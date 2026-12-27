package dispatch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// interruptTime is how long a fakeGrader run takes to end once interrupted.
const interruptTime = 10 * time.Millisecond

// fakeGrader runs each command for the time in its RunConfig and checks that it never
// holds more than its capacity. Command[0] is the task's name.
type fakeGrader struct {
	t        *testing.T
	capacity Cost
	fail     map[string]error

	mu     sync.Mutex
	used   Cost
	starts []string
}

func (g *fakeGrader) run(ctx context.Context, name string, seconds float64, cost Cost) error {
	g.mu.Lock()
	g.used = g.used.add(cost)
	g.starts = append(g.starts, name)
	if !g.used.fits(g.capacity) {
		g.t.Errorf("%s: %+v in use of %+v", name, g.used, g.capacity)
	}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.used = g.used.sub(cost)
		g.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		time.Sleep(interruptTime)
		return ctx.Err()
	case <-time.After(time.Duration(seconds * float64(time.Second))):
		return g.fail[name]
	}
}

func (g *fakeGrader) RunBox3(ctx context.Context, req *eval.Box3Request, mem int64) (*eval.Box3Response, error) {
	if err := g.run(ctx, req.Command[0], req.RunConfig.TimeLimit, Cost{1, mem}); err != nil {
		return nil, err
	}
	return &eval.Box3Response{Stats: &eval.RunStats{Message: req.Command[0]}}, nil
}

func (g *fakeGrader) RunMultibox3(ctx context.Context, req *eval.Multibox3Request, mgrMem, userMem int64) (*eval.Box3Response, []*eval.RunStats, error) {
	users := len(req.UserSandboxConfigs)
	err := g.run(ctx, req.ManagerSandbox.Command[0], req.ManagerSandbox.RunConfig.TimeLimit, Cost{1 + users, mgrMem + int64(users)*userMem})
	// As the real scheduler does; a rerun must not see it.
	require.Empty(g.t, req.ManagerSandbox.RunConfig.Directories)
	req.ManagerSandbox.RunConfig.Directories = append(req.ManagerSandbox.RunConfig.Directories, language.Directory{In: "/fifo0"})
	if err != nil {
		return nil, nil, err
	}
	return &eval.Box3Response{Stats: &eval.RunStats{Message: req.ManagerSandbox.Command[0]}}, make([]*eval.RunStats, users), nil
}

func (g *fakeGrader) Close(context.Context) error { return nil }

func (g *fakeGrader) started() []string {
	synctest.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.starts...)
}

type fixture struct {
	*fakeGrader
	d       *Dispatcher
	ex      *Executor
	r       *Runner
	preempt bool
}

// withGrader runs f in a synctest bubble, so sleeping costs no time and Wait is exact,
// and checks that all capacity is free at the end.
func withGrader(t *testing.T, slots int, f func(t *testing.T, fx *fixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		capacity := Cost{slots, 1024}
		g := &fakeGrader{t: t, capacity: capacity, fail: map[string]error{}}
		fx := &fixture{fakeGrader: g, ex: NewExecutor(g, scratch.New(afero.NewMemMapFs()), capacity), preempt: true}
		fx.d = New(slog.New(slog.DiscardHandler), fx.ex)
		fx.r = fx.d.Runner(nil, func() bool { return fx.preempt })
		f(t, fx)
		time.Sleep(time.Hour)
		synctest.Wait()
		require.Equal(t, capacity, fx.ex.free())
		require.Empty(t, fx.d.queue)
	})
}

// resolve returns the name of the task that ran.
func resolve(res Result, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return res.Box.Stats.Message, nil
}

func task(name string, seconds float64, memKB int64) Task[string] {
	return Task[string]{Resolve: resolve, Request: Request{MemQuota: memKB, Box: &eval.Box2Request{
		Command: []string{name}, RunConfig: &eval.RunConfig{TimeLimit: seconds},
	}}}
}

func communication(name string, seconds float64, users int) Task[string] {
	manager := task(name, seconds, 1).Request.Box
	return Task[string]{Resolve: resolve, Request: Request{MemQuota: 1, UserMemQuota: 1, Multibox: &eval.Multibox2Request{
		ManagerSandbox:     manager,
		UserSandboxConfigs: slicesRepeat(&eval.Box2Request{RunConfig: &eval.RunConfig{}}, users),
	}}}
}

