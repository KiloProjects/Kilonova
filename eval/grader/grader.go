package grader

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/plan"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/util/slicealg"
	"github.com/davecgh/go-spew/spew"
	"github.com/shopspring/decimal"
)

const (
	skippedVerdict  = "translate:skipped"
	acceptedVerdict = "test_verdict.accepted"
)

type submissionHandler struct {
	base *sudoapi.BaseAPI

	unit    *dispatch.Unit
	langMgr eval.LanguageManager

	settings *kilonova.ProblemEvalSettings
	pb       *kilonova.Problem
	sub      *kilonova.Submission
	files    []*kilonova.SubmissionFile

	lang language.GraderLang
}

func (sh *submissionHandler) getCode() []byte {
	if len(sh.files) == 0 {
		return []byte{}
	}
	return sh.files[0].Data
}

func (sh *submissionHandler) getFilename() string {
	if len(sh.files) == 0 {
		return "none.txt"
	}
	return sh.files[0].Filename
}

func (sh *submissionHandler) genSubCompileRequest(ctx context.Context) (*tasks.CompileRequest, error) {
	req := &tasks.CompileRequest{
		File: &eval.BucketFile{
			Bucket:   datastore.BucketTypeCompiles,
			Filename: fmt.Sprintf("%d.bin", sh.sub.ID),
			Mode:     0777,
		},
		Lang:        sh.lang,
		CodeFiles:   make(map[string][]byte),
		HeaderFiles: make(map[string][]byte),

		OriginalFilename: sh.getFilename(),

		Store: sh.base.DataStore(),
	}
	atts, err := sh.base.ProblemAttachments(ctx, sh.pb.ID)
	if err != nil {
		return nil, err
	}

	for _, codeFile := range sh.settings.GraderFiles {
		lang := sh.langMgr.LanguageFromFilename(codeFile)
		if lang == nil || (lang.InternalName() != sh.lang.InternalName() && !slices.Contains(sh.lang.SimilarLanguages(), lang.InternalName())) {
			continue
		}
		for _, att := range atts {
			if att.Name == codeFile {
				data, err := sh.base.AttachmentData(ctx, att.ID)
				if err != nil {
					slog.WarnContext(ctx, "Couldn't get attachment data", slog.Any("err", err))
					return nil, errors.New("couldn't get grader data")
				}
				name := strings.Replace(path.Base(att.Name), path.Ext(att.Name), language.FirstExtension(lang), 1)
				req.CodeFiles[path.Join("/box", name)] = data
			}
		}
	}
	subCode := sh.getCode()
	if len(sh.settings.GraderFiles) > 0 && sh.sub.Language == "pascal" {
		// In interactive problems, include the source code as header
		// Apparently the fpc compiler allows only one file as parameter, this should solve it
		req.HeaderFiles[sh.lang.SourceName(sh.getFilename())] = subCode
	} else {
		// But by default it should be a code file
		req.CodeFiles[sh.lang.SourceName(sh.getFilename())] = subCode
	}
	for _, headerFile := range sh.settings.HeaderFiles {
		for _, att := range atts {
			if att.Name == headerFile {
				data, err := sh.base.AttachmentData(ctx, att.ID)
				if err != nil {
					slog.WarnContext(ctx, "Couldn't get attachment data", slog.Any("err", err))
					return nil, errors.New("couldn't get grader data")
				}
				req.HeaderFiles[path.Join("/box", path.Base(att.Name))] = data
			}
		}
	}
	return req, nil
}

