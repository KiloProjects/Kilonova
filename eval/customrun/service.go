package customrun

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/tasks"
)

const (
	retention       = 10 * time.Minute // of a final result
	retainedPerUser = 3
)

var (
	errCancelled = errors.New("execution cancelled")
	errExpired   = errors.New("execution expired")
)

// Job is an execution to be created.
type Job struct {
	Spec   *Spec
	Limits Limits

	UserID    int
	ProblemID int // 0 for a standalone execution; only logged
	Deadline  time.Duration

	// Exempt lifts the per-user limits: PerMinute, and one execution at a time.
	Exempt    bool
	PerMinute int // 0 means no limit
}

// Service holds the executions of one instance.
type Service struct {
	ctx           context.Context // ends them all
	runner        *dispatch.Runner
	store         *datastore.Manager
	logger        *slog.Logger
	maxConcurrent func() int

	wg sync.WaitGroup

	mu         sync.Mutex
	closed     bool
	executions map[string]*execution
	waiting    []*execution // in creation order
	active     int          // admitted, and not yet done with their sandboxes
	created    map[int][]time.Time
}

// execution is guarded by Service.mu, except for the fields above the blank line.
type execution struct {
	id     string
	userID int
	ctx    context.Context
	cancel context.CancelCauseFunc

	job              *Job // nil once final: it holds the source and the inputs
	view             Execution
	created, started time.Time
	ended            time.Time
}

// New returns a service whose executions end with ctx. maxConcurrent is how many may
// compile or run at once.
func New(ctx context.Context, runner *dispatch.Runner, store *datastore.Manager, logger *slog.Logger, maxConcurrent func() int) *Service {
	return &Service{
		ctx: ctx, runner: runner, store: store, logger: logger, maxConcurrent: maxConcurrent,
		executions: make(map[string]*execution), created: make(map[int][]time.Time),
	}
}

// Close waits for the executions in flight. The context given to New must have ended.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.wg.Wait()
}

// Create queues an execution and returns its identifier.
func (s *Service) Create(job *Job) (string, error) {
	if err := job.Spec.validate(s.runner, job.Limits); err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return "", kilonova.Statusf(http.StatusServiceUnavailable, "The platform is shutting down")
	}
	now := time.Now()
	if !job.Exempt {
		if err := s.checkUser(job, now); err != nil {
			return "", err
		}
		s.created[job.UserID] = append(s.created[job.UserID], now)
	}

	ctx, cancel := context.WithCancelCause(s.ctx)
	ctx, stop := context.WithDeadlineCause(ctx, now.Add(job.Deadline), errExpired)
	e := &execution{
		id: rand.Text(), userID: job.UserID, ctx: ctx,
		cancel: func(cause error) { cancel(cause); stop() },
		job:    job, view: Execution{State: StateQueued, Results: []Result{}}, created: now,
	}
	s.executions[e.id] = e
	s.waiting = append(s.waiting, e)
	// Whatever the execution is doing when its context ends, it is over at that moment.
	context.AfterFunc(ctx, func() { s.settle(e, StateCancelled, "") })
	s.admit()
	return e.id, nil
}

func (s *Service) checkUser(job *Job, now time.Time) error {
	for id, times := range s.created {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
		if s.created[id] = times; len(times) == 0 {
			delete(s.created, id)
		}
	}
	if job.PerMinute > 0 && len(s.created[job.UserID]) >= job.PerMinute {
		return kilonova.Statusf(http.StatusTooManyRequests, "You cannot create more than %d executions in a minute, please wait a bit", job.PerMinute)
	}
	for _, e := range s.executions {
		if e.userID == job.UserID && !e.view.State.Final() {
			return kilonova.Statusf(http.StatusTooManyRequests, "Your previous execution has not finished yet")
		}
	}
	return nil
}

// Get returns an execution to its creator or to an admin.
func (s *Service) Get(id string, userID int, admin bool) (*Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.find(id, userID, admin)
	if err != nil {
		return nil, err
	}
	view := e.view
	view.Results = slices.Clone(view.Results)
	return &view, nil
}

// Cancel stops an execution. It does nothing to a final one.
func (s *Service) Cancel(id string, userID int, admin bool) error {
	s.mu.Lock()
	e, err := s.find(id, userID, admin)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	e.cancel(errCancelled)
	s.settle(e, StateCancelled, "")
	return nil
}

func (s *Service) find(id string, userID int, admin bool) (*execution, error) {
	e, ok := s.executions[id]
	if !ok || (e.userID != userID && !admin) {
		return nil, kilonova.Statusf(http.StatusNotFound, "Execution not found")
	}
	return e, nil
}

// admit starts executions while there is room. s.mu must be held.
func (s *Service) admit() {
	for len(s.waiting) > 0 && s.active < max(1, s.maxConcurrent()) && !s.closed {
		e := s.waiting[0]
		s.waiting = slices.Delete(s.waiting, 0, 1)
		s.active++
		e.started, e.view.State = time.Now(), StateCompiling
		spec := e.job.Spec
		s.wg.Go(func() {
			defer func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.active--
				s.admit()
			}()
			state, message := s.run(e, spec)
			s.settle(e, state, message)
		})
	}
}

// update changes what can be read about an execution that is not over.
func (s *Service) update(e *execution, change func(view *Execution)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !e.view.State.Final() {
		change(&e.view)
	}
}

