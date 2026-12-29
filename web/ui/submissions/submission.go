package submissions

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/modals"
	"github.com/alecthomas/chroma/v2"
	chtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/dustin/go-humanize"
	"github.com/shopspring/decimal"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type SubmissionPageParams struct {
	Submission      *kilonova.FullSubmission
	SubmissionFiles []*kilonova.SubmissionFile
	ForceShowCode   bool

	LanguageFormatter func(string) string
	OlderSubmissions  *modals.OlderSubmissionsParams
}

func (p SubmissionPageParams) outputOnly() bool {
	return p.Submission.Language == "outputOnly" || p.Submission.Language == "ai"
}

// ShowsCode reports whether the page has the source code, not the prompt to show it.
func (p SubmissionPageParams) ShowsCode() bool {
	return len(p.SubmissionFiles) > 0 && (p.Submission.CodeTrulyVisible || p.ForceShowCode && !p.outputOnly())
}

type PastePageParams struct {
	SubmissionPageParams
	Paste *kilonova.SubmissionPaste
}

// pollTrigger re-fetches the page every second until grading is done.
func pollTrigger(sub *kilonova.FullSubmission) string {
	if sub.Status != kilonova.StatusFinished {
		return "kn-poll, every 1s"
	}
	return "kn-poll"
}

func Submission(ctx context.Context, params SubmissionPageParams) Node {
	sub := params.Submission
	u := user.UserBriefContext(ctx)

	return Div(ID("sub-holder"), Attr("hx-select", "#sub-holder"), Attr("hx-get", fmt.Sprintf("/submissions/%d", sub.ID)),
		Attr("hx-swap", "outerMorph"), Attr("hx-trigger", pollTrigger(sub)),
		H1(ui.T(ctx, "sub"), Textf(" #%d", sub.ID)),
		ui.Page(
			ui.Sidebar(Class("lg:order-last"), summary(ctx, sub, nil, params.LanguageFormatter), olderSubs(ctx, params.OlderSubmissions)),
			ui.PageContent(scoreBreakdown(ctx, params)),
		),
		Map(params.SubmissionFiles, func(file *kilonova.SubmissionFile) Node {
			if params.outputOnly() {
				return outputOnlyCode(ctx, sub, file)
			}
			return code(ctx, sub, file, params.ForceShowCode)
		}),
		ui.ButtonRow(Class("my-2"), Iff(u != nil, func() Node {
			return Group{
				If(u.IsAdmin() && sub.Status != kilonova.StatusFinished,
					ui.Button(ui.Danger, Attr("hx-post", fmt.Sprintf("/submissions/%d/cancel", sub.ID)), Attr("hx-swap", "none"),
						Attr("hx-confirm", ui.TS(ctx, "subCancelConfirm")), ui.T(ctx, "cancelSub")),
				),
				If(sub.CanDelete(u), Group{
					ui.Button(ui.Danger, Attr("hx-delete", fmt.Sprintf("/submissions/%d", sub.ID)),
						Attr("hx-target", "body"), Attr("hx-swap", "outerHTML"), Attr("hx-confirm", ui.TS(ctx, "subDeleteConfirm")),
						ui.T(ctx, "removeSub")),
					postForm(fmt.Sprintf("/submissions/%d/reevaluate", sub.ID), ui.T(ctx, "reevaluate")),
				}),
				If(flags.PastesEnabled.Get(ctx) && sub.IsEditor(u), postForm(fmt.Sprintf("/submissions/%d/paste", sub.ID), ui.T(ctx, "create_paste"))),
			}
		})),
	)
}