func executeSubmission(ctx context.Context, base *sudoapi.BaseAPI, unit *dispatch.Unit, langMgr eval.LanguageManager, sub *kilonova.Submission) error {
	graderLogger.InfoContext(ctx, "Executing submission", slog.Int("id", sub.ID), slog.Any("status", sub.Status))
	defer func() {
		// In case anything ever happens, make sure it is at least marked as finished
		if err := base.UpdateWorkingSubmission(ctx, sub.ID, kilonova.SubmissionUpdate{Status: kilonova.StatusFinished}); err != nil {
			slog.WarnContext(ctx, "Couldn't finish submission", slog.Any("err", err))
		}
	}()

	sh := submissionHandler{
		base:    base,
		unit:    unit,
		langMgr: langMgr,
		sub:     sub,
		lang:    langMgr.Language(sub.Language),
	}
	if sub.Language == "ai" {
		sh.lang = langMgr.Language("outputOnly")
	}

	if sh.lang == nil {
		slog.WarnContext(ctx, "Could not find submission language when evaluating", slog.String("lang", sub.Language))
		return fmt.Errorf("language not found for submission")
	}

	defer func() {
		err := sh.markSubtestsDone(ctx)
		if err != nil {
			slog.WarnContext(ctx, "Couldn't clean up subtests", slog.Any("err", err))
		}
	}()

	problem, err := base.Problem(ctx, sub.ProblemID)
	if err != nil {
		return fmt.Errorf("couldn't get submission problem: %w", err)
	}

	problemSettings, err := base.ProblemSettings(ctx, problem)
	if err != nil {
		return fmt.Errorf("couldn't get problem settings: %w", err)
	}

	files, err := base.RawSubmissionFiles(ctx, sub.ID)
	if err != nil {
		return fmt.Errorf("couldn't get submission files: %w", err)
	}

	sh.pb = problem
	sh.settings = problemSettings
	sh.files = files
	defer func() {
		if err := base.DataStore().Compilations().RemoveFile(fmt.Sprintf("%d.bin", sub.ID)); err != nil {
			slog.WarnContext(ctx, "Couldn't remove compilation artifact", slog.Any("err", err))
		}
	}()
	if err := sh.compileSubmission(ctx); err != nil {
		if kilonova.ErrorCode(err) != 204 { // Skip
			slog.WarnContext(ctx, "Non-skip error code", slog.Any("err", err))
			return err
		}
		return nil
	}

	checker, err := sh.getAppropriateChecker(ctx)
	if err != nil {
		return fmt.Errorf("couldn't get checker: %w", err)
	}

	if info, err := checker.Prepare(ctx); err != nil {
		info = "Checker compile error:\n" + info
		if err := base.UpdateWorkingSubmission(ctx, sub.ID, kilonova.SubmissionUpdate{
			Status: kilonova.StatusFinished, Score: &problem.DefaultPoints,
			CompileError: new(true), CompileMessage: &info,
			ChangeVerdict: true, ICPCVerdict: new("test_verdict.internal_error"),
		}); err != nil {
			return fmt.Errorf("error during update of compile information: %w", err)
		}
		return fmt.Errorf("could not prepare checker: %w", err)
	}

	subTests, err := base.SubTests(ctx, sub.ID)
	if err != nil {
		if err := base.UpdateWorkingSubmission(ctx, sub.ID, kilonova.SubmissionUpdate{
			Status: kilonova.StatusFinished, Score: &problem.DefaultPoints,
			ChangeVerdict: true, ICPCVerdict: new("test_verdict.internal_error"),
		}); err != nil {
			return fmt.Errorf("could not update submission after subtest fetch fail: %w", err)
		}
		return fmt.Errorf("could not fetch subtests: %w", err)
	}

	if err := sh.evaluate(ctx, checker, subTests); err != nil {
		slog.WarnContext(ctx, "Couldn't evaluate submission", slog.Any("err", err))
		return err
	}

	if err := checker.Cleanup(ctx); err != nil {
		slog.WarnContext(ctx, "Couldn't remove checker artifact", slog.Any("err", err))
	}
	return nil
}

func (sh *submissionHandler) evaluate(ctx context.Context, checker checkers.Checker, subTests []*kilonova.SubTest) error {
	planner, err := sh.planner(ctx, checker, subTests)
	if err != nil {
		return err
	}
	outcomes, err := sh.runTests(ctx, checker, planner, subTests)
	if err != nil {
		return err
	}
	if sh.sub.SubmissionType == kilonova.EvalTypeICPC {
		return sh.finishICPC(ctx, subTests, outcomes)
	}
	return sh.scoreTests(ctx)
}

