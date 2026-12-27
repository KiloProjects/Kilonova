package tasks

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/shopspring/decimal"
)

const (
	managerMemoryLimit = 512 * 1024
	managerTimeLimit   = 5
)

type BatchResponse struct {
	Time     float64
	Memory   int
	Comments string
}

type BatchRequest struct {
	InputName  string
	OutputName string

	// TimeLimit is in seconds, MemoryLimit is in kilobytes
	MemoryLimit int
	TimeLimit   float64

	CodeFilename string

	Lang       language.GraderLang
	ExecFile   *eval.BucketFile
	InputFile  *eval.BucketFile
	OutputFile *eval.BucketFile
}

// BatchTask runs a compiled submission on one test. ctx is only used for logging.
func BatchTask(ctx context.Context, memQuota int64, req *BatchRequest, logger *slog.Logger) dispatch.Task[*BatchResponse] {
	bReq := &eval.Box2Request{
		InputBucketFiles: map[string]*eval.BucketFile{
			// Test input
			"/box/" + req.InputName: req.InputFile,
			// User executable
			req.Lang.CompiledName(req.CodeFilename): req.ExecFile,
		},

		RunConfig: &eval.RunConfig{
			EnvToSet:      req.Lang.RunEnv(),
			MemoryLimit:   req.MemoryLimit,
			TimeLimit:     req.TimeLimit,
			WallTimeLimit: 2*req.TimeLimit + 1,
		},

		OutputBucketFiles: map[string]*eval.BucketFile{
			"/box/" + req.OutputName: req.OutputFile,
		},

		Command: req.Lang.RunCommand([]string{req.Lang.ExecuteName(req.CodeFilename)}, req.MemoryLimit),
	}

	// if our specified language is not compiled, then it means that
	// the mounts specified should be added at runtime
	if !req.Lang.Compiled() {
		bReq.RunConfig.Directories = req.Lang.Mounts()
	}

	if req.TimeLimit == 0 {
		bReq.RunConfig.WallTimeLimit = 30
	}

	if req.InputName == "stdin" {
		bReq.RunConfig.InputPath = "/box/stdin"
	}
	if req.OutputName == "stdout" {
		bReq.RunConfig.OutputPath = "/box/stdout"
	}

	return dispatch.Task[*BatchResponse]{
		Request: dispatch.Request{Box: bReq, MemQuota: memQuota},
		Resolve: func(res dispatch.Result, err error) (*BatchResponse, error) {
			if err != nil || res.Box == nil {
				return &BatchResponse{Comments: internalError(ctx, err)}, nil
			}
			resp := parseResponse(ctx, res.Box.Stats, logger, req.OutputFile.Filename)
			if resp.Comments == "" && !slices.Contains(res.Box.BucketFiles, "/box/"+req.OutputName) {
				resp.Comments = "No output file found"
			}
			return &resp, nil
		},
	}
}

// internalError is the verdict of a run that failed. Contestants see it, and an executor's
// error can hold the grader's address, so only the message of a too large task is shown.
func internalError(ctx context.Context, err error) string {
	slog.WarnContext(ctx, "Could not run sandbox task", slog.Any("err", err))
	if errors.Is(err, dispatch.ErrTooLarge) {
		return "translate:internal_error (" + err.Error() + ")"
	}
	return "translate:internal_error"
}

type CommunicationRequest struct {
	ProblemID  int
	GraderFile *eval.BucketFile

	SubID     int
	SubFile   *eval.BucketFile
	SubtestID int
	UseStdin  bool

	// TimeLimit is in seconds, MemoryLimit is in kilobytes
	MemoryLimit int
	TimeLimit   float64

	SubLang     language.GraderLang
	CheckerLang language.GraderLang
	TestID      int

	CodeFilename    string
	CheckerFilename string

	NumUserSandboxes int64
}

type CommunicationResponse struct {
	BatchResponse

	Score decimal.Decimal
}

