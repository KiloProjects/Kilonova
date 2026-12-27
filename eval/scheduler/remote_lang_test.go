package scheduler_test

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scheduler"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/stretchr/testify/require"
)

// TestRemoteLanguages runs a+b in a real sandbox on a live `kn grader-serve`, through
// the same client/scratch/dispatcher path the platform uses in remote mode.
// Skipped unless KN_TEST_GRADER_ENDPOINT and KN_TEST_GRADER_TOKEN are set.
func TestRemoteLanguages(t *testing.T) {
	endpoint, token := os.Getenv("KN_TEST_GRADER_ENDPOINT"), os.Getenv("KN_TEST_GRADER_TOKEN")
	if endpoint == "" || token == "" {
		t.Skip("KN_TEST_GRADER_ENDPOINT / KN_TEST_GRADER_TOKEN not set")
	}
	ctx := context.Background()
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // test grader is self-signed

	client := scheduler.NewGraderClient(httpClient, endpoint, token)
	sc, err := scratch.NewHTTP(httpClient, endpoint+"/scratch", token)
	require.NoError(t, err)
	executor := dispatch.NewExecutor(client, sc, dispatch.Cost{})
	dispatcher := dispatch.New(slog.Default(), executor)
	langMgr, err := scheduler.NewRemoteLanguageManager(ctx, client, slog.Default(), func(c dispatch.Cost) { dispatcher.SetCapacity(executor, c) })
	require.NoError(t, err)
	unit := dispatcher.Runner(nil, nil).Admit()

	for name, code := range map[string]string{
		"julia": "a, b = parse.(Int, split(readline()))\nprintln(a + b)\n",
	} {
		t.Run(name, func(t *testing.T) {
			lang := langMgr.Language(name)
			require.NotNil(t, lang, "grader does not report %s", name)
			t.Logf("version: %s", langMgr.LanguageVersions(ctx)[name])

			memLimit := language.MemoryLimit(lang, 64*1024) // a typical 64MB problem
			res, err := unit.Submit(ctx, dispatch.Needed, dispatch.Task[dispatch.Result]{Request: dispatch.Request{Box: &eval.Box2Request{
				InputByteFiles: map[string]*eval.ByteFile{
					lang.SourceName(""): {Data: []byte(code), Mode: 0o666},
					"/box/stdin":        {Data: []byte("2 3\n"), Mode: 0o666},
				},
				Command: lang.RunCommand([]string{lang.ExecuteName("")}, memLimit),
				RunConfig: &eval.RunConfig{
					EnvToSet:       lang.RunEnv(),
					Directories:    lang.Mounts(),
					MemoryLimit:    memLimit,
					TimeLimit:      1 * max(lang.TimeLimitMultiplier(), 1),
					WallTimeLimit:  10,
					InputPath:      "/box/stdin",
					OutputPath:     "/box/stdout",
					StderrToStdout: true,
				},
				OutputByteFiles: []string{"/box/stdout"},
			}}, Resolve: func(res dispatch.Result, err error) (dispatch.Result, error) { return res, err }}).Wait(ctx)
			require.NoError(t, err)
			resp := res.Box
			out := string(resp.ByteFiles["/box/stdout"])
			t.Logf("stats: %+v", *resp.Stats)
			require.Contains(t, []string{"", "OK"}, resp.Stats.Status, "output %q", out)
			require.Equal(t, "5", strings.TrimSpace(out))
		})
	}
}
