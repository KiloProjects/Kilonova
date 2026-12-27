package checkers

import (
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/tasks"
)

func standardCheckerTask(lang language.GraderLang, job *customCheckerInput) dispatch.Task[verdict] {
	req := initRequest(lang, job)

	req.Command = append(
		lang.RunCommand([]string{lang.ExecuteName(job.c.filename)}, checkerMemoryLimit),
		"/box/correct.in",
		"/box/correct.out",
		"/box/program.out",
	)
	req.RunConfig.OutputPath = "/box/verdict.out"
	req.RunConfig.StderrPath = "/box/verdict.err"
	req.OutputByteFiles = []string{"/box/verdict.out", "/box/verdict.err"}

	return checkerTask(req, ErrOut, tasks.ParseStandardManagerOutput)
}
