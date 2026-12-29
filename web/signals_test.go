package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

const visitor, alice, bob, editor, admin = 0, sudoapitest.Alice, sudoapitest.Bob, sudoapitest.Editor, sudoapitest.Admin

type site struct {
	*sudoapitest.Env
	handler http.Handler
}

func newSite(t *testing.T, schema string) site {
	t.Parallel()
	e := sudoapitest.New(t, schema)
	return site{e, NewWeb(e.Base, nil).Handler()}
}

func (s site) do(userID int, method, path string, form url.Values) *httptest.ResponseRecorder {
	s.Helper()
	r := httptest.NewRequestWithContext(s.Context(), method, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, s.Login(r, userID))
	return w
}

func (s site) page(userID int, path string) string {
	s.Helper()
	w := s.do(userID, http.MethodGet, path, nil)
	require.Equal(s, http.StatusOK, w.Code, path)
	return w.Body.String()
}

// contest makes contest 1, with problem 1 and alice registered.
func (s site) contest(end string) {
	s.Helper()
	s.Exec(`INSERT INTO contests (id, name, start_time, end_time, type, visible) VALUES (1, 'Cup', NOW() - interval '2 hours', NOW() + $1::text::interval, 'official', true)
		ON CONFLICT (id) DO UPDATE SET end_time = EXCLUDED.end_time`, end)
	s.Exec("INSERT INTO contest_problems (contest_id, problem_id) SELECT 1, 1 WHERE NOT EXISTS (SELECT 1 FROM contest_problems)")
	s.Exec("INSERT INTO contest_registrations (user_id, contest_id) SELECT 3, 1 WHERE NOT EXISTS (SELECT 1 FROM contest_registrations)")
}

func TestActivity(t *testing.T) {
	s := newSite(t, "kn_web_activity")
	report := func(userID int, path, seconds string) int {
		return s.do(userID, http.MethodPost, path, url.Values{"seconds": {seconds}, "first_viewed_at": {"2020-01-01"}}).Code
	}
	const path, script = "/problems/1/activity", `data-url="/problems/1/activity"`

	require.NotContains(t, s.page(alice, "/problems/1"), script, "collection disabled")
	require.Equal(t, http.StatusPreconditionFailed, report(alice, path, "0"))
	s.SetFlag(flags.SignalsEnabled, true)

	require.Contains(t, s.page(alice, "/problems/1"), script)
	require.Zero(t, s.Count("problem_views"), "loading the page is not a view")
	for _, uid := range []int{visitor, editor, admin} {
		require.NotContains(t, s.page(uid, "/problems/1"), script)
	}
	require.Equal(t, http.StatusUnauthorized, report(visitor, path, "0"))
	require.Equal(t, http.StatusNoContent, report(editor, path, "0"))
	require.Zero(t, s.Count("problem_views"))

	require.Equal(t, http.StatusNoContent, report(alice, path, "0"))
	require.Equal(t, 1, s.Count("problem_views WHERE first_viewed_at > NOW() - interval '1 minute' AND focused_seconds = 0"))
	s.Exec("UPDATE problem_views SET first_viewed_at = NOW() - interval '1 day'")
	report(alice, path, "86400")
	require.Equal(t, 1, s.Count("problem_views WHERE focused_seconds = 120"), "clamped")
	report(alice, path, "60") // a second tab, moments later
	require.Equal(t, 1, s.Count("problem_views WHERE focused_seconds BETWEEN 120 AND 125"))

	s.Submit(bob, 1, 100)
	require.NotContains(t, s.page(bob, "/problems/1"), script, "solver")
	require.NoError(t, s.Base.SetActivityOptOut(t.Context(), alice, true))
	require.NotContains(t, s.page(alice, "/problems/1"), script, "objected")

	s.Exec("DROP TABLE problem_views")
	require.NoError(t, s.Base.SetActivityOptOut(t.Context(), alice, false))
	require.Equal(t, http.StatusNoContent, report(alice, path, "0"), "a storage error is not the user's problem")
}

