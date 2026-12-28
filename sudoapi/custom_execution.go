package sudoapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
)

const (
	// privilegedDeadline multiplies the deadline of admins and problem editors: they run
	// under a problem's own limits, or with several inputs.
	privilegedDeadline = 10
	adminExecInputs    = 100
)

// ExecutionRequest is a custom execution that brings its own setup.
type ExecutionRequest struct {
	Language string
	Filename string // for Java, where it is the name of the main class; may be empty
	Source   []byte
	Files    map[string][]byte // compiled with the source, or headers

	TimeLimit   float64 // seconds
	MemoryLimit int     // KB

	InputName, OutputName string
	Inputs                [][]byte

	Communication *ExecutionCommunication
}

type ExecutionCommunication struct {
	ManagerName   string
	ManagerSource []byte
	Processes     int
	UseStdin      bool
}

// RegisterCustomRuns connects the service behind custom executions, once there is a grader.
func (s *BaseAPI) RegisterCustomRuns(runs *customrun.Service) { s.runs = runs }

func (s *BaseAPI) customRuns() (*customrun.Service, error) {
	if !flags.CustomRunsEnabled.Of(s.flagset) {
		return nil, kilonova.ErrFeatureDisabled
	}
	if s.runs == nil {
		return nil, Statusf(http.StatusServiceUnavailable, "The grader is not available")
	}
	return s.runs, nil
}

// CanUseExecutionsPage is only about the page: the API is open to every logged-in user.
func (s *BaseAPI) CanUseExecutionsPage(user *kilonova.UserBrief) bool {
	return isAdminOrListed(user, flags.CustomRunsPageUsers.Of(s.flagset))
}

// CanUseLanguage reports whether the restricted languages (see flags.RestrictedLanguages) leave this one to user.
func (s *BaseAPI) CanUseLanguage(user *kilonova.UserBrief, name string) bool {
	return !slices.Contains(flags.RestrictedLanguages.Of(s.flagset), name) || isAdminOrListed(user, flags.RestrictedLanguageUsers.Of(s.flagset))
}

// CreateExecution runs a program outside of any problem. Communication runs and several inputs are for admins.
func (s *BaseAPI) CreateExecution(ctx context.Context, user *kilonova.UserBrief, req *ExecutionRequest) (string, error) {
	runs, err := s.customRuns()
	if err != nil {
		return "", err
	}
	if !user.IsAuthed() {
		return "", Statusf(http.StatusUnauthorized, "You must be authenticated to do this")
	}
	if req.Communication != nil && !user.IsAdmin() {
		return "", Statusf(http.StatusForbidden, "Only admins can run communication programs")
	}

	lang := s.executionLanguage(req.Language)
	if lang == nil {
		return "", Statusf(http.StatusBadRequest, "Language is not available")
	}
	if !s.CanUseLanguage(user, req.Language) {
		return "", Statusf(http.StatusBadRequest, "You cannot use this language")
	}
	filename, err := executionFilename(lang, req.Filename)
	if err != nil {
		return "", err
	}
	program := &tasks.Program{Lang: lang, Filename: filename, Source: req.Source, Standalone: true}
	for name, data := range req.Files {
		if err := s.addExtraFile(program, name, data); err != nil {
			return "", err
		}
	}
	spec := &customrun.Spec{
		Program: program, TimeLimit: req.TimeLimit, MemoryLimit: req.MemoryLimit,
		InputName: req.InputName, OutputName: req.OutputName, Inputs: req.Inputs,
	}
	if comm := req.Communication; comm != nil {
		managerLang := s.langMgr.LanguageFromFilename(comm.ManagerName)
		if managerLang == nil || !customrun.ValidFileName(comm.ManagerName) {
			return "", Statusf(http.StatusBadRequest, "The manager's file name is invalid or its language is not available")
		}
		spec.Communication = &customrun.Communication{
			Manager:   checkers.Program(managerLang, comm.ManagerName, comm.ManagerSource),
			Processes: comm.Processes, UseStdin: comm.UseStdin,
		}
	}
	return s.createExecution(runs, user, spec, 0, customrun.Limits{
		SourceSize: s.sourceSizeLimit(user, flags.DefaultSourceSize.Of(s.flagset), lang),
		Standalone: &customrun.StandaloneLimits{
			TimeLimit:   float64(flags.CustomRunsMaxTime.Of(s.flagset)),
			MemoryLimit: flags.TestMaxMemKB.Of(s.flagset),
		},
	})
}

