package box

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/language"
)

const (
	runErrRetries = 3
	runErrTimeout = 200 * time.Millisecond

	// interruptGrace bounds the wait for isolate after an interrupt. It normally exits within
	// 20 ms, but a program it left behind can hold its output pipe open for ever.
	interruptGrace = 2 * time.Second
)

var errDirty = errors.New("sandbox runner did not exit cleanly")

var _ eval.Sandbox = &IsolateBox{}

// IsolateBox is the struct for the current box
type IsolateBox struct {
	// the mutex makes sure we don't do anything stupid while we do other stuff
	mu    sync.Mutex
	path  string
	boxID int

	memoryQuota int64

	// dirty is set when processes of a run may still be alive in the box. It must be closed, not reused.
	dirty bool

	logger *slog.Logger
}

// sandboxDevices are bound one by one, because a recursive bind of /dev would
// also expose mounts such as /dev/pts and /dev/mqueue to submissions.
var sandboxDevices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom"}

// deviceMounts returns a directory rule for each device that is a mount point of its own.
// isolate binds /dev non-recursively, so in an unprivileged LXC container, where the
// real nodes are mounted over mode-000 placeholder files, it would expose the placeholders.
func deviceMounts(devices []string) (res []language.Directory) {
	for _, dev := range devices {
		node, err := os.Stat(dev)
		if err != nil || node.Mode()&fs.ModeCharDevice == 0 {
			continue
		}
		dir, err := os.Stat(path.Dir(dev))
		if err != nil {
			continue
		}
		nodeStat, ok1 := node.Sys().(*syscall.Stat_t)
		dirStat, ok2 := dir.Sys().(*syscall.Stat_t)
		// A bind mount from the same filesystem is missed, but LXC's nodes come from the host's /dev.
		if ok1 && ok2 && nodeStat.Dev != dirStat.Dev {
			res = append(res, language.Directory{In: dev, Opts: "dev"})
		}
	}
	return res
}

// buildRunFlags compiles all flags into an array
func (b *IsolateBox) buildRunFlags(ctx context.Context, c *eval.RunConfig, metaFilePath string) (res []string) {
	res = append(res, "--box-id="+strconv.Itoa(b.boxID))

	res = append(res, "--cg", "--processes")
	// res = append(res, "--cg-timing")
	for _, dir := range slices.Concat(c.Directories, deviceMounts(sandboxDevices)) {
		if dir.Removes {
			res = append(res, "--dir="+dir.In+"=")
			continue
		}
		toAdd := "--dir="
		toAdd += dir.In
		if dir.Out == "" {
			if !dir.Verbatim {
				toAdd += "=" + dir.In
			}
		} else {
			toAdd += "=" + dir.Out
		}
		if dir.Opts != "" {
			toAdd += ":" + dir.Opts
		}
		res = append(res, toAdd)
	}

	if c.InheritEnv {
		res = append(res, "--full-env")
	}
	for _, env := range c.EnvToInherit {
		res = append(res, "--env="+env)
	}

	if c.EnvToSet != nil {
		for key, val := range c.EnvToSet {
			res = append(res, "--env="+key+"="+val)
		}
	}

	if c.EnableInternet {
		res = append(res, "--share-net")
	}

	if c.AllowINode {
		// Each set bit is a restriction. Keep all of them except i-node operations (4).
		res = append(res, "--syscalls="+strconv.Itoa(0xffff&^4))
	}

	if c.TimeLimit != 0 {
		res = append(res, "--time="+strconv.FormatFloat(c.TimeLimit, 'f', -1, 64))
	}
	if c.WallTimeLimit != 0 {
		res = append(res, "--wall-time="+strconv.FormatFloat(c.WallTimeLimit, 'f', -1, 64))
	}

	if c.MemoryLimit != 0 {
		if b.memoryQuota > 0 && int64(c.MemoryLimit) > b.memoryQuota {
			slog.InfoContext(ctx, "Memory limit supplied exceeds quota", slog.Int64("quota", b.memoryQuota), slog.Int("target_limit", c.MemoryLimit))
			c.MemoryLimit = int(b.memoryQuota)
		}
		res = append(res, "--cg-mem="+strconv.Itoa(c.MemoryLimit))
	} else if b.memoryQuota > 0 {
		// Still include a memory limit if quota is defined.
		// Just a sanity check to ensure resources aren't exhausted.
		res = append(res, "--cg-mem="+strconv.FormatInt(b.memoryQuota, 10))
	}

	if c.FileSizeLimit != 0 {
		res = append(res, "--fsize="+strconv.Itoa(c.FileSizeLimit))
	}

	if c.InputPath == "" {
		c.InputPath = "/dev/null"
	}
	if c.OutputPath == "" {
		c.OutputPath = "/dev/null"
	}
	res = append(res, "--stdin="+c.InputPath)
	res = append(res, "--stdout="+c.OutputPath)

	if c.StderrToStdout {
		res = append(res, "--stderr-to-stdout")
	} else {
		if c.StderrPath == "" {
			c.StderrPath = "/dev/null"
		}
		res = append(res, "--stderr="+c.StderrPath)
	}

	if len(metaFilePath) > 0 {
		res = append(res, "--meta="+metaFilePath)
	}

	res = append(res, "--silent", "--run", "--")

	return
}

