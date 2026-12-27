package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEditPagesOfUnknownIDs(t *testing.T) {
	s := newSite(t, "kn_web_pbedit")
	s.Exec(`INSERT INTO tests (id, score, problem_id, visible_id) VALUES (1, 10, 1, 1), (2, 10, 2, 1);
		INSERT INTO subtasks (id, score, problem_id, visible_id) VALUES (1, 10, 1, 1), (2, 10, 2, 1)`)
	get := func(status int, path string) {
		t.Helper()
		require.Equal(t, status, s.do(editor, http.MethodGet, "/problems/1/edit/"+path, nil).Code, path)
	}
	for _, kind := range []string{"test", "subtasks"} {
		get(200, kind+"/1")
		get(404, kind+"/2") // another problem's
		get(404, kind+"/99")
		get(400, kind+"/x")
	}
	s.BreakReads("tests")
	s.BreakReads("subtasks")
	get(500, "test/1")
	get(500, "subtasks/1")
}
