package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	_ "embed"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/util/slicealg"
	"github.com/danielgtaylor/huma/v2"
	"github.com/shopspring/decimal"
)

func (s *API) maxScore(w http.ResponseWriter, r *http.Request) {
	var args struct {
		UserID int
	}
	if err := parseRequest(r, &args); err != nil {
		errorData(w, err, 400)
		return
	}

	// Same rule as maxScoreBreakdown: only editors may ask about somebody else
	if !s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r)) {
		args.UserID = -1
	}
	if args.UserID <= 0 {
		if user.UserBrief(r) == nil {
			errorData(w, "No user specified", 400)
			return
		}
		args.UserID = user.UserBrief(r).ID
	}

	returnData(w, s.base.MaxScore(r.Context(), args.UserID, util.Problem(r).ID))
}

type scoreBreakdownRet struct {
	MaxScore decimal.Decimal               `json:"max_score"`
	Problem  *kilonova.Problem             `json:"problem"`
	Subtasks []*kilonova.SubmissionSubTask `json:"subtasks"`

	// ProblemEditor is true only if the request author is public
	// It does not take into consideration if the supplied user is the problem editor
	ProblemEditor bool `json:"problem_editor"`
	// Subtests are arranged from submission subtasks so something legible can be rebuilt to show more information on the subtasks
	Subtests []*kilonova.SubTest `json:"subtests"`
}

func (s *API) maxScoreBreakdown(w http.ResponseWriter, r *http.Request) {
	var args struct {
		UserID int

		ContestID  *int
		ViewFrozen bool `json:"view_frozen"`
	}
	if err := parseRequest(r, &args); err != nil {
		errorData(w, err, 400)
		return
	}

	var contest *kilonova.Contest
	if args.ContestID != nil {
		c, err := s.base.Contest(r.Context(), *args.ContestID)
		if err != nil {
			statusError(w, err)
			return
		}
		contest = c
	}

	// This endpoint may leak stuff that shouldn't be generally seen (like in contests), so restrict this option to editors only
	// OR to contest editors/testers when ContestID is supplied
	// It isn't used anywhere right now, but it might be useful in the future
	if !(s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r)) || (contest != nil && contest.IsTester(user.UserBrief(r)))) {
		args.UserID = -1
	}
	if args.UserID <= 0 {
		if user.UserBrief(r) == nil {
			errorData(w, "No user specified", 400)
			return
		}
		args.UserID = user.UserBrief(r).ID
	}

	var maxScore decimal.Decimal
	if contest == nil {
		maxScore = s.base.MaxScore(r.Context(), args.UserID, util.Problem(r).ID)
	} else {
		maxScore = s.base.ContestMaxScore(
			r.Context(), args.UserID, util.Problem(r).ID, contest.ID,
			s.base.UserContestFreezeTime(user.UserBrief(r), contest, args.ViewFrozen),
		)
	}

	switch util.Problem(r).ScoringStrategy {
	case kilonova.ScoringTypeMaxSub, kilonova.ScoringTypeICPC:
		id, err := s.base.MaxScoreSubID(r.Context(), args.UserID, util.Problem(r).ID)
		if err != nil {
			statusError(w, err)
			return
		}
		if id <= 0 {
			returnData(w, scoreBreakdownRet{
				MaxScore: maxScore,
				Problem:  util.Problem(r),
				Subtasks: []*kilonova.SubmissionSubTask{},
				Subtests: []*kilonova.SubTest{},

				ProblemEditor: s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r)),
			})
			return
		}
		sub, err := s.base.Submission(r.Context(), id, user.UserBrief(r))
		if err != nil {
			statusError(w, err)
			return
		}

		returnData(w, scoreBreakdownRet{
			MaxScore: maxScore,
			Problem:  util.Problem(r),
			Subtasks: sub.SubTasks,
			Subtests: sub.SubTests,

			ProblemEditor: s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r)),
		})
	case kilonova.ScoringTypeSumSubtasks:
		stks, err := s.base.MaximumScoreSubTasks(r.Context(), util.Problem(r).ID, args.UserID, args.ContestID)
		if err != nil {
			statusError(w, err)
			return
		}

		tests, err := s.base.MaximumScoreSubTaskTests(r.Context(), util.Problem(r).ID, args.UserID, args.ContestID)
		if err != nil {
			statusError(w, err)
			return
		}

		returnData(w, scoreBreakdownRet{
			MaxScore: maxScore,
			Problem:  util.Problem(r),
			Subtasks: stks,
			Subtests: tests,

			ProblemEditor: s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r)),
		})
	default:
		slog.WarnContext(r.Context(), "Unknown problem scoring type", slog.Any("type", util.Problem(r).ScoringStrategy))
		errorData(w, "Unknown problem scoring type", 500)
		return
	}

}

