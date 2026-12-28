// Package executions has the page for running programs in the sandbox without a submission.
package executions

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

//go:embed form.js
var formJS string

// Language is a language programs can be run in.
type Language struct{ Name, PrintableName string }

type PageParams struct {
	Enabled   bool // feature.custom_executions.enabled
	Admin     bool // shows what only admins may ask for
	Languages []Language
}

// Page is the form for running a program in the sandbox without a submission. The
// execution it creates is shown below it.
func Page(ctx context.Context, p PageParams) Node {
	number := func(name, value, minimum, step string) Node {
		return ui.Input(Type("number"), Name(name), Value(value), Min(minimum), Step(step), Required())
	}
	return Group{
		ui.Panel(
			H1(ui.T(ctx, "executions.title")),
			If(!p.Enabled, ui.Alert(ui.Warning, ui.T(ctx, "executions.disabled"), If(p.Admin, Group{Text(" "), A(Href("/admin/settings"), ui.T(ctx, "settings.title"))}))),
			Form(ID("executionForm"), AutoComplete("off"), Attr("x-data", `{problem: "", inputs: 1, language: ""}`),
				Attr("hx-post", "/executions"), Attr("hx-encoding", "multipart/form-data"), Attr("hx-target", "#executionResult"),
				ui.Field(ui.T(ctx, "language"),
					ui.Select(ID("executionLanguage"), Name("language"), Attr("x-init", "language = $el.value"), Attr("@change", "language = $el.value"), Map(p.Languages, func(l Language) Node {
						return Option(Value(l.Name), If(l.Name == "cpp17", Selected()), Text(l.PrintableName))
					})),
				),
				ui.Field(ui.T(ctx, "codeFilename"), Attr("x-show", "language === 'java'"), Attr("x-cloak"),
					ui.Input(Type("text"), Name("filename"), Value("Main.java")),
				),
				Div(Class("block my-2"), Textarea(ID("executionSource"), Name("source"), Aria("label", ui.TS(ctx, "executions.source")))),

				ui.Field(ui.T(ctx, "executions.problem"), ui.Input(Type("number"), Name("problem_id"), Min("1"), Attr("x-model", "problem"))),

				// Disabled when hidden, so that the browser neither validates nor sends it.
				FieldSet(Attr("x-show", "!problem"), Attr(":disabled", "!!problem"),
					Div(Class("flex flex-wrap gap-x-6"),
						ui.Field(ui.T(ctx, "executions.time_limit"), number("time_limit", "1", "0.01", "any")),
						ui.Field(ui.T(ctx, "executions.memory_limit"), number("memory_limit", "262144", "1", "1")),
						ui.Field(ui.T(ctx, "executions.input_name"), ui.Input(Type("text"), Name("input_name"), Value("stdin"))),
						ui.Field(ui.T(ctx, "executions.output_name"), ui.Input(Type("text"), Name("output_name"), Value("stdout"))),
					),
					ui.Field(ui.T(ctx, "executions.files"), ui.Input(Type("file"), Name("files"), Multiple())),
					If(p.Admin, ui.Collapsible(ui.T(ctx, "executions.communication"),
						ui.Help(ui.T(ctx, "executions.communication_help")),
						ui.Field(ui.T(ctx, "executions.manager"), ui.Input(Type("file"), Name("manager"))),
						ui.Field(ui.T(ctx, "executions.processes"), number("processes", "1", "1", "1")),
						ui.Checkbox(ui.T(ctx, "executions.stdio"), Name("stdio"), Value("true"), Checked()),
					)),
				),

				Template(Attr("x-for", "i in inputs"), Attr(":key", "i"),
					ui.Field(Group{ui.T(ctx, "input"), Span(Attr("x-show", "inputs > 1"), Attr("x-text", "' #' + i"))},
						ui.Textarea(Name("input"), Rows("4"), Class("block w-full font-mono")),
					),
				),
				ui.ButtonRow(
					ui.SubmitButton(ui.T(ctx, "executions.run")),
					If(p.Admin, Group{
						ui.Button(ui.Neutral, Attr("@click", "inputs++"), ui.T(ctx, "executions.add_input")),
						ui.Button(ui.Neutral, Attr("x-show", "inputs > 1"), Attr("x-cloak"), Attr("@click", "inputs--"), ui.T(ctx, "executions.remove_input")),
					}),
				),
			),
			Script(Raw(formJS)),
		),
		Div(ID("executionResult"), Aria("live", "polite")),
	}
}