func (sh *submissionHandler) planner(ctx context.Context, checker checkers.Checker, subTests []*kilonova.SubTest) (*plan.Planner, error) {
	tests := slicealg.Map(subTests, func(st *kilonova.SubTest) int { return st.ID })
	switch sh.sub.SubmissionType {
	case kilonova.EvalTypeICPC:
		return plan.ICPC(tests, sh.canSpeculate(checker)), nil
	case kilonova.EvalTypeClassic:
		if !sh.pb.SkipFailedSubtasks {
			return plan.Classic(tests), nil
		}
		subTasks, err := sh.base.SubmissionSubTasks(ctx, sh.sub.ID)
		if err != nil {
			return nil, fmt.Errorf("couldn't get submission subtasks: %w", err)
		}
		if len(subTasks) == 0 {
			return plan.Classic(tests), nil
		}
		if slices.Contains(subTasks, nil) { // its tests could not be read
			return nil, errors.New("couldn't get the tests of a subtask")
		}
		groups := slicealg.Map(subTasks, func(stk *kilonova.SubmissionSubTask) []int { return stk.Subtests })
		return plan.Subtasks(tests, groups, sh.canSpeculate(checker)), nil
	default:
		return nil, errors.New("invalid eval type")
	}
}

// canSpeculate tells whether everything that runs for a test can be interrupted cleanly.
func (sh *submissionHandler) canSpeculate(checker checkers.Checker) bool {
	switch sh.pb.TaskType {
	case kilonova.TaskTypeBatch, kilonova.TaskTypeCommunication: // both verified by TestSandboxInterrupt
	default:
		return false
	}
	helper := checker.Language() // the manager's, in a communication problem
	return sh.lang.Interruptible() && (helper == nil || helper.Interruptible())
}

// testRun is a test that was requested. out is set once it is done.
type testRun struct {
	chain  *dispatch.Chain
	cancel context.CancelFunc
	out    *subtestOutput
}