// executionLanguage returns nil if programs cannot be run in the language, or not at the moment.
func (s *BaseAPI) executionLanguage(name string) language.GraderLang {
	if name == "outputOnly" {
		return nil
	}
	return s.langMgr.Language(name)
}

// executionFilename is the name to keep the source under. Only Java programs can choose it, as in submissions.
func executionFilename(lang language.GraderLang, name string) (string, error) {
	if name == "" || lang.InternalName() != "java" {
		return lang.DefaultFilename(), nil
	}
	if !customrun.ValidFileName(name) || path.Ext(name) != ".java" {
		return "", Statusf(http.StatusBadRequest, "The file name must be that of the main class, such as Main.java")
	}
	return name, nil
}

// addExtraFile sorts files as ProblemSettings does with a problem's executable attachments.
func (s *BaseAPI) addExtraFile(program *tasks.Program, name string, data []byte) error {
	if !customrun.ValidFileName(name) {
		return Statusf(http.StatusBadRequest, "Invalid name for an extra file: %q", name)
	}
	graders := len(program.Graders)
	if ext := path.Ext(name); ext == ".h" || ext == ".hpp" {
		program.AddHeader(name, data)
	} else if !program.AddGrader(s.langMgr.LanguageFromFilename(name), name, data) {
		return Statusf(http.StatusBadRequest, "The extra file %q cannot be compiled together with the source", name)
	} else if len(program.Graders) == graders {
		return Statusf(http.StatusBadRequest, "Two extra files would both be named like %q", name)
	}
	return nil
}

// CreateProblemExecution runs a program in a problem's setup, for its editors.
func (s *BaseAPI) CreateProblemExecution(ctx context.Context, user *kilonova.UserBrief, problem *kilonova.Problem, langName, filename string, source []byte, inputs [][]byte) (string, error) {
	runs, err := s.customRuns()
	if err != nil {
		return "", err
	}
	if !s.IsProblemEditor(user, problem) {
		return "", Statusf(http.StatusForbidden, "You must be an editor of the problem to do this")
	}
	if problem.TaskType != kilonova.TaskTypeBatch && problem.TaskType != kilonova.TaskTypeCommunication {
		return "", Statusf(http.StatusBadRequest, "Programs cannot be run for this type of problem")
	}

	langs, err := s.ProblemLanguages(ctx, problem, user)
	if err != nil {
		return "", err
	}
	lang := s.executionLanguage(langName)
	if lang == nil || !slices.ContainsFunc(langs, func(l language.Lang) bool { return l.InternalName() == langName }) {
		return "", Statusf(http.StatusBadRequest, "Language not supported by problem")
	}
	if filename, err = executionFilename(lang, filename); err != nil {
		return "", err
	}
	settings, err := s.ProblemSettings(ctx, problem)
	if err != nil {
		return "", err
	}
	program, err := s.ProblemProgram(ctx, problem, settings, lang, filename, source)
	if err != nil {
		return "", err
	}
	spec := &customrun.Spec{
		Program: program, TimeLimit: problem.TimeLimit, MemoryLimit: problem.MemoryLimit, Inputs: inputs,
	}
	spec.InputName, spec.OutputName = problem.IONames()
	if problem.TaskType == kilonova.TaskTypeCommunication {
		if spec.Communication, err = s.problemCommunication(ctx, problem, settings); err != nil {
			return "", err
		}
	}
	return s.createExecution(runs, user, spec, problem.ID, customrun.Limits{SourceSize: s.sourceSizeLimit(user, problem.SourceSize, lang)})
}