func Paste(ctx context.Context, params PastePageParams) Node {
	sub := params.Submission
	return Div(ID("paste-holder"), Attr("hx-select", "#paste-holder"), Attr("hx-get", "/pastes/"+params.Paste.ID),
		Attr("hx-swap", "outerMorph"), Attr("hx-trigger", pollTrigger(sub)),
		H1(ui.T(ctx, "paste_title"), Text(" #"+params.Paste.ID)),
		ui.Page(
			ui.Sidebar(Class("lg:order-last"), summary(ctx, sub, params.Paste.Author, params.LanguageFormatter), olderSubs(ctx, params.OlderSubmissions)),
			ui.PageContent(Map(params.SubmissionFiles, func(file *kilonova.SubmissionFile) Node {
				return code(ctx, sub, file, params.ForceShowCode)
			})),
		),
		scoreBreakdown(ctx, params.SubmissionPageParams),
		If(params.Paste.IsEditor(user.UserBriefContext(ctx)),
			ui.Button(ui.Danger, Attr("hx-delete", "/pastes/"+params.Paste.ID), Attr("hx-target", "body"), Attr("hx-swap", "outerHTML"),
				Attr("hx-confirm", ui.TS(ctx, "pasteDeleteConfirm")), ui.T(ctx, "del_paste")),
		),
	)
}

func olderSubs(ctx context.Context, params *modals.OlderSubmissionsParams) Node {
	return Iff(params != nil, func() Node { return ui.Panel(modals.OlderSubmissions(ctx, params)) })
}

func postForm(action string, label Node) Node {
	return Form(Method("post"), Action(action), Class("inline-block"), ui.SubmitButton(label))
}

func scoreBreakdown(ctx context.Context, params SubmissionPageParams) Node {
	sub := params.Submission
	var tests Node
	switch {
	case sub.CompileError != nil && *sub.CompileError:
	case len(sub.SubTasks) > 0 && sub.SubmissionType == kilonova.EvalTypeClassic:
		tests = subTasks(ctx, sub, false)
	default:
		tests = Group{H2(ui.T(ctx, "tests")), testTable(ctx, testTableParams{
			Subtests: sub.SubTests, Subtasks: sub.SubTasks, ProblemEditor: sub.ProblemEditor, Precision: sub.ScorePrecision, SubType: sub.SubmissionType,
		})}
	}
	return ui.Panel(compileErrorInfo(ctx, sub), tests)
}

// scoreOutOf renders "earned / max" at the problem's precision.
func scoreOutOf(percentage, maxScore decimal.Decimal, precision int32) string {
	earned := ui.RemoveTrailingZeros(percentage.Shift(-2).Mul(maxScore).StringFixed(precision))
	return earned + " / " + ui.RemoveTrailingZeros(maxScore.StringFixed(precision))
}

type subTaskParams struct {
	SubTask       *kilonova.SubmissionSubTask
	Precision     int32
	Subtests      []*kilonova.SubTest
	ProblemEditor bool
	DefaultOpen   bool
	// BreakdownMode links to the submission the subtask's score came from, for the
	// max-score breakdown of sum-of-subtasks problems (currently rendered in Preact).
	BreakdownMode bool
}

func subTask(ctx context.Context, params subTaskParams) Node {
	st := params.SubTask
	badge := ui.Pill(Class("float-right"), I(Class("fas fa-cog animate-spin")))
	if st.FinalPercentage != nil {
		badge = ui.Pill(Class("float-right score-cell"), Data("score", st.FinalPercentage.String()),
			Text(scoreOutOf(*st.FinalPercentage, st.Score, params.Precision)))
	}
	return Details(ID(fmt.Sprintf("sub-subtask-%d", st.ID)), Class("list-group-item"), If(params.DefaultOpen, Attr("open")),
		Summary(Class("pb-1 mt-1"),
			Span(ui.T(ctx, "nthSubTask", st.VisibleID), Text(" "),
				If(params.BreakdownMode, Group{
					Text("("), ui.T(ctx, "from_sub"), Text(" "),
					A(Href(fmt.Sprintf("/submissions/%d", st.SubmissionID)), Textf("#%d", st.SubmissionID)), Text(")"),
				}),
			),
			Text(" "), badge,
		),
		testTable(ctx, testTableParams{
			Subtests: params.Subtests, ProblemEditor: params.ProblemEditor, Precision: params.Precision, SubType: kilonova.EvalTypeClassic, Subtask: st,
		}),
	)
}

