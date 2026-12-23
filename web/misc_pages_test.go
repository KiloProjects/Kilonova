package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/stretchr/testify/require"
)

func TestWebManifest(t *testing.T) {
	ctx := config.WithFlagset(t.Context(), config.NewFlagset())
	require.NoError(t, flags.NavbarBranding.Update(ctx, `My "site"`))
	w := httptest.NewRecorder()
	webManifest(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/site.webmanifest", nil))
	require.Equal(t, "application/manifest+json", w.Header().Get("Content-Type"))

	var got struct {
		Name  string
		Icons []struct{ Src string }
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Equal(t, `My "site"`, got.Name)
	require.Len(t, got.Icons, 2)
	for _, icon := range got.Icons {
		u, err := url.Parse(icon.Src)
		require.NoError(t, err)
		_, err = fs.Stat(embedded, strings.TrimPrefix(u.Path, "/"))
		require.NoError(t, err)
	}
}

func TestLegalPagesRedirect(t *testing.T) {
	ctx := config.WithFlagset(t.Context(), config.NewFlagset())
	require.NoError(t, flags.TermsURL.Update(ctx, "/posts/terms"))
	require.NoError(t, flags.PrivacyURL.Update(ctx, "https://example.com/privacy"))
	rt := &Web{}
	for want, handler := range map[string]http.HandlerFunc{"/posts/terms": rt.termsOfService, "https://example.com/privacy": rt.privacyPolicy} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/legal", nil))
		require.Equal(t, http.StatusFound, w.Code)
		require.Equal(t, want, w.Header().Get("Location"))
	}
}