func slicesRepeat(req *eval.Box2Request, n int) (res []*eval.Box2Request) {
	for range n {
		res = append(res, req)
	}
	return res
}

func requireResult(t *testing.T, h *Handle[string], want string) {
	t.Helper()
	got, err := h.Wait(t.Context())
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestCapacity(t *testing.T) {
	t.Run("slots", func(t *testing.T) {
		withGrader(t, 4, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			for range 10 {
				u.Submit(t.Context(), Needed, task("a", 1, 1))
			}
			require.Len(t, fx.started(), 4)
		})
	})
	t.Run("communication waits for all its slots and is not overtaken", func(t *testing.T) {
		withGrader(t, 3, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			u.Submit(t.Context(), Needed, task("a", 1, 1))
			u.Submit(t.Context(), Needed, communication("comm", 1, 2))
			u.Submit(t.Context(), Needed, task("b", 1, 1))
			require.Equal(t, []string{"a"}, fx.started())
			time.Sleep(time.Second)
			require.Equal(t, []string{"a", "comm"}, fx.started())
			time.Sleep(time.Second)
			require.Equal(t, []string{"a", "comm", "b"}, fx.started())
		})
	})
	t.Run("memory", func(t *testing.T) {
		withGrader(t, 4, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			u.Submit(t.Context(), Needed, task("a", 1, 768))
			u.Submit(t.Context(), Needed, task("b", 1, 512))
			require.Equal(t, []string{"a"}, fx.started())
		})
	})
	t.Run("a task that can never fit fails at once", func(t *testing.T) {
		withGrader(t, 2, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			_, err := u.Submit(t.Context(), Needed, task("big", 1, 2048)).Wait(t.Context())
			require.ErrorIs(t, err, ErrTooLarge)
			require.ErrorContains(t, err, "2048 KB of memory")
			_, err = u.Submit(t.Context(), Needed, communication("comm", 1, 2)).Wait(t.Context())
			require.ErrorIs(t, err, ErrTooLarge)
			require.ErrorContains(t, err, "3 sandboxes")
			require.Empty(t, fx.started())
		})
	})
	t.Run("capacity is refreshed", func(t *testing.T) {
		withGrader(t, 2, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			u.Submit(t.Context(), Needed, task("a", 1, 1024))
			queued := u.Submit(t.Context(), Needed, task("b", 1, 1024))
			fx.d.SetCapacity(fx.ex, Cost{2, 512})
			_, err := queued.Wait(t.Context())
			require.ErrorContains(t, err, "512 KB")
			fx.d.SetCapacity(fx.ex, fx.capacity)
		})
	})
}

func TestOrder(t *testing.T) {
	withGrader(t, 1, func(t *testing.T, fx *fixture) {
		a, b := fx.r.Admit(), fx.r.Admit()
		a.Submit(t.Context(), Needed, task("first", 1, 1))
		synctest.Wait()
		spec := a.Submit(t.Context(), Speculative, task("a-spec", 1, 1))
		promoted := a.Submit(t.Context(), Speculative, task("a-promoted", 1, 1))
		b.Submit(t.Context(), Needed, task("b1", 1, 1))
		b.Submit(t.Context(), Needed, task("b2", 1, 1))
		a.Submit(t.Context(), Needed, task("a2", 1, 1))
		promoted.Promote()
		requireResult(t, spec, "a-spec")
		require.Equal(t, []string{"first", "a-promoted", "a2", "b1", "b2", "a-spec"}, fx.started())
	})
	t.Run("a later unit uses spare slots", func(t *testing.T) {
		withGrader(t, 4, func(t *testing.T, fx *fixture) {
			a, b := fx.r.Admit(), fx.r.Admit()
			a.Submit(t.Context(), Needed, task("a", 1, 1))
			for range 4 {
				b.Submit(t.Context(), Needed, task("b", 1, 1))
			}
			require.ElementsMatch(t, []string{"a", "b", "b", "b"}, fx.started())
		})
	})
}

