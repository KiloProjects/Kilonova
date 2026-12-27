package signals

import (
	"time"

	"github.com/KiloProjects/kilonova/util/opt"
)

// Export is everything stored about one user, as they download it.
type Export struct {
	Problems []ExportProblem `json:"problems"`
	Answers  []ExportAnswer  `json:"difficulty_answers"`
}

type ExportProblem struct {
	ProblemID      int            `json:"problem_id"`
	FirstViewedAt  *time.Time     `json:"first_viewed_at"` // nil when only reveals are known
	FocusedSeconds int            `json:"focused_seconds"`
	Reveals        []ExportReveal `json:"reveals"`
}

type ExportReveal struct {
	Kind       Kind      `json:"kind"`
	RevealedAt time.Time `json:"revealed_at"`
}

type ExportAnswer struct {
	ProblemID       int              `json:"problem_id"`
	VersusProblemID opt.Option[int]  `json:"versus_problem_id"`
	Answer          Answer           `json:"answer"` // -1 easier, 0 as expected or the same, 1 harder
	UsedHelp        opt.Option[bool] `json:"used_help"`
	Solved          bool             `json:"solved"`
	CreatedAt       time.Time        `json:"created_at"`
}

// NewExport groups one user's rows by problem.
func NewExport(views []View, reveals []Reveal, votes []Vote) *Export {
	e := &Export{Problems: []ExportProblem{}, Answers: []ExportAnswer{}}
	index := map[int]int{} // problem ID -> position in e.Problems
	problem := func(id int) *ExportProblem {
		i, ok := index[id]
		if !ok {
			i = len(e.Problems)
			index[id] = i
			e.Problems = append(e.Problems, ExportProblem{ProblemID: id, Reveals: []ExportReveal{}})
		}
		return &e.Problems[i]
	}
	for _, v := range views {
		pb := problem(v.ProblemID)
		pb.FirstViewedAt, pb.FocusedSeconds = &v.FirstViewedAt, v.FocusedSeconds
	}
	for _, r := range reveals {
		pb := problem(r.ProblemID)
		pb.Reveals = append(pb.Reveals, ExportReveal{r.Kind, r.RevealedAt})
	}
	for _, v := range votes {
		e.Answers = append(e.Answers, ExportAnswer{v.ProblemID, v.VersusProblemID, v.Answer, v.UsedHelp, v.Solved, v.CreatedAt})
	}
	return e
}
