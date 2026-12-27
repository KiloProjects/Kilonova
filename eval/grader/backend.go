package grader

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/box"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/scheduler"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/spf13/afero"
)

// Backend is the sandbox side of grading: the box scheduler (local isolate or a
// remote grader), its scratch store and the language inventory. Build one per
// process and share it between every tenant's Handler, so box IDs and the
// memory budget are handed out once and all tasks wait in one queue.
type Backend struct {
	sched      eval.Box3Scheduler
	dispatcher *dispatch.Dispatcher
	langs      eval.LanguageManager
}

// NewBackend connects to the sandbox described by conf. scratchDir is only used
// in local mode.
func NewBackend(ctx context.Context, conf config.EvalConf, scratchDir string) (*Backend, error) {
	initLogger()
	if conf.IsRemote() {
		return newRemoteBackend(ctx, conf)
	}
	return newLocalBackend(ctx, conf, scratchDir)
}

// runner is one tenant's front on the shared dispatcher, bound to its datastore and flags.
func (b *Backend) runner(base *sudoapi.BaseAPI) *dispatch.Runner {
	return b.dispatcher.Runner(base.DataStore(), func() bool { return flags.GraderPreemption.Of(base.Flagset()) })
}

func (b *Backend) Close(ctx context.Context) error {
	return b.sched.Close(ctx)
}

func newLocalBackend(ctx context.Context, conf config.EvalConf, scratchDir string) (*Backend, error) {
	var boxFunc scheduler.BoxFunc
	var boxVersion = "NONE"
	if scheduler.CheckCanRun(ctx, box.New) {
		boxFunc = box.New
		boxVersion = box.IsolateVersion()
	} else if scheduler.CheckCanRun(ctx, box.NewStupid) && conf.AllowInsecureSandbox {
		slog.WarnContext(ctx, "Secure sandbox not found. Using stupid sandbox")
		boxFunc = box.NewStupid
		boxVersion = "stupid"
	}
	if boxFunc == nil {
		return nil, errors.New("no local sandbox available and eval mode is not remote")
	}

	if err := os.MkdirAll(scratchDir, 0777); err != nil {
		return nil, fmt.Errorf("couldn't create scratch dir: %w", err)
	}
	scratchFS := afero.NewBasePathFs(afero.NewOsFs(), scratchDir)
	sc := scratch.New(scratchFS)
	// Fixed dir + orphan janitor, so files left by a crash are reaped on the next run.
	// NOTE: TTL hardcoded to grader-serve's default
	go scratch.PeriodicSweep(ctx, scratchFS, 15*time.Minute, time.Hour, graderLogger)

	slog.InfoContext(ctx, "Trying to spin up local grader")
	bm, err := scheduler.New(conf.StartingBox, conf.NumConcurrent, conf.GlobalMaxMem, graderLogger, sc, boxFunc)
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "Running local grader", slog.String("version", boxVersion))

	capacity := dispatch.Cost{Slots: conf.NumConcurrent, MemoryKB: conf.GlobalMaxMem}
	dispatcher := dispatch.New(graderLogger, dispatch.NewExecutor(bm, sc, capacity))
	// Version probes only move byte files, so they need no tenant datastore.
	langs := scheduler.NewLanguageManager(ctx, dispatcher.Runner(nil, nil), graderLogger)
	return &Backend{sched: bm, dispatcher: dispatcher, langs: langs}, nil
}

// newRemoteBackend wires the platform against a remote grader: JSON control plane
// (GraderClient) + HTTP data plane (scratch), both on the grader's one TLS+token
// endpoint. No local sandbox is created.
func newRemoteBackend(ctx context.Context, conf config.EvalConf) (*Backend, error) {
	rc := conf.Remote
	if rc.Endpoint == "" || rc.Token == "" {
		return nil, fmt.Errorf("KN_EVAL_MODE=remote requires KN_EVAL_REMOTE_ENDPOINT and KN_EVAL_REMOTE_TOKEN")
	}
	// One transport for both planes: the control plane and the /scratch data
	// plane must never disagree about whether the grader is verified.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if conf.AllowInsecureSandbox {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in, local/dev only
		slog.WarnContext(ctx, "Grader certificate verification is DISABLED (KN_SANDBOX_ALLOW_INSECURE). Never do this in production",
			slog.String("endpoint", rc.Endpoint))
	}

	// Bounded per-transfer so a dropped connection fails the eval fast instead of
	// hanging (design D2). ponytail: 60s covers the largest test file; lift to a
	// config field if real transfers approach it.
	scratchClient := &http.Client{Timeout: 60 * time.Second, Transport: transport}
	remoteScratch, err := scratch.NewHTTP(scratchClient, rc.Endpoint+"/scratch", rc.Token)
	if err != nil {
		return nil, fmt.Errorf("couldn't set up remote scratch: %w", err)
	}

	client := scheduler.NewGraderClient(&http.Client{Transport: transport}, rc.Endpoint, rc.Token)
	executor := dispatch.NewExecutor(client, remoteScratch, dispatch.Cost{}) // the grader reports its capacity below
	dispatcher := dispatch.New(graderLogger, executor)
	// The grader may be down or mid-deploy when the platform starts. Nothing is
	// evaluated without its language inventory, so keep asking until it answers.
	var langs eval.LanguageManager
	err = retry(ctx, time.Second, time.Minute, func() (err error) {
		langs, err = scheduler.NewRemoteLanguageManager(ctx, client, graderLogger, func(capacity dispatch.Cost) {
			dispatcher.SetCapacity(executor, capacity)
			slog.InfoContext(ctx, "Remote grader capacity", slog.Int("slots", capacity.Slots), slog.Int64("max_mem_kb", capacity.MemoryKB))
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't fetch remote language inventory: %w", err)
	}

	slog.InfoContext(ctx, "Running remote grader", slog.String("endpoint", rc.Endpoint))
	return &Backend{sched: client, dispatcher: dispatcher, langs: langs}, nil
}

// retry calls try until it succeeds or ctx ends. It waits first after the first
// failure and twice as long after each further one, up to limit.
func retry(ctx context.Context, first, limit time.Duration, try func() error) error {
	for delay := first; ; delay = min(2*delay, limit) {
		err := try()
		if err == nil {
			return nil
		}
		// The text, not the error under "err": the platform's logger drops records
		// whose err is a network error, and this one must be seen.
		slog.WarnContext(ctx, "Grader is not reachable, retrying", slog.String("reason", err.Error()), slog.Duration("retry_in", delay))
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
	}
}
