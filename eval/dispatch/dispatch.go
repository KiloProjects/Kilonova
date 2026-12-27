package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type state int

const (
	queued state = iota
	running
	finished // the handle is settled, though an interrupted run may still be ending
)

// job is a submitted task without its result type. Fields after the blank line are guarded by Dispatcher.mu.
type job struct {
	ctx     context.Context
	runner  *Runner
	req     Request
	cost    Cost
	order   int64
	seq     int64
	resolve func(Result, error)
	fail    func(error)
	done    chan struct{}

	tier      Tier
	state     state
	stopWatch func() bool // stops watching ctx

	// Of the current run:
	started     time.Time
	interrupt   context.CancelFunc
	interrupted bool
}

func compareJobs(a, b *job) int {
	return cmp.Or(-cmp.Compare(a.tier, b.tier), cmp.Compare(a.order, b.order), cmp.Compare(a.seq, b.seq))
}

// Dispatcher is the queue in front of the executors. Build one per process, so
// capacity is accounted for once.
type Dispatcher struct {
	logger   *slog.Logger
	admitted atomic.Int64

	mu        sync.Mutex
	executors []*Executor
	queue     []*job // sorted by compareJobs
	seq       int64
}

func New(logger *slog.Logger, executors ...*Executor) *Dispatcher {
	return &Dispatcher{logger: logger, executors: executors}
}

// SetCapacity replaces what the platform believes ex can run. Running tasks are left alone.
func (d *Dispatcher) SetCapacity(ex *Executor, capacity Cost) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ex.capacity = capacity
	d.dispatch()
}

func (d *Dispatcher) slots() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	var total int
	for _, ex := range d.executors {
		total += ex.capacity.Slots
	}
	return total
}

func (d *Dispatcher) nextSeq() int64 {
	d.seq++
	return d.seq
}

func (d *Dispatcher) submit(j *job) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if j.seq == 0 {
		j.seq = d.nextSeq()
	}
	if err := j.ctx.Err(); err != nil {
		d.settle(j, cancelled(err))
		return
	}
	j.stopWatch = context.AfterFunc(j.ctx, func() { d.cancel(j, j.ctx.Err()) })
	d.enqueue(j)
	d.dispatch()
}

func (d *Dispatcher) promote(j *job) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if j.tier == Needed || j.state == finished {
		return
	}
	if j.state == running {
		// An interrupt already sent cannot be taken back, but the rerun is then needed work.
		j.tier = Needed
		return
	}
	d.dequeue(j)
	j.tier = Needed
	d.enqueue(j)
	d.dispatch()
}

func (d *Dispatcher) cancel(j *job, cause error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch j.state {
	case queued:
		d.dequeue(j)
	case running:
		j.interrupted = true
		j.interrupt()
	case finished:
		return
	}
	d.settle(j, cancelled(cause))
	d.dispatch() // it may have been first in line and blocking the others
}

// settle ends the task with an error, without its resolver.
func (d *Dispatcher) settle(j *job, err error) {
	j.state = finished
	if j.stopWatch != nil {
		j.stopWatch()
	}
	j.fail(err)
	close(j.done)
}

func (d *Dispatcher) enqueue(j *job) {
	j.state = queued
	i, _ := slices.BinarySearchFunc(d.queue, j, compareJobs)
	d.queue = slices.Insert(d.queue, i, j)
}

func (d *Dispatcher) dequeue(j *job) {
	if i, ok := slices.BinarySearchFunc(d.queue, j, compareJobs); ok {
		d.queue = slices.Delete(d.queue, i, i+1)
	}
}

// dispatch starts tasks in order for as long as the first one fits. Nothing overtakes a
// first task that does not, or a stream of small tasks could starve a large one.
func (d *Dispatcher) dispatch() {
	for len(d.queue) > 0 {
		j := d.queue[0]
		if err := d.tooLarge(j.cost); err != nil {
			d.dequeue(j)
			j.state = finished
			j.stopWatch()
			// To the task it is a failed run like any other. Not under the lock: the resolver is foreign code.
			go func() {
				j.resolve(Result{}, err)
				close(j.done)
			}()
			continue
		}
		i := slices.IndexFunc(d.executors, func(ex *Executor) bool { return j.cost.fits(ex.free()) })
		if i < 0 {
			if j.tier == Needed && j.runner.preempt != nil && j.runner.preempt() {
				d.preemptFor(j)
			}
			return
		}
		d.dequeue(j)
		d.start(j, d.executors[i])
	}
}

// tooLarge explains why a task of that cost can never run, or returns nil.
func (d *Dispatcher) tooLarge(cost Cost) error {
	var limit Cost
	for _, ex := range d.executors {
		if cost.fits(ex.capacity) {
			return nil
		}
		limit = Cost{max(limit.Slots, ex.capacity.Slots), max(limit.MemoryKB, ex.capacity.MemoryKB)}
	}
	if cost.Slots > limit.Slots {
		return fmt.Errorf("%w: it needs %d sandboxes, more than the grader's %d", ErrTooLarge, cost.Slots, limit.Slots)
	}
	return fmt.Errorf("%w: it needs %d KB of memory, more than the grader's %d KB", ErrTooLarge, cost.MemoryKB, limit.MemoryKB)
}

// Check reports, as an [ErrTooLarge], a request that no executor could ever run.
func (r *Runner) Check(req Request) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	return r.d.tooLarge(req.cost())
}

// preemptFor interrupts speculative tasks to make room for j, which is started by the
// dispatch that follows the end of their runs.
func (d *Dispatcher) preemptFor(j *job) {
	// Runs that are already ending may be enough.
	for _, ex := range d.executors {
		if j.cost.fits(ex.freeSoon()) {
			return
		}
	}
	for _, ex := range d.executors {
		victims := ex.victimsFor(j.cost)
		for _, v := range victims {
			d.logger.InfoContext(v.ctx, "Preempting speculative task",
				slog.Duration("discarded", time.Since(v.started)), slog.Int64("owner", v.order), slog.Int64("for_owner", j.order))
			v.interrupted = true
			v.interrupt()
		}
		if len(victims) > 0 {
			return
		}
	}
}

func (d *Dispatcher) start(j *job, ex *Executor) {
	ctx, interrupt := context.WithCancel(j.ctx)
	j.state, j.started, j.interrupt, j.interrupted = running, time.Now(), interrupt, false
	ex.running = append(ex.running, j)
	go func() {
		defer interrupt()
		res, err := ex.run(ctx, j.runner.store, j.req)
		if d.ended(j, ex) {
			j.resolve(res, err)
			close(j.done)
		}
	}()
}

// ended gives back the capacity of a run that is over and reports whether its outcome counts.
func (d *Dispatcher) ended(j *job, ex *Executor) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	defer d.dispatch()
	ex.running = slices.DeleteFunc(ex.running, func(r *job) bool { return r == j })
	switch {
	case j.state == finished: // cancelled
		return false
	case j.ctx.Err() != nil: // cancelled, and the watcher has not got here yet
		d.settle(j, cancelled(j.ctx.Err()))
		return false
	case j.interrupted: // preempted
		d.enqueue(j)
		return false
	}
	j.state = finished
	j.stopWatch()
	return true
}