func TestCancel(t *testing.T) {
	// A cancelled task must not reach its resolver.
	watched := func(t *testing.T, name string) Task[string] {
		tk := task(name, 10, 1)
		tk.Resolve = func(Result, error) (string, error) { t.Errorf("%s was resolved", name); return "", nil }
		return tk
	}
	t.Run("queued", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			u.Submit(t.Context(), Needed, task("a", 1, 1))
			h := u.Submit(t.Context(), Needed, watched(t, "b"))
			h.Cancel()
			_, err := h.Wait(t.Context())
			require.ErrorIs(t, err, ErrCancelled)
			time.Sleep(time.Minute)
			require.Equal(t, []string{"a"}, fx.started())
		})
	})
	t.Run("running, capacity is held until the run has ended", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			h := u.Submit(t.Context(), Needed, watched(t, "a"))
			u.Submit(t.Context(), Needed, task("b", 1, 1))
			synctest.Wait()
			h.Cancel()
			h.Cancel()
			_, err := h.Wait(t.Context())
			require.ErrorIs(t, err, ErrCancelled)
			require.Equal(t, []string{"a"}, fx.started())
			time.Sleep(interruptTime)
			require.Equal(t, []string{"a", "b"}, fx.started())
		})
	})
	t.Run("through the context", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			ctx, cancel := context.WithCancel(t.Context())
			u := fx.r.Admit()
			running := u.Submit(ctx, Needed, watched(t, "a"))
			queued := u.Submit(ctx, Needed, watched(t, "b"))
			synctest.Wait()
			cancel()
			late := u.Submit(ctx, Needed, watched(t, "c"))
			for _, h := range []*Handle[string]{running, queued, late} {
				_, err := h.Wait(t.Context())
				require.ErrorIs(t, err, ErrCancelled)
				require.ErrorIs(t, err, context.Canceled)
			}
			require.Equal(t, []string{"a"}, fx.started())
		})
	})
	t.Run("a finished task is left alone", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			h := fx.r.Admit().Submit(t.Context(), Speculative, task("a", 1, 1))
			requireResult(t, h, "a")
			h.Cancel()
			h.Promote()
			requireResult(t, h, "a")
		})
	})
}

func TestChain(t *testing.T) {
	withGrader(t, 1, func(t *testing.T, fx *fixture) {
		u := fx.r.Admit()
		blocker := u.Submit(t.Context(), Needed, task("blocker", 1, 1))
		other := u.Submit(t.Context(), Speculative, task("other", 1, 1))
		c := u.Chain(Speculative)
		first := c.Submit(t.Context(), task("first", 1, 1))
		c.Promote() // the current task overtakes, and so does the next one
		requireResult(t, blocker, "blocker")
		requireResult(t, first, "first")
		requireResult(t, c.Submit(t.Context(), task("second", 1, 1)), "second")
		requireResult(t, other, "other")
		require.Equal(t, []string{"blocker", "first", "other", "second", "other"}, fx.started())
	})
}

func TestChainKeepsItsPlace(t *testing.T) {
	withGrader(t, 1, func(t *testing.T, fx *fixture) {
		u := fx.r.Admit()
		a, b := u.Chain(Speculative), u.Chain(Speculative)
		blocker := u.Submit(t.Context(), Needed, task("blocker", 1, 1))
		b1 := b.Submit(t.Context(), task("b1", 1, 1))
		a1 := a.Submit(t.Context(), task("a1", 1, 1))
		last := u.Submit(t.Context(), Speculative, task("last", 1, 1))
		requireResult(t, blocker, "blocker")
		requireResult(t, a1, "a1") // b1 starts now
		a2 := a.Submit(t.Context(), task("a2", 1, 1))
		requireResult(t, b1, "b1")
		requireResult(t, a2, "a2")
		requireResult(t, last, "last")
		require.Equal(t, []string{"blocker", "a1", "b1", "a2", "last"}, fx.started())
	})
}

