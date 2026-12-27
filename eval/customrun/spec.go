// Package customrun runs programs in the sandbox outside of submissions: compile once,
// run on each input, and report everything the sandbox saw. There is no checker and no
// score, and nothing is stored: executions live in memory for a few minutes.
//
// It knows nothing about who may run what, or about problems. Its callers decide that.
package customrun

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/tasks"
)

// maxExtraFiles bounds the time spent on copying them, which is not part of any limit of the sandbox.
const maxExtraFiles = 20

// Spec is what to run.
type Spec struct {
	Program *tasks.Program

	// TimeLimit (seconds) and MemoryLimit (KB) are extended like a problem's for languages that need it.
	TimeLimit   float64
	MemoryLimit int
	// FileSizeLimit is the largest size, in KB, of each file the program writes.
	FileSizeLimit int

	// Not used by communication runs. "stdin" and "stdout" are the standard streams.
	InputName, OutputName string

	Inputs [][]byte

	Communication *Communication // nil for a batch run
}

// Communication describes the other side of a communication run.
type Communication struct {
	// Manager is compiled for this execution, unless Prepare is set.
	Manager *tasks.Program
	// Prepare returns the compiled manager, for one that is kept between runs. Manager then only
	// needs its language and file name. The error is shown to the user.
	Prepare func(ctx context.Context, unit *dispatch.Unit) (*eval.BucketFile, error)

	Processes int
	UseStdin  bool
}

// Limits is what a request may ask for. Sizes are in bytes.
type Limits struct {
	SourceSize int
	InputSize  int
	Inputs     int

	// Standalone holds the limits of a request that chooses its own setup. It is nil
	// if the setup comes from a problem.
	Standalone *StandaloneLimits
}

type StandaloneLimits struct {
	TimeLimit   float64 // seconds
	MemoryLimit int     // KB
}

// ValidFileName tells whether a user may name a file so. There is no leading dot: those are the run's own files.
func ValidFileName(name string) bool { return fileName.MatchString(name) }

var fileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

func invalid(format string, args ...any) error {
	return kilonova.Statusf(http.StatusBadRequest, format, args...)
}

func (spec *Spec) validate(runner *dispatch.Runner, limits Limits) error {
	if spec.Program.Lang == nil {
		return invalid("Language is not available")
	}
	if len(spec.Program.Source) == 0 {
		return invalid("Empty source code")
	}
	if len(spec.Program.Source) > limits.SourceSize {
		return invalid("Source code exceeds %d bytes", limits.SourceSize)
	}
	if len(spec.Inputs) == 0 {
		return invalid("No input given")
	}
	if len(spec.Inputs) > limits.Inputs {
		return invalid("At most %d input(s) are allowed", limits.Inputs)
	}
	for _, input := range spec.Inputs {
		if len(input) > limits.InputSize {
			return invalid("Input exceeds %d bytes", limits.InputSize)
		}
	}
	if limits.Standalone != nil {
		if err := spec.validateStandalone(limits); err != nil {
			return err
		}
	}

	if comm := spec.Communication; comm != nil {
		if comm.Manager.Lang == nil {
			return invalid("The manager's language is not available")
		}
		// Before building the task, which allocates a request for each of them.
		if comm.Processes < 1 || comm.Processes >= runner.Slots() {
			return invalid("The number of processes must be between 1 and %d", runner.Slots()-1)
		}
	}
	if err := runner.Check(spec.request()); err != nil {
		if errors.Is(err, dispatch.ErrTooLarge) {
			return invalid("%s", err.Error())
		}
		return err
	}
	return nil
}

