package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/danielgtaylor/huma/v2"
)

func (s *API) fullSubmission(ctx context.Context, id int, lookingUser *kilonova.UserBrief, looking bool) (sub *sudoapi.FullSubmission, err error) {
	if looking {
		sub, err = s.base.Submission(ctx, id, lookingUser)
	} else {
		sub, err = s.base.FullSubmission(ctx, id)
	}
	if err != nil {
		return nil, err
	}

	code, err := s.base.SubmissionCode(ctx, &sub.Submission, sub.Problem, lookingUser, looking)
	if err != nil {
		return nil, err
	}
	//nolint:staticcheck
	sub.Code = code
	if len(code) > 0 && util.CookieAuth(ctx) {
		s.base.RecordSolutionReveal(ctx, user.UserFullContext(ctx), &sub.Submission, sub.Problem)
	}

	return sub, nil
}

// getSubmissionByID returns a submission based on an ID
func (s *API) getSubmissionByID() func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var args struct {
			SubID int `json:"id"`
		}
		if err := parseRequest(r, &args); err != nil {
			errorData(w, err, http.StatusBadRequest)
			return
		}

		sub, err := s.fullSubmission(r.Context(), args.SubID, user.UserBrief(r), true)
		if err != nil {
			statusError(w, err)
			return
		}

		returnData(w, sub)
	}
}

func (s *API) filterSubs() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var args kilonova.SubmissionFilter
		if err := parseRequest(r, &args); err != nil {
			errorData(w, err, http.StatusBadRequest)
			return
		}

		subs, err := s.base.Submissions(r.Context(), args, true, user.UserBrief(r))
		if err != nil {
			statusError(w, err)
			return
		}

		returnData(w, subs)
	}
}

func (s *API) createSubmission(w http.ResponseWriter, r *http.Request) {
	r.ParseMultipartForm(1 * 1024 * 1024) // 1MB
	defer cleanupMultipart(r)
	var args struct {
		Lang      string `json:"language"`
		ProblemID int    `json:"problem_id"`
		ContestID *int   `json:"contest_id"`
	}
	if err := parseRequest(r, &args); err != nil {
		statusError(w, err)
		return
	}

	problem, err := s.base.Problem(r.Context(), args.ProblemID)
	if err != nil {
		statusError(w, err)
		return
	}

	if !s.base.IsProblemVisible(user.UserBrief(r), problem) {
		errorData(w, "Problem is not visible", 401)
		return
	}

	lang := s.base.Language(args.Lang)
	if lang == nil {
		errorData(w, "Invalid language", 400)
		return
	}

	f, fh, err := r.FormFile("code")
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			errorData(w, "Missing `code` file with source code", 400)
			return
		}
		slog.WarnContext(r.Context(), "Could not open multipart file", slog.Any("err", err))
		errorData(w, "Could not open multipart file", 500)
		return
	}

	code, err := io.ReadAll(f)
	if err != nil {
		slog.WarnContext(r.Context(), "Could not read source code", slog.Any("err", err))
		errorData(w, "Could not read source code", 500)
		return
	}

	var extraCode []byte
	var extraCodeFilename string
	if problem.TaskType == kilonova.TaskTypeAI {
		f, fh, err := r.FormFile("extra_code")
		if err == nil {
			extraCodeFilename = fh.Filename
			extraCode, err = io.ReadAll(f)
			if err != nil {
				slog.WarnContext(r.Context(), "Could not read extra code", slog.Any("err", err))
				errorData(w, "Could not read extra code", 500)
				return
			}
		}
	}

	id, err := s.base.CreateSubmission(context.WithoutCancel(r.Context()), user.UserFull(r), problem, code, fh.Filename, lang, args.ContestID, false, extraCode, extraCodeFilename)
	if err != nil {
		statusError(w, err)
		return
	}

	returnData(w, id)
}

type SubmissionCreateInput struct {
	RawBody huma.MultipartFormFiles[struct {
		Language string        `form:"language" required:"true"`
		Code     huma.FormFile `form:"code" required:"true"`
		// Currently, ExtraCode is meant only for AI problems
		ExtraCode huma.FormFile `form:"extra_code" required:"false"`
		ContestID int           `form:"contest_id"`
	}]
}

type SubmissionCreateOutput struct {
	Body int
}

func (s *API) createSubmissionV2(ctx context.Context, args *SubmissionCreateInput) (*SubmissionCreateOutput, error) {
	data := args.RawBody.Data()
	defer data.Code.Close()

	lang := s.base.Language(data.Language)
	if lang == nil {
		return nil, huma.Error400BadRequest("Invalid language")
	}

	code, err := io.ReadAll(data.Code)
	if err != nil {
		slog.WarnContext(ctx, "Could not read source code", slog.Any("err", err))
		return nil, huma.Error500InternalServerError("Could not read source code", err)
	}

	if data.ExtraCode.IsSet && util.ProblemContext(ctx).TaskType != kilonova.TaskTypeAI {
		return nil, huma.Error400BadRequest("Extra code is only allowed for AI tasks")
	}
	var extraCode []byte
	if data.ExtraCode.IsSet {
		extraCode, err = io.ReadAll(data.ExtraCode)
		if err != nil {
			slog.WarnContext(ctx, "Could not read extra code", slog.Any("err", err))
			return nil, huma.Error500InternalServerError("Could not read extra code", err)
		}
	}

	var cid *int
	if data.ContestID > 0 {
		cid = &data.ContestID
	}

	id, err := s.base.CreateSubmission(context.WithoutCancel(ctx), user.UserFullContext(ctx), util.ProblemContext(ctx), code, data.Code.Filename, lang, cid, false, extraCode, data.ExtraCode.Filename)
	if err != nil {
		return nil, huma.Error500InternalServerError("Could not create submission", err)
	}

	return &SubmissionCreateOutput{id}, nil
}

type SubmissionGetInput struct {
	SubmissionID int `path:"subID"`
}

type SubmissionGetOutput struct {
	Body *sudoapi.FullSubmission
}

// submissionGet returns a submission based on an ID
func (s *API) submissionGet(ctx context.Context, args *SubmissionGetInput) (*SubmissionGetOutput, error) {
	sub, err := s.fullSubmission(ctx, args.SubmissionID, user.UserBriefContext(ctx), true)
	if err != nil {
		return nil, huma.Error500InternalServerError("Could not get submission", err)
	}

	return &SubmissionGetOutput{sub}, nil
}