func (s *API) deleteProblem(w http.ResponseWriter, r *http.Request) {
	if err := s.base.DeleteProblem(context.WithoutCancel(r.Context()), util.Problem(r)); err != nil {
		statusError(w, err)
		return
	}
	returnData(w, "Deleted problem")
}

var (
	//go:embed templData/default_en_statement.md
	enPbStatementStr string
	//go:embed templData/default_ro_statement.md
	roPbStatementStr string
	//go:embed templData/default_de_statement.md
	dePbStatementStr string

	defaultEnProblemStatement = template.Must(template.New("enStmt").Parse(enPbStatementStr))
	defaultRoProblemStatement = template.Must(template.New("enStmt").Parse(roPbStatementStr))
	defaultDeProblemStatement = template.Must(template.New("enStmt").Parse(dePbStatementStr))
)

func (s *API) addStubStatement(ctx context.Context, pb *kilonova.Problem, lang *string, author *kilonova.UserBrief) error {
	if lang == nil || *lang == "" {
		return nil
	}

	if !(*lang == "en" || *lang == "ro") {
		return kilonova.Statusf(400, "Invalid statement language")
	}

	var attTempl *template.Template
	switch *lang {
	case "en":
		attTempl = defaultEnProblemStatement
	case "ro":
		attTempl = defaultRoProblemStatement
	case "de":
		attTempl = defaultDeProblemStatement
	default:
		slog.WarnContext(ctx, "Unknown language", slog.String("lang", *lang))
		return nil
	}

	inFile := "stdin"
	outFile := "stdout"
	if !pb.ConsoleInput {
		inFile = pb.TestName + ".in"
		outFile = pb.TestName + ".out"
	}
	var buf bytes.Buffer
	if err := attTempl.Execute(&buf, struct {
		InputFile  string
		OutputFile string
	}{InputFile: inFile, OutputFile: outFile}); err != nil {
		slog.WarnContext(ctx, "Template rendering error", slog.Any("err", err))
		return nil
	}
	if err := s.base.CreateProblemAttachment(ctx, &kilonova.Attachment{
		Visible: false,
		Private: false,
		Exec:    false,
		Name:    fmt.Sprintf("statement-%s.md", *lang),
	}, pb.ID, &buf, &author.ID); err != nil {
		slog.WarnContext(ctx, "Could not create problem attachment", slog.Any("err", err))
	}
	return nil
}