func (spec *Spec) validateStandalone(limits Limits) error {
	if spec.TimeLimit <= 0 || spec.TimeLimit > limits.Standalone.TimeLimit {
		return invalid("The time limit must be positive and at most %g seconds", limits.Standalone.TimeLimit)
	}
	if spec.MemoryLimit <= 0 || spec.MemoryLimit > limits.Standalone.MemoryLimit {
		return invalid("The memory limit must be positive and at most %d KB", limits.Standalone.MemoryLimit)
	}

	program := spec.Program
	if len(program.Graders) > 0 && !language.TakesExtraSources(program.Lang) {
		return invalid("Programs in this language must be in a single file")
	}
	if len(program.Headers) > 0 && !language.TakesHeaders(program.Lang) {
		return invalid("Header files are only allowed for C and C++")
	}
	if len(program.Graders)+len(program.Headers) > maxExtraFiles {
		return invalid("At most %d extra files are allowed", maxExtraFiles)
	}
	for _, files := range []map[string][]byte{program.Graders, program.Headers} {
		for name, data := range files {
			if name == program.Lang.SourceName(program.Filename) {
				return invalid("An extra file has the name of the source file")
			}
			if len(data) > limits.SourceSize {
				return invalid("An extra file exceeds %d bytes", limits.SourceSize)
			}
		}
	}

	if comm := spec.Communication; comm != nil {
		if len(comm.Manager.Source) == 0 || len(comm.Manager.Source) > limits.SourceSize {
			return invalid("The manager must have between 1 and %d bytes", limits.SourceSize)
		}
		return nil
	}
	for _, name := range []string{spec.InputName, spec.OutputName} {
		if !ValidFileName(name) {
			return invalid("Invalid input or output file name")
		}
		if "/box/"+name == program.Lang.CompiledName(program.Filename) {
			return invalid("The file name %q is taken by the program", name)
		}
	}
	if spec.InputName == spec.OutputName {
		return invalid("The input and the output need different file names")
	}
	if spec.InputName == "stdout" || spec.OutputName == "stdin" {
		return invalid("The input cannot be named stdout, nor the output stdin")
	}
	return nil
}

// request has the cost of one run. Its files are missing.
func (spec *Spec) request() dispatch.Request {
	if spec.Communication != nil {
		return spec.communicationTask(context.Background(), nil, nil, nil, nil).Request
	}
	return spec.batchTask(context.Background(), nil, nil, nil).Request
}

func (spec *Spec) timeLimit() float64 { return language.TimeLimit(spec.Program.Lang, spec.TimeLimit) }

func (spec *Spec) batchTask(ctx context.Context, binary *eval.BucketFile, input []byte, logger *slog.Logger) dispatch.Task[*tasks.BatchResponse] {
	memory := language.MemoryLimit(spec.Program.Lang, spec.MemoryLimit)
	return tasks.BatchTask(ctx, int64(memory), &tasks.BatchRequest{
		InputName: spec.InputName, OutputName: spec.OutputName,
		MemoryLimit: memory, TimeLimit: spec.timeLimit(), FileSizeLimit: spec.FileSizeLimit,
		Lang: spec.Program.Lang, CodeFilename: spec.Program.Filename, ExecFile: binary,
		Input: input,
	}, logger)
}

func (spec *Spec) communicationTask(ctx context.Context, binary, manager *eval.BucketFile, input []byte, logger *slog.Logger) dispatch.Task[*tasks.CommunicationResponse] {
	comm := spec.Communication
	memory := language.MemoryLimit(spec.Program.Lang, spec.MemoryLimit)
	return tasks.CommunicationTask(ctx, int64(memory), &tasks.CommunicationRequest{
		MemoryLimit: memory, TimeLimit: spec.timeLimit(), FileSizeLimit: spec.FileSizeLimit,
		SubLang: spec.Program.Lang, CodeFilename: spec.Program.Filename, SubFile: binary,
		CheckerLang: comm.Manager.Lang, CheckerFilename: comm.Manager.Filename, GraderFile: manager,
		NumUserSandboxes: int64(comm.Processes), UseStdin: comm.UseStdin,
		Input: input,
	}, logger)
}