func TestPreemption(t *testing.T) {
	t.Run("least work is lost, and the task is rerun", func(t *testing.T) {
		withGrader(t, 2, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			old := u.Submit(t.Context(), Speculative, task("old", 10, 1))
			time.Sleep(8 * time.Second)
			recent := u.Submit(t.Context(), Speculative, task("recent", 10, 1))
			time.Sleep(time.Second)
			needed := u.Submit(t.Context(), Needed, task("needed", 5, 1))
			require.Equal(t, []string{"old", "recent"}, fx.started())
			time.Sleep(interruptTime)
			require.Equal(t, []string{"old", "recent", "needed"}, fx.started())
			requireResult(t, needed, "needed")
			requireResult(t, old, "old")
			requireResult(t, recent, "recent")
			require.Equal(t, []string{"old", "recent", "needed", "recent"}, fx.started())
		})
	})
	t.Run("the latest admitted unit pays, and one slot costs one task", func(t *testing.T) {
		withGrader(t, 3, func(t *testing.T, fx *fixture) {
			a, b := fx.r.Admit(), fx.r.Admit()
			b.Submit(t.Context(), Speculative, task("b", 100, 1))
			time.Sleep(time.Second)
			a.Submit(t.Context(), Speculative, task("a", 100, 1))
			a.Submit(t.Context(), Speculative, task("a", 100, 1))
			synctest.Wait()
			a.Submit(t.Context(), Needed, task("n1", 200, 1))
			a.Submit(t.Context(), Speculative, task("a3", 1, 1)) // another dispatch while b is ending
			time.Sleep(interruptTime)
			require.Equal(t, []string{"b", "a", "a", "n1"}, fx.started())
		})
	})
	t.Run("a large victim spares the small ones", func(t *testing.T) {
		withGrader(t, 3, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			u.Submit(t.Context(), Speculative, task("large", 100, 900))
			time.Sleep(time.Second)
			u.Submit(t.Context(), Speculative, task("small", 100, 100))
			synctest.Wait()
			u.Submit(t.Context(), Needed, task("needed", 100, 800))
			time.Sleep(interruptTime)
			require.Equal(t, []string{"large", "small", "needed"}, fx.started())
			fx.d.mu.Lock()
			defer fx.d.mu.Unlock()
			require.Len(t, fx.ex.running, 2)
		})
	})
	t.Run("a communication run is staged afresh", func(t *testing.T) {
		withGrader(t, 3, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			comm := u.Submit(t.Context(), Speculative, communication("comm", 1, 2))
			synctest.Wait()
			u.Submit(t.Context(), Needed, task("needed", 1, 1))
			requireResult(t, comm, "comm")
			require.Equal(t, []string{"comm", "needed", "comm"}, fx.started())
		})
	})
	t.Run("needed work is never interrupted", func(t *testing.T) {
		withGrader(t, 2, func(t *testing.T, fx *fixture) {
			early, late := fx.r.Admit(), fx.r.Admit()
			late.Submit(t.Context(), Needed, task("late", 2, 1))
			promoted := late.Submit(t.Context(), Speculative, task("promoted", 1, 1))
			synctest.Wait()
			promoted.Promote()
			early.Submit(t.Context(), Needed, task("early", 1, 1))
			time.Sleep(interruptTime)
			require.Equal(t, 2, len(fx.started()))
			requireResult(t, promoted, "promoted")
			require.Equal(t, "early", fx.started()[2])
		})
	})
	t.Run("a task promoted while being preempted returns as needed", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			early, late := fx.r.Admit(), fx.r.Admit()
			h := early.Submit(t.Context(), Speculative, task("spec", 1, 1))
			synctest.Wait()
			late.Submit(t.Context(), Needed, task("late1", 1, 1))
			late.Submit(t.Context(), Needed, task("late2", 1, 1))
			h.Promote()
			requireResult(t, h, "spec")
			require.Equal(t, []string{"spec", "spec"}, fx.started()[:2])
		})
	})
	t.Run("nothing is interrupted when it would not help", func(t *testing.T) {
		withGrader(t, 3, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			u.Submit(t.Context(), Needed, task("needed", 1, 600))
			spec := u.Submit(t.Context(), Speculative, task("spec", 0.5, 100))
			synctest.Wait()
			u.Submit(t.Context(), Needed, task("big", 1, 600))
			requireResult(t, spec, "spec")
			require.Equal(t, []string{"needed", "spec"}, sorted(fx.started()))
		})
	})
	t.Run("cancelling a task that is being preempted", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			u := fx.r.Admit()
			spec := u.Submit(t.Context(), Speculative, task("spec", 1, 1))
			synctest.Wait()
			needed := u.Submit(t.Context(), Needed, task("needed", 1, 1))
			spec.Cancel()
			requireResult(t, needed, "needed")
			require.Equal(t, []string{"spec", "needed"}, fx.started())
		})
	})
	t.Run("switched off", func(t *testing.T) {
		withGrader(t, 1, func(t *testing.T, fx *fixture) {
			fx.preempt = false
			u := fx.r.Admit()
			spec := u.Submit(t.Context(), Speculative, task("spec", 1, 1))
			synctest.Wait()
			needed := u.Submit(t.Context(), Needed, task("needed", 1, 1))
			requireResult(t, spec, "spec")
			requireResult(t, needed, "needed")
			require.Equal(t, []string{"spec", "needed"}, fx.started())
		})
	})
}