func (s *API) initProblem(w http.ResponseWriter, r *http.Request) {
	var args struct {
		Title        string `json:"title"`
		ConsoleInput bool   `json:"consoleInput"`

		StatementLang *string `json:"statementLang"`
		ProblemListID *int    `json:"pblistID"`
	}
	if err := parseRequest(r, &args); err != nil {
		statusError(w, err)
		return
	}

	// Do the check before problem creation because it'd be awkward to create the problem and then show the error
	if args.StatementLang != nil && !(*args.StatementLang == "" || *args.StatementLang == "en" || *args.StatementLang == "ro") {
		errorData(w, "Invalid statement language", 400)
		return
	}

	pb, err := s.base.CreateProblem(r.Context(), args.Title, user.UserBrief(r), args.ConsoleInput)
	if err != nil {
		statusError(w, err)
		return
	}

	if args.ProblemListID != nil {
		list, err := s.base.ProblemList(r.Context(), *args.ProblemListID)
		if err == nil {
			list.List = append(list.List, pb.ID)
			if err := s.base.UpdateProblemListProblems(r.Context(), list.ID, list.List); err != nil {
				slog.WarnContext(r.Context(), "Could not update list problems", slog.Any("err", err))
			}
		}
	}

	if err := s.addStubStatement(r.Context(), pb, args.StatementLang, user.UserBrief(r)); err != nil {
		statusError(w, err)
		return
	}

	returnData(w, pb.ID)
}

func (s *API) importProblemArchive(w http.ResponseWriter, r *http.Request) {
	pb, err := s.base.CreateProblem(r.Context(), "unnamed", user.UserBrief(r), true)
	if err != nil {
		statusError(w, err)
		return
	}

	r = r.WithContext(context.WithValue(r.Context(), util.ProblemKey, pb))
	if err := s.processArchive(r, true); err != nil {
		statusError(w, err)
		return
	}

	// Get problem after most likely setting new properties after import
	if pb2, err := s.base.Problem(r.Context(), pb.ID); err != nil {
		slog.ErrorContext(r.Context(), "Could not get problem again", slog.Any("err", err))
	} else {
		pb = pb2
	}

	var args struct {
		StatementLang *string `json:"statementLang"`
		ProblemListID *int    `json:"pblistID"`
	}
	if err := parseRequest(r, &args); err != nil {
		statusError(w, err)
		return
	}

	if args.ProblemListID != nil {
		list, err := s.base.ProblemList(r.Context(), *args.ProblemListID)
		if err == nil {
			list.List = append(list.List, pb.ID)
			if err := s.base.UpdateProblemListProblems(r.Context(), list.ID, list.List); err != nil {
				slog.WarnContext(r.Context(), "Could not update problem list problems", slog.Any("err", err))
			}
		}
	}

	if err := s.addStubStatement(r.Context(), pb, args.StatementLang, user.UserBrief(r)); err != nil {
		statusError(w, err)
		return
	}

	returnData(w, pb.ID)
}

func (s *API) getProblems(ctx context.Context, args kilonova.ProblemFilter) ([]*kilonova.Problem, error) {
	args.Look = true
	args.LookingUser = user.UserBriefContext(ctx)

	return s.base.Problems(ctx, args)
}

