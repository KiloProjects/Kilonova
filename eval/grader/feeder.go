package grader

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var (
	workingUpdate = kilonova.SubmissionUpdate{Status: kilonova.StatusWorking}

	// grader.log is process-wide: one Backend and possibly one Handler per tenant share it.
	openAction   sync.Once
	closeAction  sync.Once
	logFile      io.Writer
	graderLogger *slog.Logger
)

// Handler evaluates one tenant's submissions, several at a time.
type Handler struct {
	base     *sudoapi.BaseAPI
	wakeChan chan struct{}

	// execute evaluates one admitted submission. A field so tests can stand in for the sandbox.
	execute func(ctx context.Context, unit *dispatch.Unit, sub *kilonova.Submission)

	started atomic.Bool
	stopped chan struct{} // closed once Start has returned

	mu         sync.Mutex
	inFlight   map[int]*evaluation // by submission ID
	lastReeval bool                // whether the last admitted submission was one; used by feed alone
}

type evaluation struct {
	reeval bool
	cancel context.CancelFunc
}

// initLogger opens grader.log once per process; Backend and every Handler share it.
func initLogger() {
	openAction.Do(func() {
		// 80 MB: most rows are near-identical so they compress very small.
		logFile = config.LogWriter("grader.log", 80)
		lvl := slog.LevelInfo
		if kilonova.DebugMode() {
			lvl = slog.LevelDebug
		}
		graderLogger = slog.New(slog.NewJSONHandler(logFile, &slog.HandlerOptions{
			AddSource: true,
			Level:     lvl,
		}))
	})
}

// NewHandler is one tenant's grader: it feeds base's waiting submissions to the
// shared Backend passed to Start.
func NewHandler(base *sudoapi.BaseAPI) (*Handler, error) {
	initLogger()
	return &Handler{
		base: base, wakeChan: make(chan struct{}, 1),
		stopped: make(chan struct{}), inFlight: make(map[int]*evaluation),
	}, nil
}

func (h *Handler) Wake() {
	select {
	case h.wakeChan <- struct{}{}:
	default:
	}
}

// Cancel implements [sudoapi.Grader].
func (h *Handler) Cancel(subID int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	ev, ok := h.inFlight[subID]
	if ok {
		ev.cancel()
	}
	return ok
}

func (h *Handler) runSubmission(ctx context.Context, unit *dispatch.Unit, langMgr eval.LanguageManager, sub *kilonova.Submission) {
	ctx, span := otel.Tracer("grader").Start(ctx, "RunSubmission", trace.WithNewRoot(),
		trace.WithAttributes(attribute.Int("submission.id", sub.ID)))
	defer span.End()

	if err := executeSubmission(ctx, h.base, unit, langMgr, sub); err != nil {
		slog.WarnContext(ctx, "Couldn't run submission", slog.Any("err", err))
	}
}

// places returns how many more submissions may be admitted, and how many of them may be re-evaluations.
func (h *Handler) places(limit int) (total, reevals int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	total, reevals = limit-len(h.inFlight), max(1, limit/8)
	for _, ev := range h.inFlight {
		if ev.reeval {
			reevals--
		}
	}
	return total, min(total, reevals)
}

// feed fills the free places. Re-evaluations go first, because their share is capped: that way
// fresh submissions cannot starve them. With a single place the two kinds take turns instead.
func (h *Handler) feed(ctx context.Context, runner *dispatch.Runner, wg *sync.WaitGroup) {
	limit := flags.GraderMaxSubmissions.Of(h.base.Flagset())
	if limit <= 0 {
		limit = max(1, runner.Slots())
	}

	kinds := []bool{true, false}
	if limit == 1 && h.lastReeval {
		kinds = []bool{false, true}
	}
	for _, reeval := range kinds {
		free, reevals := h.places(limit)
		if reeval {
			free = reevals
		}
		if free <= 0 {
			continue
		}
		subs, err := h.nextSubmissions(ctx, reeval, free)
		if err != nil {
			slog.WarnContext(ctx, "Couldn't get queued submissions", slog.Bool("reeval", reeval), slog.Any("err", err))
			continue
		}
		if len(subs) > 0 {
			graderLogger.InfoContext(ctx, "Found queued submissions", slog.Bool("reeval", reeval), slog.Int("count", len(subs)))
		}
		for _, sub := range subs {
			h.admit(ctx, runner, wg, sub, reeval)
		}
	}
}

