---
title: Configuration and the v26.09 migration
---

# Overview

Starting with v26.09, Kilonova no longer reads `config.toml` or `grader.toml`. Configuration is split in two:

| Kind | Where it lives | Examples |
|---|---|---|
| Host wiring, set once per deployment | `KN_*` environment variables | database DSN, data and log directories, SMTP credentials, sandbox capacity, remote grader endpoint and TLS files |
| Instance settings, editable at runtime | the `flags` table in PostgreSQL (admin UI → *Flags*, or the config form on the admin page) | default language, per-test memory cap, banned hot problems, every feature toggle |

The process never reads or writes a configuration file: flags are stored in the database (see *Flag storage* below). Environment variables are documented by the binary itself: `kn --help` lists the platform variables, `kn grader-serve --help` the grader ones, and `.env.example` in the repository has all of them with comments.

!!! note "Precedence"
    An explicit CLI flag (`--data-dir /srv/kn`) wins over the process environment, which wins over a `.env` file in the working directory, which wins over the built-in default. `.env` is read by the process itself, so it also works under `sudo ./kn main`.

# Migrating an existing deployment

`config.toml`, `grader.toml` and `flags.json` are no longer read. To convert them, run `kn config-migrate` from v26.09, then upgrade.

!!! tip "Docker and orchestrators"
    You don't need `.env` at all. Pass the variables through `environment:` / `env_file:` in Compose, or as secrets in Kubernetes, and mount only the data directory — flags live in the database, so nothing else needs to be writable. Leaving `KN_DB_DSN` empty makes the driver use the standard libpq variables (`PGHOST`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, `PGSSLMODE`, ...), which most Postgres images and operators already provide.

# Variable reference

## Platform (`kn main`)

| Variable | Default | Replaces | Notes |
|---|---|---|---|
| `KN_DATA_DIR` | *(required)* | `common.data_dir` | absolute root directory: datastore buckets plus `logs/` |
| `KN_DEBUG` | `false` | `common.debug` | |
| `KN_LOG_FILE` | `true` | *(new)* | also write rotating logs under `$KN_DATA_DIR/logs`; stdout always gets them. Containers set this `false`, which sends the dedicated logs (`db.log`, `grader.log`, ...) to stdout too |
| `KN_HOST_PREFIX` | `http://localhost:8070` | `common.host_prefix` | public URL; used for CORS and as the OIDC issuer |
| `KN_DB_DSN` | *(empty)* | `common.db_dsn` | empty falls back to `PG*` variables |
| `KN_DB_RUN_MIGRATIONS` | `true` | flag `behavior.db.run_migrations` | |
| `KN_DB_LOG_SQL` | `false` | flag `behavior.db.log_sql` | debugging |
| `KN_DB_COUNT_QUERIES` | `false` | flag `behavior.db.count_queries` | debugging |
| `KN_LISTEN` | `localhost:8070` | flags `server.listen.host` / `port` | web server bind address |
| `KN_TRUE_IP_HEADER` | *(empty)* | flag `server.listen.true_ip_header` | e.g. `X-Forwarded-For` behind a reverse proxy |
| `KN_PROMETHEUS_LISTEN` | *(empty)* | flags `integrations.prometheus.enabled` / `port` | e.g. `:8071`; empty disables `/metrics` |
| `KN_MAXMIND_DB` | `/usr/share/GeoIP/GeoLite2-City.mmdb` | flag `integrations.maxmind.db_path` | |
| `KN_OTEL_ENABLED` | `false` | flag `integrations.otel.enabled` | endpoint from the standard `OTEL_*` variables; also read by `kn grader-serve` |
| `KN_DISCORD_TOKEN` | *(empty)* | flags `integrations.discord.enabled` / `token` | a set token enables the integration |
| `KN_DISCORD_CLIENT_ID` / `KN_DISCORD_CLIENT_SECRET` | *(empty)* | flags `integrations.discord.client_*` | |
| `KN_OPENAI_TOKEN` | *(empty)* | flag `integrations.openai.token` | enables statement translation/transcription; no longer visible to templates |
| `KN_OPENAI_MODEL` / `KN_OPENAI_VISION_MODEL` | `gpt-5.6-sol` | flags `integrations.openai.default_model` / `vision_model` | the per-request model field is gone |

| `KN_SMTP_HOST` | *(empty)* | `email.enabled` + `email.host` | `host:port`; empty disables mail |
| `KN_SMTP_USERNAME` | | `email.username` | |
| `KN_SMTP_PASSWORD` | | `email.password` | |
| `KN_SMTP_FROM` | username | `email.sendAs` | |
| `KN_MAIL_DIR` | *(empty)* | | development: write each email as an `.eml` file in this directory instead of sending it; wins over SMTP |
| `KN_EVAL_MODE` | `local` | `eval.mode` | `local`, `remote`, or `off` (grade nothing: for a second platform on a database that another one grades) |
| `KN_EVAL_REMOTE_ENDPOINT` | | `eval.remote.endpoint` | required in remote mode, e.g. `https://grader:9000` |
| `KN_EVAL_REMOTE_TOKEN` | | `eval.remote.token` | required in remote mode |

