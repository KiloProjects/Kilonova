package plan

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func seq(n int) (tests []int) {
	for i := range n {
		tests = append(tests, i+1)
	}
	return tests
}

// simulate evaluates a submission whose tests score pcts (100 when missing) and returns what is
// stored. pick chooses which of the requested tests finishes next.
func simulate(t *testing.T, p *Planner, pcts map[int]int64, pick func(needed, speculative []int) int) (run, skipped []int) {
	t.Helper()
	for {
		r, s := p.Decide()
		run, skipped = append(run, r...), append(skipped, s...)
		needed, speculative := p.Wanted()
		if len(needed) == 0 {
			require.Empty(t, speculative, "speculating on nothing")
			break
		}
		test := pick(needed, speculative)
		pct, ok := pcts[test]
		if !ok {
			pct = 100
		}
		p.Report(test, decimal.NewFromInt(pct))
	}
	slices.Sort(run)
	slices.Sort(skipped)
	require.Equal(t, p.tests, slices.Sorted(slices.Values(slices.Concat(run, skipped))), "every test is decided exactly once")
	return run, skipped
}

func neededFirst(needed, _ []int) int { return needed[0] }
func lastFirst(needed, speculative []int) int {
	return slices.Max(slices.Concat(needed, speculative))
}

func TestStoredTests(t *testing.T) {
	shared := [][]int{{1, 2, 5, 6, 7}, {1, 2, 3, 4, 6, 7}}
	for name, tc := range map[string]struct {
		n        int
		subtasks [][]int // nil for ICPC
		pcts     map[int]int64
		skipped  []int
	}{
		"shared test waits for a live subtask":  {7, shared, map[int]int64{5: 0}, nil},
		"both subtasks fail":                    {7, shared, map[int]int64{3: 0, 5: 0}, []int{4, 6, 7}},
		"a shared pass does not revive":         {5, [][]int{{1, 2, 3}, {4, 2, 5}}, map[int]int64{4: 0}, []int{5}},
		"partial score does not stop a subtask": {3, [][]int{{1, 2, 3}}, map[int]int64{1: 40, 2: 1}, nil},
		"test in no subtask":                    {4, [][]int{{1, 3}}, nil, []int{2, 4}},
		"empty subtask":                         {2, [][]int{{}, {1}}, nil, []int{2}},
		"ICPC accepted":                         {4, nil, nil, nil},
		"ICPC stops below 100":                  {6, nil, map[int]int64{4: 99, 6: 0}, []int{5, 6}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, speculate := range []bool{false, true} {
				for _, pick := range []func(_, _ []int) int{neededFirst, lastFirst} {
					p := ICPC(seq(tc.n), speculate)
					if tc.subtasks != nil {
						p = Subtasks(seq(tc.n), tc.subtasks, speculate)
					}
					_, skipped := simulate(t, p, tc.pcts, pick)
					require.Equal(t, tc.skipped, skipped)
				}
			}
		})
	}
}

func requireWanted(t *testing.T, p *Planner, needed, speculative []int) {
	t.Helper()
	n, s := p.Wanted()
	require.Equal(t, needed, n)
	require.Equal(t, speculative, s)
}

func TestClassicNeedsEverythingAtOnce(t *testing.T) {
	p := Classic(seq(3))
	requireWanted(t, p, seq(3), nil)
	p.Report(1, decimal.Zero)
	requireWanted(t, p, []int{2, 3}, nil)
	run, skipped := simulate(t, Classic(seq(3)), map[int]int64{1: 0, 2: 0}, neededFirst)
	require.Equal(t, seq(3), run)
	require.Empty(t, skipped)
}

func TestSpeculation(t *testing.T) {
	p := Subtasks(seq(6), [][]int{{1, 2, 3}, {4, 5, 6}}, true)
	requireWanted(t, p, []int{1, 4}, []int{2, 3, 5, 6})

	// A speculative result is held until the tests before it are known.
	p.Report(3, hundred)
	run, skipped := p.Decide()
	require.Empty(t, run)
	require.Empty(t, skipped)

	// The next test of a live subtask is promoted, the rest of a dead one withdrawn.
	p.Report(1, hundred)
	p.Report(4, decimal.Zero)
	run, skipped = p.Decide()
	require.Equal(t, []int{1, 4}, run)
	require.Equal(t, []int{5, 6}, skipped)
	requireWanted(t, p, []int{2}, nil)

	// Now the held result turns out not to count.
	p.Report(2, decimal.Zero)
	run, skipped = p.Decide()
	require.Equal(t, []int{2}, run)
	require.Equal(t, []int{3}, skipped)
	requireWanted(t, p, nil, nil)
}

func TestICPCOutOfOrderFailure(t *testing.T) {
	p := ICPC(seq(8), true)
	p.Report(6, decimal.Zero) // whatever comes before it, 7 and 8 are over
	_, skipped := p.Decide()
	require.Equal(t, []int{7, 8}, skipped)
	for test := range 3 {
		p.Report(test+1, hundred)
	}
	p.Report(4, decimal.Zero)
	run, skipped := p.Decide()
	require.Equal(t, seq(4), run)
	require.Equal(t, []int{5, 6}, skipped)
}

func TestWithoutSpeculation(t *testing.T) {
	p := Subtasks(seq(5), [][]int{{1, 2, 3}, {4, 2, 5}}, false)
	requireWanted(t, p, []int{1, 4}, nil)
	p.Report(4, hundred)
	requireWanted(t, p, []int{1, 2}, nil)
	p.Report(2, hundred)
	requireWanted(t, p, []int{1, 5}, nil)
	p.Report(1, hundred)
	requireWanted(t, p, []int{3, 5}, nil)
}

// TestRandomLayouts compares the planner with the rule as the spec words it, evaluated on the
// outcomes of all tests, for results arriving in random order.
func TestRandomLayouts(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		n := 1 + rng.IntN(12)
		pcts := make(map[int]int64)
		for test := 1; test <= n; test++ {
			pcts[test] = []int64{0, 40, 100, 100, 100, 100}[rng.IntN(6)]
		}
		subtasks := make([][]int, 1+rng.IntN(5))
		for i := range subtasks {
			for test := 1; test <= n; test++ {
				if rng.IntN(2) == 0 {
					subtasks[i] = append(subtasks[i], test)
				}
			}
		}

		var want []int
		for test := 1; test <= n; test++ {
			if slices.ContainsFunc(subtasks, func(stk []int) bool {
				i := slices.Index(stk, test)
				return i >= 0 && !slices.ContainsFunc(stk[:i], func(earlier int) bool { return pcts[earlier] == 0 })
			}) {
				want = append(want, test)
			}
		}

		for _, speculate := range []bool{false, true} {
			run, _ := simulate(t, Subtasks(seq(n), subtasks, speculate), pcts, func(needed, speculative []int) int {
				all := slices.Concat(needed, speculative)
				return all[rng.IntN(len(all))]
			})
			require.Equal(t, want, run, "%v %v", subtasks, pcts)
			for _, stk := range subtasks {
				full, stored := int64(100), int64(100)
				for _, test := range stk {
					full = min(full, pcts[test])
					if slices.Contains(run, test) {
						stored = min(stored, pcts[test])
					} else {
						stored = 0 // what a skipped test is stored with
					}
				}
				require.Equal(t, full, stored, "%v %v", subtasks, pcts)
			}
		}
	}
}
