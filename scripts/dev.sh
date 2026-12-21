#!/usr/bin/env bash
# Runs this checkout against the development database, next to whatever else
# is running: its own port, its own log, mail written to files.
#
#   scripts/dev.sh start [--grade]   build, then (re)start the platform on :$KN_DEV_PORT
#   scripts/dev.sh stop              stop what start started
#   scripts/dev.sh status
#   scripts/dev.sh psql [ARGS...]    psql on the development database
#   scripts/dev.sh kn ARGS...        a kn subcommand of this checkout, e.g.
#                                    kn impersonate-token --username NAME, kn flag list
#   scripts/dev.sh reload-flags      make the platform on :$KN_DEV_PORT read the flags table
#                                    again, e.g. after `kn flag set`
#
# Without --grade the platform runs with KN_EVAL_MODE=off, so it is safe beside
# another platform on the same database. --grade also starts `kn grader-serve`
# (as root, isolate needs it) from the same build and lets the platform grade:
# only one platform per database may do that.
#
# Environment: KN_DEV_PORT (8071), and KN_DEV_VM (ubuntu), the OrbStack machine
# that holds Postgres and isolate; set it empty to run on this host instead.
# Everything else comes from .env in the repository root.
set -euo pipefail
cd "$(dirname "$0")/.."

ROOT=$PWD
PORT=${KN_DEV_PORT:-8071}
VM=${KN_DEV_VM-ubuntu}
STATE=$ROOT/.dev
BIN=$STATE/kn
URL=http://localhost:$PORT

if [[ -n $VM ]]; then
	# The repository is mounted in the machine under the same path.
	vm() { orb -m "$VM" "$@"; }
	goos=linux
else
	vm() { "$@"; }
	goos=$(go env GOOS)
fi

build() {
	mkdir -p "$STATE"
	GOOS=$goos CGO_ENABLED=0 go build -o "$BIN" ./cmd/kn
}

# A process is ours when it runs this checkout's binary: no pid files to go stale.
pids() { vm pgrep -f "^$BIN $1" || true; }

stop_one() { # name, kn subcommand, kill prefix
	local pid
	pid=$(pids "$2")
	[[ -z $pid ]] && return 0
	vm $3 kill $pid
	for _ in $(seq 50); do
		[[ -z $(pids "$2") ]] && { echo "stopped $1 (pid $pid)" >&2; return 0; }
		sleep 0.2
	done
	echo "$1 (pid $pid) did not stop" >&2
	return 1
}

stop() {
	stop_one platform main ""
	stop_one grader grader-serve "sudo"
}

# wait_for NAME SUBCOMMAND LOG CHECK...: until CHECK succeeds; fails early when the process died.
wait_for() {
	local name=$1 sub=$2 log=$3
	shift 3
	for _ in $(seq 100); do
		"$@" >/dev/null 2>&1 && return 0
		if [[ -z $(pids "$sub") ]]; then
			echo "$name exited while starting; last lines of $log:" >&2
			tail -n 25 "$log" >&2
			return 1
		fi
		sleep 0.4
	done
	echo "$name did not come up in 60 s; see $log" >&2
	return 1
}

start() {
	local grade=false
	[[ ${1-} == --grade ]] && grade=true

	echo "building..." >&2
	go generate ./...
	pnpm -C web/assets build >"$STATE/assets.log" 2>&1 || { tail -n 30 "$STATE/assets.log" >&2; exit 1; }
	build
	stop

	local mode=(KN_EVAL_MODE=off)
	if $grade; then
		local other
		other=$(vm pgrep -af '[^ ]*kn[^ /]* main$' | grep -v "^[0-9]* $BIN " || true)
		if [[ -n $other ]]; then
			echo "another platform is running, and only one may grade a database:" >&2
			echo "$other" >&2
			exit 1
		fi
		mode=()
		# The platform connects to the grader once, at startup, and both must be the same build.
		vm bash -c "setsid nohup sudo '$BIN' grader-serve >'$STATE/grader.log' 2>&1 &"
		wait_for grader grader-serve "$STATE/grader.log" vm bash -c \
			'set -a; . ./.env; set +a; exec 3<>"/dev/tcp/127.0.0.1/${KN_GRADER_LISTEN##*:}"'
	fi

	# KN_LOG_FILE=false: stdout already has everything, and run.log belongs to the other platform.
	vm bash -c "setsid nohup env ${mode[*]-} KN_LISTEN=0.0.0.0:$PORT KN_HOST_PREFIX=$URL \
		KN_MAIL_DIR='$STATE/mail' KN_LOG_FILE=false '$BIN' main >'$STATE/platform.log' 2>&1 &"
	wait_for platform main "$STATE/platform.log" curl -fsS -m 2 "$URL/healthz"
	status
}

status() {
	local pid
	pid=$(pids main)
	if [[ -n $pid ]]; then
		echo "platform: pid $pid, $URL, healthz $(curl -s -o /dev/null -m 2 -w '%{http_code}' "$URL/healthz" || true)"
		echo "          log $STATE/platform.log, mail $STATE/mail/"
	else
		echo "platform: not running"
	fi
	pid=$(pids grader-serve)
	if [[ -n $pid ]]; then
		echo "grader:   pid $pid, log $STATE/grader.log"
	else
		echo "grader:   not running (the platform does not grade)"
	fi
}

dev_psql() { vm bash -c 'set -a; . ./.env; set +a; exec psql "$KN_DB_DSN" "$@"' _ "$@"; }

# The endpoint wants an admin session: any admin will do, and the session ends right after.
reload_flags() {
	local admin sid rc=0
	build
	admin=$(dev_psql -At -c "SELECT name FROM users WHERE admin ORDER BY id LIMIT 1")
	sid=$(vm env KN_LOG_FILE=false "$BIN" impersonate-token --username "$admin" 2>/dev/null)
	curl -fsS -m 10 -X POST -H "Authorization: $sid" "$URL/api/admin/v2/flags/reload" || rc=$?
	curl -s -m 10 -o /dev/null -X POST -H 'Sec-Fetch-Site: same-origin' -H "Origin: $URL" -b "kn-sessionid=$sid" "$URL/logout" || true
	[[ $rc -eq 0 ]] && echo "flags reloaded on $URL" >&2
	return $rc
}

cmd=${1-}
[[ $# -gt 0 ]] && shift
case $cmd in
start) start "$@" ;;
stop) stop ;;
status) status ;;
psql) dev_psql "$@" ;;
reload-flags) reload_flags ;;
kn)
	build
	vm env KN_LOG_FILE=false "$BIN" "$@"
	;;
*)
	sed -n '2,/^set -euo/p' "$0" | sed '$d; s/^# \{0,1\}//' >&2
	exit 2
	;;
esac