type fullSearchProblem struct {
	ID        int       `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Name      string    `json:"name"`

	Visible      bool `json:"visible"`
	VisibleTests bool `json:"visible_tests"`

	TimeLimit     float64 `json:"time_limit"`
	MemoryLimit   int     `json:"memory_limit"`
	SourceSize    int     `json:"source_size"`
	SourceCredits string  `json:"source_credits"`

	PublishedAt *time.Time `json:"published_at"`

	TaskType kilonova.TaskType `json:"task_type"`

	ScoreUserID *int `json:"score_user_id"`

	MaxScore *decimal.Decimal `json:"max_score"`
	// For showing the published/unpublished label
	IsEditor bool `json:"is_editor"`

	Tags []*kilonova.Tag `json:"tags"`

	SolvedBy    int `json:"solved_by"`
	AttemptedBy int `json:"attempted_by"`

	ReviewRequestedAt *time.Time `json:"review_requested_at"`
}

type problemSearchResult struct {
	Problems []*fullSearchProblem `json:"problems"`

	Count int `json:"count"`
}

func getSearchProblem(pb *sudoapi.FullProblem) *fullSearchProblem {
	return &fullSearchProblem{
		ID:                pb.ID,
		CreatedAt:         pb.CreatedAt,
		Name:              pb.Name,
		Visible:           pb.Visible,
		VisibleTests:      pb.VisibleTests,
		TimeLimit:         pb.TimeLimit,
		MemoryLimit:       pb.MemoryLimit,
		SourceSize:        pb.SourceSize,
		SourceCredits:     pb.SourceCredits,
		PublishedAt:       pb.PublishedAt,
		TaskType:          pb.TaskType,
		ScoreUserID:       pb.ScoreUserID,
		MaxScore:          pb.MaxScore,
		IsEditor:          pb.IsEditor,
		Tags:              pb.Tags,
		SolvedBy:          pb.SolvedBy,
		AttemptedBy:       pb.AttemptedBy,
		ReviewRequestedAt: pb.ReviewRequestedAt,
	}
}

func (s *API) searchProblems(ctx context.Context, args kilonova.ProblemFilter) (*problemSearchResult, error) {
	args.Look = true
	args.LookingUser = user.UserBriefContext(ctx)

	if args.Limit == 0 || args.Limit > 50 {
		args.Limit = 50
	}

	var scoreUser = user.UserBriefContext(ctx)
	if args.ScoreUserID != nil {
		userBrief, err := s.base.UserBrief(ctx, *args.ScoreUserID)
		if err != nil {
			return nil, err
		}
		scoreUser = userBrief
	}

	problems, cnt, err := s.base.SearchProblems(ctx, args, scoreUser, user.UserBriefContext(ctx))
	if err != nil {
		return nil, err
	}
	return &problemSearchResult{Problems: slicealg.Map(problems, getSearchProblem), Count: cnt}, nil
}

func (s *API) updateProblem(ctx context.Context, args kilonova.ProblemUpdate) error {
	return s.base.UpdateProblem(ctx, util.ProblemContext(ctx).ID, args, user.UserBriefContext(ctx))
}

func (s *API) translateProblemStatement() http.HandlerFunc {
	var translateMu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		if s.llm == nil {
			errorData(w, "LLM integration is not configured on this instance", 400)
			return
		}
		if !translateMu.TryLock() {
			errorData(w, "Will not process more than one pending translation at once. Please try again later.", 400)
			return
		}
		defer translateMu.Unlock()
		att, err := s.base.ProblemAttByName(r.Context(), util.Problem(r).ID, "statement-ro.md")
		if err != nil {
			statusError(w, err)
			return
		}
		data, err := s.base.AttachmentData(r.Context(), att.ID)
		if err != nil {
			statusError(w, err)
			return
		}
		t := time.Now()
		output, err := s.llm.TranslateStatement(r.Context(), string(data))
		if err != nil {
			errorData(w, err, 400)
			return
		}
		s.base.LogUserAction(r.Context(), "Triggered LLM translation", slog.Any("problem", util.Problem(r)), slog.Duration("duration", time.Since(t)))
		att2, err := s.base.ProblemAttByName(r.Context(), util.Problem(r).ID, "statement-en-llm.md")
		if err != nil {
			if errors.Is(err, kilonova.ErrNotFound) {
				att2 = &kilonova.Attachment{Name: "statement-en-llm.md"}
				err = s.base.CreateProblemAttachment(r.Context(), att2, util.Problem(r).ID, strings.NewReader(output), &user.UserBrief(r).ID)
				if err != nil {
					statusError(w, err)
					return
				}
				returnData(w, "Created translation")
				return
			}
			statusError(w, err)
			return
		}
		if err := s.base.UpdateAttachmentData(r.Context(), att2.ID, []byte(output), user.UserBrief(r)); err != nil {
			statusError(w, err)
			return
		}

		returnData(w, "Updated translation")
	}
}

func (s *API) transcribeProblemPDF() http.HandlerFunc {
	var transcribeMu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		var args struct {
			Filename string `json:"filename"`
		}
		if err := parseRequest(r, &args); err != nil {
			statusError(w, err)
			return
		}
		if s.llm == nil {
			errorData(w, "LLM integration is not configured on this instance", 400)
			return
		}
		if !transcribeMu.TryLock() {

			errorData(w, "Will not process more than one pending transcription at once. Please try again later.", 400)
			return
		}
		defer transcribeMu.Unlock()
		if args.Filename == "" {
			errorData(w, "Filename is required", 400)
			return
		}
		if !strings.HasSuffix(args.Filename, ".pdf") {
			errorData(w, "Filename must end with .pdf", 400)
			return
		}

		att, err := s.base.ProblemAttByName(r.Context(), util.Problem(r).ID, args.Filename)
		if err != nil {
			statusError(w, err)
			return
		}
		data, err := s.base.AttachmentData(r.Context(), att.ID)
		if err != nil {
			statusError(w, err)
			return
		}
		t := time.Now()
		output, err := s.llm.TranscribeStatement(r.Context(), bytes.NewReader(data))
		if err != nil {
			errorData(w, err, 400)
			return
		}
		targetFilename := strings.ReplaceAll(args.Filename, ".pdf", ".md")

		s.base.LogUserAction(r.Context(), "Triggered LLM transcription", slog.Any("problem", util.Problem(r)), slog.Duration("duration", time.Since(t)))
		att2, err := s.base.ProblemAttByName(r.Context(), util.Problem(r).ID, targetFilename)
		if err == nil {
			// Save old statement
			if err := s.base.UpdateAttachment(r.Context(), att2.ID, &kilonova.AttachmentUpdate{
				Name:    new(strings.ReplaceAll(args.Filename, ".pdf", "_old.md")),
				Private: new(true),
			}); err != nil {
				statusError(w, err)
				return
			}
		} else if !errors.Is(err, kilonova.ErrNotFound) {
			statusError(w, err)
			return
		}

		att2 = &kilonova.Attachment{Name: targetFilename}
		err = s.base.CreateProblemAttachment(r.Context(), att2, util.Problem(r).ID, strings.NewReader(output), &user.UserBrief(r).ID)
		if err != nil {
			statusError(w, err)
			return
		}
		returnData(w, "Created transcription")
	}
}

func boolPtrString(val *bool) string {
	if val == nil {
		return "N/A"
	}
	if *val {
		return "true"
	}
	return "false"
}

func (s *API) togglePblistProblems(w http.ResponseWriter, r *http.Request) {
	var args struct {
		Deep            bool  `json:"deep"`
		Visible         *bool `json:"visible"`
		VisibleTests    *bool `json:"visibleTests"`
		ReviewRequested *bool `json:"reviewRequested"`
	}
	if err := parseRequest(r, &args); err != nil {
		errorData(w, err, 400)
		return
	}

	if err := s.base.ToggleDeepPbListProblems(r.Context(), util.ProblemList(r), args.Deep, kilonova.ProblemUpdate{Visible: args.Visible, VisibleTests: args.VisibleTests, ReviewRequested: args.ReviewRequested}); err != nil {
		statusError(w, err)
		return
	}

	s.base.LogUserAction(r.Context(), "Bulk updated problem lists",
		slog.Any("problem_list", util.ProblemList(r)),
		slog.String("visible_problems", boolPtrString(args.Visible)),
		slog.String("downloadable_tests", boolPtrString(args.VisibleTests)),
		slog.String("review_requested", boolPtrString(args.ReviewRequested)),
		slog.Bool("deep", args.Deep),
	)

	returnData(w, "Updated problems")
}

func (s *API) addProblemEditor(w http.ResponseWriter, r *http.Request) {
	var args struct {
		Username string `json:"username"`
	}
	if err := parseRequest(r, &args); err != nil {
		errorData(w, err, 400)
		return
	}

	userBrief, err := s.base.UserBriefByName(r.Context(), args.Username)
	if err != nil {
		statusError(w, err)
		return
	}

	if err := s.base.AddProblemEditor(r.Context(), util.Problem(r).ID, userBrief.ID); err != nil {
		statusError(w, err)
		return
	}

	returnData(w, "Added problem editor")
}

func (s *API) addProblemViewer(w http.ResponseWriter, r *http.Request) {
	var args struct {
		Username string `json:"username"`
	}
	if err := parseRequest(r, &args); err != nil {
		errorData(w, err, 400)
		return
	}

	userBrief, err := s.base.UserBriefByName(r.Context(), args.Username)
	if err != nil {
		statusError(w, err)
		return
	}

	if userBrief.ID == user.UserBrief(r).ID {
		errorData(w, "You can't demote yourself to viewer rank!", 400)
		return
	}

	if err := s.base.AddProblemViewer(r.Context(), util.Problem(r).ID, userBrief.ID); err != nil {
		statusError(w, err)
		return
	}

	returnData(w, "Added problem viewer")
}

func (s *API) stripProblemAccess(ctx context.Context, args struct {
	UserID int `json:"user_id"`
}) error {
	if args.UserID == user.UserBriefContext(ctx).ID {
		return kilonova.Statusf(400, "You can't strip your own access!")
	}

	return s.base.StripProblemAccess(ctx, util.ProblemContext(ctx).ID, args.UserID)
}

type problemAccessControl struct {
	Editors []*kilonova.UserBrief `json:"editors"`
	Viewers []*kilonova.UserBrief `json:"viewers"`
}

func (s *API) getProblemAccessControl(ctx context.Context, _ struct{}) (*problemAccessControl, error) {
	editors, err := s.base.ProblemEditors(ctx, util.ProblemContext(ctx).ID)
	if err != nil {
		return nil, err
	}

	viewers, err := s.base.ProblemViewers(ctx, util.ProblemContext(ctx).ID)
	if err != nil {
		return nil, err
	}

	return &problemAccessControl{
		Editors: editors,
		Viewers: viewers,
	}, nil
}

func (s *API) problemLanguages(ctx context.Context, _ struct{}) ([]*apiLanguage, error) {
	langs, err := s.base.ProblemLanguages(ctx, util.ProblemContext(ctx), user.UserBriefContext(ctx))
	if err != nil {
		return nil, err
	}
	return slicealg.Map(langs, apiLanguageFromDomain), nil
}

func (s *API) getProblem(ctx context.Context, _ struct{}) (*kilonova.Problem, error) {
	return util.ProblemContext(ctx), nil
}

// v2

type ProblemGetInput struct {
	Body *struct {
		// ID  *int  `json:"id,omitempty"`
		IDs []int `json:"ids,omitempty" nullable:"false"`
		// ConsoleInput *bool `json:"console_input,omitempty"`
		// Visible *bool `json:"visible,omitempty"`
		Name *string `json:"name,omitempty"`

		FuzzyName *string `json:"fuzzyName,omitempty"`

		// // DeepListID - the list ID in which to search recursively for problems
		// DeepListID *int `json:"deepListID,omitempty"`
		//
		// // EditorUserID filter marks if the user is part of the *editors* of the problem
		// // Note that it excludes factors like admin or contest editor, it's just the editors in the access section.
		// EditorUserID *int `json:"editorUserID,omitempty"`

		Tags []*kilonova.TagGroup `json:"tags,omitempty" nullable:"false"`

		// Should be "en" or "ro", if non-nil
		Language *string `json:"lang,omitempty"`

		// UnsolvedBy  *int `json:"unsolvedBy,omitempty"`
		// SolvedBy    *int `json:"solvedBy,omitempty"`
		// AttemptedBy *int `json:"attemptedBy,omitempty"`

		// This is actually not used during filtering in DB, it's used by (*api.API).searchProblems
		// ScoreUserID *int `json:"scoreUserID,omitempty"`

		Limit  uint64 `json:"limit,omitempty"`
		Offset uint64 `json:"offset,omitempty"`

		Ordering   string `json:"ordering,omitempty"`
		Descending bool   `json:"descending,omitempty"`
	}
}

type ProblemGetOutput struct {
	Body problemSearchResult
}

func (s *API) problemGet(ctx context.Context, input *ProblemGetInput) (*ProblemGetOutput, error) {
	var args kilonova.ProblemFilter
	if input.Body != nil {
		args = kilonova.ProblemFilter{
			IDs:       input.Body.IDs,
			Name:      input.Body.Name,
			FuzzyName: input.Body.FuzzyName,
			Tags:      input.Body.Tags,
			Language:  input.Body.Language,

			Limit:  cmp.Or(input.Body.Limit, 10),
			Offset: input.Body.Offset,

			Ordering:   input.Body.Ordering,
			Descending: input.Body.Descending,
		}
	}
	args.Look = true
	args.LookingUser = user.UserBriefContext(ctx)

	if args.Limit == 0 || args.Limit > 50 {
		args.Limit = 50
	}

	var scoreUser = user.UserBriefContext(ctx)
	if args.ScoreUserID != nil {
		userBrief, err := s.base.UserBrief(ctx, *args.ScoreUserID)
		if err != nil {
			return nil, err
		}
		scoreUser = userBrief
	}

	problems, cnt, err := s.base.SearchProblems(ctx, args, scoreUser, user.UserBriefContext(ctx))
	if err != nil {
		return nil, err
	}
	return &ProblemGetOutput{problemSearchResult{Problems: slicealg.Map(problems, getSearchProblem), Count: cnt}}, nil
}

type apiLanguage struct {
	InternalName  string `json:"internal_name"`
	PrintableName string `json:"printable_name"`
}

func apiLanguageFromDomain(lang language.Lang) *apiLanguage {
	return &apiLanguage{
		InternalName:  lang.InternalName(),
		PrintableName: lang.PrintableName(),
	}
}

type apiProblem struct {
	ID        int       `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Name      string    `json:"name"`
	TestName  string    `json:"test_name"`

	DefaultPoints decimal.Decimal `json:"default_points"`

	Visible      bool `json:"visible"`
	VisibleTests bool `json:"visible_tests"`

	TimeLimit   float64 `json:"time_limit"`
	MemoryLimit int     `json:"memory_limit"`
	SourceSize  int     `json:"source_size"`

	SourceCredits string `json:"source_credits"`

	ScoreScale decimal.Decimal `json:"score_scale"`

	ConsoleInput   bool  `json:"console_input"`
	ScorePrecision int32 `json:"score_precision"`

	PublishedAt     *time.Time           `json:"published_at"`
	ScoringStrategy kilonova.ScoringType `json:"scoring_strategy"`

	SkipFailedSubtasks bool `json:"skip_failed_subtasks" doc:"Whether a subtask's tests stop running once one of them scores 0%. It never changes a score."`

	TaskType kilonova.TaskType `json:"task_type"`

	// CommunicationProcesses int `json:"communication_processes"`

	Languages         []*apiLanguage     `json:"submitLanguages"`
	StatementVariants []StatementVariant `json:"statementVariants"`
	Tags              []*kilonova.Tag    `json:"tags"`
}

