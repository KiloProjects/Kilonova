package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/stretchr/testify/require"
)

// The runs themselves are tested in api and eval/customrun; without a grader, a form that was read ends in 503.
func TestExecutions(t *testing.T) {
	s := newSite(t, "kn_web_executions")
	post := func(userID int, path string, fields map[string]string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for name, value := range fields {
			require.NoError(t, form.WriteField(name, value))
		}
		require.NoError(t, form.Close())
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, s.Login(r, userID))
		return w
	}
	alone := map[string]string{"language": "cpp17", "source": "x", "input": "", "time_limit": "1", "memory_limit": "1024"}
	inProblem := map[string]string{"language": "cpp17", "source": "x", "input": "", "problem_id": "1"}

	for _, uid := range []int{alice, editor} {
		require.Equal(t, http.StatusForbidden, s.do(uid, http.MethodGet, "/executions", nil).Code)
		require.Equal(t, http.StatusForbidden, post(uid, "/executions", inProblem).Code)
	}
	require.Contains(t, s.page(admin, "/executions"), "alert-yellow")
	require.Equal(t, http.StatusBadRequest, post(admin, "/executions", alone).Code)

	s.SetFlag(flags.CustomRunsEnabled, true)
	require.NotContains(t, s.page(admin, "/executions"), "alert-yellow")
	require.Equal(t, http.StatusServiceUnavailable, post(admin, "/executions", alone).Code)
	require.Equal(t, http.StatusServiceUnavailable, post(admin, "/executions", inProblem).Code)
	gone := s.do(admin, http.MethodGet, "/executions/none", nil)
	require.Equal(t, http.StatusOK, gone.Code, "an error would not be swapped in, and the page would go on polling")
	require.Contains(t, gone.Body.String(), `id="execution"`)
	require.NotContains(t, gone.Body.String(), "hx-trigger")

	// On the whitelist: the page without what is only for admins, and still the rules of sudoapi.
	s.SetFlag(flags.CustomRunsPageUsers, []string{"Alice"})
	require.Equal(t, http.StatusForbidden, s.do(editor, http.MethodGet, "/executions", nil).Code)
	adminOnly := []string{`href="/admin/settings"`, `name="manager"`, "inputs++", `value="lean"`}
	adminPage, alicePage := s.page(admin, "/executions"), s.page(alice, "/executions")
	for _, part := range adminOnly {
		require.Contains(t, adminPage, part)
		require.NotContains(t, alicePage, part)
	}
	require.Contains(t, alicePage, `value="cpp17"`)
	require.Equal(t, http.StatusServiceUnavailable, post(alice, "/executions", alone).Code)
	require.Equal(t, http.StatusOK, s.do(alice, http.MethodGet, "/executions/none", nil).Code)

	require.Equal(t, http.StatusNotFound, post(admin, "/executions", map[string]string{"problem_id": "99"}).Code)
	require.Equal(t, http.StatusBadRequest, post(admin, "/executions", map[string]string{"source": "x"}).Code)
}
