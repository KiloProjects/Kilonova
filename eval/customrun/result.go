package customrun

import (
	"strings"
	"syscall"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/tasks"
)

type State string

const (
	StateQueued    State = "queued"
	StateCompiling State = "compiling"
	StateRunning   State = "running"

	StateFinished  State = "finished"
	StateCancelled State = "cancelled"
	StateExpired   State = "expired"
	StateFailed    State = "failed"
)

// Final tells whether the execution is over.
func (s State) Final() bool {
	return s != StateQueued && s != StateCompiling && s != StateRunning
}

// Execution is what can be read about an execution.
type Execution struct {
	State State `json:"state" enum:"queued,compiling,running,finished,cancelled,expired,failed"`
	// Message explains the failed state.
	Message string `json:"message,omitempty"`

	Compile *Compilation `json:"compile,omitempty"`
	// ManagerCompile is only set if the request brought its own manager.
	ManagerCompile *Compilation `json:"manager_compile,omitempty"`

	Results []Result `json:"results" nullable:"false" doc:"One for each input that was run, in order"`
}

type Compilation struct {
	Success bool   `json:"success"`
	Output  string `json:"output"`
}

type Verdict string

const (
	VerdictOK            Verdict = "ok"
	VerdictTimeLimit     Verdict = "time_limit"
	VerdictWallTimeLimit Verdict = "wall_time_limit"
	VerdictMemoryLimit   Verdict = "memory_limit"
	VerdictOutputLimit   Verdict = "output_limit"
	VerdictRuntimeError  Verdict = "runtime_error"
	VerdictSignal        Verdict = "signal"
	VerdictSandboxError  Verdict = "sandbox_error"
)

// Process is what the sandbox reported about one process.
type Process struct {
	Verdict  Verdict `json:"verdict" enum:"ok,time_limit,wall_time_limit,memory_limit,output_limit,runtime_error,signal,sandbox_error"`
	ExitCode int     `json:"exit_code"`
	Signal   int     `json:"signal" doc:"0 if none. In a communication run, processes still running when the manager ends are interrupted with signal 2"`
	Time     float64 `json:"time" doc:"CPU time, in seconds"`
	Memory   int     `json:"memory" doc:"In KB"`
}

// Result is the outcome of one input: of a batch run, or of a communication run.
type Result struct {
	Program *Process `json:"program,omitempty"`
	Output  *string  `json:"output,omitempty" doc:"Missing if the program did not create its output file"`
	Stderr  *string  `json:"stderr,omitempty"`

	Score     *string   `json:"score,omitempty" doc:"What a submission would get, from 0 to 100"`
	Message   *string   `json:"message,omitempty" doc:"The manager's standard error"`
	Manager   *Process  `json:"manager,omitempty"`
	Processes []Process `json:"processes,omitempty"`
}

// newProcess names the outcome of a run. full tells that a file it wrote reached the size limit.
func newProcess(stats *eval.RunStats, timeLimit float64, full bool) *Process {
	if stats == nil {
		return &Process{Verdict: VerdictSandboxError}
	}
	p := &Process{ExitCode: stats.ExitCode, Signal: stats.ExitSignal, Time: stats.Time, Memory: stats.Memory}
	switch {
	case stats.Status == "XX":
		p.Verdict = VerdictSandboxError
	case full || stats.ExitSignal == int(syscall.SIGXFSZ):
		p.Verdict = VerdictOutputLimit
	case stats.Status == "TO" && strings.Contains(stats.Message, "wall"):
		p.Verdict = VerdictWallTimeLimit
	case stats.Status == "TO":
		p.Verdict = VerdictTimeLimit
	case stats.MemoryLimitExceeded:
		p.Verdict = VerdictMemoryLimit
	case stats.Status == "SG":
		p.Verdict = VerdictSignal
	case stats.Status == "RE":
		p.Verdict = VerdictRuntimeError
	case timeLimit > 0 && stats.Time > timeLimit: // the sandbox checks it only now and then
		p.Verdict = VerdictTimeLimit
	default:
		p.Verdict = VerdictOK
	}
	return p
}

func text(data []byte) string { return strings.ToValidUTF8(string(data), "\uFFFD") }

func (spec *Spec) batchResult(resp *tasks.BatchResponse) Result {
	limit := spec.FileSizeLimit * 1024
	full := limit > 0 && max(len(resp.Output), len(resp.Stderr)) >= limit
	result := Result{
		Program: newProcess(resp.Stats, spec.timeLimit(), full),
		Stderr:  new(text(resp.Stderr)),
	}
	if resp.Output != nil {
		result.Output = new(text(resp.Output))
	}
	return result
}

func (spec *Spec) communicationResult(resp *tasks.CommunicationResponse) Result {
	limit := spec.FileSizeLimit * 1024
	message := text(resp.ManagerStderr)
	if resp.Comments == tasks.InvalidScore {
		message = tasks.InvalidScore + "\n" + message
	}
	result := Result{
		Score:   new(resp.Score.String()),
		Message: new(strings.TrimSpace(message)),
		Manager: newProcess(resp.Manager, 0, limit > 0 && len(resp.ManagerStderr) >= limit),
	}
	for _, stats := range resp.Users {
		result.Processes = append(result.Processes, *newProcess(stats, spec.timeLimit(), false))
	}
	return result
}
