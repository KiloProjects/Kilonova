package api

import (
	"context"
	"net/http"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/danielgtaylor/huma/v2"
)

// executionBodyLimit has room for an input at its default limit, escaped, and for the sources.
const executionBodyLimit = 16 << 20

// registerExecutionOps adds custom executions. problems is the group that resolves {problemID}.
func (s *API) registerExecutionOps(api, problems huma.API) {
	op := func(api huma.API, id, method, path string, status int) huma.Operation {
		return huma.Operation{
			OperationID:     id,
			Method:          method,
			Path:            path,
			DefaultStatus:   status,
			Security:        []map[string][]string{{"apiKey": {}}, {"oauth": {"api"}}},
			Middlewares:     huma.Middlewares{s.MustBeAuthedV2(api)},
			MaxBodyBytes:    executionBodyLimit,
			BodyReadTimeout: 30 * time.Second,
		}
	}
	huma.Register(api, op(api, "create-execution", http.MethodPost, "/executions", http.StatusAccepted), s.createExecution)
	huma.Register(api, op(api, "get-execution", http.MethodGet, "/executions/{execID}", http.StatusOK), s.getExecution)
	huma.Register(api, op(api, "cancel-execution", http.MethodDelete, "/executions/{execID}", http.StatusNoContent), s.cancelExecution)
	huma.Register(problems, op(problems, "create-problem-execution", http.MethodPost, "/{problemID}/executions", http.StatusAccepted), s.createProblemExecution)
}

type executionInput struct {
	Body struct {
		Language string            `json:"language" example:"cpp20"`
		Filename string            `json:"filename,omitempty" doc:"Only used for Java: the name of the main class with .java" example:"Main.java"`
		Source   string            `json:"source"`
		Files    map[string]string `json:"files,omitempty" doc:"Compiled together with the source, or headers, by name"`

		TimeLimit   float64 `json:"time_limit" doc:"In seconds" example:"1"`
		MemoryLimit int     `json:"memory_limit" doc:"In KB" example:"262144"`

		InputName  string   `json:"input_name,omitempty" default:"stdin" doc:"stdin, or the name of a file"`
		OutputName string   `json:"output_name,omitempty" default:"stdout" doc:"stdout, or the name of a file"`
		Inputs     []string `json:"inputs" nullable:"false" doc:"The program runs once for each. More than one is for admins"`

		Communication *struct {
			Manager struct {
				Name   string `json:"name" example:"manager.cpp"`
				Source string `json:"source"`
			} `json:"manager"`
			Processes int  `json:"processes" doc:"How many processes of the program run beside the manager"`
			Stdio     bool `json:"stdio,omitempty" doc:"The processes talk to the manager over standard input and output, not over FIFOs given as arguments"`
		} `json:"communication,omitempty" doc:"Runs the program against a manager. For admins"`
	}
}

type problemExecutionInput struct {
	Body struct {
		Language string   `json:"language" example:"cpp20"`
		Filename string   `json:"filename,omitempty" doc:"Only used for Java: the name of the main class with .java" example:"Main.java"`
		Source   string   `json:"source"`
		Inputs   []string `json:"inputs" nullable:"false" doc:"The program runs once for each. More than one is for admins"`
	}
}

type executionCreatedOutput struct {
	Body struct {
		ID string `json:"id"`
	}
}

type executionIDInput struct {
	ID string `path:"execID"`
}

type executionOutput struct {
	Body *customrun.Execution
}

func byteSlices(texts []string) [][]byte {
	data := make([][]byte, len(texts))
	for i, text := range texts {
		data[i] = []byte(text)
	}
	return data
}

// executionError keeps the cause of an internal error, already logged, from the user.
func executionError(err error) error {
	if code, ok := kilonova.MaybeErrorCode(err); ok {
		return huma.NewError(code, err.Error())
	}
	return huma.Error500InternalServerError("Could not process the execution")
}

func executionCreated(id string, err error) (*executionCreatedOutput, error) {
	if err != nil {
		return nil, executionError(err)
	}
	out := &executionCreatedOutput{}
	out.Body.ID = id
	return out, nil
}

func (s *API) createExecution(ctx context.Context, in *executionInput) (*executionCreatedOutput, error) {
	req := &sudoapi.ExecutionRequest{
		Language: in.Body.Language, Filename: in.Body.Filename, Source: []byte(in.Body.Source), Files: make(map[string][]byte),
		TimeLimit: in.Body.TimeLimit, MemoryLimit: in.Body.MemoryLimit,
		InputName: in.Body.InputName, OutputName: in.Body.OutputName, Inputs: byteSlices(in.Body.Inputs),
	}
	for name, data := range in.Body.Files {
		req.Files[name] = []byte(data)
	}
	if comm := in.Body.Communication; comm != nil {
		req.Communication = &sudoapi.ExecutionCommunication{
			ManagerName: comm.Manager.Name, ManagerSource: []byte(comm.Manager.Source),
			Processes: comm.Processes, UseStdin: comm.Stdio,
		}
	}
	return executionCreated(s.base.CreateExecution(ctx, user.UserBriefContext(ctx), req))
}

func (s *API) createProblemExecution(ctx context.Context, in *problemExecutionInput) (*executionCreatedOutput, error) {
	return executionCreated(s.base.CreateProblemExecution(ctx, user.UserBriefContext(ctx), util.ProblemContext(ctx),
		in.Body.Language, in.Body.Filename, []byte(in.Body.Source), byteSlices(in.Body.Inputs)))
}

func (s *API) getExecution(ctx context.Context, in *executionIDInput) (*executionOutput, error) {
	exec, err := s.base.Execution(user.UserBriefContext(ctx), in.ID)
	if err != nil {
		return nil, executionError(err)
	}
	return &executionOutput{exec}, nil
}

func (s *API) cancelExecution(ctx context.Context, in *executionIDInput) (*struct{}, error) {
	if err := s.base.CancelExecution(user.UserBriefContext(ctx), in.ID); err != nil {
		return nil, executionError(err)
	}
	return nil, nil
}
