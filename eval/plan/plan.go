// Package plan decides which tests of a submission are run and which are skipped.
//
// Tests are organised in groups. A group fails at its first test, in order, with a
// failing percentage. A test is run if at least one group containing it has not failed
// at an earlier test, and is skipped otherwise. The answer depends only on what the tests
// score, never on the order in which their results arrive.
package plan

import (
	"math"
	"slices"

	"github.com/shopspring/decimal"
)

var hundred = decimal.NewFromInt(100)

type group struct {
	tests []int // in order

	next   int // position of the first test without a result
	failed int // position of the first test known to fail
}

// Planner follows the evaluation of one submission. It is not safe for concurrent use.
type Planner struct {
	tests     []int
	groups    []*group
	fails     func(percentage decimal.Decimal) bool
	speculate bool

	failing map[int]bool // the reported tests, and whether their result fails a group
	decided map[int]bool
}

func newPlanner(tests []int, groups [][]int, fails func(decimal.Decimal) bool, speculate bool) *Planner {
	p := &Planner{tests: tests, fails: fails, speculate: speculate, failing: make(map[int]bool), decided: make(map[int]bool)}
	for _, tests := range groups {
		p.groups = append(p.groups, &group{tests: tests, failed: math.MaxInt})
	}
	return p
}

// Classic runs every test, all needed at once.
func Classic(tests []int) *Planner {
	var groups [][]int
	for _, test := range tests {
		groups = append(groups, []int{test})
	}
	return newPlanner(tests, groups, func(decimal.Decimal) bool { return false }, false)
}

// Subtasks stops a subtask at its first test with 0%. A subtask is worth the minimum of its
// tests, so what is skipped cannot change it. Tests in no subtask are skipped.
func Subtasks(tests []int, subtasks [][]int, speculate bool) *Planner {
	return newPlanner(tests, subtasks, func(p decimal.Decimal) bool { return !p.IsPositive() }, speculate)
}

// ICPC stops at the first test below 100%.
func ICPC(tests []int, speculate bool) *Planner {
	return newPlanner(tests, [][]int{tests}, func(p decimal.Decimal) bool { return !p.Equal(hundred) }, speculate)
}

// Report records the percentage of a test that was run.
func (p *Planner) Report(test int, percentage decimal.Decimal) {
	p.failing[test] = p.fails(percentage)
	for _, g := range p.groups {
		if i := slices.Index(g.tests, test); i >= 0 && p.failing[test] {
			g.failed = min(g.failed, i)
		}
		for g.next < len(g.tests) && p.reported(g.tests[g.next]) {
			g.next++
		}
	}
}

func (p *Planner) reported(test int) bool {
	_, ok := p.failing[test]
	return ok
}

// status tells whether some group containing test may still want it, and whether one certainly does.
func (p *Planner) status(test int) (live, certain bool) {
	for _, g := range p.groups {
		if i := slices.Index(g.tests, test); i >= 0 && i <= g.failed {
			live = true
			certain = certain || i <= g.next
		}
	}
	return live, certain
}

// Decide returns, once each, the tests whose fate is now known: those whose result counts, and
// those that are skipped, whether or not they have a result. Call it before the first Report too.
func (p *Planner) Decide() (run, skipped []int) {
	for _, test := range p.tests {
		if p.decided[test] {
			continue
		}
		live, certain := p.status(test)
		switch {
		case !live:
			skipped = append(skipped, test)
		case certain && p.reported(test):
			run = append(run, test)
		default:
			continue
		}
		p.decided[test] = true
	}
	return run, skipped
}

// Wanted returns the tests without a result that should be queued or running now: the needed
// ones will count for certain, the speculative ones only if no earlier test rules them out.
func (p *Planner) Wanted() (needed, speculative []int) {
	for _, test := range p.tests {
		if p.reported(test) {
			continue
		}
		if live, certain := p.status(test); certain {
			needed = append(needed, test)
		} else if live && p.speculate {
			speculative = append(speculative, test)
		}
	}
	return needed, speculative
}