// CommunicationTask runs a submission's processes against the problem's manager on one test.
// memQuota is reserved for each user process. ctx is only used for logging.
func CommunicationTask(ctx context.Context, memQuota int64, req *CommunicationRequest, logger *slog.Logger) dispatch.Task[*CommunicationResponse] {
	managerReq := &eval.Box2Request{
		InputBucketFiles: map[string]*eval.BucketFile{
			// Test input
			"/box/input.txt": {
				Bucket:   datastore.BucketTypeTests,
				Filename: strconv.Itoa(req.TestID) + ".in",
				Mode:     0666,
			},
			// Manager executable
			req.CheckerLang.CompiledName(req.CheckerFilename): req.GraderFile,
		},

		Command: req.CheckerLang.RunCommand([]string{req.CheckerLang.ExecuteName(req.CheckerFilename)}, managerMemoryLimit),
		RunConfig: &eval.RunConfig{
			InputPath:  "/box/input.txt",
			OutputPath: "/box/verdict.out",
			StderrPath: "/box/verdict.err",

			MemoryLimit: managerMemoryLimit,
			TimeLimit:   max(managerTimeLimit, float64(req.NumUserSandboxes)*(req.TimeLimit+1.0)),
		},

		OutputByteFiles: []string{"/box/verdict.out", "/box/verdict.err"},
	}
	managerReq.RunConfig.WallTimeLimit = managerReq.RunConfig.TimeLimit*2 + 1

	// if our specified language is not compiled, then it means that
	// the mounts specified should be added at runtime
	if !req.CheckerLang.Compiled() {
		managerReq.RunConfig.Directories = req.CheckerLang.Mounts()
	}

	userReqs := make([]*eval.Box2Request, req.NumUserSandboxes)

	for i := range userReqs {
		userReqs[i] = &eval.Box2Request{
			InputBucketFiles: map[string]*eval.BucketFile{
				// User executable
				req.SubLang.CompiledName(req.CodeFilename): req.SubFile,
			},

			RunConfig: &eval.RunConfig{
				EnvToSet:      req.SubLang.RunEnv(),
				MemoryLimit:   req.MemoryLimit,
				TimeLimit:     req.TimeLimit,
				WallTimeLimit: 2*req.TimeLimit + 1,
			},

			Command: req.SubLang.RunCommand([]string{req.SubLang.ExecuteName(req.CodeFilename)}, req.MemoryLimit),
		}

		// if our specified language is not compiled, then it means that
		// the mounts specified should be added at runtime
		if !req.SubLang.Compiled() {
			userReqs[i].RunConfig.Directories = req.SubLang.Mounts()
		}

		if req.TimeLimit == 0 {
			userReqs[i].RunConfig.WallTimeLimit = 30
		}
	}

	return dispatch.Task[*CommunicationResponse]{
		Request: dispatch.Request{
			Multibox: &eval.Multibox2Request{
				ManagerSandbox:     managerReq,
				UserSandboxConfigs: userReqs,

				UseStdin: req.UseStdin,
			},
			MemQuota:     managerMemoryLimit,
			UserMemQuota: memQuota,
		},
		Resolve: func(res dispatch.Result, err error) (*CommunicationResponse, error) {
			return resolveCommunication(ctx, req, res, err, logger), nil
		},
	}
}

func resolveCommunication(ctx context.Context, req *CommunicationRequest, res dispatch.Result, err error, logger *slog.Logger) *CommunicationResponse {
	if err != nil || res.Box == nil {
		return &CommunicationResponse{BatchResponse: BatchResponse{Comments: internalError(ctx, err)}}
	}
	userResp := parseResponse(ctx, mergeStats(res.UserStats...), logger, strconv.Itoa(req.SubtestID))
	mgrResp := parseResponse(ctx, res.Box.Stats, logger, strconv.Itoa(req.SubtestID))
	mgrResp.Time = userResp.Time
	mgrResp.Memory = userResp.Memory
	if mgrResp.Comments == "translate:memory_limit" {
		// The contestant's program is not the one that ran out of memory.
		slog.WarnContext(ctx, "Manager exceeded its memory limit", slog.Int("subtest_id", req.SubtestID), slog.Int("sub_id", req.SubID))
		mgrResp.Comments = "translate:internal_error"
	}

	if userResp.Comments != "" {
		return &CommunicationResponse{
			BatchResponse: userResp,
			Score:         decimal.Zero,
		}
	}

	if mgrResp.Comments != "" {
		return &CommunicationResponse{
			BatchResponse: mgrResp,
			Score:         decimal.Zero,
		}
	}

	score, output := ParseStandardManagerOutput(res.Box)
	mgrResp.Comments = output

	return &CommunicationResponse{
		BatchResponse: mgrResp,
		Score:         score,
	}
}

