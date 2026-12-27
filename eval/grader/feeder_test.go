package grader

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubEval stands in for evaluation: a submission runs until the test finishes it.
type stubEval struct {
	mu      sync.Mutex
	running map[int]chan struct{}
	order   []int
}

func (e *stubEval) ids() (fresh, reevals int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id := range e.running {
		if id >= firstReeval {
			reevals++
		} else {
			fresh++
		}
	}
	return fresh, reevals
}

// finish ends a running submission, any or only a re-evaluation.
func (e *stubEval) finish(reeval bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, ch := range e.running {
		if !reeval || id >= firstReeval {
			close(ch)
			delete(e.running, id)
			return
		}
	}
}

const firstReeval = 1000

func TestFeeder(t *testing.T) {
	env := sudoapitest.New(t, "grader_feeder")
	config.SetLogToFile(false) // or NewHandler creates a logs directory here
	fillQueue := func() {
		env.Exec(`DELETE FROM submissions;
			INSERT INTO submissions (id, user_id, problem_id, language, status) SELECT i, 3, 1, 'cpp17', 'waiting' FROM generate_series(1, 40) i;
			INSERT INTO submissions (id, user_id, problem_id, language, status) SELECT 1000 + i, 3, 1, 'cpp17', 'reevaling' FROM generate_series(0, 39) i`)
	}

	start := func(t *testing.T, limit int) (*stubEval, *Handler, context.CancelFunc) {
		require.NoError(t, flags.GraderMaxSubmissions.Update(env.Ctx(), limit))
		h, err := NewHandler(env.Base)
		require.NoError(t, err)
		e := &stubEval{running: map[int]chan struct{}{}}
		h.execute = func(ctx context.Context, _ *dispatch.Unit, sub *kilonova.Submission) {
			ch := make(chan struct{})
			e.mu.Lock()
			e.running[sub.ID] = ch
			e.order = append(e.order, sub.ID)
			e.mu.Unlock()
			select {
			case <-ch:
				env.Base.UpdateWorkingSubmission(ctx, sub.ID, kilonova.SubmissionUpdate{Status: kilonova.StatusFinished})
			case <-ctx.Done():
			}
		}
		ctx, cancel := context.WithCancel(env.Ctx())
		h.started.Store(true)
		runner := dispatch.New(slog.Default(), dispatch.NewExecutor(nil, nil, dispatch.Cost{Slots: 4, MemoryKB: 1})).Runner(nil, nil)
		go func() {
			defer close(h.stopped)
			h.handle(ctx, runner)
		}()
		h.Wake()
		return e, h, cancel
	}
	eventually := func(t *testing.T, e *stubEval, fresh, reevals int) {
		t.Helper()
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			f, r := e.ids()
			require.Equal(c, [2]int{fresh, reevals}, [2]int{f, r})
		}, 3*time.Second, 5*time.Millisecond)
	}

	t.Run("16 places", func(t *testing.T) {
		fillQueue()
		e, h, cancel := start(t, 16)
		defer cancel()
		eventually(t, e, 14, 2)
		for range 5 { // the freed place goes to the kind that lost it, and the share holds
			e.finish(true)
			eventually(t, e, 14, 2)
			e.finish(false)
			eventually(t, e, 14, 2)
		}
		subs, err := env.Base.RawSubmissions(env.Ctx(), kilonova.SubmissionFilter{Status: kilonova.StatusWorking})
		require.NoError(t, err)
		require.Len(t, subs, 16, "the rest must keep their status")

		// Queued again while in flight: it must not run twice at once.
		env.Exec(`UPDATE submissions SET status = 'reevaling' WHERE status = 'working'`)
		h.Wake()
		time.Sleep(100 * time.Millisecond)
		eventually(t, e, 14, 2)

		cancel()
		h.Close(t.Context())
		require.Empty(t, h.inFlight, "Close returned before the submissions in flight")
		seen := map[int]bool{}
		for _, id := range e.order {
			require.False(t, seen[id], "submission %d ran twice", id)
			seen[id] = true
		}
	})

	t.Run("0 means the number of slots", func(t *testing.T) {
		fillQueue()
		e, h, cancel := start(t, 0)
		eventually(t, e, 3, 1)
		cancel()
		h.Close(t.Context())
	})

	t.Run("queued again during its evaluation", func(t *testing.T) {
		env.Exec(`DELETE FROM submissions; INSERT INTO submissions (id, user_id, problem_id, language, status) VALUES (1, 3, 1, 'cpp17', 'waiting')`)
		e, h, cancel := start(t, 1)
		eventually(t, e, 1, 0)
		require.NoError(t, env.Base.ResetProblemSubmissions(env.Ctx(), &kilonova.Problem{ID: 1}))
		e.finish(false)
		eventually(t, e, 1, 0)
		require.Equal(t, []int{1, 1}, e.order, "the re-evaluation was lost")
		require.NoError(t, env.Base.ResetSubmission(env.Ctx(), 1))
		e.finish(false)
		eventually(t, e, 1, 0)
		require.Equal(t, []int{1, 1, 1}, e.order, "the reset was lost")
		e.finish(false)
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			sub, err := env.Base.RawSubmission(env.Ctx(), 1)
			require.NoError(c, err)
			require.Equal(c, kilonova.StatusFinished, sub.Status)
		}, 3*time.Second, 5*time.Millisecond)
		cancel()
		h.Close(t.Context())
	})

	t.Run("one place is shared in turns", func(t *testing.T) {
		env.Exec(`DELETE FROM submissions; INSERT INTO submissions (id, user_id, problem_id, language, status)
			VALUES (1, 3, 1, 'cpp17', 'waiting'), (2, 3, 1, 'cpp17', 'waiting'), (1000, 3, 1, 'cpp17', 'reevaling'), (1001, 3, 1, 'cpp17', 'reevaling')`)
		e, h, cancel := start(t, 1)
		for n := 1; n <= 4; n++ {
			require.Eventually(t, func() bool {
				e.mu.Lock()
				defer e.mu.Unlock()
				return len(e.order) == n && len(e.running) == 1
			}, 3*time.Second, 5*time.Millisecond)
			e.finish(false)
		}
		require.Equal(t, []int{1000, 1, 1001, 2}, e.order)
		cancel()
		h.Close(t.Context())
	})
}