// nextSubmissions returns the oldest queued submissions that are not in flight. One that is
// can be queued again: re-evaluating a whole problem also marks what is being evaluated.
func (h *Handler) nextSubmissions(ctx context.Context, reeval bool, count int) ([]*kilonova.Submission, error) {
	h.mu.Lock()
	inFlight := maps.Clone(h.inFlight)
	h.mu.Unlock()

	filter := kilonova.SubmissionFilter{Status: kilonova.StatusWaiting, Ascending: true, Limit: count + len(inFlight)}
	if reeval {
		filter.Status = kilonova.StatusReevaling
	}
	subs, err := h.base.RawSubmissions(ctx, filter)
	if err != nil {
		return nil, err
	}
	subs = slices.DeleteFunc(subs, func(sub *kilonova.Submission) bool { _, ok := inFlight[sub.ID]; return ok })
	return subs[:min(count, len(subs))], nil
}

func (h *Handler) admit(ctx context.Context, runner *dispatch.Runner, wg *sync.WaitGroup, sub *kilonova.Submission, reeval bool) {
	// In flight from here on, so that Cancel reaches it while it is being prepared.
	ctx, cancel := context.WithCancel(ctx)
	h.mu.Lock()
	h.inFlight[sub.ID] = &evaluation{reeval, cancel}
	h.mu.Unlock()
	leave := func() {
		cancel()
		h.mu.Lock()
		delete(h.inFlight, sub.ID)
		h.mu.Unlock()
	}

	sub, err := h.prepare(ctx, sub, reeval)
	if err != nil || sub == nil {
		if err != nil {
			slog.WarnContext(ctx, "Couldn't prepare submission for evaluation", slog.Any("err", err))
		}
		leave()
		return
	}
	h.lastReeval = reeval

	unit := runner.Admit()
	wg.Go(func() {
		defer func() {
			leave()
			h.Wake()
		}()
		h.execute(ctx, unit, sub)
	})
}

// prepare marks a submission from the queue as working. It returns nil if the submission
// was cancelled or deleted since the queue was read.
func (h *Handler) prepare(ctx context.Context, queued *kilonova.Submission, reeval bool) (*kilonova.Submission, error) {
	sub, err := h.base.RawSubmission(ctx, queued.ID)
	if kilonova.ErrorCode(err) == 404 || err == nil && sub.Status != queued.Status {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if reeval {
		if err := h.base.ResetSubmission(ctx, sub.ID); err != nil {
			return nil, err
		}
		if sub, err = h.base.RawSubmission(ctx, sub.ID); err != nil {
			return nil, err
		}
	}
	return sub, h.base.UpdateSubmission(ctx, sub.ID, workingUpdate)
}

// handle feeds submissions until ctx ends, then waits for those in flight: their tasks are cancelled with ctx.
func (h *Handler) handle(ctx context.Context, runner *dispatch.Runner) error {
	var wg sync.WaitGroup
	defer wg.Wait()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-h.wakeChan:
		case <-ticker.C:
		}
		h.feed(ctx, runner, &wg)
	}
}

// Start runs this tenant's feed loop on backend until ctx ends. It does not close
// backend, which other tenants may share.
func (h *Handler) Start(ctx context.Context, backend *Backend) error {
	h.started.Store(true)
	defer close(h.stopped)

	h.execute = func(ctx context.Context, unit *dispatch.Unit, sub *kilonova.Submission) {
		h.runSubmission(ctx, unit, backend.langs, sub)
	}
	h.base.RegisterGrader(h) // To allow waking from outside grader
	h.base.RegisterLanguageManager(backend.langs)

	runner := backend.runner(h.base)
	runs := customrun.New(ctx, runner, h.base.DataStore(), graderLogger, func() int { return flags.CustomRunsMaxConcurrent.Of(h.base.Flagset()) })
	h.base.RegisterCustomRuns(runs)
	defer runs.Close()

	slog.InfoContext(ctx, "Connected to eval")

	if err := h.handle(ctx, runner); err != nil {
		slog.ErrorContext(ctx, "Handling error", slog.Any("err", err))
		return err
	}
	return nil
}

// Close waits, until ctx ends, for the submissions in flight. The context given to Start must have ended.
func (h *Handler) Close(ctx context.Context) {
	if h.started.Load() {
		select {
		case <-h.stopped:
		case <-ctx.Done():
			slog.WarnContext(ctx, "Submissions were still in flight at shutdown")
		}
	}
	closeAction.Do(func() {
		// Nothing to close when logs go to stdout (KN_LOG_FILE=false).
		if c, ok := logFile.(io.Closer); ok {
			if err := c.Close(); err != nil {
				slog.WarnContext(ctx, "Error closing grader.log", slog.Any("err", err))
			}
		}
	})
}