func subTasks(ctx context.Context, sub *kilonova.FullSubmission, expandedTests bool) Node {
	return Group{
		ui.Collapsible(ui.T(ctx, "subTasks"), ID("sub-subtasks"), Attr("open"),
			Div(Class("list-group mb-2"), Map(sub.SubTasks, func(st *kilonova.SubmissionSubTask) Node {
				return subTask(ctx, subTaskParams{
					SubTask: st, Subtests: sub.SubTests, ProblemEditor: sub.ProblemEditor, Precision: sub.ScorePrecision, DefaultOpen: len(sub.SubTasks) == 1,
				})
			})),
		),
		ui.Collapsible(ui.T(ctx, "individualTests"), ID("expanded-tests"), If(expandedTests, Attr("open")),
			testTable(ctx, testTableParams{
				Subtests: sub.SubTests, Subtasks: sub.SubTasks, ProblemEditor: sub.ProblemEditor, Precision: sub.ScorePrecision, SubType: sub.SubmissionType,
			}),
		),
	}
}

type testTableParams struct {
	Subtests      []*kilonova.SubTest
	Subtasks      []*kilonova.SubmissionSubTask // when set, adds a column listing each test's subtasks
	Subtask       *kilonova.SubmissionSubTask   // when set, only its tests are shown, scored against it
	ProblemEditor bool
	Precision     int32
	SubType       kilonova.EvalType
}

func testTable(ctx context.Context, params testTableParams) Node {
	classic := params.SubType == kilonova.EvalTypeClassic
	subtests := slices.Clone(params.Subtests)
	if params.Subtask != nil {
		subtests = slices.DeleteFunc(subtests, func(st *kilonova.SubTest) bool { return !slices.Contains(params.Subtask.Subtests, st.ID) })
	}
	slices.SortFunc(subtests, func(a, b *kilonova.SubTest) int { return cmp.Compare(a.VisibleID, b.VisibleID) })

	return ui.Table(ui.Compact, If(params.Subtask != nil, Class("default-background")),
		ui.TableHead(
			ui.T(ctx, "id"), ui.T(ctx, "time"), ui.T(ctx, "memory"), ui.T(ctx, "verdict"),
			If(classic, ui.T(ctx, "score")),
			If(classic && len(params.Subtasks) > 0, ui.T(ctx, "subTasks")),
			If(params.ProblemEditor, ui.T(ctx, "output")),
		),
		TBody(Map(subtests, func(st *kilonova.SubTest) Node { return testRow(ctx, params, st) })),
	)
}

func testRow(ctx context.Context, params testTableParams, st *kilonova.SubTest) Node {
	classic := params.SubType == kilonova.EvalTypeClassic
	dash := Td(Text("-"))
	var cells Node
	switch {
	case st.Skipped:
		cells = Group{dash, dash, Td(testVerdict(ctx, st.Verdict)), If(classic, dash)}
	case st.Done:
		maxScore := st.Score
		if params.Subtask != nil {
			maxScore = params.Subtask.Score
		}
		score := Text(scoreOutOf(st.Percentage, maxScore, params.Precision))
		if len(params.Subtasks) > 0 {
			score = Group{Text(st.Percentage.String() + "% "), ui.T(ctx, "correct")}
		}
		cells = Group{
			Td(Text(fmt.Sprint(math.Floor(st.Time*1000)) + " ms")),
			Td(Text(humanize.IBytes(uint64(st.Memory * 1024)))),
			Td(testVerdict(ctx, st.Verdict)),
			If(classic, Td(Class("text-on-score score-cell"), Data("score", st.Percentage.String()), score)),
		}
	default:
		cells = Group{Td(), Td(), Td(Div(Class("fas fa-spinner animate-spin"), Role("status")), Text(" "), ui.T(ctx, "waiting")), If(classic, dash)}
	}

	return Tr(
		Th(Scope("row"), ID(fmt.Sprintf("test-%d", st.VisibleID)), Text(strconv.Itoa(st.VisibleID))),
		cells,
		Iff(classic && len(params.Subtasks) > 0, func() Node {
			var ids []string
			for _, stk := range params.Subtasks {
				if slices.Contains(stk.Subtests, st.ID) {
					ids = append(ids, strconv.Itoa(stk.VisibleID))
				}
			}
			return Td(Text(strings.Join(ids, ", ")))
		}),
		If(params.ProblemEditor, Td(If(!st.Skipped, A(Href(fmt.Sprintf("/assets/subtest/%d", st.ID)), ui.T(ctx, "output"))))),
	)
}