// Result shows an execution, and fetches itself again until it is over.
func Result(ctx context.Context, id string, exec *customrun.Execution) Node {
	url := "/executions/" + id
	running := !exec.State.Final()
	return ui.Panel(ID("execution"),
		If(running, Group{Attr("hx-get", url), Attr("hx-trigger", "every 1s"), Attr("hx-swap", "outerMorph")}),
		H2(ui.T(ctx, "executions.result"), Text(" "), stateBadge(exec.State)),
		If(exec.Message != "", ui.Alert(ui.Danger, Class("whitespace-pre-wrap"), Text(exec.Message))),
		If(running, ui.Button(ui.Danger, Attr("hx-post", url+"/cancel"), Attr("hx-target", "#execution"), Attr("hx-swap", "outerHTML"), ui.T(ctx, "button.cancel"))),
		compilation(ctx, "executions.compile", exec.Compile),
		compilation(ctx, "executions.manager_compile", exec.ManagerCompile),
		Group(inputResults(ctx, exec.Results)),
	)
}

// Gone takes the place of a [Result] that can no longer be read, and does not ask for it again.
func Gone(ctx context.Context, reason string) Node {
	return ui.Panel(ID("execution"), H2(ui.T(ctx, "executions.result")), ui.Alert(ui.Warning, ui.T(ctx, "executions.gone"), Text(" "), Text(reason)))
}

func stateBadge(state customrun.State) Node {
	switch state {
	case customrun.StateFinished:
		return ui.Badge(ui.Success, Text(string(state)))
	case customrun.StateFailed, customrun.StateExpired, customrun.StateCancelled:
		return ui.Badge(ui.Danger, Text(string(state)))
	default:
		return ui.Badge(Text(string(state)))
	}
}

func verdictBadge(v customrun.Verdict) Node {
	tone := ui.Danger
	if v == customrun.VerdictOK {
		tone = ui.Success
	}
	return ui.Badge(tone, Text(strings.ReplaceAll(string(v), "_", " ")))
}

func compilation(ctx context.Context, titleKey string, c *customrun.Compilation) Node {
	if c == nil {
		return nil
	}
	return Group{
		H3(ui.T(ctx, titleKey), Text(" "), ui.YesNo(c.Success)),
		If(c.Output != "", programText(c.Output)),
	}
}

func inputResults(ctx context.Context, results []customrun.Result) []Node {
	nodes := make([]Node, len(results))
	for i, r := range results {
		nodes[i] = Section(
			H3(ui.T(ctx, "input"), Textf(" #%d", i+1)),
			processTable(ctx, r),
			labelledText(ctx, "score", r.Score),
			labelledText(ctx, "executions.message", r.Message),
			If(r.Program != nil && r.Output == nil, ui.Alert(ui.Warning, ui.T(ctx, "executions.no_output"))),
			labelledText(ctx, "output", r.Output),
			labelledText(ctx, "executions.stderr", r.Stderr),
		)
	}
	return nodes
}

func processTable(ctx context.Context, r customrun.Result) Node {
	row := func(name string, p *customrun.Process) Node {
		return Tr(
			Td(Text(name)), Td(verdictBadge(p.Verdict)), Td(Text(strconv.Itoa(p.ExitCode))), Td(Text(strconv.Itoa(p.Signal))),
			Td(Textf("%g s", p.Time)), Td(Textf("%d KB", p.Memory)),
		)
	}
	var rows []Node
	if r.Program != nil {
		rows = append(rows, row(ui.TS(ctx, "executions.program"), r.Program))
	}
	if r.Manager != nil {
		rows = append(rows, row(ui.TS(ctx, "executions.manager"), r.Manager))
	}
	for i := range r.Processes {
		rows = append(rows, row(fmt.Sprintf("%s #%d", ui.TS(ctx, "executions.program"), i), &r.Processes[i]))
	}
	return Div(Class("overflow-x-auto my-2"), ui.Table(ui.Compact,
		ui.TableHead(ui.T(ctx, "executions.process"), ui.T(ctx, "verdict"), ui.T(ctx, "executions.exit_code"),
			ui.T(ctx, "executions.signal"), ui.T(ctx, "time"), ui.T(ctx, "memory")),
		TBody(rows...),
	))
}

func labelledText(ctx context.Context, key string, text *string) Node {
	if text == nil {
		return nil
	}
	return Group{H4(ui.T(ctx, key)), programText(cmp.Or(*text, "-"))}
}

func programText(text string) Node {
	return Pre(Class("mb-2 max-h-96 overflow-auto whitespace-pre-wrap break-all"), Text(text))
}