## Sandbox capacity (`kn main` in local mode, and `kn grader-serve`)

| Variable | Default | Replaces |
|---|---|---|
| `KN_SANDBOX_NUM_CONCURRENT` | `3` | `eval.num_concurrent` / `grader.num_concurrent` |
| `KN_SANDBOX_GLOBAL_MAX_MEM_KB` | `2097152` | `eval.global_max_mem_kb` / `grader.global_max_mem_kb` |
| `KN_SANDBOX_STARTING_BOX` | `1` | `eval.starting_box` / `grader.starting_box` |
| `KN_SANDBOX_ENSURE_CG_KEEPER` | `false` | flag `feature.grader.ensure_keeper` |
| `KN_SANDBOX_ALLOW_INSECURE` | `false` | flag `feature.grader.force_secure_sandbox` (inverted) |

The meaning of `KN_SANDBOX_ALLOW_INSECURE` follows `KN_EVAL_MODE`, and it is never for production either way: in `local` mode it allows the insecure stupidbox fallback when isolate is missing, and in `remote` mode it skips verification of the grader's TLS certificate, which is what lets a development stack use a self-signed one. The connection is still TLS and the bearer token is still required. `KN_SANDBOX_ENSURE_CG_KEEPER` makes the grader prepare isolate's cgroup subtree itself instead of relying on the `isolate-cg-keeper` systemd unit; enable it in containers, and leave it off on a host where that unit runs.

These were editable from the admin page before v26.09 but only took effect after a restart, so they are now environment-only.

## Remote grader (`kn grader-serve`)

| Variable | Default | Replaces | Notes |
|---|---|---|---|
| `KN_DATA_DIR` | *(required)* | parent of `grader.scratch_dir` | absolute root directory: `scratch/` (served on `/scratch`) and `logs/` |
| `KN_GRADER_LISTEN` | `:9000` | `grader.listen` | |
| `KN_GRADER_TLS_CERT` | *(required)* | `grader.cert_file` | |
| `KN_GRADER_TLS_KEY` | *(required)* | `grader.key_file` | |
| `KN_GRADER_SCRATCH_TTL_SEC` | `3600` | `grader.scratch_ttl_sec` | orphan cleanup; keep it far above the longest eval |
| `KN_GRADER_CLIENT_<NAME>` | *(at least one)* | `[[grader.client]]` | one variable per client; `KN_GRADER_CLIENT_KILONOVA=<token>` registers client `kilonova` |


`grader-serve` ignores the platform variables other than `KN_DATA_DIR`, `KN_SANDBOX_*` and `KN_OTEL_ENABLED`. With OpenTelemetry enabled on both processes, the platform sends its trace context on every `/run/*` and `/languages` request and the grader continues that trace; give each process its own `OTEL_SERVICE_NAME` to tell them apart. The migration tool derives its `KN_DATA_DIR` from the parent of the legacy `scratch_dir`, so `/var/lib/kilonova/scratch` keeps working unchanged.

## Flag storage

Runtime flags live in the `flags` table of the platform database, one row per flag. They are loaded after migrations run and before the first request is served; an admin edit writes exactly that one row.

## Running under your own name

An instance that is not kilonova.ro sets these on the admin settings page, under *Site identity*:

| Flag | Default | Effect |
|---|---|---|
| `frontend.navbar.branding` | `Kilonova` | site name in the navbar, page titles, front page, web app manifest and emails; the footer says "Powered by Kilonova" whatever the name |
| `admin.mailer.branding` | *(empty)* | a different name for emails |
| `frontend.footer.contact_email` | `admin@kilonova.ro` | contact address; empty hides the link |
| `frontend.footer.source_url` | the upstream repository | source code link; an instance running a modified version must link its own source (AGPL-3.0, section 13) |
| `frontend.legal.terms_url`, `frontend.legal.privacy_url` | *(empty)* | where `/termsOfService` and `/privacyPolicy` redirect, such as a blog post; empty shows the texts of kilonova.ro, which name it as the operator |

## Moved to the flag store

| Flag | Default | Replaces |
|---|---|---|
| `frontend.default_language` | `en` | `common.default_language` |
| `eval.test_max_mem_kb` | `655360` | `common.test_max_mem_kb` |
| `frontend.banned_hot_problems` | `[]` | `frontend.banned_hot_problems` |

All three remain editable from the config form on the admin page and are stored in the database. An invalid default language now falls back to English with a warning instead of refusing to start.

## Removed

The flags listed in the tables above with a `flag ...` origin no longer exist as flags; they were read once at startup, so editing them from the admin page never took effect anyway. `feature.grader.isolate_config_path` was never read and is dropped without replacement.

`common.log_dir`
 and `grader.scratch_dir` have no replacement: both processes use `$KN_DATA_DIR/logs`, and the grader uses `$KN_DATA_DIR/scratch`. Move or symlink your old log directory if you want the history in one place.

`KN_CONF_PATH`,
 `KN_GRADER_CONF_PATH`, `-c/--config` on `kn main` and `--grader-config` on `kn grader-serve`.
