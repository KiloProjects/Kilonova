package adminviews

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
)

var enCtx = uitest.Ctx("en")

func TestPanel(t *testing.T) {
	t.Run("renders flags with original values and role lists", func(t *testing.T) {
		got := uitest.Render(t, Panel(enCtx, PanelParams{
			AuthedUserID:  7,
			Admins:        []*kilonova.UserBrief{{ID: 1, Name: "root"}},
			BoolFlags:     []config.Flag[bool]{config.GenFlag("test.adminviews.bool", true, "Bool <b>")},
			IntArrayFlags: []config.Flag[[]int]{config.GenFlag("test.adminviews.ints", []int{1, 2}, "Ints")},
			StrArrayFlags: []config.Flag[[]string]{config.GenFlag("test.adminviews.strs", []string{`a,"b`}, "Strs")},
		}))
		uitest.Contains(t, got, `data-flag="test.adminviews.bool"`, `data-type="bool"`, `data-org_value="true"`, "checked", "Bool &lt;b&gt;",
			`data-type="int_array"`, `data-org_value="[1,2]"`, `value="[1,2]"`, `value="[&#34;a,\&#34;b&#34;]"`, `id="admin-group"`, `href="/profile/root"`, "N/A", "`/user/byName/${user}`")
		require.NotContains(t, got, "setAdmin(1, false)", "only the root admin may strip roles")
	})

	t.Run("root admin can remove others but not themselves", func(t *testing.T) {
		got := uitest.Render(t, Panel(enCtx, PanelParams{
			AuthedUserID: 1,
			Admins:       []*kilonova.UserBrief{{ID: 1, Name: "root"}, {ID: 5, Name: "alice", Admin: true}},
			Proposers:    []*kilonova.UserBrief{{ID: 5, Name: "alice", Admin: true}, {ID: 6, Name: "bob", Proposer: true}},
		}))
		uitest.Contains(t, got, `onclick="setAdmin(5, false)"`, `onclick="setProposer(6, false)"`)
		require.NotContains(t, got, "setAdmin(1, false)")
		require.NotContains(t, got, "setProposer(5, false)", "admins can't lose proposer status on its own")
	})
}

func TestUserGen(t *testing.T) {
	t.Run("selects the default language", func(t *testing.T) {
		got := uitest.Render(t, UserGen(enCtx, "en"))
		uitest.Contains(t, got, `<option value="en" selected>`, `<option value="ro">`)
	})
}

func TestAuditLog(t *testing.T) {
	t.Run("author kinds", func(t *testing.T) {
		got := uitest.Render(t, AuditLog(enCtx, AuditLogParams{Logs: []*kilonova.AuditLog{
			{ID: 1, Message: "<x>", Author: &kilonova.UserBrief{ID: 3, Name: "bob"}},
			{ID: 2, SystemLog: true},
			{ID: 3},
		}}))
		uitest.Contains(t, got, `<a href="/profile/bob">bob</a> (#3)`, "fa-cog", "fa-question-square", "&lt;x&gt;")
	})
}

func TestDebug(t *testing.T) {
	t.Run("bucket actions and metric values", func(t *testing.T) {
		f, n := 1.5, uint64(42)
		got := uitest.Render(t, Debug(enCtx, DebugParams{
			Metrics: []*Metric{{Name: "a", Float: &f}, {Name: "b", Int: &n}, {Name: "c"}},
			BucketStats: []*datastore.BucketStats{
				{Name: `ev"il`, MaxTTL: time.Hour, Cache: true},
				{Name: "persist", Persistent: true, MaxSize: 4096},
			},
		}))
		uitest.Contains(t, got, ">1.5<", ">42<", "???", `onclick="evictBucket(&#34;ev\&#34;il&#34;)"`, "cleanBucket", "1h0m0s", "Persist")
		// one in the script, one for the non-persistent bucket
		require.Equal(t, 2, strings.Count(got, "evictBucket("), "want evict button only on the non-persistent bucket")
	})
}

func TestGraderInfo(t *testing.T) {
	got := uitest.Render(t, GraderInfo(enCtx, []*sudoapi.GraderLanguage{{Name: "C++", Command: "g++ <x>", Version: "13"}}))
	uitest.Contains(t, got, "<code>g++ &lt;x&gt;</code>", "<code>13</code>")
}

func TestContestGen(t *testing.T) {
	t.Run("posts a multipart bundle with a dry run toggle", func(t *testing.T) {
		got := uitest.Render(t, ContestGen(enCtx))
		uitest.Contains(t, got, `action="/admin/contest_gen"`, `enctype="multipart/form-data"`, `name="bundle"`, `name="dryRun"`)
	})
}

func TestTabs(t *testing.T) {
	got := uitest.Render(t, Tabs(enCtx, "/admin/user_gen"))
	uitest.Contains(t, got, `<a class="p-1 topbar-selected" href="/admin/user_gen">`, `href="/admin/contest_gen"`, `href="/admin/sessions"`, `<a class="p-1" href="/admin">`)
}

func TestCatalog(t *testing.T) {
	t.Run("has a section per primitive family", func(t *testing.T) {
		got := uitest.Render(t, Catalog(enCtx))
		uitest.Contains(t, got, "<h1>UI Catalog</h1>", "<h2>Buttons</h2>", "<h2>Form fields</h2>", "<h2>Panels and collapsibles</h2>",
			"<h2>Badges</h2>", "<h2>Alerts</h2>", "<h2>Tables</h2>", "<h2>Page layout</h2>",
			// the example links point at these
			`<section id="buttons"`, `<section id="tables"`, `<form onsubmit="return false"`)
	})

	t.Run("shows the colour tokens and the pairs that must stay readable", func(t *testing.T) {
		got := uitest.Render(t, Catalog(enCtx))
		uitest.Contains(t, got, `<section id="colour-tokens"`, `style="background-color: var(--surface-2)"`, `style="background-color: var(--on-neutral)"`,
			`<span class="bg-tag-other text-on-solid rounded-md px-2 py-1">on-solid on tag-other<span class="ml-2 font-bold" data-ratio=""></span></span>`,
			`<p class="text-fg-muted">fg-muted on surface-2<span`, `<p class="text-link">link on page<span`, "fg on the warning tint")
		// 8 fills, 4 texts on 3 surfaces, 3 alert tints: each has a slot for its measured ratio
		require.Equal(t, 23, strings.Count(got, `data-ratio=""`))
	})

	t.Run("has a control to override each theme token", func(t *testing.T) {
		got := uitest.Render(t, Catalog(enCtx))
		uitest.Contains(t, got, `<form id="token-overrides"`, `<input data-token="--hue-brand" type="range" min="0" max="360"`,
			`<input data-token="--hue-neutral" type="range"`, `<input data-token="--primary" type="color"`, `<input data-token="--tag-other" type="color"`,
			`onclick="this.form.reset()"`)
	})

	t.Run("has a swatch for every colour token of tailwind.css", func(t *testing.T) {
		css, err := os.ReadFile("../../assets/tailwind.css")
		require.NoError(t, err)
		tokens := regexp.MustCompile(`--color-([a-z0-9-]+): var\(--`).FindAllStringSubmatch(string(css), -1)
		require.NotEmpty(t, tokens)
		got := uitest.Render(t, Catalog(enCtx))
		for _, m := range tokens {
			if !strings.HasPrefix(m[1], "gray-") { // the scale the tokens are made of, not a token
				require.Contains(t, got, "var(--"+m[1]+")", "add %q to colourTokens in catalog.go", m[1])
			}
		}
	})
}