func compileErrorInfo(ctx context.Context, sub *kilonova.FullSubmission) Node {
	var msg string
	if sub.CompileMessage != nil {
		msg = *sub.CompileMessage
	}
	pre := func(text string) Node { return Pre(Class("mb-2"), Style("word-break: break-all;"), Text(text)) }

	if sub.CompileError != nil && *sub.CompileError {
		return Group{
			H2(ui.T(ctx, "compileErr")),
			ui.Collapsible(ui.T(ctx, "compileMsg"), ID("compile-error-details"), Attr("open"), pre(cmp.Or(msg, "No compilation message available"))),
		}
	}
	if msg != "" {
		return ui.Collapsible(ui.T(ctx, "compileMsg"), ID("compile-error-details"), pre(msg))
	}
	return nil
}

// summary is the submission info table. pasteAuthor adds "shared by" rows on paste pages.
func summary(ctx context.Context, sub *kilonova.FullSubmission, pasteAuthor *kilonova.UserBrief, langFmt func(string) string) Node {
	row := func(key string, value ...Node) Node {
		return Tr(Td(ui.T(ctx, key)), Td(Group(value)))
	}
	dashOr := func(v float64, format func() string) Node {
		if v == -1 {
			return Text("-")
		}
		return Text(format())
	}
	problemURL := fmt.Sprintf("/problems/%d", sub.Problem.ID)
	if sub.ContestID != nil {
		problemURL = fmt.Sprintf("/contests/%d%s", *sub.ContestID, problemURL)
	}
	graded := sub.Status == kilonova.StatusFinished || sub.Status == kilonova.StatusReevaling
	u := user.UserBriefContext(ctx)

	return ui.Panel(
		H2(ui.T(ctx, "info")),
		ui.Table(TBody(
			Iff(pasteAuthor != nil, func() Node {
				return Group{
					row("shared_by", A(Href("/profile/"+pasteAuthor.Name), Text(pasteAuthor.Name))),
					row("sub_id", A(Href(fmt.Sprintf("/submissions/%d", sub.ID)), Textf("#%d", sub.ID))),
				}
			}),
			row("sub_author", A(Href("/profile/"+sub.Author.Name), Text(sub.Author.Name))),
			row("problemSingle", A(Href(problemURL), Text(sub.Problem.Name))),
			row("submission.list", A(Href(problemURL+"/submissions"), ui.T(ctx, "header.past_submissions"))),
			row("uploadDate", ui.ServerTimestamp(sub.CreatedAt)),
			If(graded && sub.SubmissionType == kilonova.EvalTypeClassic,
				row("score", ui.Badge(Class("score-cell"), Data("score", sub.Score.String()), ui.Score(sub.Problem, &sub.Score, false)))),
			If(graded && (sub.SubmissionType != kilonova.EvalTypeClassic || cancelled(&sub.Submission)), row("verdict", ui.Badge(icpcVerdict(ctx, sub)))),
			If(graded, row("time", dashOr(sub.MaxTime, func() string { return fmt.Sprint(math.Floor(sub.MaxTime*1000)) + " ms" }))),
			If(graded, row("memory", dashOr(float64(sub.MaxMemory), func() string { return humanize.IBytes(uint64(sub.MaxMemory * 1024)) }))),
			If(sub.Problem.DefaultPoints.IsPositive(), row("defaultPoints", Text(sub.Problem.DefaultPoints.String()))),
			row("language", Text(langFmt(sub.Language))),
			If(sub.CodeSize > 0, row("codeSize", Text(humanize.IBytes(uint64(sub.CodeSize))))),
			row("status", Text(string(sub.Status))),
			Iff(sub.CompileTime != nil, func() Node { return row("compileTime", Text(fmt.Sprint(math.Floor(*sub.CompileTime*1000))+" ms")) }),
			Iff(u.IsAdmin() && sub.IP != nil, func() Node {
				// <wbr> after every ":" lets an IPv6 address wrap instead of stretching the sidebar.
				return row("ipAddr", Map(strings.SplitAfter(sub.IP.String(), ":"), func(p string) Node { return Group{Text(p), Wbr()} }))
			}),
		)),
	)
}