func TestActivityInContest(t *testing.T) {
	s := newSite(t, "kn_web_contest")
	s.SetFlag(flags.SignalsEnabled, true)
	s.contest("1 hour")
	s.Exec("INSERT INTO attachments (id, visible, private, name, data) VALUES (1, true, false, 'statement-en.md', 'x'), (2, true, false, 'statement-en-editorial.md', 'x')")
	s.Exec("INSERT INTO problem_attachments_m2m (problem_id, attachment_id) VALUES (1, 1), (1, 2)")

	const path = "/contests/1/problems/1"
	body := s.page(alice, path+"?var=en-md-editorial")
	require.Contains(t, body, `data-url="/contests/1/problems/1/activity" data-first-view-only=""`)
	require.Zero(t, s.Count("problem_reveals"))

	report := func() {
		w := s.do(alice, http.MethodPost, path+"/activity", url.Values{"seconds": {"600"}})
		require.Equal(t, http.StatusNoContent, w.Code)
	}
	report()
	s.Exec("UPDATE problem_views SET first_viewed_at = NOW() - interval '1 day'")
	report()
	require.Equal(t, 1, s.Count("problem_views WHERE focused_seconds = 0"))

	s.contest("-1 minute")
	require.NotContains(t, s.page(alice, path+"?var=en-md-editorial"), `data-first-view-only="`)
	require.Equal(t, 1, s.Count("problem_reveals WHERE kind = 'editorial'"))
	report()
	require.Equal(t, 1, s.Count("problem_views WHERE focused_seconds = 120"), "upsolving counts")
}

func TestEditorialReveal(t *testing.T) {
	s := newSite(t, "kn_web_editorial")
	s.SetFlag(flags.SignalsEnabled, true)
	s.Exec("INSERT INTO attachments (id, visible, private, name, data) VALUES (1, true, false, 'statement-en.md', 'x'), (2, true, false, 'statement-en-editorial.md', 'x')")
	s.Exec("INSERT INTO problem_attachments_m2m (problem_id, attachment_id) VALUES (1, 1), (1, 2)")
	s.Submit(alice, 1, 40)
	s.Submit(bob, 1, 100)

	s.page(alice, "/problems/1")
	require.Zero(t, s.Count("problem_reveals"))
	s.page(alice, "/problems/1?var=en-md-editorial")
	s.page(bob, "/problems/1?var=en-md-editorial")
	s.page(visitor, "/problems/1?var=en-md-editorial")
	require.Equal(t, 1, s.Count("problem_reveals"))
	s.Exec("UPDATE problem_reveals SET revealed_at = '2026-01-01'")
	s.page(alice, "/problems/1?var=en-md-editorial")
	require.Equal(t, 1, s.Count("problem_reveals WHERE user_id = 3 AND kind = 'editorial' AND revealed_at = '2026-01-01'"))
}

func TestProblemTags(t *testing.T) {
	s := newSite(t, "kn_web_tags")
	s.SetFlag(flags.SignalsEnabled, true)
	s.Exec("INSERT INTO tags (id, name, type) VALUES (1, 'dynamic programming', 'method'), (2, 'Ana', 'author')")
	s.Exec("INSERT INTO problem_tags (problem_id, tag_id) VALUES (1, 1), (1, 2)")
	s.Submit(bob, 1, 100)

	for _, uid := range []int{visitor, alice} {
		body := s.page(uid, "/problems/1")
		require.NotContains(t, body, "dynamic programming")
		require.Contains(t, body, "Ana")
	}
	require.Contains(t, s.page(bob, "/problems/1"), "dynamic programming")
	for uid, reveals := range map[int]int{visitor: 0, bob: 0, editor: 0} {
		w := s.do(uid, http.MethodPost, "/problems/1/tags", nil)
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), "dynamic programming")
		require.Equal(t, reveals, s.Count("problem_reveals"))
	}
	require.Contains(t, s.do(alice, http.MethodPost, "/problems/1/tags", nil).Body.String(), "dynamic programming")
	require.Equal(t, 1, s.Count("problem_reveals WHERE user_id = 3 AND kind = 'tags'"))
}