// WriteFile writes an eval file to the specified path inside the box
func (b *IsolateBox) WriteFile(fpath string, r io.Reader, mode fs.FileMode) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return writeFile(b.getFilePath(fpath), r, mode)
}

func (b *IsolateBox) ReadFile(fpath string, w io.Writer) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return readFile(b.getFilePath(fpath), w)
}

func (b *IsolateBox) SaveFile(fpath string, wf eval.SaveFiler) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return saveFile(b.getFilePath(fpath), wf)
}

func (b *IsolateBox) GetID() int {
	return b.boxID
}

func (b *IsolateBox) MemoryQuota() int64 {
	return b.memoryQuota
}

// FileExists returns if a file exists or not
func (b *IsolateBox) FileExists(fpath string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return checkFile(b.getFilePath(fpath))
}

// getFilePath returns a path to the file location on disk of a box file
func (b *IsolateBox) getFilePath(boxpath string) string {
	return boxFilePath(b.path, boxpath)
}

func (b *IsolateBox) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	cleanup := func() error {
		return exec.Command(isolatePath, "--cg", "--box-id="+strconv.Itoa(b.boxID), "--cleanup").Run()
	}
	if cleanup() == nil {
		return nil
	}
	// A cleanup that finds live processes kills them and fails; the next one succeeds.
	return cleanup()
}

// runCommand runs isolate once. An interrupted run still returns its statistics: RunCommand decides about them.
func (b *IsolateBox) runCommand(ctx context.Context, command []string, conf *eval.RunConfig) (*eval.RunStats, error) {
	metaFile, err := os.CreateTemp("", "kn-meta-*")
	if err != nil {
		return nil, fmt.Errorf("couldn't create meta file: %w", err)
	}
	defer os.Remove(metaFile.Name())
	defer metaFile.Close()

	var isolateOut bytes.Buffer
	cmd := exec.CommandContext(ctx, isolatePath, append(b.buildRunFlags(ctx, conf, metaFile.Name()), command...)...)
	cmd.Stdout = &isolateOut
	cmd.Stderr = &isolateOut
	// Isolate handles SIGINT by killing everything in the box. Killing isolate itself would orphan the program.
	cmd.Cancel = func() error {
		return cmd.Process.Signal(os.Interrupt)
	}
	cmd.WaitDelay = interruptGrace
	err = cmd.Run()
	if state := cmd.ProcessState; state != nil {
		ws, ok := state.Sys().(syscall.WaitStatus)
		if (ok && ws.Signaled()) || errors.Is(err, exec.ErrWaitDelay) {
			b.dirty = true
			return nil, fmt.Errorf("%w: %w", errDirty, err)
		}
	}
	if _, isExit := errors.AsType[*exec.ExitError](err); err != nil && !isExit && ctx.Err() == nil {
		return nil, err
	}
	return parseMetaFile(ctx, metaFile, isolateOut), nil
}

