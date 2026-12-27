package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/davecgh/go-spew/spew"
	"github.com/shopspring/decimal"
)

// checkSubTaskTests makes sure that every test exists and belongs to the problem.
func (s *API) checkSubTaskTests(ctx context.Context, problemID int, testIDs []int) error {
	for _, id := range testIDs {
		test, err := s.base.Test(ctx, id)
		if errors.Is(err, kilonova.ErrNotFound) {
			return kilonova.Statusf(400, "One of the tests does not exist")
		} else if err != nil {
			return kilonova.Statusf(500, "couldn't check the subtask's tests")
		}
		if test.ProblemID != problemID {
			return kilonova.Statusf(400, "One of the tests does not belong to the same problem as subtask")
		}
	}
	return nil
}

func (s *API) createSubTask(w http.ResponseWriter, r *http.Request) {
	var args struct {
		VisibleID int   `json:"visible_id"`
		Score     int   `json:"score"`
		Tests     []int `json:"tests"`
	}
	if err := parseJSONBody(r, &args); err != nil {
		statusError(w, err)
		return
	}

	if _, err := s.base.ProblemSubTask(r.Context(), util.Problem(r).ID, args.VisibleID); err == nil {
		errorData(w, "SubTask with that ID already exists!", 400)
		return
	} else if !errors.Is(err, kilonova.ErrNotFound) {
		errorData(w, "Couldn't check for an existing subtask", 500)
		return
	}

	if len(args.Tests) == 0 {
		errorData(w, "No tests specified", 400)
		return
	}

	if err := s.checkSubTaskTests(r.Context(), util.Problem(r).ID, args.Tests); err != nil {
		statusError(w, err)
		return
	}

	stk := kilonova.SubTask{
		ProblemID: util.Problem(r).ID,
		VisibleID: args.VisibleID,
		Score:     decimal.NewFromInt(int64(args.Score)),
		Tests:     args.Tests,
	}

	if err := s.base.CreateSubTask(r.Context(), &stk); err != nil {
		statusError(w, err)
		return
	}
	returnData(w, stk.ID)
}

func (s *API) updateSubTask(w http.ResponseWriter, r *http.Request) {
	var args struct {
		SubTaskID *int     `json:"subtask_id"`
		NewID     *int     `json:"new_id"`
		Score     *float64 `json:"score"`
		Tests     []int    `json:"tests"`
	}
	if err := parseJSONBody(r, &args); err != nil {
		statusError(w, err)
		return
	}

	if args.SubTaskID == nil {
		errorData(w, "SubTask ID must not be empty", 400)
		return
	}

	stk, err := s.base.SubTask(r.Context(), *args.SubTaskID)
	if errors.Is(err, kilonova.ErrNotFound) {
		statusError(w, err)
		return
	} else if err != nil {
		errorData(w, "Couldn't get subtask", 500)
		return
	}
	if stk.ProblemID != util.Problem(r).ID {
		errorData(w, "SubTask does not belong to the problem", 400)
		return
	}

	var score *decimal.Decimal
	if args.Score != nil {
		score = new(decimal.NewFromFloat(*args.Score))
	}

	if err := s.base.UpdateSubTask(r.Context(), stk.ID, kilonova.SubTaskUpdate{
		VisibleID: args.NewID,
		Score:     score,
	}); err != nil {
		statusError(w, err)
		return
	}

	if args.Tests != nil {
		if err := s.checkSubTaskTests(r.Context(), stk.ProblemID, args.Tests); err != nil {
			statusError(w, err)
			return
		}

		if err := s.base.UpdateSubTaskTests(r.Context(), stk.ID, args.Tests); err != nil {
			statusError(w, err)
			return
		}
	}

	returnData(w, "Updated SubTask")
}

func (s *API) bulkDeleteSubTasks(w http.ResponseWriter, r *http.Request) {
	var removedSubTasks int
	var subtaskIDs []int
	if err := parseJSONBody(r, &subtaskIDs); err != nil {
		statusError(w, err)
		return
	}

	for _, id := range subtaskIDs {
		if stk, err := s.base.SubTask(r.Context(), id); err == nil {
			if stk.ProblemID != util.Problem(r).ID {
				continue
			}
			if err := s.base.DeleteSubTask(r.Context(), stk.ID); err == nil {
				removedSubTasks++
			}
		}
	}
	if removedSubTasks != len(subtaskIDs) {
		errorData(w, "Some SubTasks could not be deleted", 500)
		return
	}
	returnData(w, "Deleted selected subTasks")
}

func (s *API) bulkUpdateSubTaskScores(w http.ResponseWriter, r *http.Request) {
	var data map[int]decimal.Decimal
	var updatedSubTasks int

	if err := parseJSONBody(r, &data); err != nil {
		statusError(w, err)
		return
	}
	for k, v := range data {
		if stk, err := s.base.SubTask(r.Context(), k); err == nil {
			if stk.ProblemID != util.Problem(r).ID {
				continue
			}
			if err := s.base.UpdateSubTask(r.Context(), stk.ID, kilonova.SubTaskUpdate{Score: &v}); err == nil {
				updatedSubTasks++
			} else {
				spew.Dump(err)
			}
		} else {
			spew.Dump(stk, err)
		}
	}

	if updatedSubTasks != len(data) {
		errorData(w, "Some subTasks could not be updated", 500)
		return
	}
	returnData(w, "Updated all subTasks")
}
