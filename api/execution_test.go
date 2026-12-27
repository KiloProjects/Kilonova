package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// echoSandbox compiles everything and copies inputs to outputs. It keeps the last requests.
type echoSandbox struct {
	scratch eval.Scratch
	block   chan struct{} // if set, runs wait for it or for their context

	mu       sync.Mutex
	compiled map[string]string // file name to contents
	before   map[string]string // of the compilation before that
	ran      *eval.RunConfig
	users    int
}

func (s *echoSandbox) files(req *eval.Box3Request) map[string]string {
	files := make(map[string]string)
	for _, f := range req.InputFiles {
		r, _ := s.scratch.ReadFile(f.Identifier)
		data, _ := io.ReadAll(r)
		r.Close()
		files[path.Base(f.BoxPath)] = string(data)
	}
	return files
}

func (s *echoSandbox) respond(outputs map[string]string) (*eval.Box3Response, error) {
	resp := &eval.Box3Response{Stats: &eval.RunStats{}, Files: map[string]string{}}
	for name, data := range outputs {
		id, err := s.scratch.SaveFile(strings.NewReader(data))
		if err != nil {
			return nil, err
		}
		resp.Files[name] = id
	}
	return resp, nil
}

func (s *echoSandbox) RunBox3(ctx context.Context, req *eval.Box3Request, _ int64) (*eval.Box3Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files := s.files(req)
	if req.OutputFilePaths[0] == "/box/compilation.out" {
		s.before, s.compiled = s.compiled, files
		return s.respond(map[string]string{"/box/compilation.out": "", "/box/output": "binary"})
	}
	s.ran = req.RunConfig
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.respond(map[string]string{req.OutputFilePaths[0]: files["stdin"] + files["sum.in"]})
}

func (s *echoSandbox) RunMultibox3(_ context.Context, req *eval.Multibox3Request, _, _ int64) (*eval.Box3Response, []*eval.RunStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users = len(req.UserSandboxConfigs)
	users := make([]*eval.RunStats, s.users)
	for i := range users {
		users[i] = &eval.RunStats{Memory: i + 1}
	}
	resp, err := s.respond(map[string]string{"/box/verdict.out": "0.5", "/box/verdict.err": s.files(req.ManagerSandbox)["input.txt"]})
	return resp, users, err
}

func (s *echoSandbox) Close(context.Context) error { return nil }

// testLangs is a grader with these languages.
type testLangs map[string]language.GraderLang

func (l testLangs) Language(name string) language.GraderLang           { return l[name] }
func (l testLangs) Languages() map[string]language.GraderLang          { return l }
func (l testLangs) LanguageVersions(context.Context) map[string]string { return map[string]string{} }
func (l testLangs) LanguageFromFilename(name string) language.GraderLang {
	return map[string]language.GraderLang{".cpp": l["cpp17"], ".py": l["python3"], ".pas": l["pascal"]}[path.Ext(name)]
}