func TestFollowExternalResource(t *testing.T) {
	s := newSite(t, "kn_web_resource")
	s.SetFlag(flags.SignalsEnabled, true)
	s.Exec(`INSERT INTO external_resources (id, name, url, type, problem_id, accepted, visible, language) VALUES
		(1, 'ok', 'https://x.test/a', 'editorial', 1, true, true, 'en'), (2, 'other', 'https://x.test/b', 'editorial', 2, true, true, 'en'), (3, 'new', 'https://x.test/c', 'editorial', 1, false, false, 'en')`)
	follow := func(uid int, id string) *httptest.ResponseRecorder {
		return s.do(uid, http.MethodGet, "/problems/1/externalResources/"+id+"/go", nil)
	}
	require.Contains(t, s.page(visitor, "/problems/1"), `href="https://x.test/a?`)
	require.Contains(t, s.page(alice, "/problems/1"), `href="/problems/1/externalResources/1/go"`)
	require.Equal(t, http.StatusNotFound, follow(alice, "2").Code, "another problem's")
	require.Equal(t, http.StatusNotFound, follow(alice, "3").Code, "not accepted")
	require.Zero(t, s.Count("problem_reveals"))

	w := follow(alice, "1")
	require.Equal(t, http.StatusFound, w.Code)
	require.True(t, strings.HasPrefix(w.Header().Get("Location"), "https://x.test/a?utm_campaign="))
	require.Equal(t, 1, s.Count("problem_reveals WHERE user_id = 3 AND kind = 'resource'"))

	s.Exec("DROP TABLE problem_reveals")
	require.Equal(t, http.StatusFound, follow(alice, "1").Code)
}

func TestSolutionReveal(t *testing.T) {
	s := newSite(t, "kn_web_solution")
	s.SetFlag(flags.SignalsEnabled, true)
	full, partial, own := s.Submit(bob, 1, 100), s.Submit(bob, 1, 60), s.Submit(alice, 1, 40)
	path := func(id int) string { return "/submissions/" + string(rune('0'+id)) }
	const code = `class="chroma"`
	require.NotContains(t, s.page(alice, path(full)), code)
	require.Zero(t, s.Count("problem_reveals"), "the page only offers to show the code")
	require.Contains(t, s.page(alice, path(full)+"?forceCode=1"), code)
	s.Exec("DELETE FROM problem_reveals")
	for _, suffix := range []string{"?forceCode=1", "/download"} {
		for _, id := range []int{partial, own} {
			s.page(alice, path(id)+suffix)
		}
		s.page(bob, path(full)+suffix)
		require.Zero(t, s.Count("problem_reveals"))
		s.page(alice, path(full)+suffix)
		require.Equal(t, 1, s.Count("problem_reveals WHERE user_id = 3 AND kind = 'solution'"))
		s.Exec("DELETE FROM problem_reveals")
	}
}

