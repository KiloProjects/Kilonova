package web

import (
	"net/http"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/stretchr/testify/require"
)

func TestCancelSubmission(t *testing.T) {
	s := newSite(t, "kn_web_cancel")
	// 1 was being evaluated, 2 has old results and waits to be evaluated again.
	s.Exec(`INSERT INTO submissions (id, user_id, problem_id, language, status, score) VALUES (1, 3, 1, 'cpp17', 'working', 0), (2, 3, 1, 'cpp17', 'reevaling', 70);
		INSERT INTO submission_tests (submission_id, visible_id, score, done, percentage, verdict) VALUES (1, 1, 50, true, 100, 'ok'), (1, 2, 50, false, 0, ''), (2, 1, 100, true, 70, 'ok');
		INSERT INTO submission_subtasks (submission_id, user_id, problem_id, visible_id, digit_precision, score) VALUES (1, 3, 1, 1, 0, 100)`)

	cancel := func(userID int, sub string) int {
		return s.do(userID, http.MethodPost, "/submissions/"+sub+"/cancel", nil).Code
	}
	for _, uid := range []int{visitor, alice, editor} {
		require.Equal(t, http.StatusForbidden, cancel(uid, "1"))
	}
	require.Equal(t, 1, s.Count("submissions WHERE status = 'working'"))

	require.Equal(t, http.StatusOK, cancel(admin, "1"))
	require.Equal(t, 1, s.Count("submissions WHERE id = 1 AND status = 'finished' AND score = 0 AND icpc_verdict = $1", kilonova.CancelledVerdict))
	require.Equal(t, 1, s.Count("submission_tests WHERE submission_id = 1 AND done AND NOT skipped AND verdict = 'ok'"), "finished tests stay")
	require.Equal(t, 1, s.Count("submission_tests WHERE submission_id = 1 AND done AND skipped AND verdict = 'translate:skipped'"))
	require.Equal(t, 1, s.Count("submission_subtasks WHERE final_percentage = 0"))
	require.Equal(t, http.StatusConflict, cancel(admin, "1"))

	require.Equal(t, http.StatusOK, cancel(admin, "2"))
	require.Equal(t, 1, s.Count("submissions WHERE id = 2 AND status = 'finished' AND score = 70 AND icpc_verdict IS NULL"))
}
