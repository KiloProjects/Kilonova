package executions

import (
	"testing"

	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/web/ui/uitest"
)

var enCtx = uitest.Ctx("en")

func TestPage(t *testing.T) {
	langs := []Language{{"cpp17", "C++17"}, {"c", "C"}}
	got := uitest.Render(t, Page(enCtx, PageParams{Enabled: true, Languages: langs}))
	uitest.Contains(t, got, `<option value="cpp17" selected>C++17</option>`, `hx-post="/executions"`, `hx-encoding="multipart/form-data"`)
	uitest.NotContains(t, got, "switched off")
	uitest.Contains(t, uitest.Render(t, Page(enCtx, PageParams{})), "switched off")
}

func TestResult(t *testing.T) {
	poll := `hx-trigger="every 1s"`
	got := uitest.Render(t, Result(enCtx, "ABC", &customrun.Execution{State: customrun.StateRunning}))
	uitest.Contains(t, got, `hx-get="/executions/ABC"`, poll, `hx-post="/executions/ABC/cancel"`)

	got = uitest.Render(t, Result(enCtx, "ABC", &customrun.Execution{
		State: customrun.StateFinished, Compile: &customrun.Compilation{Success: true, Output: "<warning>"},
		Results: []customrun.Result{
			{Program: &customrun.Process{Verdict: customrun.VerdictRuntimeError, ExitCode: 3}, Output: new("<b>"), Stderr: new("")},
			{Score: new("50"), Message: new("half"), Manager: &customrun.Process{Verdict: customrun.VerdictOK}, Processes: make([]customrun.Process, 2)},
		},
	}))
	uitest.Contains(t, got, "&lt;warning&gt;", "&lt;b&gt;", "runtime error", "Input #2", "half", "Program #1")
	uitest.NotContains(t, got, poll, "/cancel", "<b>")
}