func TestDifficultyVote(t *testing.T) {
	s := newSite(t, "kn_web_votes")
	const page, path, marker = "/problems/1", "/problems/1/difficultyVote", `data-flashname="difficulty_vote"`
	offered := func(uid int) bool { return strings.Contains(s.page(uid, page), marker) }
	vote := func(uid int, kv ...string) *httptest.ResponseRecorder {
		form := url.Values{}
		for i := 0; i < len(kv); i += 2 {
			form.Set(kv[i], kv[i+1])
		}
		return s.do(uid, http.MethodPost, path, form)
	}

	s.Submit(alice, 1, 100)
	require.False(t, offered(alice), "votes disabled")
	require.Equal(t, http.StatusPreconditionFailed, vote(alice, "answer", "1").Code)
	s.SetFlag(flags.SignalsVotes, true) // feature.signals.enabled stays off

	require.NoError(t, s.Base.SetActivityOptOut(t.Context(), alice, true))
	require.True(t, offered(alice), "solved, though they objected to activity data")
	s.Submit(admin, 1, 100)
	s.Submit(editor, 1, 100)
	for _, uid := range []int{visitor, admin, editor, bob} {
		require.False(t, offered(uid))
	}

	// A real attempt is three evaluated submissions that compiled.
	s.Submit(bob, 1, 20)
	s.Submit(bob, 1, 45)
	id := s.Submit(bob, 1, 0)
	s.Exec("UPDATE submissions SET compile_error = true WHERE id = $1", id)
	require.False(t, offered(bob))
	require.Equal(t, http.StatusForbidden, vote(bob, "answer", "1").Code)
	s.Submit(bob, 1, 30)
	body := s.page(bob, page)
	require.Contains(t, body, marker)
	require.NotContains(t, body, "used_help")
	require.Equal(t, http.StatusOK, vote(bob, "answer", "1", "used_help", "true").Code)
	require.Equal(t, 1, s.Count("difficulty_votes WHERE user_id = 4 AND answer = 1 AND used_help IS NULL AND NOT solved"))
	require.Equal(t, http.StatusBadRequest, vote(bob, "versus_2", "1").Code)

	for _, bad := range [][]string{{}, {"answer", "2"}, {"answer", "harder"}, {"answer", "1", "used_help", "x"},
		{"versus_x", "1"}, {"versus_2", "1"}, {"versus_1", "1"}, {"used_help", "true"}, {"answer", "", "used_help", "true"},
		{"answer", "1", "versus_2", "1"}} {
		require.Equal(t, http.StatusBadRequest, vote(alice, bad...).Code, "%v", bad)
	}
	require.Zero(t, s.Count("difficulty_votes WHERE user_id = 3"))

	require.Equal(t, http.StatusOK, vote(alice, "answer", "-1", "used_help", "false").Code)
	w := vote(alice, "answer", "0")
	require.Contains(t, w.Body.String(), `name="answer" value="0" checked`)
	require.NotContains(t, w.Body.String(), marker, "the fragment is the panel's content only")
	require.Equal(t, 1, s.Count("difficulty_votes WHERE user_id = 3 AND answer = 0 AND used_help IS NULL AND solved"))

	require.NotContains(t, s.page(alice, page), "versus")
	s.Submit(alice, 2, 100)
	require.Contains(t, s.page(alice, page), `name="versus_2" value="" checked`)
	body = vote(alice, "answer", "1", "used_help", "true", "versus_2", "1").Body.String()
	for _, checked := range []string{`name="answer" value="1" checked`, `name="used_help" value="true" checked`, `name="versus_2" value="1" checked`} {
		require.Contains(t, body, checked, "saved together")
	}

	require.Equal(t, http.StatusOK, vote(alice, "answer", "").Code)
	require.Zero(t, s.Count("difficulty_votes WHERE user_id = 3 AND versus_problem_id IS NULL"))
	require.Equal(t, 1, s.Count("difficulty_votes WHERE user_id = 3 AND versus_problem_id = 2"), "not in the form, so left alone")
	require.Equal(t, http.StatusOK, vote(alice, "answer", "", "used_help", "", "versus_2", "").Code)
	require.Zero(t, s.Count("difficulty_votes WHERE user_id = 3"))
	require.Equal(t, 1, s.Count("difficulty_votes WHERE user_id = 4"))

	// Alice compares 1 with 2, then a re-evaluation takes her full score on 2 away.
	require.Equal(t, http.StatusOK, vote(alice, "versus_2", "1").Code)
	s.Exec("UPDATE submissions SET score = 90 WHERE user_id = 3 AND problem_id = 2")
	require.Contains(t, s.page(alice, page), `name="versus_2" value="1" checked disabled`)
	require.Equal(t, http.StatusBadRequest, vote(alice, "versus_2", "0").Code)
	require.Equal(t, http.StatusOK, vote(alice, "versus_2", "").Code)
	require.Zero(t, s.Count("difficulty_votes WHERE user_id = 3"))

	require.Equal(t, http.StatusUnauthorized, vote(visitor, "answer", "1").Code, "session ended")

	s.contest("-1 minute")
	require.NotContains(t, s.page(alice, "/contests/1/problems/1"), marker)
}

