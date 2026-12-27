package checkers

import (
	"math"
	"strconv"
	"strings"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/shopspring/decimal"
)

func legacyCheckerTask(lang language.GraderLang, job *customCheckerInput) dispatch.Task[verdict] {
	req := initRequest(lang, job)

	req.Command = append(
		lang.RunCommand([]string{lang.ExecuteName(job.c.filename)}, checkerMemoryLimit),
		"/box/program.out",
		"/box/correct.out",
		"/box/correct.in",
	)
	req.RunConfig.OutputPath = "/box/verdict.out"
	req.OutputByteFiles = []string{"/box/verdict.out"}

	return checkerTask(req, ErrOut, parseLegacyOutput)
}

func parseLegacyOutput(resp *eval.Box2Response) (decimal.Decimal, string) {
	val, ok := resp.ByteFiles["/box/verdict.out"]
	if !ok || val == nil {
		return decimal.Zero, "Invalid checker output"
	}
	percVal, message, found := strings.Cut(strings.TrimSpace(string(val)), " ")

	percentage, err := strconv.ParseFloat(percVal, 64)
	if err != nil || math.IsInf(percentage, 0) || math.IsNaN(percentage) { // decimal panics on them
		return decimal.Zero, "Wrong checker output"
	}

	var output string
	if val := strings.TrimSpace(message); val == "" || !found {
		output = "No checker message"
	} else {
		output = val
	}
	return decimal.NewFromFloat(percentage), output
}
