package dispatch

import (
	"cmp"
	"context"
	"slices"

	"github.com/KiloProjects/kilonova/eval"
)

// Executor is a grader, local or remote, with the scratch store its sandboxes read from.
// Everything but sched and scratch is guarded by the mutex of the Dispatcher it belongs to.
type Executor struct {
	sched   eval.Box3Scheduler
	scratch eval.Scratch

	capacity Cost
	running  []*job // cancelled and preempted runs too, until they have really ended
}

func NewExecutor(sched eval.Box3Scheduler, scratch eval.Scratch, capacity Cost) *Executor {
	return &Executor{sched: sched, scratch: scratch, capacity: capacity}
}

func (ex *Executor) free() Cost {
	free := ex.capacity
	for _, j := range ex.running {
		free = free.sub(j.cost)
	}
	return free
}

// freeSoon is the free capacity once every interrupted run has ended.
func (ex *Executor) freeSoon() Cost {
	free := ex.free()
	for _, j := range ex.running {
		if j.interrupted {
			free = free.add(j.cost)
		}
	}
	return free
}

// victimsFor picks the running speculative tasks to interrupt so that cost fits, or none if that
// is not enough. The latest admitted and most recently started go first: they lose the least work.
func (ex *Executor) victimsFor(cost Cost) []*job {
	var victims []*job
	for _, j := range ex.running {
		if j.tier == Speculative && !j.interrupted {
			victims = append(victims, j)
		}
	}
	slices.SortFunc(victims, func(a, b *job) int {
		return cmp.Or(-cmp.Compare(a.order, b.order), -a.started.Compare(b.started))
	})

	free := ex.freeSoon()
	n := 0
	for ; n < len(victims) && !cost.fits(free); n++ {
		free = free.add(victims[n].cost)
	}
	if !cost.fits(free) {
		return nil
	}
	// A large task taken last can make smaller ones taken before it unnecessary.
	victims = victims[:n]
	for i := n - 1; i >= 0; i-- {
		if without := free.sub(victims[i].cost); cost.fits(without) {
			free = without
			victims = slices.Delete(victims, i, i+1)
		}
	}
	return victims
}

// run moves the request's files to the executor, runs it and brings its outputs back.
func (ex *Executor) run(ctx context.Context, store eval.Store, req Request) (Result, error) {
	s := &stager{scratch: ex.scratch, store: store}
	defer s.clearInputs(ctx)

	if req.Multibox == nil {
		boxReq, err := s.stage(ctx, req.Box)
		if err != nil {
			return Result{}, err
		}
		resp, err := ex.sched.RunBox3(ctx, boxReq, req.MemQuota)
		if err != nil {
			return Result{}, err
		}
		box, err := s.collect(ctx, req.Box, resp)
		return Result{Box: box}, err
	}

	manager, err := s.stage(ctx, req.Multibox.ManagerSandbox)
	if err != nil {
		return Result{}, err
	}
	users := make([]*eval.Box3Request, 0, len(req.Multibox.UserSandboxConfigs))
	for _, userReq := range req.Multibox.UserSandboxConfigs {
		user, err := s.stage(ctx, userReq)
		if err != nil {
			return Result{}, err
		}
		users = append(users, user)
	}
	resp, stats, err := ex.sched.RunMultibox3(ctx, &eval.Multibox3Request{
		ManagerSandbox:     manager,
		UserSandboxConfigs: users,
		UseStdin:           req.Multibox.UseStdin,
	}, req.MemQuota, req.UserMemQuota)
	if err != nil {
		return Result{UserStats: stats}, err
	}
	box, err := s.collect(ctx, req.Multibox.ManagerSandbox, resp)
	return Result{Box: box, UserStats: stats}, err
}