// settle ends an execution, once: the first caller wins, unless its context ended before.
func (s *Service) settle(e *execution, state State, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.view.State.Final() {
		return
	}
	if cause := context.Cause(e.ctx); cause != nil {
		state, message = StateCancelled, ""
		if errors.Is(cause, errExpired) {
			state = StateExpired
		}
	}
	job := e.job
	e.view.State, e.view.Message, e.ended, e.job = state, message, time.Now(), nil
	e.cancel(nil) // for its timer
	s.waiting = slices.DeleteFunc(s.waiting, func(w *execution) bool { return w == e })
	s.forgetOld(e)

	var inputs int
	for _, input := range job.Spec.Inputs {
		inputs += len(input)
	}
	queued := e.ended.Sub(e.created)
	if !e.started.IsZero() {
		queued = e.started.Sub(e.created)
	}
	slog.InfoContext(e.ctx, "Custom execution ended",
		slog.String("id", e.id), slog.Int("user_id", e.userID), slog.Int("problem_id", job.ProblemID),
		slog.Bool("communication", job.Spec.Communication != nil), slog.String("lang", job.Spec.Program.Lang.InternalName()),
		slog.Int("source_size", len(job.Spec.Program.Source)), slog.Int("inputs", len(job.Spec.Inputs)), slog.Int("inputs_size", inputs),
		slog.String("state", string(state)), slog.Duration("queued", queued), slog.Duration("total", e.ended.Sub(e.created)))
}

// forgetOld drops the oldest results of the user whose execution has just ended, and e itself later.
func (s *Service) forgetOld(e *execution) {
	time.AfterFunc(retention, func() {
		// Again: a compilation cancelled at its very end may have stored its program after it was removed.
		s.remove(s.tempFile(e.id + ".bin"))
		s.remove(s.tempFile(e.id + "-manager.bin"))
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.executions, e.id)
	})
	kept := slices.SortedFunc(maps.Values(s.executions), func(a, b *execution) int { return cmp.Or(b.ended.Compare(a.ended), b.created.Compare(a.created)) })
	kept = slices.DeleteFunc(kept, func(o *execution) bool { return o.userID != e.userID || !o.view.State.Final() })
	for _, old := range kept[min(retainedPerUser, len(kept)):] {
		delete(s.executions, old.id)
	}
}

// run compiles and runs an admitted execution and returns the state it ends in, with the message
// of a failed one. They do not matter if the execution's context has ended meanwhile.
func (s *Service) run(e *execution, spec *Spec) (State, string) {
	unit := s.runner.Admit()
	binary := s.tempFile(e.id + ".bin")
	defer s.remove(binary)
	compiled, message := s.compile(e, unit, spec.Program, binary)
	if message != "" {
		return StateFailed, message
	}
	s.update(e, func(view *Execution) { view.Compile = compiled })
	if !compiled.Success {
		return StateFinished, ""
	}

	var manager *eval.BucketFile
	if comm := spec.Communication; comm != nil && comm.Prepare != nil {
		var err error
		if manager, err = comm.Prepare(e.ctx, unit); err != nil {
			return StateFailed, err.Error()
		}
	} else if comm != nil {
		manager = s.tempFile(e.id + "-manager.bin")
		defer s.remove(manager)
		compiled, message := s.compile(e, unit, comm.Manager, manager)
		if message != "" {
			return StateFailed, message
		}
		s.update(e, func(view *Execution) { view.ManagerCompile = compiled })
		if !compiled.Success {
			return StateFinished, ""
		}
	}

	s.update(e, func(view *Execution) { view.State = StateRunning })
	for _, input := range spec.Inputs {
		var result Result
		if spec.Communication != nil {
			resp, err := unit.Submit(e.ctx, dispatch.Needed, spec.communicationTask(e.ctx, binary, manager, input, s.logger)).Wait(e.ctx)
			if err != nil || resp.Manager == nil {
				return StateFailed, "The sandbox could not run the program"
			}
			result = spec.communicationResult(resp)
		} else {
			resp, err := unit.Submit(e.ctx, dispatch.Needed, spec.batchTask(e.ctx, binary, input, s.logger)).Wait(e.ctx)
			if err != nil || resp.Stats == nil {
				return StateFailed, "The sandbox could not run the program"
			}
			result = spec.batchResult(resp)
		}
		s.update(e, func(view *Execution) { view.Results = append(view.Results, result) })
	}
	return StateFinished, ""
}

// compile returns a message instead if the compiler could not be run.
func (s *Service) compile(e *execution, unit *dispatch.Unit, program *tasks.Program, file *eval.BucketFile) (*Compilation, string) {
	resp, err := tasks.Compile(e.ctx, unit, program.CompileRequest(file, s.store), s.logger)
	if err != nil || (!resp.Success && resp.Stats == nil) {
		return nil, "The compiler could not be run"
	}
	return &Compilation{Success: resp.Success, Output: cmp.Or(resp.Output, resp.Other)}, ""
}

// tempFile names a compiled program. Those of submissions are numbers.
func (s *Service) tempFile(name string) *eval.BucketFile {
	return &eval.BucketFile{Bucket: datastore.BucketTypeCompiles, Filename: "run-" + name, Mode: 0777}
}

func (s *Service) remove(file *eval.BucketFile) {
	if err := s.store.Compilations().RemoveFile(file.Filename); err != nil {
		slog.WarnContext(s.ctx, "Couldn't remove compiled program", slog.Any("err", err))
	}
}
