package problempages

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"

	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/flashes"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

//go:embed scripts/activity.js
var activityJS string

// ActivityParams makes the statement page report when it is seen and how long it is in focus.
type ActivityParams struct {
	URL string
	// FirstViewOnly is set inside running contests.
	FirstViewOnly bool
}

func activityScript(p ActivityParams) Node {
	return Script(Data("url", p.URL), If(p.FirstViewOnly, Data("first-view-only", "")),
		Data("report-seconds", strconv.Itoa(int(signals.ReportInterval.Seconds()))),
		Data("idle-seconds", strconv.Itoa(int(signals.IdleLimit.Seconds()))),
		Raw(activityJS))
}

const difficultyID = "difficulty-vote"

// difficultyPanel is dismissable on every problem at once; answering swaps only its content.
func difficultyPanel(ctx context.Context, q *sudoapi.DifficultyQuestions) Node {
	return flashes.Panel(ctx, flashes.DifficultyVote,
		Div(Class("flex justify-between"),
			H2(ui.T(ctx, "difficulty.title")),
			flashes.DismissButton(flashes.DifficultyVote),
		),
		Div(ID(difficultyID), Class("px-2"), DifficultyVote(ctx, q)),
	)
}

// DifficultyVote is the content of the difficulty panel: the optional questions about a
// problem, with the user's stored answers filled in.
func DifficultyVote(ctx context.Context, q *sudoapi.DifficultyQuestions) Node {
	var answer *signals.Answer
	var usedHelp *bool
	if q.Answer != nil {
		answer, usedHelp = &q.Answer.Answer, q.Answer.UsedHelp
	}
	help := func(key string, value bool) Node {
		return ui.Radio(ui.T(ctx, key), Name("used_help"), Value(strconv.FormatBool(value)), If(usedHelp != nil && *usedHelp == value, Checked()))
	}
	return Group{
		ui.Help(ui.T(ctx, "difficulty.private")),
		voteForm(ctx, q.ProblemID, nil, true, answer != nil,
			answerRadios(ctx, ui.T(ctx, "difficulty.question"), "answer", "difficulty.as_expected", answer),
			If(q.Solved, ui.RadioGroup(ui.T(ctx, "difficulty.used_help"), help("yes", true), help("no", false))),
		),
		Map(q.Comparisons, func(c sudoapi.DifficultyComparison) Node {
			return voteForm(ctx, q.ProblemID, &c.Versus.ID, c.CanAnswer, c.Answer != nil,
				Input(Type("hidden"), Name("versus"), Value(strconv.Itoa(c.Versus.ID))),
				answerRadios(ctx, ui.T(ctx, "difficulty.compare", c.Versus.Name), "versus_answer", "difficulty.same", c.Answer),
			)
		}),
	}
}

func answerRadios(ctx context.Context, legend Node, name, sameKey string, current *signals.Answer) Node {
	radio := func(key string, a signals.Answer) Node {
		return ui.Radio(ui.T(ctx, key), Name(name), Value(strconv.Itoa(int(a))), Required(), If(current != nil && *current == a, Checked()))
	}
	return ui.RadioGroup(legend,
		radio("difficulty.easier", signals.Easier), radio(sameKey, signals.Same), radio("difficulty.harder", signals.Harder))
}

func voteForm(ctx context.Context, problemID int, versusID *int, canAnswer, answered bool, children ...Node) Node {
	url := fmt.Sprintf("/problems/%d/difficultyVote", problemID)
	deleteURL := url
	if versusID != nil {
		deleteURL += fmt.Sprintf("?versus=%d", *versusID)
	}
	return Form(Attr("hx-post", url), Attr("hx-target", "#"+difficultyID), AutoComplete("off"),
		FieldSet(If(!canAnswer, Disabled()), Group(children)),
		ui.ButtonRow(
			If(canAnswer, ui.SubmitButton(ui.T(ctx, "difficulty.save"))),
			If(answered, ui.Button(ui.Neutral, Attr("hx-delete", deleteURL), Attr("hx-target", "#"+difficultyID), ui.T(ctx, "button.remove"))),
		),
	)
}
