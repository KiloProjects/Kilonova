package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

func TestSubmissionSignals(t *testing.T) {
	e := sudoapitest.New(t, "kn_api_submission")
	e.SetFlag(flags.SignalsEnabled, true)
	a := New(e.Base, nil)
	full, partial, own := e.Submit(sudoapitest.Bob, 1, 100), e.Submit(sudoapitest.Bob, 2, 60), e.Submit(sudoapitest.Alice, 3, 100)
	e.Exec("DELETE FROM max_scores WHERE user_id = 3") // or the guard on solvers would hide a mistake

	// Both APIs, by cookie or token.
	get := func(v2 bool, subID, userID int, token bool) {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/submissions/getByID?id="+strconv.Itoa(subID), nil)
		handler := a.HandlerV1()
		if v2 {
			r = httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/submissions/%d", subID), nil)
			handler = a.HandlerV2()
		}
		if token {
			r.Header.Set("Authorization", e.Session(userID))
			userID = 0
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, e.Login(r, userID))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "code_size")
	}
	for _, v2 := range []bool{false, true} {
		get(v2, partial, sudoapitest.Alice, false)
		get(v2, own, sudoapitest.Alice, false)
		get(v2, full, sudoapitest.Alice, true)
		require.Zero(t, e.Count("problem_reveals"))
		get(v2, full, sudoapitest.Alice, false)
		require.Equal(t, 1, e.Count("problem_reveals WHERE user_id = 3 AND problem_id = 1 AND kind = 'solution'"))
		e.Exec("DELETE FROM problem_reveals")
	}
}

func TestArchiveReveals(t *testing.T) {
	e := sudoapitest.New(t, "kn_api_archive")
	e.SetFlag(flags.SignalsEnabled, true)
	e.Exec("INSERT INTO tags (id, name, type) VALUES (1, 'dp', 'method'), (2, 'Ana', 'author')")
	e.Exec("INSERT INTO problem_tags (problem_id, tag_id) VALUES (1, 1), (1, 2)")
	e.Exec("INSERT INTO attachments (id, visible, private, name, data) VALUES (1, true, false, 'statement-en-editorial.md', 'x')")
	e.Exec("INSERT INTO problem_attachments_m2m (problem_id, attachment_id) VALUES (1, 1)")
	e.Submit(sudoapitest.Editor, 1, 60)
	handler := NewAssets(e.Base).AssetsRouter()

	download := func(userID int, options string, want ...string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, e.Login(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/problem/1/problemArchive?license_ack=true"+options, nil), userID))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "PK", w.Body.String()[:2])
		require.Equal(t, len(want), e.Count("problem_reveals"), "%v", want)
		for _, kind := range want {
			require.Equal(t, 1, e.Count("problem_reveals WHERE user_id = $1 AND kind = $2", userID, kind), kind)
		}
		e.Exec("DELETE FROM problem_reveals")
	}
	const all = "&attachments=true&details=true&tags=true&editors=true&submissions=true"
	download(sudoapitest.Alice, "&details=true&editors=true")
	download(sudoapitest.Alice, "&submissions=true") // the author only has 60 points
	download(sudoapitest.Alice, "&tags=true", "tags")
	e.Submit(sudoapitest.Editor, 1, 100)
	download(sudoapitest.Alice, all, "tags", "editorial", "solution")
	download(sudoapitest.Editor, all)
	e.Exec("DELETE FROM problem_tags WHERE tag_id = 1")
	download(sudoapitest.Alice, "&tags=true") // author tags are public
}