func cancelled(sub *kilonova.Submission) bool {
	return sub.ICPCVerdict != nil && *sub.ICPCVerdict == kilonova.CancelledVerdict
}

func icpcVerdict(ctx context.Context, sub *kilonova.FullSubmission) Node {
	switch {
	case sub.Score.Equal(decimal.NewFromInt(100)):
		return Group{I(Class("fas fa-fw fa-check")), Text(" "), ui.T(ctx, "accepted")}
	case sub.ICPCVerdict != nil && *sub.ICPCVerdict != "":
		return Text(icpcVerdictText(ctx, *sub.ICPCVerdict))
	}
	return ui.T(ctx, "rejected")
}

func showCodePrompt(ctx context.Context) Node {
	return ui.Panel(
		H2(ui.T(ctx, "showSourceCodeQ")),
		P(Class("mb-4"), ui.T(ctx, "showSourceCodeExpl")),
		ui.LinkButton("?forceCode=1", Class("inline-block mx-auto"), ui.T(ctx, "showSourceCodeBtn")),
	)
}

func downloadLink(ctx context.Context, sub *kilonova.FullSubmission) Node {
	return Div(Class("block my-2"),
		ui.LinkButton(fmt.Sprintf("/submissions/%d/download", sub.ID), Class("text-lg"), ui.T(ctx, "download")),
	)
}

// outputOnlyCode offers the uploaded output for download instead of highlighting it.
func outputOnlyCode(ctx context.Context, sub *kilonova.FullSubmission, file *kilonova.SubmissionFile) Node {
	if file == nil || len(file.Data) == 0 {
		return nil
	}
	if !sub.CodeTrulyVisible {
		return showCodePrompt(ctx)
	}
	return ui.Panel(
		H2(ui.T(ctx, "sourceCode"), Text(" ("), Code(Text(file.Filename)), Text(")")),
		downloadLink(ctx, sub),
	)
}

// code shows the highlighted source, or a prompt to reveal it. forceShow is set on pastes.
func code(ctx context.Context, sub *kilonova.FullSubmission, file *kilonova.SubmissionFile, forceShow bool) Node {
	if file == nil || len(file.Data) == 0 {
		return nil
	}
	if !forceShow && !sub.CodeTrulyVisible {
		return showCodePrompt(ctx)
	}
	return ui.Panel(
		H2(ui.T(ctx, "sourceCode"), Text(" ("), Code(Text(file.Filename)), Text("):")),
		syntaxHighlight(file.Data, sub.Language),
		downloadLink(ctx, sub),
	)
}

var chromaFmt = chtml.New(chtml.WithClasses(true), chtml.TabWidth(4))

// syntaxHighlight renders code as chroma HTML, which escapes the source itself.
func syntaxHighlight(code []byte, lang string) Node {
	return NodeFunc(func(w io.Writer) error {
		switch lang {
		case "pascal":
			lang = "pas"
		case "nodejs":
			lang = "js"
		}
		lexer := lexers.Get(strings.TrimFunc(lang, unicode.IsDigit))
		if lexer == nil {
			lexer = lexers.Fallback
		}
		it, err := chroma.Coalesce(lexer).Tokenise(nil, string(code))
		if err != nil {
			return err
		}
		return chromaFmt.Format(w, styles.Get("github"), it)
	})
}

var (
	icpcVerdictRe = regexp.MustCompile(`test_verdict.([a-z_]+)`)
	testVerdictRe = regexp.MustCompile(`translate:([a-z_]+)`)
)

// testVerdict translates "translate:key" markers in a checker verdict and keeps its line breaks.
func testVerdict(ctx context.Context, verdict string) Node {
	translated := testVerdictRe.ReplaceAllStringFunc(verdict, func(s string) string {
		return kilonova.MaybeGetText(util.LanguageContext(ctx), strings.ReplaceAll(s, "translate:", "test_verdict."))
	})
	var lines Group
	for i, line := range strings.Split(translated, "\n") {
		if i > 0 {
			lines = append(lines, Br())
		}
		lines = append(lines, Text(line))
	}
	return lines
}