type ProblemSingleGetOutput struct {
	Body *apiProblem
}

func (s *API) problemSingleGet(ctx context.Context, _ *struct{}) (*ProblemSingleGetOutput, error) {
	languages, err := s.base.ProblemLanguages(ctx, util.ProblemContext(ctx), user.UserBriefContext(ctx))
	if err != nil {
		return nil, err
	}
	statementVariants, err := s.getStatementVariants(ctx, util.ProblemContext(ctx), user.UserBriefContext(ctx))
	if err != nil {
		return nil, err
	}
	tags, err := s.base.ProblemTags(ctx, util.ProblemContext(ctx).ID)
	if err != nil {
		return nil, err
	}

	problem := util.ProblemContext(ctx)
	pb := apiProblem{
		// Problem fields
		ID:              problem.ID,
		CreatedAt:       problem.CreatedAt,
		Name:            problem.Name,
		TestName:        problem.TestName,
		DefaultPoints:   problem.DefaultPoints,
		Visible:         problem.Visible,
		VisibleTests:    problem.VisibleTests,
		TimeLimit:       problem.TimeLimit,
		MemoryLimit:     problem.MemoryLimit,
		SourceSize:      problem.SourceSize,
		SourceCredits:   problem.SourceCredits,
		ScoreScale:      problem.ScoreScale,
		ConsoleInput:    problem.ConsoleInput,
		ScorePrecision:  problem.ScorePrecision,
		PublishedAt:     problem.PublishedAt,
		ScoringStrategy: problem.ScoringStrategy,

		SkipFailedSubtasks: problem.SkipFailedSubtasks,

		TaskType: problem.TaskType,
		// CommunicationProcesses: problem.CommunicationProcesses,

		// Extra fields
		Languages:         slicealg.Map(languages, apiLanguageFromDomain),
		StatementVariants: statementVariants,
		Tags:              tags,
	}

	return &ProblemSingleGetOutput{&pb}, nil
}

