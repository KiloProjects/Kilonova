package checkers

import (
	"context"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/shopspring/decimal"
)

// Checker is an interface for a function that statelessly tries to evaluate a subtest from a submission
type Checker interface {
	Prepare(context.Context) (string, error)
	Cleanup(context.Context) error

	CodeFilename() string

	// RunChecker returns a comment and a decimal number [0, 100] signifying the percentage of correctness of the subtest.
	// Its sandbox task, if any, goes through chain. The answer means nothing once ctx is done.
	RunChecker(ctx context.Context, chain *dispatch.Chain, subtestID int, testID int) (string, decimal.Decimal)

	Language() language.GraderLang
}

// verdict is a checker's message and the percentage it gave.
type verdict struct {
	output     string
	percentage decimal.Decimal
}

// checkerTask runs req and reads the verdict from its output. onError is the message when it could not run.
func checkerTask(req *eval.Box2Request, onError string, parse func(*eval.Box2Response) (decimal.Decimal, string)) dispatch.Task[verdict] {
	return dispatch.Task[verdict]{
		Request: dispatch.Request{Box: req, MemQuota: checkerMemoryLimit},
		Resolve: func(res dispatch.Result, err error) (verdict, error) {
			if err != nil || res.Box == nil {
				return verdict{output: onError}, nil
			}
			percentage, output := parse(res.Box)
			return verdict{output, percentage}, nil
		},
	}
}

func runChecker(ctx context.Context, chain *dispatch.Chain, task dispatch.Task[verdict]) (string, decimal.Decimal) {
	v, err := chain.Submit(ctx, task).Wait(ctx)
	if err != nil {
		return ErrOut, decimal.Zero
	}
	return v.output, v.percentage
}