func sorted(s []string) []string {
	if len(s) == 2 && s[0] > s[1] {
		s[0], s[1] = s[1], s[0]
	}
	return s
}

func TestExecutorFailure(t *testing.T) {
	withGrader(t, 1, func(t *testing.T, fx *fixture) {
		down := errors.New("grader down")
		fx.fail["a"] = down
		u := fx.r.Admit()
		failing := u.Submit(t.Context(), Needed, task("a", 1, 1))
		next := u.Submit(t.Context(), Needed, task("b", 1, 1))
		_, err := failing.Wait(t.Context())
		require.ErrorIs(t, err, down)
		require.NotErrorIs(t, err, ErrCancelled)
		requireResult(t, next, "b")
	})
}

// copyGrader returns its only input file as "/box/out" and "/box/saved".
type copyGrader struct {
	fakeGrader
	scratch eval.Scratch
}

func (g *copyGrader) RunBox3(_ context.Context, req *eval.Box3Request, _ int64) (*eval.Box3Response, error) {
	files := map[string]string{}
	for _, path := range req.OutputFilePaths {
		r, err := g.scratch.ReadFile(req.InputFiles[0].Identifier)
		if err != nil {
			return nil, err
		}
		if files[path], err = g.scratch.SaveFile(r); err != nil {
			return nil, err
		}
	}
	return &eval.Box3Response{Stats: &eval.RunStats{}, Files: files}, nil
}

// TestStaging: files travel datastore -> scratch -> datastore, and scratch is left empty.
func TestStaging(t *testing.T) {
	store, err := datastore.New(afero.NewMemMapFs())
	require.NoError(t, err)
	require.NoError(t, store.Tests().WriteFile("1.in", strings.NewReader("payload")))
	scratchFS := afero.NewMemMapFs()
	sc := scratch.New(scratchFS)
	g := &copyGrader{scratch: sc}
	d := New(slog.New(slog.DiscardHandler), NewExecutor(g, sc, Cost{1, 1}))
	unit := d.Runner(store, nil).Admit()

	run := func(input string) (Result, error) {
		return unit.Submit(t.Context(), Needed, Task[Result]{
			Request: Request{Box: &eval.Box2Request{
				InputBucketFiles:  map[string]*eval.BucketFile{"/box/in": {Bucket: datastore.BucketTypeTests, Filename: input}},
				RunConfig:         &eval.RunConfig{},
				OutputByteFiles:   []string{"/box/out"},
				OutputBucketFiles: map[string]*eval.BucketFile{"/box/saved": {Bucket: datastore.BucketTypeSubtests, Filename: "7"}},
			}},
			Resolve: func(res Result, err error) (Result, error) { return res, err },
		}).Wait(t.Context())
	}

	res, err := run("1.in")
	require.NoError(t, err)
	require.Equal(t, "payload", string(res.Box.ByteFiles["/box/out"]))
	require.Equal(t, []string{"/box/saved"}, res.Box.BucketFiles)
	r, err := store.Subtests().Reader("7")
	require.NoError(t, err)
	saved, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, "payload", string(saved))

	_, err = run("missing.in")
	require.Error(t, err)

	left, err := afero.ReadDir(scratchFS, ".")
	if err == nil {
		require.Empty(t, left)
	}
}
