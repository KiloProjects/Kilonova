// Package signals describes how a user worked on a problem ("Activity Data" in the
// privacy policy) and how difficult they said it was. The types and rules here do
// not know about the database or the web; signalspg stores them.
//
// Activity Data is views and reveals: it stops when the user objects and is
// folded into Aggregates before it is 12 months old. Votes are content the user submits:
// neither applies to them.
//
// Idea for later: whether most of a submission was pasted into the on-site editor. It means
// nothing while the normal way to submit is to write code locally and paste it; it could once
// the site has an IDE-like editor. It would have to go back into the privacy policy first.
package signals

import (
	"time"

	"github.com/KiloProjects/kilonova/util/opt"
)

const (
	// ReportInterval is how much focused time the browser collects before reporting it.
	ReportInterval = time.Minute
	// IdleLimit is how long after the last interaction a focused page still counts.
	IdleLimit = 5 * time.Minute
	// MaxReport is the most focused time one report may add.
	MaxReport = 2 * time.Minute
	// reportSlack absorbs network jitter between two reports.
	reportSlack = 2 * time.Second

	// MinAttempts is how many evaluated submissions count as a real attempt at a problem.
	MinAttempts = 3
	// CompareWindow is how recently the problem to compare with must have been solved.
	CompareWindow = 180 * 24 * time.Hour

	// MinGroup is how many users a problem's expiring signals must come from to be counted:
	// who solved a problem is public, so a smaller count could be traced back to someone.
	MinGroup = 5
	// retentionMonths is how many whole months signals are kept after the one they are from.
	retentionMonths = 10
)

// Kind is a kind of help shown to a user before they solved a problem.
type Kind string

const (
	KindHint      Kind = "hint" // reserved: nothing records it yet
	KindTags      Kind = "tags"
	KindEditorial Kind = "editorial"
	KindSolution  Kind = "solution"
	KindResource  Kind = "resource"
)

// View is when a user first saw a problem and how long they kept it in focus.
// FocusedSeconds is reported by the browser: weak evidence, never proof.
type View struct {
	UserID         int       `db:"user_id"`
	ProblemID      int       `db:"problem_id"`
	FirstViewedAt  time.Time `db:"first_viewed_at"`
	FocusedSeconds int       `db:"focused_seconds"`
}

// Reveal is the first time a user saw a kind of help. It always predates their full score.
type Reveal struct {
	UserID     int       `db:"user_id"`
	ProblemID  int       `db:"problem_id"`
	Kind       Kind      `db:"kind"`
	RevealedAt time.Time `db:"revealed_at"`
}

// Answer is a relative difficulty.
type Answer int

const (
	Easier Answer = -1
	Same   Answer = 0 // also "as expected"
	Harder Answer = 1
)

// Vote is a user's opinion of ProblemID, relative to the problem VersusProblemID or, when
// that is None, to what they usually solve.
type Vote struct {
	UserID          int              `db:"user_id"`
	ProblemID       int              `db:"problem_id"`
	VersusProblemID opt.Option[int]  `db:"versus_problem_id"`
	Answer          Answer           `db:"answer"`
	UsedHelp        opt.Option[bool] `db:"used_help"` // None when not answered
	Solved          bool             `db:"solved"`    // full score at the time of answering
	CreatedAt       time.Time        `db:"created_at"`
}

// Aggregate counts a problem's expired signals. It never includes the ones still stored.
type Aggregate struct {
	ProblemID             int       `db:"problem_id"`
	Viewers               int       `db:"viewers"`
	Solvers               int       `db:"solvers"`
	TagSolvers            int       `db:"tag_solvers"`
	HelpedSolvers         int       `db:"helped_solvers"`
	FocusedSecondsSolvers int64     `db:"focused_seconds_solvers"`
	FocusedSecondsOthers  int64     `db:"focused_seconds_others"`
	UpdatedAt             time.Time `db:"updated_at"`
}

// Tracked reports whether signals may be recorded for a viewer of a problem.
// isEditor is only called when everything else allows it.
func Tracked(enabled, loggedIn, objected bool, isEditor func() bool) bool {
	return enabled && loggedIn && !objected && !isEditor()
}

// ClampFocus is how many of the reported seconds to add, given the time since the
// previous report for the same user and problem.
func ClampFocus(reported int, sinceLast time.Duration) int {
	limit := min(MaxReport, sinceLast+reportSlack)
	return max(0, min(reported, int(limit.Seconds())))
}

// RetentionCutoff is the instant before which signals are due for folding: the start of a
// month, so that a whole month is folded together.
func RetentionCutoff(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month()-retentionMonths, 1, 0, 0, 0, 0, time.UTC)
}