// problemCommunication is a communication problem's manager, compiled and kept as submissions do.
func (s *BaseAPI) problemCommunication(ctx context.Context, problem *kilonova.Problem, settings *kilonova.ProblemEvalSettings) (*customrun.Communication, error) {
	if settings.CheckerName == "" {
		return nil, Statusf(http.StatusBadRequest, "The problem has no manager")
	}
	att, err := s.ProblemAttByName(ctx, problem.ID, settings.CheckerName)
	if err != nil {
		return nil, fmt.Errorf("couldn't get problem manager metadata: %w", err)
	}
	code, err := s.ProblemAttDataByName(ctx, problem.ID, settings.CheckerName)
	if err != nil {
		return nil, fmt.Errorf("couldn't get problem manager code: %w", err)
	}
	return &customrun.Communication{
		Manager:   &tasks.Program{Lang: s.langMgr.LanguageFromFilename(settings.CheckerName), Filename: settings.CheckerName},
		Processes: problem.CommunicationProcesses, UseStdin: problem.ConsoleInput,
		Prepare: func(ctx context.Context, unit *dispatch.Unit) (*eval.BucketFile, error) {
			info, err := checkers.NewStandardCustomChecker(unit, s.langMgr, s.mgr, slog.Default(), problem, settings.CheckerName, code, nil, att.LastUpdatedAt).Prepare(ctx)
			if err != nil {
				slog.WarnContext(ctx, "Couldn't prepare manager", slog.Any("err", err), slog.Int("problem_id", problem.ID))
				return nil, fmt.Errorf("manager compile error:\n%s", info)
			}
			return &eval.BucketFile{Bucket: datastore.BucketTypeCheckers, Filename: fmt.Sprintf("%d.bin", problem.ID), Mode: 0777}, nil
		},
	}, nil
}

func (s *BaseAPI) createExecution(runs *customrun.Service, user *kilonova.UserBrief, spec *customrun.Spec, problemID int, limits customrun.Limits) (string, error) {
	spec.FileSizeLimit = max(1, flags.CustomRunsMaxOutputKB.Of(s.flagset)) // 0 would be no limit
	limits.InputSize = flags.CustomRunsMaxInputKB.Of(s.flagset) * 1024
	limits.Inputs = 1
	if user.IsAdmin() {
		limits.Inputs = adminExecInputs
	}
	deadline := time.Duration(flags.CustomRunsDeadline.Of(s.flagset)) * time.Second
	if user.IsAdmin() || problemID != 0 {
		deadline *= privilegedDeadline
	}
	return runs.Create(&customrun.Job{
		Spec: spec, Limits: limits, UserID: user.ID, ProblemID: problemID, Deadline: deadline,
		Exempt: user.IsAdmin(), PerMinute: flags.CustomRunsPerMinute.Of(s.flagset),
	})
}

// Execution returns an execution to its creator or to an admin; to others it does not exist.
func (s *BaseAPI) Execution(user *kilonova.UserBrief, id string) (*customrun.Execution, error) {
	runs, err := s.customRuns()
	if err != nil {
		return nil, err
	}
	if !user.IsAuthed() {
		return nil, Statusf(http.StatusUnauthorized, "You must be authenticated to do this")
	}
	return runs.Get(id, user.ID, user.IsAdmin())
}

// CancelExecution has the same rule as [BaseAPI.Execution]. An execution that is over stays as it is.
func (s *BaseAPI) CancelExecution(user *kilonova.UserBrief, id string) error {
	runs, err := s.customRuns()
	if err != nil {
		return err
	}
	if !user.IsAuthed() {
		return Statusf(http.StatusUnauthorized, "You must be authenticated to do this")
	}
	return runs.Cancel(id, user.ID, user.IsAdmin())
}