// The panel can stop being offered between storing an answer and rendering the panel again.
func TestDifficultyNoLongerOffered(t *testing.T) {
	s := newSite(t, "kn_web_unoffered")
	pb, err := s.Base.Problem(t.Context(), 1)
	require.NoError(t, err)
	r := s.Login(httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil), visitor)
	w := httptest.NewRecorder()
	NewWeb(s.Base, nil).difficultyFragment(w, r.WithContext(context.WithValue(r.Context(), util.ProblemKey, pb)), nil)
	require.Equal(t, http.StatusNoContent, w.Code)
	require.Contains(t, w.Header().Get("HX-Trigger"), "Saved")
}

func TestToastHeaderIsASCII(t *testing.T) {
	const message = "Să răspunzi și cât 😀"
	w := httptest.NewRecorder()
	htmxErrorToast(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil), message)
	header := w.Header().Get("HX-Trigger")
	for _, b := range []byte(header) {
		require.Less(t, b, byte(0x80), header)
	}
	var got struct{ ShowToast htmxShowToast }
	require.NoError(t, json.Unmarshal([]byte(header), &got))
	require.Equal(t, message, got.ShowToast.Message)
}

func TestActivitySettings(t *testing.T) {
	s := newSite(t, "kn_web_settings")
	s.SetFlag(flags.SignalsEnabled, true)
	pb, err := s.Base.Problem(t.Context(), 1)
	require.NoError(t, err)
	for _, uid := range []int{alice, bob} {
		u, err := s.Base.UserFull(t.Context(), uid)
		require.NoError(t, err)
		s.Base.ReportActivity(t.Context(), u, pb, 0)
		s.Base.RecordReveal(t.Context(), u, pb, signals.KindTags)
		s.Exec("INSERT INTO difficulty_votes (user_id, problem_id, answer, solved) VALUES ($1, 1, 1, true)", uid)
	}
	export := func() (e signals.Export) {
		require.NoError(t, json.Unmarshal([]byte(s.page(alice, "/settings/activity.json")), &e))
		return e
	}
	e := export()
	require.Len(t, e.Problems, 1)
	require.WithinDuration(t, time.Now(), *e.Problems[0].FirstViewedAt, time.Minute)
	require.Len(t, e.Problems[0].Reveals, 1)
	require.Len(t, e.Answers, 1)

	require.Equal(t, http.StatusTemporaryRedirect, s.do(visitor, http.MethodGet, "/settings/activity.json", nil).Code)
	for _, path := range []string{"/settings/activity", "/settings/difficultyAnswers/delete", "/settings/integrations/x/revoke"} {
		w := s.do(visitor, http.MethodPost, path, url.Values{"opt_out": {"true"}})
		require.Equal(t, http.StatusUnauthorized, w.Code, path)
		require.Contains(t, w.Body.String(), "nothing was saved")
	}

	const checked = `name="opt_out" value="true" checked`
	require.NotContains(t, s.page(alice, "/settings"), checked)
	// One session throughout: the setting must not wait for the cached user to expire.
	sid := s.Session(alice)
	withSession := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "kn-sessionid", Value: sid})
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, s.Login(r, visitor))
		return w
	}
	require.NotContains(t, withSession(http.MethodGet, "/settings", nil).Body.String(), checked)
	require.Equal(t, http.StatusSeeOther, withSession(http.MethodPost, "/settings/activity", url.Values{"opt_out": {"true"}, "user_id": {"4"}}).Code)
	require.Contains(t, withSession(http.MethodGet, "/settings", nil).Body.String(), checked)
	require.Equal(t, 1, s.Count("problem_views WHERE user_id = 4"), "only the caller is affected")
	require.Equal(t, 1, s.Count("problem_views"))
	e = export()
	require.Empty(t, e.Problems)
	require.Len(t, e.Answers, 1)

	// Works with feature.signals.votes off, as it is here.
	require.Equal(t, http.StatusSeeOther, s.do(alice, http.MethodPost, "/settings/difficultyAnswers/delete", nil).Code)
	require.Equal(t, 1, s.Count("difficulty_votes"))
	require.Equal(t, 1, s.Count("difficulty_votes WHERE user_id = 4"))
}