// runTests runs what the planner asks for and stores every test as soon as it is decided.
// It returns the outcomes of the tests that count, by subtest ID.
func (sh *submissionHandler) runTests(ctx context.Context, checker checkers.Checker, planner *plan.Planner, subTests []*kilonova.SubTest) (map[int]*subtestOutput, error) {
	byID := make(map[int]*kilonova.SubTest, len(subTests))
	for _, st := range subTests {
		byID[st.ID] = st
	}

	runCtx, cancelAll := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancelAll()

	runs := make(map[int]*testRun) // without the skipped ones
	done := make(chan int, len(subTests))
	request := func(id int, tier dispatch.Tier) {
		if run, ok := runs[id]; ok {
			if tier == dispatch.Needed {
				run.chain.Promote()
			}
			return
		}
		testCtx, cancel := context.WithCancel(runCtx)
		run := &testRun{chain: sh.unit.Chain(tier), cancel: cancel}
		runs[id] = run
		wg.Go(func() {
			defer cancel()
			out, err := sh.handleSubTest(testCtx, run.chain, checker, byID[id])
			if err != nil {
				if testCtx.Err() == nil {
					slog.WarnContext(ctx, "Error handling subtest", slog.Any("err", err))
				}
				// A test that was not evaluated is not a passed one.
				out = &subtestOutput{Comments: checkers.ErrOut}
			}
			run.out = out
			done <- id
		})
	}

	outcomes := make(map[int]*subtestOutput)
	for {
		counted, skipped := planner.Decide()
		for _, id := range skipped {
			if run, ok := runs[id]; ok {
				run.cancel()
				delete(runs, id)
			}
		}
		needed, speculative := planner.Wanted()
		for _, id := range needed {
			request(id, dispatch.Needed)
		}
		for _, id := range speculative {
			request(id, dispatch.Speculative)
		}

		for _, id := range counted {
			out := runs[id].out
			if err := sh.base.UpdateSubTest(ctx, id, kilonova.SubTestUpdate{
				Memory: &out.Memory, Percentage: &out.Score, Time: &out.Time, Verdict: &out.Comments, Done: new(true),
			}); err != nil {
				slog.WarnContext(ctx, "Couldn't store subtest", slog.Any("err", err))
				out = &subtestOutput{Comments: checkers.ErrOut}
			}
			outcomes[id] = out
		}
		for _, id := range skipped {
			if err := sh.base.UpdateSubTest(ctx, id, kilonova.SubTestUpdate{
				Done: new(true), Skipped: new(true), Verdict: new(skippedVerdict),
			}); err != nil {
				slog.WarnContext(ctx, "Couldn't update skipped subtest", slog.Any("err", err))
			}
		}
		if len(needed) == 0 {
			return outcomes, ctx.Err()
		}

		select {
		case id := <-done:
			if ctx.Err() != nil {
				return nil, ctx.Err() // it may have been interrupted
			}
			if run, ok := runs[id]; ok {
				planner.Report(id, run.out.Score)
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (sh *submissionHandler) finishICPC(ctx context.Context, subTests []*kilonova.SubTest, outcomes map[int]*subtestOutput) error {
	upd := kilonova.SubmissionUpdate{
		Status: kilonova.StatusFinished, Score: new(decimal.NewFromInt(100)),
		ChangeVerdict: true, ICPCVerdict: new(acceptedVerdict),
	}
	for _, subTest := range subTests {
		if out, ok := outcomes[subTest.ID]; ok && !out.Score.Equal(decimal.NewFromInt(100)) {
			upd.Score = &sh.pb.DefaultPoints
			upd.ICPCVerdict = new(fmt.Sprintf("%s (test_verdict.test_x #%d)", strings.ReplaceAll(out.Comments, "translate:", "test_verdict."), subTest.VisibleID))
			break
		}
	}

	subTests, err := sh.base.SubTests(ctx, sh.sub.ID)
	if err != nil {
		slog.WarnContext(ctx, "Could not get subtests for max score/mem updating", slog.Any("err", err))
		return err
	}
	upd.MaxTime, upd.MaxMemory = maxUsage(subTests)
	return sh.base.UpdateWorkingSubmission(ctx, sh.sub.ID, upd)
}

// maxUsage is over the tests that were run: the others are stored with no time and memory.
func maxUsage(subTests []*kilonova.SubTest) (*float64, *int) {
	var time float64
	var memory int
	for _, subTest := range subTests {
		time = max(time, subTest.Time)
		memory = max(memory, subTest.Memory)
	}
	return &time, &memory
}

func (sh *submissionHandler) compileSubmission(ctx context.Context) error {
	req, err := sh.genSubCompileRequest(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't generate compilation request", slog.Any("err", err))
		return fmt.Errorf("couldn't generate compilation request: %w", err)
	}

	resp, err := tasks.Compile(ctx, sh.unit, req, graderLogger)
	if err != nil {
		return fmt.Errorf("error from eval: %w", err)
	}

	var compileTime *float64
	if resp.Stats != nil {
		compileTime = &resp.Stats.Time
	}
	if err := sh.base.UpdateWorkingSubmission(ctx, sh.sub.ID, kilonova.SubmissionUpdate{
		CompileError: new(!resp.Success), CompileMessage: &resp.Output, CompileTime: compileTime,
	}); err != nil {
		spew.Dump(err)
		return fmt.Errorf("couldn't update submission: %w", err)
	}

	if !resp.Success {
		if err := sh.base.UpdateWorkingSubmission(ctx, sh.sub.ID, kilonova.SubmissionUpdate{
			Status: kilonova.StatusFinished, Score: &sh.pb.DefaultPoints,
			ChangeVerdict: true, ICPCVerdict: new("test_verdict.compile_error"),
		}); err != nil {
			return fmt.Errorf("couldn't finalize submission with compiler error: %w", err)
		}
		stks, err := sh.base.SubmissionSubTasks(ctx, sh.sub.ID)
		if err != nil {
			return fmt.Errorf("couldn't get submission subtasks: %w", err)
		}
		for _, stk := range stks {
			if err := sh.base.UpdateSubmissionSubtaskPercentage(ctx, stk.ID, decimal.Zero); err != nil {
				return fmt.Errorf("couldn't finish subtasks: %w", err)
			}
		}
		return kilonova.Statusf(204, "Compile failed")
	}
	return nil
}

// handleSubTest runs and checks one test, without storing the outcome.
func (sh *submissionHandler) handleSubTest(ctx context.Context, chain *dispatch.Chain, checker checkers.Checker, subTest *kilonova.SubTest) (*subtestOutput, error) {
	if subTest.TestID == nil {
		slog.ErrorContext(ctx, "A subtest whose test was purged was detected.", slog.Any("subtest", subTest))
		return nil, kilonova.Statusf(400, "Trying to handle subtest whose test was purged. This should never happen")
	}

	var output *subtestOutput
	var err error
	switch sh.pb.TaskType {
	case kilonova.TaskTypeBatch, kilonova.TaskTypeAI:
		output, err = sh.handleBatchSubTest(ctx, chain, checker, subTest)
	case kilonova.TaskTypeCommunication:
		output, err = sh.handleCommunicationSubTest(ctx, chain, checker, subTest)
	default:
		err = errors.New("invalid task type")
	}
	if err != nil {
		return nil, err
	}

	// Hide fatal signals for ICPC submissions
	if sh.sub.SubmissionType == kilonova.EvalTypeICPC {
		if strings.Contains(output.Comments, "Caught fatal signal") || strings.Contains(output.Comments, "Exited with error status") {
			output.Comments = "translate:runtime_error"
		}
	}
	return output, nil
}

type subtestOutput struct {
	Memory   int
	Time     float64
	Comments string
	Score    decimal.Decimal
}

func (sh *submissionHandler) handleBatchSubTest(ctx context.Context, chain *dispatch.Chain, checker checkers.Checker, subTest *kilonova.SubTest) (*subtestOutput, error) {
	memoryLimit := language.MemoryLimit(sh.lang, sh.pb.MemoryLimit)

	execRequest := &tasks.BatchRequest{
		ExecFile: &eval.BucketFile{
			Bucket:   datastore.BucketTypeCompiles,
			Filename: fmt.Sprintf("%d.bin", sh.sub.ID),
			Mode:     0777,
		},
		OutputFile: &eval.BucketFile{
			Bucket:   datastore.BucketTypeSubtests,
			Filename: strconv.Itoa(subTest.ID),
			Mode:     0644,
		},
		InputName:   sh.pb.TestName + ".in",
		OutputName:  sh.pb.TestName + ".out",
		MemoryLimit: memoryLimit,
		TimeLimit:   sh.pb.TimeLimit * cmp.Or(sh.lang.TimeLimitMultiplier(), 1.0),
		Lang:        sh.lang,
		InputFile: &eval.BucketFile{
			Bucket:   datastore.BucketTypeTests,
			Filename: strconv.Itoa(*subTest.TestID) + ".in",
			Mode:     0666,
		},

		CodeFilename: sh.getFilename(),
	}
	if sh.pb.ConsoleInput {
		execRequest.InputName = "stdin"
		execRequest.OutputName = "stdout"
	}

	graderLogger.InfoContext(ctx, "Executing batch subtest", slog.Any("output_file", execRequest.OutputFile), slog.Any("sub_file", execRequest.InputFile))
	resp, err := chain.Submit(ctx, tasks.BatchTask(ctx, int64(memoryLimit), execRequest, graderLogger)).Wait(ctx)
	if err != nil {
		return nil, fmt.Errorf("couldn't execute subtest: %w", err)
	}
	var testScore decimal.Decimal

	// Make sure TLEs are fully handled
	if resp.Time > execRequest.TimeLimit {
		resp.Time = execRequest.TimeLimit
		resp.Comments = "translate:timeout"
	}

	if resp.Comments == "" {
		resp.Comments, testScore = checker.RunChecker(ctx, chain, subTest.ID, *subTest.TestID)
		if err := ctx.Err(); err != nil {
			return nil, err // the checker did not get to decide
		}
	}

	output := &subtestOutput{
		Memory:   resp.Memory,
		Time:     resp.Time,
		Comments: resp.Comments,
		Score:    testScore,
	}

	return output, nil
}

func (sh *submissionHandler) handleCommunicationSubTest(ctx context.Context, chain *dispatch.Chain, checker checkers.Checker, subTest *kilonova.SubTest) (*subtestOutput, error) {
	execRequest := &tasks.CommunicationRequest{
		ProblemID: sh.pb.ID,
		GraderFile: &eval.BucketFile{
			Bucket:   datastore.BucketTypeCheckers,
			Filename: fmt.Sprintf("%d.bin", sh.pb.ID),
			Mode:     0777,
		},
		SubID: sh.sub.ID,
		SubFile: &eval.BucketFile{
			Bucket:   datastore.BucketTypeCompiles,
			Filename: fmt.Sprintf("%d.bin", sh.sub.ID),
			Mode:     0777,
		},
		SubtestID: subTest.ID,

		UseStdin: sh.pb.ConsoleInput,

		MemoryLimit: language.MemoryLimit(sh.lang, sh.pb.MemoryLimit),
		TimeLimit:   sh.pb.TimeLimit * cmp.Or(sh.lang.TimeLimitMultiplier(), 1.0),

		SubLang:     sh.lang,
		CheckerLang: checker.Language(),

		CodeFilename:    sh.getFilename(),
		CheckerFilename: checker.CodeFilename(),

		TestID:           *subTest.TestID,
		NumUserSandboxes: int64(sh.pb.CommunicationProcesses),
	}

	if execRequest.CheckerLang == nil {
		return nil, fmt.Errorf("checker language not found")
	}

	graderLogger.InfoContext(ctx, "Executing communication subtest", slog.Int("subtest_id", subTest.ID), slog.Int("sub_id", sh.sub.ID))
	resp, err := chain.Submit(ctx, tasks.CommunicationTask(ctx, int64(execRequest.MemoryLimit), execRequest, graderLogger)).Wait(ctx)
	if err != nil {
		return nil, fmt.Errorf("couldn't execute subtest: %w", err)
	}

	// Make sure TLEs are fully handled
	if resp.Time > execRequest.TimeLimit {
		resp.Time = execRequest.TimeLimit
		resp.Comments = "translate:timeout"
	}

	output := &subtestOutput{
		Memory:   resp.Memory,
		Time:     resp.Time,
		Comments: resp.Comments,
		Score:    resp.Score,
	}

	return output, nil
}

func (sh *submissionHandler) markSubtestsDone(ctx context.Context) error {
	sts, err := sh.base.SubTests(ctx, sh.sub.ID)
	if err != nil {
		return fmt.Errorf("error during getting subtests: %w", err)
	}
	for _, st := range sts {
		if st.Done {
			continue
		}
		if err := sh.base.UpdateSubTest(ctx, st.ID, kilonova.SubTestUpdate{Done: new(true)}); err != nil {
			slog.WarnContext(ctx, "Couldn't mark subtest done", slog.Any("subtest", st), slog.Any("err", err))
		}
	}
	return nil
}

func (sh *submissionHandler) scoreTests(ctx context.Context) error {
	subtests, err := sh.base.SubTests(ctx, sh.sub.ID)
	if err != nil {
		return err
	}

	subTasks, err := sh.base.SubmissionSubTasks(ctx, sh.sub.ID)
	if err != nil {
		return err
	}
	if len(subTasks) == 0 {
		subTasks = nil
	}

	var score = sh.pb.DefaultPoints

	if len(subTasks) > 0 {
		subMap := make(map[int]*kilonova.SubTest)
		for _, st := range subtests {
			subMap[st.ID] = st
		}
		for _, stk := range subTasks {
			percentage := decimal.NewFromInt(100)
			if len(stk.Subtests) == 0 { // Empty subtasks should be invalidated
				percentage = decimal.Zero
			}
			for _, id := range stk.Subtests {
				st, ok := subMap[id]
				if !ok {
					slog.WarnContext(ctx, "Couldn't find subtest. This should not really happen.")
					continue
				}
				percentage = decimal.Min(percentage, st.Percentage)
			}
			// subTaskScore = stk.Score * (percentage / 100) rounded to the precision
			subTaskScore := stk.Score.Mul(percentage.Shift(-2)).Round(sh.pb.ScorePrecision)
			score = score.Add(subTaskScore)
			if err := sh.base.UpdateSubmissionSubtaskPercentage(ctx, stk.ID, percentage); err != nil {
				slog.WarnContext(ctx, "Couldn't update subtask percentage", slog.Any("err", err))
			}
		}
	} else {
		for _, subtest := range subtests {
			// testScore = subtest.Score * (subtest.Percentage / 100) rounded to the precision
			testScore := subtest.Score.Mul(subtest.Percentage.Shift(-2)).Round(sh.pb.ScorePrecision)
			score = score.Add(testScore)
		}
	}

	time, memory := maxUsage(subtests)
	return sh.base.UpdateWorkingSubmission(ctx, sh.sub.ID, kilonova.SubmissionUpdate{Status: kilonova.StatusFinished, Score: &score, MaxTime: time, MaxMemory: memory})
}

func (sh *submissionHandler) getAppropriateChecker(ctx context.Context) (checkers.Checker, error) {
	if sh.settings.CheckerName == "" {
		return &checkers.DiffChecker{Store: sh.base.DataStore()}, nil
	}
	att, err := sh.base.ProblemAttByName(ctx, sh.pb.ID, sh.settings.CheckerName)
	if err != nil {
		return nil, fmt.Errorf("couldn't get problem checker metadata: %w", err)
	}
	data, err := sh.base.ProblemAttDataByName(ctx, sh.pb.ID, sh.settings.CheckerName)
	if err != nil {
		return nil, fmt.Errorf("couldn't get problem checker code: %w", err)
	}
	subCode := sh.getCode()

	// AI tasks
	if sh.settings.HasUv {
		uvToml, err := sh.base.ProblemAttDataByName(ctx, sh.pb.ID, "pyproject.toml")
		if err != nil {
			return nil, fmt.Errorf("couldn't get UV checker metadata: %w", err)
		}
		uvLock, err := sh.base.ProblemAttDataByName(ctx, sh.pb.ID, "uv.lock")
		if err != nil {
			return nil, fmt.Errorf("couldn't get UV checker lockfile: %w", err)
		}

		return checkers.NewAIChecker(
			sh.unit,
			sh.base.DataStore(),
			graderLogger,
			sh.pb,
			sh.settings.CheckerName,
			data,
			uvToml,
			uvLock,
		), nil
	}

	// Legacy checker
	if sh.settings.LegacyChecker {
		return checkers.NewLegacyCustomChecker(
			sh.unit,
			sh.langMgr,
			sh.base.DataStore(),
			graderLogger,
			sh.pb,
			sh.settings.CheckerName,
			data,
			subCode,
			att.LastUpdatedAt,
		), nil
	}

	// Standard checker
	return checkers.NewStandardCustomChecker(
		sh.unit,
		sh.langMgr,
		sh.base.DataStore(),
		graderLogger,
		sh.pb,
		sh.settings.CheckerName,
		data,
		subCode,
		att.LastUpdatedAt,
	), nil
}