type ProblemLanguagesOutput struct {
	Body []*apiLanguage
}

func (s *API) problemLanguagesV2(ctx context.Context, _ *struct{}) (*ProblemLanguagesOutput, error) {
	languages, err := s.base.ProblemLanguages(ctx, util.ProblemContext(ctx), user.UserBriefContext(ctx))
	return &ProblemLanguagesOutput{Body: slicealg.Map(languages, apiLanguageFromDomain)}, err
}

type StatementVariant struct {
	Language string `json:"language" enum:"en,ro" doc:"Statement language"`
	Format   string `json:"format" enum:"md,pdf" doc:"Statement format. Markdown is the recommended one to interpret, as PDFs are usually served only for historical purposes."`
	Type     string `json:"type" doc:"Usually empty, can be used to distinguish between multiple loose types of variants."`

	Permalink string `json:"permalink" doc:"Link to the statement's contents, raw. It is not guaranteed that this URL will remain the same."`
	RenderURL string `json:"renderURL" doc:"For markdown statements, this URL represents the HTML rendered version of this statement. See additional documentation for how to correctly render the HTML. It is not guaranteed that this URL will remain the same."`

	LastUpdatedAt time.Time `json:"lastUpdatedAt" doc:"Last updated time of the underlying file for the statement."`
}