func dumpFileListing(w io.Writer, p string, showPath string, indent string, rec bool) {
	entries, err := os.ReadDir(p)
	if err != nil {
		fmt.Fprintf(w, "%sCould not read `%s`: %#v", indent, showPath, err)
	} else {
		fmt.Fprintf(w, "%s- `%s` contents:\n", indent, showPath)
		for _, entry := range entries {
			var mode string
			info, err := entry.Info()
			if err != nil {
				mode = "ERR:" + err.Error()
			} else {
				mode = info.Mode().String()
			}

			fmt.Fprintf(w, "%s\t`%s` (mode: %s) size: %d\n", indent, info.Name(), mode, info.Size())
			if info.IsDir() && rec {
				dumpFileListing(w, path.Join(p, info.Name()), path.Join(showPath, info.Name()), indent+"\t", rec)
			}

		}
	}
}

func (b *IsolateBox) RunCommand(ctx context.Context, command []string, conf *eval.RunConfig) (*eval.RunStats, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.dirty {
		return nil, errDirty
	}

	var meta *eval.RunStats
	var err error

	if strings.HasPrefix(command[0], "/box") {
		p := b.getFilePath(command[0])
		if _, err := os.Stat(p); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				slog.WarnContext(ctx, "Executable does not exist in sandbox and will probably error", slog.Int("box_id", b.boxID))
			} else {
				slog.WarnContext(ctx, "Could not find file to run in sandbox", slog.Any("err", err))
			}
		}
	}

	for i := 1; i <= runErrRetries; i++ {
		if ctx.Err() != nil {
			return interruptedStats(ctx, meta)
		}
		meta, err = b.runCommand(ctx, command, conf)
		if errors.Is(err, errDirty) {
			slog.WarnContext(ctx, "Sandbox runner died or hung", slog.Int("box_id", b.boxID), slog.Any("err", err))
			if ctx.Err() != nil {
				// A leftover process that dies badly must not cost the manager's verdict.
				return interruptedStats(ctx, nil)
			}
			return nil, err
		}
		if ctx.Err() != nil {
			return interruptedStats(ctx, meta)
		}
		if err == nil && meta != nil && meta.Status != "XX" {
			if meta.ExitCode == 127 {
				if strings.Contains(meta.InternalMessage, "execve") { // It's text file busy, most likely...
					// Not yet marked as a stable solution
					// if i > 1 {
					// 	// Only warn if it comes to the second attempt. First error is often enough in prod
					slog.WarnContext(ctx, "Text file busy error in sandbox, will retry. Check grader.log for more details", slog.Int("box_id", b.boxID), slog.Int("attempt", i), slog.Int("max_retries", runErrRetries))
					// }
					b.logger.WarnContext(ctx, "Text file busy error, retrying", slog.Int("box_id", b.boxID), slog.Int("attempt", i), slog.Int("max_retries", runErrRetries), slog.Any("metadata", meta))
					sleep(ctx, runErrTimeout)
					continue
				}
				slog.WarnContext(ctx, "Exit code 127 in sandbox (not execve). Check grader.log for more details", slog.Int("box_id", b.boxID))
				var s strings.Builder
				dumpFileListing(&s, b.getFilePath("/"), "/", "", true)
				b.logger.WarnContext(
					ctx,
					"Exit code 127 in box",
					slog.Int("box_id", b.boxID),
					slog.Any("conf", conf),
					slog.Any("command", command),
					slog.String("internal_message", meta.InternalMessage),
					slog.String("fileListing", s.String()), // TODO: Maybe make a []string of file list?
				)
			}
			return meta, nil
		}

		if i > 1 {
			// Only warn if it comes to the second attempt. First error is often enough in prod
			slog.WarnContext(ctx, "Run error in sandbox, retrying. Check grader.log for more details", slog.Int("box_id", b.boxID), slog.Int("attempt", i), slog.Int("max_retries", runErrRetries))
		}
		b.logger.WarnContext(ctx, "Run error in box, retrying", slog.Int("box_id", b.boxID), slog.Int("attempt", i), slog.Int("max_retries", runErrRetries), slog.Any("err", err), slog.Any("metadata", meta))
		sleep(ctx, runErrTimeout)
	}
	if ctx.Err() != nil {
		return interruptedStats(ctx, meta)
	}
	return meta, err
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// interruptedStats is the outcome of a run whose context is done. Statistics are never trusted
// to tell a cancellation: a run interrupted while starting can look like a clean exit.
func interruptedStats(ctx context.Context, stats *eval.RunStats) (*eval.RunStats, error) {
	if !eval.IsRunOver(ctx) {
		return nil, ctx.Err()
	}
	if stats == nil || stats.Status == "XX" {
		stats = &eval.RunStats{Status: "SG", ExitSignal: int(syscall.SIGINT), Message: "Interrupted"}
	}
	return stats, nil
}

