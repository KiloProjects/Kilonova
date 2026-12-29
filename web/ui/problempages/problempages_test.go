package problempages

import (
	"context"
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/contests"
	"github.com/KiloProjects/kilonova/web/ui/problems"
	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

var ctx = uitest.Ctx("en")

func problem() *kilonova.Problem {
	return &kilonova.Problem{ID: 7, Name: "<sum>", TestName: "sum", TimeLimit: 0.5, MemoryLimit: 65536, ScoringStrategy: kilonova.ScoringTypeMaxSub}
}

func statementParams() StatementParams {
	pb := problem()
	return StatementParams{
		Topbar:        &problems.TopbarParams{Problem: pb, Page: "pb_statement", FullyVisible: true},
		Info:          &problems.InfoParams{Problem: pb},
		StatementHTML: "<p>statement</p>",
		ReqPath:       "/problems/7",
	}
}

func TestStatement(t *testing.T) {
	t.Run("visitor gets login prompt, user gets submit form", func(t *testing.T) {
		p := statementParams()
		got := uitest.Render(t, Statement(ctx, p))
		uitest.Contains(t, got, `href="/login?back=%2Fproblems%2F7"`, "<p>statement</p>", "sum.in", "sum.out", "64MB", "0.5s")
		uitest.NotContains(t, got, `id="sendSubForm"`, `id="variant-select"`)

		p.SubmitForm = &SubmitFormParams{Topbar: p.Topbar}
		got = uitest.Render(t, Statement(ctx, p))
		uitest.Contains(t, got, `id="sendSubForm"`)
		uitest.NotContains(t, got, "/login?back=")
	})
	t.Run("console input uses glossary entries", func(t *testing.T) {
		p := statementParams()
		p.Topbar.Problem.ConsoleInput = true
		uitest.Contains(t, uitest.Render(t, Statement(ctx, p)), `<kn-glossary name="stdin" content="stdout"></kn-glossary>`)
	})
	t.Run("variant picker only with several variants, llm warning", func(t *testing.T) {
		p := statementParams()
		a := &kilonova.StatementVariant{Language: "en", Format: "md", Type: "llm"}
		b := &kilonova.StatementVariant{Language: "ro", Format: "pdf"}
		p.Variants = []*kilonova.StatementVariant{a, b}
		p.SelectedVariant = a
		got := uitest.Render(t, Statement(ctx, p))
		uitest.Contains(t, got, `<option value="en-md-llm" selected>`, `<option value="ro-pdf-">`, "<blockquote>")
	})
	t.Run("an only variant that isn't shown can be picked", func(t *testing.T) {
		p := statementParams()
		editorial := &kilonova.StatementVariant{Language: "en", Format: "md", Type: "editorial"}
		p.Variants, p.SelectedVariant = []*kilonova.StatementVariant{editorial}, &kilonova.StatementVariant{}
		uitest.Contains(t, uitest.Render(t, Statement(ctx, p)), `<option value="" disabled selected>-</option><option value="en-md-editorial">`)
		p.SelectedVariant = editorial
		uitest.NotContains(t, uitest.Render(t, Statement(ctx, p)), `id="variant-select"`)
	})
	t.Run("contest sidebar replaces problem sidebar", func(t *testing.T) {
		p := statementParams()
		p.ParentLists = []ParentList{{List: &kilonova.ProblemList{ID: 3, Title: "List"}}}
		uitest.Contains(t, uitest.Render(t, Statement(ctx, p)), `href="/problem_lists/3"`)
		c := &kilonova.Contest{ID: 9, Name: "Cup"}
		p.Topbar.Contest = c
		p.ContestSidebar = &contests.SidebarParams{Info: contests.Info{Contest: c}}
		uitest.NotContains(t, uitest.Render(t, Statement(ctx, p)), `href="/problem_lists/3"`)
	})
	t.Run("parent list marks current problem and shows score only when loaded", func(t *testing.T) {
		p := statementParams()
		uid, score := 1, decimal.NewFromInt(40)
		p.ParentLists = []ParentList{{List: &kilonova.ProblemList{ID: 3}, Problems: []*kilonova.ScoredProblem{
			{Problem: kilonova.Problem{ID: 7, Name: "a<b"}, ScoreUserID: &uid, MaxScore: &score},
			{Problem: kilonova.Problem{ID: 8, Name: "other"}},
		}}}
		got := uitest.Render(t, Statement(ctx, p))
		uitest.Contains(t, got, `class="topbar-selected p-0" href="/problems/7?list_id=3">a&lt;b</a> (<span data-pbid-reload="7">40p</span>)`, `<a href="/problems/8?list_id=3">other</a></li>`)
	})
	t.Run("external resource links only for editors", func(t *testing.T) {
		p := statementParams()
		p.ShowExternalResources = true
		uitest.NotContains(t, uitest.Render(t, Statement(ctx, p)), "externalResources/create")
		p.Topbar.IsProblemEditor = true
		uitest.Contains(t, uitest.Render(t, Statement(ctx, p)), `href="/problems/7/externalResources/create"`)
	})
	t.Run("scoring strategy is a JS string", func(t *testing.T) {
		p := statementParams()
		p.Topbar.Problem.ScoringStrategy = "</script>"
		got := uitest.Render(t, Statement(ctx, p))
		uitest.Contains(t, got, "let strat = \"\\u003c/script\\u003e\";")
	})
}

func TestActivityScript(t *testing.T) {
	p := statementParams()
	uitest.NotContains(t, uitest.Render(t, Statement(ctx, p)), "visibilitychange")
	p.Activity = &ActivityParams{URL: "/problems/7/activity"}
	got := uitest.Render(t, Statement(ctx, p))
	uitest.Contains(t, got, `data-url="/problems/7/activity"`, `data-report-seconds="60"`, `data-idle-seconds="300"`)
	uitest.NotContains(t, got, `data-first-view-only="`)
	p.Activity.FirstViewOnly = true
	uitest.Contains(t, uitest.Render(t, Statement(ctx, p)), `data-first-view-only=""`)
}

func TestResourceLinks(t *testing.T) {
	p := statementParams()
	p.ShowExternalResources = true
	p.ExternalResources = []*kilonova.ExternalResource{{ID: 4, URL: "https://x.test/a", Name: "Editorial"}}
	uitest.Contains(t, uitest.Render(t, Statement(ctx, p)), `href="https://x.test/a?utm_campaign=kilonova`)
	authed := context.WithValue(ctx, user.AuthedUserKey, &kilonova.UserBrief{ID: 2})
	got := uitest.Render(t, Statement(authed, p))
	uitest.Contains(t, got, `href="/problems/7/externalResources/4/go"`)
	uitest.NotContains(t, got, "x.test")
}

func TestDifficultyPanel(t *testing.T) {
	p := statementParams()
	uitest.NotContains(t, uitest.Render(t, Statement(ctx, p)), "difficulty")

	p.Difficulty = &sudoapi.DifficultyQuestions{ProblemID: 7}
	got := uitest.Render(t, Statement(ctx, p))
	uitest.Contains(t, got, `data-flashname="difficulty_vote"`, `data-flashdiscard="difficulty_vote"`, `hx-post="/problems/7/difficultyVote"`)
	uitest.Contains(t, got, `name="answer" value="" checked`)
	uitest.NotContains(t, got, "used_help", "versus")

	hidden := uitest.Ctx("en")
	require.NoError(t, flags.HiddenFlashes.Update(hidden, []string{"difficulty_vote"}))
	uitest.NotContains(t, uitest.Render(t, Statement(hidden, p)), "difficulty")

	harder := opt.Some(signals.Harder)
	got = uitest.Render(t, DifficultyVote(ctx, &sudoapi.DifficultyQuestions{ProblemID: 7, Solved: true,
		Answer: opt.Some(signals.Vote{Answer: signals.Easier, UsedHelp: opt.Some(true)}),
		Comparisons: []sudoapi.DifficultyComparison{
			{Versus: &kilonova.Problem{ID: 8, Name: "<new>"}, CanAnswer: true},
			{Versus: &kilonova.Problem{ID: 9, Name: "old"}, Answer: harder, CanAnswer: true},
			{Versus: &kilonova.Problem{ID: 10, Name: "lost"}, Answer: harder},
		}}))
	uitest.Contains(t, got, `name="answer" value="-1" checked`, `name="used_help" value="true" checked`,
		`name="versus_8" value="" checked`, `<a href="/problems/8">&lt;new&gt;</a>`, `name="versus_9" value="1" checked class`,
		`name="versus_10" value="1" checked disabled`, `name="versus_10" value="" class`)
	require.Equal(t, 5, strings.Count(got, " checked"), "one per question")
	require.Equal(t, 3, strings.Count(got, " disabled"), "a comparison that can only be removed keeps \"no answer\"")
	require.Equal(t, 1, strings.Count(got, "Save answers"))
	uitest.NotContains(t, got, "<new>", "data-flashname")
}

func TestStatementDescription(t *testing.T) {
	pb := &kilonova.Problem{Name: "sum", SourceCredits: "ONI"}
	tags := []*kilonova.Tag{{Name: "Ana", Type: kilonova.TagTypeAuthor}, {Name: "dp", Type: kilonova.TagTypeMethod}, {Name: "Bob", Type: kilonova.TagTypeAuthor}}
	require.Equal(t, "sum - propusă la ONI - de către Ana, Bob", StatementDescription(pb, tags))
	require.Equal(t, "x", StatementDescription(&kilonova.Problem{Name: "x"}, nil))
}

func TestFormatStmtVariant(t *testing.T) {
	require.Equal(t, "🇬🇧 English - Custom - LaTeX", ui.StatementVariantName(ctx, &kilonova.StatementVariant{Language: "en", Format: "tex", Type: "custom"}))
}

func TestSubmitForm(t *testing.T) {
	cs := []*kilonova.Contest{{ID: 1, Name: "A"}, {ID: 2, Name: "B"}}
	t.Run("in contest", func(t *testing.T) {
		tb := &problems.TopbarParams{Problem: problem(), Contest: cs[0], CanSubmitInContest: true}
		got := uitest.Render(t, SubmitForm(ctx, SubmitFormParams{Topbar: tb}))
		uitest.Contains(t, got, `<input type="hidden" id="sub_contestid" value="1">`, `class="block mb-2 form-label"`, "\nreloadRemainingAttempts()\n")
		tb.CanSubmitInContest = false
		got = uitest.Render(t, SubmitForm(ctx, SubmitFormParams{Topbar: tb}))
		uitest.Contains(t, got, `value="-1"`, `form-label hidden`)
	})
	t.Run("running contests", func(t *testing.T) {
		tb := &problems.TopbarParams{Problem: problem(), FullyVisible: true}
		got := uitest.Render(t, SubmitForm(ctx, SubmitFormParams{Topbar: tb, RunningContests: cs}))
		uitest.Contains(t, got, `<option value="-1" selected>-</option>`, `form-label hidden`)
		tb.FullyVisible = false
		got = uitest.Render(t, SubmitForm(ctx, SubmitFormParams{Topbar: tb, RunningContests: cs}))
		uitest.Contains(t, got, `<option value="" disabled selected>`)
		uitest.NotContains(t, got, "form-label hidden")
		got = uitest.Render(t, SubmitForm(ctx, SubmitFormParams{Topbar: tb, RunningContests: cs[:1]}))
		uitest.Contains(t, got, `<option value="1" selected>A</option>`)
	})
	t.Run("page name is a JS string", func(t *testing.T) {
		tb := &problems.TopbarParams{Problem: problem(), Page: "pb_submit"}
		uitest.Contains(t, uitest.Render(t, SubmitForm(ctx, SubmitFormParams{Topbar: tb})), `const problemID = 7;`, `const pageName = "pb_submit";`)
	})
}

func TestSubmitPage(t *testing.T) {
	tb := &problems.TopbarParams{Problem: problem()}
	// Without a contest the form takes the full width; in one it sits next to the contest sidebar.
	got := uitest.Render(t, SubmitPage(ctx, SubmitPageParams{Form: SubmitFormParams{Topbar: tb}}))
	uitest.Contains(t, got, `page-content-full-wrapper"><form id="sendSubForm"`)
	uitest.NotContains(t, got, "<aside")
	tb.Contest = &kilonova.Contest{ID: 1}
	got = uitest.Render(t, SubmitPage(ctx, SubmitPageParams{Form: SubmitFormParams{Topbar: tb}, ContestSidebar: &contests.SidebarParams{Info: contests.Info{Contest: tb.Contest}}}))
	uitest.Contains(t, got, `page-content-wrapper"><form id="sendSubForm"`, `<aside class="min-h-0 page-sidebar">`)
}

func TestStatistics(t *testing.T) {
	subs := &sudoapi.Submissions{
		Submissions: []*kilonova.Submission{{ID: 5, UserID: 1, MaxTime: 0.25, MaxMemory: -1}, {ID: 6, UserID: 2, MaxTime: -1}},
		Users:       map[int]*kilonova.UserBrief{1: {ID: 1, Name: "alice"}},
	}
	stats := &sudoapi.ProblemStatistics{TimeLeaderboard: subs, MemoryLeaderboard: &sudoapi.Submissions{}, SizeLeaderboard: subs}
	p := StatisticsParams{Topbar: &problems.TopbarParams{Problem: problem()}, Stats: stats}

	page := uitest.Render(t, Statistics(ctx, p))
	uitest.Contains(t, page, `<h1>`, `<a href="/submissions/5">250ms</a>`, `<a href="/profile/alice">alice</a>`, "????", `<td>2.</td>`)
	uitest.NotContains(t, page, "hx-swap-oob", "memory", "codeSize") // empty memory board, zero-size best entry

	modal := uitest.Render(t, StatisticsModal(ctx, p))
	uitest.Contains(t, modal, `<div hx-swap-oob="beforeend:#modals"><dialog class="modal-container modal-container-large">`, `<code>&lt;sum&gt;</code>`, `<div class="modal-footer"></div>`, "<h2>")
}

func TestArchive(t *testing.T) {
	tb := &problems.TopbarParams{Problem: problem(), CanViewTests: true}
	p := ArchiveParams{Topbar: tb, Settings: &kilonova.ProblemEvalSettings{CheckerName: "checker.cpp"}, Tests: []*kilonova.Test{{ID: 11, VisibleID: 1}}}
	got := uitest.Render(t, Archive(ctx, p))
	uitest.Contains(t, got, `method="GET" action="/assets/problem/7/problemArchive"`, `type="checkbox" name="tests" value="true" checked`, "text-sm text-muted", `type="checkbox" name="license_ack" value="true" required`, `href="/assets/problem/7/test/11/input" download`)
	uitest.NotContains(t, got, "captcha_img", "<script", `name="all_submissions"`, `name="private_attachments"`)

	tb.IsProblemEditor, tb.CanViewTests = true, false
	p.CaptchaID = "abc"
	got = uitest.Render(t, Archive(ctx, p))
	uitest.Contains(t, got, `<input type="checkbox" name="all_submissions" value="true" class="form-checkbox">`, `src="/captcha/abc.png"`, `name="captcha_id" value="abc"`)
	uitest.NotContains(t, got, "text-sm text-muted", `name="tests"`)
}