type StatementVariantsOutput struct {
	Body []StatementVariant
}

func (s *API) getStatementVariants(ctx context.Context, problem *kilonova.Problem, user *kilonova.UserBrief) ([]StatementVariant, error) {
	variant, err := s.base.ProblemDescVariants(ctx, problem.ID, s.base.IsProblemEditor(user, problem))
	if err != nil {
		return nil, huma.Error500InternalServerError("Could not get variants", err)
	}
	var outVariants []StatementVariant
	for _, v := range variant {

		out := StatementVariant{
			Language: v.Language,
			Format:   v.Format,
			Type:     v.Type,

			Permalink:     s.base.HostURL().JoinPath("assets/problem", strconv.Itoa(problem.ID), "attachment", v.AttachmentName).String(),
			LastUpdatedAt: v.LastUpdatedAt,
		}
		if kilonova.StatementFormatOf(v.Format).View == kilonova.StatementViewHTML {
			out.RenderURL = out.Permalink + "?format=html"
		}
		outVariants = append(outVariants, out)
	}
	return outVariants, nil
}

func (s *API) statementVariants(ctx context.Context, _ *struct{}) (*StatementVariantsOutput, error) {
	variants, err := s.getStatementVariants(ctx, util.ProblemContext(ctx), user.UserBriefContext(ctx))
	return &StatementVariantsOutput{variants}, err
}
