package pbedit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/problems"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type GeneralParams struct {
	Problem *kilonova.Problem
	Topbar  *problems.TopbarParams

	// Checklist must not be nil; pass a zero checklist if it couldn't be loaded.
	Checklist *kilonova.ProblemChecklist
	// Diagnostics are preformatted "LEVEL: message" lines.
	Diagnostics []string
	// Settings is nil if the eval settings couldn't be computed.
	Settings *kilonova.ProblemEvalSettings
	Tags     []*kilonova.Tag

	MaxMemMB   float64
	LLMEnabled bool
}

// General is the problem editor's general settings page, with the checklist and diagnostics.
func General(ctx context.Context, params GeneralParams) Node {
	pb := params.Problem
	isAdmin := user.UserBriefContext(ctx).IsAdmin()
	return Group{page(ctx, params.Topbar,
		ui.PageContent(
			ui.Panel(
				H2(ui.T(ctx, "header.edit.index")),
				updateForm(ctx, pb, params.MaxMemMB),
				Div(Class("block my-2"),
					ui.Button(ui.Danger, ID("deleteProblemButton"), ui.T(ctx, "deleteProblem")),
				),
			),
			ui.Panel(
				H2(Class("mb-0"), ui.T(ctx, "problem_tags")),
				ui.Help(Class("mb-2"), ui.T(ctx, "problem_tags_explainer")),
				El("kn-pb-tag-edit", Attr("enc", encodeTags(params.Tags)), Attr("pbid", strconv.Itoa(pb.ID))),
			),
			checklist(ctx, pb, params.Checklist, len(params.Diagnostics) == 0, isAdmin),
			script("general.js", map[string]any{"PROBLEM": pb}),
		),
		ui.Sidebar(
			ui.Panel(Class("reset-list"),
				Iff(params.Settings != nil, func() Node { return evalSettings(params.Settings) }),
				ui.Button(ui.Danger, Class("mt-2"), Attr("onclick", "reevaluateSubs()"), Text("Reevaluare submisii")),
			),
			ui.Panel(
				H3(ui.T(ctx, "problem_diagnostics")),
				If(len(params.Diagnostics) > 0, Ul(Map(params.Diagnostics, func(d string) Node { return Li(Text(d)) }))),
				If(len(params.Diagnostics) == 0, P(ui.T(ctx, "no_notices"))),
			),
			If(params.LLMEnabled, ui.Panel(
				H3(ui.T(ctx, "experimentalZone")),
				ui.FormPanel(ID("translateStatementForm"),
					H4(ui.T(ctx, "translateStatement")),
					ui.SubmitButton(Attr("onclick", "translateStatement()"), ui.T(ctx, "button.create")),
				),
				script("general_llm.js", nil),
			)),
		),
	), script("general_bottom.js", nil)}
}

func updateForm(ctx context.Context, pb *kilonova.Problem, maxMemMB float64) Node {
	field := func(key string, controls ...Node) Node { return ui.Field(ui.T(ctx, key), controls...) }
	option := func(value string, selected bool, key string) Node {
		return Option(Value(value), If(selected, Selected()), ui.T(ctx, key))
	}
	return Form(ID("updateProblemForm"), AutoComplete("off"),
		field("title", ui.Input(ID("problemName"), Type("text"), Value(pb.Name))),
		Label(Class("block my-2"), ui.T(ctx, "author_moved")),
		field("source", ui.Input(ID("sourceCredits"), Type("text"), Value(pb.SourceCredits))),
		ui.Checkbox(ui.T(ctx, "consoleInput"), ID("consoleInput"), If(pb.ConsoleInput, Checked())),
		field("scoring_strategy",
			ui.Select(ID("scoring_strategy"),
				option("max_submission", pb.ScoringStrategy == "max_submission", "max_submission_strat"),
				option("sum_subtasks", pb.ScoringStrategy == "sum_subtasks", "sum_subtasks_strat"),
				option("acm-icpc", pb.ScoringStrategy == "acm-icpc", "acm_icpc_strat"),
			),
		),
		ui.Checkbox(ui.T(ctx, "skipFailedSubtasks"), ID("skipFailedSubtasks"), If(pb.SkipFailedSubtasks, Checked())),
		field("testName", ui.Input(ID("testName"), Type("text"), Value(pb.TestName))),
		field("memoryLimit",
			ui.Input(ID("memoryLimit"), Type("number"), Placeholder("Limită de memorie (total)"), Min("0"),
				Step("0.1"), Max(fmt.Sprint(maxMemMB)), Pattern(`[\d]*`), Value(fmt.Sprint(kbToMB(pb.MemoryLimit))), Required()),
			Text(" "), Span(Class("ml-1 text-xl"), Text("MB")),
		),
		field("timeLimit",
			ui.Input(ID("timeLimit"), Type("number"), Placeholder("Limită de timp..."), Min("0"),
				Step("0.01"), Pattern(`[\d]*`), Value(fmt.Sprint(pb.TimeLimit)), Required()),
			Text(" "), Span(Class("ml-1 text-xl"), ui.T(ctx, "seconds")),
		),
		field("scorePrecision",
			ui.Input(ID("scorePrecision"), Type("number"), Min("0"), Max("4"), Step("1"), Pattern(`[\d]*`),
				Value(strconv.Itoa(int(pb.ScorePrecision)))),
		),
		Details(
			Summary(ui.T(ctx, "advancedOptions")),
			field("defaultPoints",
				ui.Input(ID("defaultPoints"), Type("number"), Min("0"), Max("100"), Step(scoreStep(pb)), Pattern(`[\d]*\.?[\d]*`),
					Value(pb.DefaultPoints.String())),
			),
			field("scoreScale",
				ui.Input(ID("scoreScale"), Type("number"), Min("0"), Max("10000"), Step("1"), Pattern(`[\d]*\.?[\d]*`),
					Value(pb.ScoreScale.String())),
			),
			field("sourceSize",
				// 2MB should be a healthy upper limit
				ui.Input(ID("sourceSize"), Type("number"), Min("100"), Max("2000000"), Step("1"), Pattern(`[\d]*`),
					Value(strconv.Itoa(pb.SourceSize))),
				Text(" "), Span(Class("ml-1 text-xl"), Text("Bytes")),
			),
			field("taskType",
				ui.Select(ID("taskType"),
					option("batch", pb.TaskType == "batch", "taskTypeBatch"),
					option("communication", pb.TaskType == "communication", "taskTypeCommunication"),
					option("ai", pb.TaskType == "ai", "taskTypeAI"),
				),
			),
			field("communicationProcesses",
				ui.Input(ID("communicationProcesses"), Type("number"), Min("1"), Max("5"), Step("1"), Pattern(`[\d]*`),
					Value(strconv.Itoa(pb.CommunicationProcesses))),
			),
		),
		ui.Checkbox(ui.T(ctx, "visibleTests"), ID("visibleTests"), If(pb.VisibleTests, Checked())),
		ui.SubmitButton(ui.T(ctx, "updateProblem")),
	)
}

