package problempages

import (
	"context"
	_ "embed"
	"fmt"
	"html"
	"strconv"

	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/util/opt"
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

// VersusPrefix and a problem's ID name the field of the comparison with that problem.
const VersusPrefix = "versus_"

// DifficultyVote is the content of the difficulty panel: the optional questions about a
// problem, with the user's stored answers filled in, saved together.
func DifficultyVote(ctx context.Context, q *sudoapi.DifficultyQuestions) Node {
	value := func(a signals.Answer) string { return strconv.Itoa(int(a)) }
	answers := func(sameKey string) []choice {
		return []choice{{value(signals.Easier), "difficulty.easier"}, {value(signals.Same), sameKey}, {value(signals.Harder), "difficulty.harder"}}
	}
	return Group{
		ui.Help(ui.T(ctx, "difficulty.private")),
		Form(Attr("hx-post", fmt.Sprintf("/problems/%d/difficultyVote", q.ProblemID)), Attr("hx-target", "#"+difficultyID), AutoComplete("off"),
			question(ctx, ui.T(ctx, "difficulty.question"), "answer", answers("difficulty.as_expected"),
				q.Answer.Map(func(v signals.Vote) string { return value(v.Answer) }), true),
			If(q.Solved, question(ctx, ui.T(ctx, "difficulty.used_help"), "used_help", []choice{{"true", "yes"}, {"false", "no"}},
				q.Answer.Or(signals.Vote{}).UsedHelp.Map(strconv.FormatBool), true)),
			Map(q.Comparisons, func(c sudoapi.DifficultyComparison) Node {
				return question(ctx, ui.TRaw(ctx, "difficulty.compare", c.Versus.ID, html.EscapeString(c.Versus.Name)),
					VersusPrefix+strconv.Itoa(c.Versus.ID), answers("difficulty.same"), c.Answer.Map(value), c.CanAnswer)
			}),
			ui.ButtonRow(ui.SubmitButton(ui.T(ctx, "difficulty.save"))),
		),
	}
}

type choice struct{ value, key string }

// question offers choices and "no answer", which removes the stored answer when saved. It is
// all that is left to choose without canAnswer: the browser does not send a disabled radio, so
// the stored answer stays until then.
func question(ctx context.Context, legend Node, name string, choices []choice, current opt.Option[string], canAnswer bool) Node {
	return ui.RadioGroup(legend, Map(append(choices, choice{"", "difficulty.no_answer"}), func(c choice) Node {
		return ui.Radio(ui.T(ctx, c.key), Name(name), Value(c.value),
			If(c.value == current.Or(""), Checked()), If(!canAnswer && c.value != "", Disabled()))
	}))
}