func parseResponse(ctx context.Context, stats *eval.RunStats, logger *slog.Logger, outputName string) BatchResponse {
	resp := BatchResponse{}

	resp.Time, resp.Memory = stats.Time, stats.Memory

	okExit := false
	switch msg, status := stats.Message, stats.Status; status {
	case "TO":
		if strings.Contains(msg, "wall") {
			resp.Comments = "translate:walltimeout"
		} else {
			resp.Comments = "translate:timeout"
		}
	case "RE", "SG":
		// The OOM killer ends a program with signal 9: SG, or RE when a parent process reports it.
		if stats.MemoryLimitExceeded {
			resp.Comments = "translate:memory_limit"
		} else {
			resp.Comments = msg
		}
	case "XX":
		resp.Comments = "Sandbox Error: " + msg
		slog.WarnContext(ctx, "Sandbox error detected, check grader.log for more details", slog.Any("output_name", outputName))
		logger.WarnContext(ctx, "Sandbox error", slog.Any("output_name", outputName), slog.Any("metadata", stats))
	default:
		okExit = true
	}
	if !okExit {
		return resp
	}

	if stats.MemoryLimitExceeded {
		resp.Comments = "translate:memory_limit"
	}

	return resp
}

func mergeStats(stats ...*eval.RunStats) *eval.RunStats {
	var mergedStats eval.RunStats

	for _, stat := range stats {
		if stat == nil {
			slog.WarnContext(context.Background(), "nil stat encountered")
			continue
		}
		// The processes run at the same time
		mergedStats.Memory += stat.Memory
		mergedStats.Time = max(mergedStats.Time, stat.Time)
		// As in CMS, the first user process that failed decides the verdict and the
		// manager's output is ignored. SIGINT and SIGPIPE are not failures of the
		// process itself: the scheduler interrupts whoever is still running once the
		// manager is done, and writing to a manager that already hung up raises SIGPIPE.
		// Running out of memory is always a failure, whatever the status says.
		runOver := stat.Status == "SG" && (stat.ExitSignal == int(syscall.SIGINT) || stat.ExitSignal == int(syscall.SIGPIPE))
		decided := mergedStats.Status != "" || mergedStats.MemoryLimitExceeded
		if !decided && (stat.MemoryLimitExceeded || !runOver) {
			mergedStats.Status, mergedStats.Message = stat.Status, stat.Message
			mergedStats.MemoryLimitExceeded = stat.MemoryLimitExceeded
		}
	}

	return &mergedStats
}

func ParseStandardManagerOutput(resp *eval.Box2Response) (decimal.Decimal, string) {
	stdout, ok := resp.ByteFiles["/box/verdict.out"]
	if !ok {
		stdout = []byte{}
	}
	stderr, ok := resp.ByteFiles["/box/verdict.err"]
	if !ok {
		stderr = []byte{}
	}

	floatScore, err := strconv.ParseFloat(strings.TrimSpace(string(stdout)), 64)
	if err != nil || math.IsInf(floatScore, 0) || math.IsNaN(floatScore) {
		return decimal.Zero, "Invalid score"
	}

	output := strings.TrimSpace(string(stderr))
	if output == "" {
		output = "No message"
	}

	return decimal.NewFromFloat(floatScore).Shift(2), output
}
