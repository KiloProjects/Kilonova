// Package dispatch decides which sandbox task runs next.
//
// Every submission is admitted as a Unit, which submits Tasks. A Dispatcher keeps
// them in one queue and sends a task to an Executor only when that executor has
// room for it. Needed tasks run before speculative ones and may interrupt them.
package dispatch

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/KiloProjects/kilonova/eval"
)

// ErrCancelled is what a cancelled task resolves to. It is never a verdict.
var ErrCancelled = errors.New("sandbox task cancelled")

// ErrTooLarge is the error of a task that no executor has the capacity for. Its message is safe to show to users.
var ErrTooLarge = errors.New("task is too large")

// Tier is how badly a task's result is wanted.
type Tier int

const (
	// Speculative tasks fill sandboxes that would otherwise idle, and give way to needed ones.
	Speculative Tier = iota
	Needed
)

// Cost is what a task takes from an executor while it runs. It also describes an executor's capacity.
type Cost struct {
	Slots    int
	MemoryKB int64
}

func (c Cost) add(o Cost) Cost   { return Cost{c.Slots + o.Slots, c.MemoryKB + o.MemoryKB} }
func (c Cost) sub(o Cost) Cost   { return Cost{c.Slots - o.Slots, c.MemoryKB - o.MemoryKB} }
func (c Cost) fits(in Cost) bool { return c.Slots <= in.Slots && c.MemoryKB <= in.MemoryKB }

// Request is one run: Box alone, or Multibox for a communication run.
type Request struct {
	Box      *eval.Box2Request
	Multibox *eval.Multibox2Request

	// MemQuota is the memory reserved for the box or, in a communication run, for the manager's.
	MemQuota int64
	// UserMemQuota is the memory reserved for each user sandbox of a communication run.
	UserMemQuota int64
}

func (r Request) cost() Cost {
	if r.Multibox == nil {
		return Cost{Slots: 1, MemoryKB: r.MemQuota}
	}
	users := len(r.Multibox.UserSandboxConfigs)
	return Cost{Slots: 1 + users, MemoryKB: r.MemQuota + int64(users)*r.UserMemQuota}
}

// Result is what the sandbox returned. In a communication run, Box is the manager's response.
type Result struct {
	Box       *eval.Box2Response
	UserStats []*eval.RunStats
}

// Task is a sandbox request and the function that gives its outcome a type.
type Task[T any] struct {
	Request Request
	// Resolve gets the response, or the error of an executor that could not run the
	// request. It is not called for a cancelled task.
	Resolve func(Result, error) (T, error)
}

// Handle refers to a submitted task.
type Handle[T any] struct {
	d   *Dispatcher
	job *job

	val T
	err error
}

// Wait returns the task's typed result. It returns early if ctx ends, which does not cancel the task.
func (h *Handle[T]) Wait(ctx context.Context) (T, error) {
	select {
	case <-h.job.done:
		return h.val, h.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

// Promote makes a speculative task needed. If it is already running, the run goes on
// and can no longer be interrupted for other work.
func (h *Handle[T]) Promote() { h.d.promote(h.job) }

// Cancel withdraws the task: a queued one never runs, a running one is interrupted.
func (h *Handle[T]) Cancel() { h.d.cancel(h.job, context.Canceled) }

// Runner submits the work of one instance, whose datastore holds the files its tasks name.
type Runner struct {
	d       *Dispatcher
	store   eval.Store
	preempt func() bool
}

// Runner binds the dispatcher to an instance's datastore, which may be nil if its tasks only
// use byte files. preempt tells whether its needed work may interrupt speculative work.
func (d *Dispatcher) Runner(store eval.Store, preempt func() bool) *Runner {
	return &Runner{d: d, store: store, preempt: preempt}
}

// Slots is how many sandboxes the executors run in parallel.
func (r *Runner) Slots() int { return r.d.slots() }

// Unit is a piece of work, such as a submission, whose tasks go before those of units admitted later.
type Unit struct {
	r     *Runner
	order int64
}

func (r *Runner) Admit() *Unit { return &Unit{r: r, order: r.d.admitted.Add(1)} }

// Submit queues a task. Cancelling ctx cancels it.
func (u *Unit) Submit[T any](ctx context.Context, tier Tier, task Task[T]) *Handle[T] {
	return u.submit(ctx, tier, 0, task)
}

func (u *Unit) submit[T any](ctx context.Context, tier Tier, seq int64, task Task[T]) *Handle[T] {
	h := &Handle[T]{d: u.r.d}
	h.job = &job{
		ctx:     ctx,
		runner:  u.r,
		req:     task.Request,
		cost:    task.Request.cost(),
		tier:    tier,
		order:   u.order,
		seq:     seq,
		done:    make(chan struct{}),
		resolve: func(res Result, err error) { h.val, h.err = task.Resolve(res, err) },
		fail:    func(err error) { h.err = err },
	}
	u.r.d.submit(h.job)
	return h
}

// Chain submits the successive tasks of one test, such as its run and then its checker. They
// share a tier, and a place among the unit's tasks: that of the moment the chain was made.
type Chain struct {
	unit *Unit
	seq  int64

	mu      sync.Mutex
	tier    Tier
	promote func() // promotes the last submitted task
}

func (u *Unit) Chain(tier Tier) *Chain {
	u.r.d.mu.Lock()
	defer u.r.d.mu.Unlock()
	return &Chain{unit: u, seq: u.r.d.nextSeq(), tier: tier}
}

// Submit queues the chain's next task, once the one before it is done. Cancelling ctx cancels it.
func (c *Chain) Submit[T any](ctx context.Context, task Task[T]) *Handle[T] {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.unit.submit(ctx, c.tier, c.seq, task)
	c.promote = h.Promote
	return h
}

// Promote makes the chain needed: its current task and those still to come.
func (c *Chain) Promote() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tier = Needed
	if c.promote != nil {
		c.promote()
	}
}

func cancelled(cause error) error { return fmt.Errorf("%w: %w", ErrCancelled, cause) }
