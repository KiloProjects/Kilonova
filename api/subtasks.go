package api

import (
	"errors"
	"net/http"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/davecgh/go-spew/spew"
	"github.com/shopspring/decimal"
)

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

	realIDs := []int{}
	for _, id := range args.Tests {
		test, err := s.base.Test(r.Context(), id)
		if err != nil {
			continue
		}
		if test.ProblemID != util.Problem(r).ID {
			continue
		}
		realIDs = append(realIDs, test.ID)
	}

	stk := kilonova.SubTask{
		ProblemID: util.Problem(r).ID,
		VisibleID: args.VisibleID,
		Score:     decimal.NewFromInt(int64(args.Score)),
		Tests:     realIDs,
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
		newIDs := make([]int, 0, len(args.Tests))
		for _, id := range args.Tests {
			test, err := s.base.Test(r.Context(), id)
			if err != nil {
				errorData(w, "One of the tests does not exist", 400)
				return
			}
			if test.ProblemID != stk.ProblemID {
				errorData(w, "One of the tests does not belong to the same problem as subtask", 400)
				return
			}
			newIDs = append(newIDs, test.ID)
		}

		if err := s.base.UpdateSubTaskTests(r.Context(), stk.ID, newIDs); err != nil {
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