func checklist(ctx context.Context, pb *kilonova.Problem, chk *kilonova.ProblemChecklist, noDiagnostics, isAdmin bool) Node {
	item := func(ok bool, end string, key string, args ...any) Node {
		return Li(ui.YesNo(ok), Text(" "), ui.T(ctx, key, args...), Text(end))
	}
	requested := pb.ReviewRequestedAt != nil
	return ui.Panel(Class("reset-list"),
		H2(ui.T(ctx, "problem_checklist")),
		H3(ui.T(ctx, "checklist_required"), Text(":")),
		Ul(
			item(chk.NumMarkdown != 0, ";", "checklist_md"),
			item(noDiagnostics, ";", "checklist_no_diagnostics"),
			item(chk.NumTests != 0, ";", "checklist_tests", chk.NumTests),
			item(chk.NumAuthorTags != 0, ";", "checklist_author_tags"),
			item(chk.NumSolutions != 0, ".", "checklist_solutions"),
		),
		H3(ui.T(ctx, "checklist_contest_required"), Text(":")),
		Ul(item(chk.NumPDF != 0, ".", "checklist_pdf")),
		H3(ui.T(ctx, "checklist_optional"), Text(":")),
		Ul(
			item(chk.NumSubtasks != 0, ";", "checklist_subtasks", chk.NumSubtasks),
			item(chk.NumOtherTags != 0, ".", "checklist_other_tags"),
		),
		ui.Button(If(requested, ui.Neutral), Class("block my-2"), ID("review_request_btn"), If(requested, Disabled()), ui.T(ctx, "request_review")),
		Iff(requested, func() Node {
			return Group{Text(" "), Span(Text("Review requested at: "), ui.ServerTimestamp(*pb.ReviewRequestedAt))}
		}),
		ui.FormPanel(ID("visibility_form"), AutoComplete("off"),
			H2(ui.T(ctx, "toggle_visibility")),
			If(!isAdmin, H3(ui.T(ctx, "visibility_admin"))),
			ui.Checkbox(ui.T(ctx, "visible"), ID("visibility_check"), If(!isAdmin, Disabled()), If(pb.Visible, Checked())),
			ui.SubmitButton(If(!isAdmin, Disabled()), ui.T(ctx, "button.update")),
		),
	)
}

func evalSettings(s *kilonova.ProblemEvalSettings) Node {
	orNA := func(vals []string) string {
		if len(vals) == 0 {
			return "N/A"
		}
		return strings.Join(vals, ", ")
	}
	langs := "Toate"
	if len(s.LanguageWhitelist) > 0 {
		langs = "[" + strings.Join(s.LanguageWhitelist, ", ") + "]"
	}
	checker := "Clasic/Default (verifică conținutul fișierului de ieșire)"
	if s.CheckerName != "" {
		checker = "Custom (este executat " + s.CheckerName + ")"
	}
	return Group{
		H3(Text("Pe baza atașamentelor, aceste informații vor fi transmise evaluatorului:")),
		Ul(
			Li(Text("Limbaje permise: "+langs)),
			Li(Text("Checker: "+checker)),
			Li(Text("Fișiere extra incluse: "+orNA(s.HeaderFiles))),
			Li(Text("Fișiere grader: "+orNA(s.GraderFiles))),
		),
	}
}

func kbToMB(kb int) float64 {
	return math.Round(float64(kb)/1024.0*100) / 100.0
}

// encodeTags matches the old encodeJSON FuncMap helper: base64 of the JSON.
func encodeTags(tags []*kilonova.Tag) string {
	b, _ := json.Marshal(tags)
	return base64.StdEncoding.EncodeToString(b)
}
