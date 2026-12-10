package authviews

import (
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/internal/auth"
	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
)

var ctx = uitest.Ctx("en")

func TestLoginPage(t *testing.T) {
	t.Run("hidden fields only when set, error escaped", func(t *testing.T) {
		uitest.Contains(t, uitest.Render(t, LoginPage(ctx, "oid", "/back", "<b>bad</b>", true)), `name="oidcID" value="oid"`, `name="back" value="/back"`, `name="persistent" value="true" checked`)
		uitest.NotContains(t, uitest.Render(t, LoginPage(ctx, "", "", "", false)), "oidcID", `name="back"`, "checked")
	})
	t.Run("a refused login is announced in an alert above the fields", func(t *testing.T) {
		got := uitest.Render(t, LoginPage(ctx, "", "", "<b>bad</b>", false))
		alert, field := strings.Index(got, `role="alert"`), strings.Index(got, `name="username"`)
		require.Positive(t, alert)
		require.Less(t, alert, field)
		require.Contains(t, got[alert:field], "&lt;b&gt;bad&lt;/b&gt;</div>")
		uitest.NotContains(t, uitest.Render(t, LoginPage(ctx, "", "", "", false)), `role="alert"`)
	})
}

func TestOAuthGrant(t *testing.T) {
	t.Run("client name is escaped inside the markup translation", func(t *testing.T) {
		got := uitest.Render(t, OAuthGrant(ctx, &auth.Request{Scopes: []string{"openid"}}, &auth.Client{Name: "<script>x</script>"}))
		uitest.NotContains(t, got, "<script>x")
		uitest.Contains(t, got, "<li>openid</li>")
	})
}

func TestConfirmLogout(t *testing.T) {
	uitest.Contains(t, uitest.Render(t, ConfirmLogout(ctx, "/p/1")), `action="/logout"`, `name="back" value="/p/1"`)
}