// New returns a new box instance from the specified ID.
//
// Keeper setup happens once, on first use. A failure is returned rather than
// fatal: CheckCanRun probes this function precisely to find out whether a
// secure sandbox is available, and killing the process here would deny the
// caller that answer (grader-serve refuses to start on its own, and the local
// grader falls back or exits by its own rules).
func New(ctx context.Context, id int, memQuota int64, logger *slog.Logger) (eval.Sandbox, error) {
	if err := keeperInit(ctx); err != nil {
		return nil, err
	}
	ret, err := exec.Command(isolatePath, "--cg", fmt.Sprintf("--box-id=%d", id), "--init").CombinedOutput()
	if strings.HasPrefix(string(ret), "Box already exists") {
		slog.InfoContext(ctx, "Box reset", slog.Int("id", id))
		if out, err := exec.Command(isolatePath, "--cg", fmt.Sprintf("--box-id=%d", id), "--cleanup").CombinedOutput(); err != nil {
			slog.WarnContext(ctx, "Could not clean up sandbox", slog.Any("err", err), slog.String("stdout", string(out)))
		}
		return New(ctx, id, memQuota, logger)
	}

	if strings.Contains(string(ret), "incompatible control group mode") { // Created without --cg
		slog.InfoContext(ctx, "Box reset", slog.Int("id", id))
		if out, err := exec.Command(isolatePath, fmt.Sprintf("--box-id=%d", id), "--cleanup").CombinedOutput(); err != nil {
			slog.WarnContext(ctx, "Could not clean up non-cgroup sandbox", slog.Any("err", err), slog.String("stdout", string(out)))
		}
		return New(ctx, id, memQuota, logger)
	}

	if strings.HasPrefix(string(ret), "Must be started as root") {
		if err := os.Chown(isolatePath, 0, 0); err != nil {
			slog.WarnContext(ctx, "Could not chown root the isolate binary", slog.Any("err", err))
			return nil, err
		}
		return New(ctx, id, memQuota, logger)
	}

	if err != nil {
		return nil, err
	}

	return &IsolateBox{path: strings.TrimSpace(string(ret)), boxID: id, memoryQuota: memQuota, logger: logger}, nil
}

func IsolateVersion() string {
	ret, err := exec.Command(isolatePath, "--version").CombinedOutput()
	if err != nil {
		return "precompiled?"
	}
	line, _, _ := bytes.Cut(ret, []byte{'\n'})
	return strings.TrimPrefix(string(line), "The process isolator ")
}

// parseMetaFile parses a specified meta file
func parseMetaFile(ctx context.Context, r io.Reader, out bytes.Buffer) *eval.RunStats {
	if r == nil {
		return nil
	}
	var file = new(eval.RunStats)

	file.InternalMessage = out.String()

	s := bufio.NewScanner(r)

	for s.Scan() {
		key, val, found := strings.Cut(s.Text(), ":")
		if !found {
			continue
		}
		switch key {
		case "cg-mem":
			file.Memory, _ = strconv.Atoi(val)
		case "exitcode":
			file.ExitCode, _ = strconv.Atoi(val)
		case "exitsig":
			file.ExitSignal, _ = strconv.Atoi(val)
		case "killed":
			file.Killed = true
		case "message":
			file.Message = val
		case "status":
			file.Status = val
		case "time":
			file.Time, _ = strconv.ParseFloat(val, 64)
		case "time-wall":
			// file.WallTime, _ = strconv.ParseFloat(val, 32)
			continue
		case "cg-oom-killed":
			file.MemoryLimitExceeded = true
		case "max-rss", "csw-voluntary", "csw-forced", "cg-enabled":
			continue
		default:
			slog.InfoContext(ctx, "Unknown isolate stat", slog.String("key", key), slog.String("value", val))
			continue
		}
	}

	return file
}
