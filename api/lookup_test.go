package api

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

// fakeLLM runs during, then answers; the endpoints look up the target attachment after that.
type fakeLLM struct{ during func() }

func (f fakeLLM) TranscribeStatement(context.Context, io.Reader) (string, error) {
	f.during()
	return "text", nil
}

func (f fakeLLM) TranslateStatement(context.Context, string) (string, error) {
	f.during()
	return "text", nil
}

func TestLookupStatus(t *testing.T) {
	e := sudoapitest.New(t, "kn_api_lookups")
	e.Exec(`INSERT INTO attachments (name, data) VALUES ('statement-ro.md', 'x'), ('statement-ro.pdf', 'x');
		INSERT INTO problem_attachments_m2m (problem_id, attachment_id) SELECT 1, id FROM attachments;
		INSERT INTO tests (id, score, problem_id, visible_id) VALUES (1, 10, 1, 1)`)
	during := func() {}
	handler := New(e.Base, fakeLLM{func() { during() }}).HandlerV1()
	do := func(status int, method, path, body, want string) string {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, e.Login(r, sudoapitest.Admin))
		require.Equal(t, status, w.Code, "%s", w.Body)
		require.Contains(t, w.Body.String(), want)
		require.NotContains(t, w.Body.String(), "%!w")
		return w.Body.String()
	}

	do(404, "GET", "/tags/getByID?id=99", "", "tag not found")
	do(404, "GET", "/blogPosts/bySlug?slug=x", "", "blog post not found")
	do(404, "POST", "/submissions/submit", `{"problem_id": 99}`, "problem not found")

	const subtask = `{"visible_id": 1, "score": 10, "tests": [1]}`
	do(200, "POST", "/problem/1/update/addSubTask", subtask, "")
	do(400, "POST", "/problem/1/update/addSubTask", subtask, "already exists")
	do(400, "POST", "/problem/1/update/addSubTask", `{"visible_id": 5, "score": 10, "tests": [1, 99]}`, "does not exist")
	do(400, "POST", "/problem/2/update/addSubTask", `{"visible_id": 5, "score": 10, "tests": [1]}`, "does not belong")
	do(400, "POST", "/problem/1/update/updateSubTask", `{"subtask_id": 1, "score": 10, "tests": [99]}`, "does not exist")
	require.Equal(t, 1, e.Count("subtasks"))
	e.BreakReads("subtasks")
	do(500, "POST", "/problem/1/update/addSubTask", strings.Replace(subtask, "1", "2", 1), "Couldn't check for an existing subtask")
	do(500, "POST", "/problem/1/update/updateSubTask", `{"subtask_id": 1}`, "Couldn't get subtask")
	require.Equal(t, 1, e.Count("subtasks_real"), "a failed lookup must not create a subtask")

	during = func() { e.Exec("ALTER TABLE attachments RENAME COLUMN execable TO moved") }
	for path, body := range map[string]string{"translateStatement": "", "transcribeStatement": `{"filename": "statement-ro.pdf"}`} {
		do(500, "POST", "/problem/1/update/"+path, body, "couldn't get attachment")
		require.Equal(t, 2, e.Count("attachments"))
		e.Exec("ALTER TABLE attachments RENAME COLUMN moved TO execable")
	}
	during = func() {}
	e.Exec("ALTER TABLE attachments ADD CONSTRAINT refuse CHECK (name <> 'statement-en-llm.md')")
	body := do(500, "POST", "/problem/1/update/translateStatement", "", "couldn't create attachment")
	require.NotContains(t, body, "success", "one answer only")
	e.Exec("ALTER TABLE attachments DROP CONSTRAINT refuse")
	do(200, "POST", "/problem/1/update/translateStatement", "", "Created translation")
	do(200, "POST", "/problem/1/update/translateStatement", "", "Updated translation")
	do(200, "POST", "/problem/1/update/transcribeStatement", `{"filename": "statement-ro.pdf"}`, "Created transcription")
}

func TestDonationUser(t *testing.T) {
	e := sudoapitest.New(t, "kn_api_donation")
	handler := New(e.Base, nil).HandlerV1()
	sid := e.Session(sudoapitest.Admin)
	donate := func(username string) int {
		t.Helper()
		body := `{"username": "` + username + `", "amount": 5, "currency": "EUR", "source": "other", "type": "onetime"}`
		r := httptest.NewRequestWithContext(e.Ctx(), "POST", "/admin/addDonation", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", sid)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}

	require.Equal(t, 200, donate("alice"))
	require.Equal(t, 1, e.Count("donations WHERE user_id = $1", sudoapitest.Alice))
	require.Equal(t, 200, donate("Someone Else"))
	require.Equal(t, 1, e.Count("donations WHERE user_id IS NULL AND real_name = 'Someone Else'"))

	e.BreakReads("users") // the admin's session is cached by now
	require.Equal(t, 500, donate("alice"))
	require.Equal(t, 2, e.Count("donations"), "a failed lookup must not record the account as a name")
}