func TestExecutions(t *testing.T) {
	e := sudoapitest.New(t, "kn_api_executions")
	sc := scratch.New(afero.NewMemMapFs())
	sandbox := &echoSandbox{scratch: sc}
	discard := slog.New(slog.DiscardHandler)
	runner := dispatch.New(discard, dispatch.NewExecutor(sandbox, sc, dispatch.Cost{Slots: 4, MemoryKB: 4 << 20})).Runner(e.Base.DataStore(), nil)
	langs := testLangs{}
	for _, name := range []string{"cpp17", "cpp20", "python3", "pascal", "lean", "java", "outputOnly"} {
		langs[name] = language.Langs[name].GraderLang()
	}
	runs := customrun.New(e.Ctx(), runner, e.Base.DataStore(), discard, func() int { return 4 })
	e.Base.RegisterLanguageManager(langs)
	e.Exec(`UPDATE problems SET time_limit = 20, memory_limit = 65536, source_size = 1000, console_input = false;
		UPDATE problems SET task_type = 'communication', communication_num_processes = 2 WHERE id = 2;
		UPDATE problems SET visible = false WHERE id = 3;
		INSERT INTO problem_user_access (problem_id, user_id, access) VALUES (2, 2, 'editor');
		INSERT INTO attachments (id, visible, private, execable, name, data) VALUES
			(1, false, true, true, 'checker.cpp', 'checker'), (4, false, true, true, 'manager.cpp', 'private-manager'), (2, false, true, true, 'stub.cpp', 'stub'), (3, false, true, true, 'stub.h', 'header');
		INSERT INTO problem_attachments_m2m (problem_id, attachment_id) VALUES (1, 1), (2, 4), (2, 2), (2, 3);`)

	handler := New(e.Base, nil).HandlerV2()
	call := func(userID int, method, path, body string) (int, string) {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, e.Login(r, userID))
		return w.Code, w.Body.String()
	}
	created := func(userID int, path, body string) string {
		t.Helper()
		code, resp := call(userID, http.MethodPost, path, body)
		require.Equal(t, http.StatusAccepted, code, resp)
		var out struct{ ID string }
		require.NoError(t, json.Unmarshal([]byte(resp), &out))
		return "/executions/" + out.ID
	}
	finished := func(userID int, path string) (exec customrun.Execution) {
		t.Helper()
		require.Eventually(t, func() bool {
			code, resp := call(userID, http.MethodGet, path, "")
			require.Equal(t, http.StatusOK, code, resp)
			require.NoError(t, json.Unmarshal([]byte(resp), &exec))
			return exec.State != customrun.StateQueued && exec.State != customrun.StateCompiling && exec.State != customrun.StateRunning
		}, 5*time.Second, 5*time.Millisecond)
		return exec
	}
	const (
		alone    = "/executions"
		sum      = "/problems/1/executions"
		interact = "/problems/2/executions"

		simple  = `{"language":"cpp20","source":"x","time_limit":1,"memory_limit":65536,"inputs":["hello"]}`
		inPb    = `{"language":"cpp17","source":"x","inputs":["hello"]}`
		several = `{"language":"cpp17","source":"x","inputs":["a","b"]}`
	)
	with := func(extra string) string { return strings.TrimSuffix(simple, "}") + "," + extra + "}" }
	communication := with(`"communication":{"manager":{"name":"manager.cpp","source":"m"},"processes":3,"stdio":true}`)

	const (
		visitor = 0
		admin   = sudoapitest.Admin
		editor  = sudoapitest.Editor
		alice   = sudoapitest.Alice
	)
	refused := func(userID, want int, path, body string) {
		t.Helper()
		code, resp := call(userID, http.MethodPost, path, body)
		require.Equal(t, want, code, resp)
		require.NotContains(t, resp, "manager.cpp")
	}

	// Off by default, and without a grader.
	refused(admin, 400, alone, simple)
	refused(admin, 400, sum, inPb)
	e.SetFlag(flags.CustomRunsEnabled, true)
	refused(admin, 503, alone, simple)
	e.Base.RegisterCustomRuns(runs)

	// Who may create what.
	refused(visitor, 401, alone, simple)
	refused(visitor, 401, sum, inPb)
	refused(alice, 403, alone, communication)
	refused(editor, 403, alone, communication)
	refused(alice, 403, sum, inPb)
	refused(alice, 401, "/problems/3/executions", inPb)
	refused(alice, 400, alone, with(`"inputs":["a","b"]`))
	refused(editor, 400, sum, several)

	// Bad requests.
	refused(alice, 400, alone, strings.Replace(simple, "cpp20", "cobol", 1))
	refused(alice, 400, alone, strings.Replace(simple, "cpp20", "lean", 1))
	refused(alice, 400, alone, strings.Replace(simple, "cpp20", "outputOnly", 1))
	refused(alice, 400, alone, with(`"time_limit":20`))
	refused(alice, 400, alone, with(`"files":{"../lib.cpp":""}`))
	refused(alice, 400, alone, with(`"files":{"lib.pas":""}`))
	refused(alice, 400, alone, strings.Replace(with(`"files":{"lib.h":""}`), "cpp20", "python3", 1))
	refused(editor, 400, interact, strings.Replace(inPb, "cpp17", "python3", 1))
	for _, override := range []string{`"time_limit":1`, `"files":{}`, `"communication":null`} {
		refused(editor, 422, sum, strings.TrimSuffix(inPb, "}")+","+override+"}")
	}

	refused(alice, 400, alone, strings.Replace(with(`"filename":"../A.java"`), "cpp20", "java", 1))
	refused(editor, 400, sum, strings.Replace(inPb, `"x"`, `"`+strings.Repeat("x", 1001)+`"`, 1))

	// The published schema must allow what communication runs leave out.
	code, schema := call(visitor, http.MethodGet, "/openapi.json", "")
	require.Equal(t, 200, code)
	var doc struct {
		Components struct {
			Schemas map[string]struct{ Required []string }
		}
	}
	require.NoError(t, json.Unmarshal([]byte(schema), &doc))
	require.Contains(t, doc.Components.Schemas, "Result")
	require.Empty(t, doc.Components.Schemas["Result"].Required)

	// A standalone one, and who may read and cancel it.
	path := created(alice, alone, with(`"files":{"lib.cpp":"lib","lib.h":"header"}`))
	exec := finished(alice, path)
	require.Equal(t, customrun.StateFinished, exec.State, exec.Message)
	require.Equal(t, "hello", *exec.Results[0].Output)
	require.Equal(t, customrun.VerdictOK, exec.Results[0].Program.Verdict)
	require.Equal(t, map[string]string{"main.cpp": "x", "lib.cpp": "lib", "lib.h": "header"}, sandbox.compiled)
	require.Equal(t, 64, sandbox.ran.FileSizeLimit)
	for user, want := range map[int]int{visitor: 401, editor: 404, alice: 200, admin: 200} {
		code, resp := call(user, http.MethodGet, path, "")
		require.Equal(t, want, code, resp)
		if want == 200 {
			want = 204
		}
		code, resp = call(user, http.MethodDelete, path, "")
		require.Equal(t, want, code, resp)
	}
	code, _ = call(alice, http.MethodGet, "/executions/none", "")
	require.Equal(t, 404, code)

	// Two at once are refused, and cancelling makes room.
	sandbox.block = make(chan struct{})
	path = created(alice, alone, simple)
	refused(alice, 429, alone, simple)
	code, resp := call(alice, http.MethodDelete, path, "")
	require.Equal(t, 204, code, resp)
	require.Equal(t, customrun.StateCancelled, finished(alice, path).State)
	close(sandbox.block)

	finished(alice, created(alice, alone, strings.Replace(with(`"filename":"Solution.java"`), "cpp20", "java", 1)))
	require.Equal(t, map[string]string{"Solution.java": "x"}, sandbox.compiled)

	// Admins: several inputs, and a manager.
	exec = finished(admin, created(admin, sum, several))
	require.Len(t, exec.Results, 2)
	require.Equal(t, "b", *exec.Results[1].Output)
	exec = finished(admin, created(admin, alone, communication))
	require.Equal(t, customrun.StateFinished, exec.State, exec.Message)
	require.True(t, exec.ManagerCompile.Success)
	require.Len(t, exec.Results[0].Processes, 3)
	require.Contains(t, sandbox.compiled, "testlib.h")

	// In a problem's setup: its limits and file names, and no checker.
	exec = finished(editor, created(editor, sum, inPb))
	require.Equal(t, customrun.StateFinished, exec.State, exec.Message)
	require.Equal(t, "hello", *exec.Results[0].Output)
	require.EqualValues(t, 20, sandbox.ran.TimeLimit)
	require.Equal(t, map[string]string{"main.cpp": "x"}, sandbox.compiled)

	exec = finished(editor, created(editor, interact, inPb))
	require.Equal(t, customrun.StateFinished, exec.State, exec.Message)
	require.Equal(t, 2, sandbox.users)
	require.Equal(t, "50", *exec.Results[0].Score)
	require.Equal(t, "hello", *exec.Results[0].Message)
	require.Equal(t, 2, exec.Results[0].Processes[1].Memory)
	require.Nil(t, exec.ManagerCompile)
	require.Equal(t, "private-manager", sandbox.compiled["main.cpp"], "the manager is compiled last")
	require.Equal(t, map[string]string{"main.cpp": "x", "stub.cpp": "stub", "stub.h": "header"}, sandbox.before)

	e.SetFlag(flags.CustomRunsEnabled, false)
	code, _ = call(alice, http.MethodGet, path, "")
	require.Equal(t, 400, code)
}
