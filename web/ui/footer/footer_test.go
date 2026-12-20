package footer

import (
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
)

func TestView(t *testing.T) {
	ctx := uitest.Ctx("ro")

	t.Run("selects the session language", func(t *testing.T) {
		got := uitest.Render(t, View(ctx, 0, time.Now()))
		require.Contains(t, got, `<option value="ro" selected>`)
		require.NotContains(t, got, `<option value="en" selected>`)
	})

	t.Run("donate link follows its flag", func(t *testing.T) {
		ctx := config.WithFlagset(ctx, config.NewFlagset())
		require.NoError(t, flags.DonationsEnabled.Update(ctx, false))
		require.NotContains(t, uitest.Render(t, View(ctx, 0, time.Now())), `href="/donate"`, "donate link shown while disabled")
	})

	t.Run("contact link follows its flag", func(t *testing.T) {
		ctx := config.WithFlagset(ctx, config.NewFlagset())
		require.Contains(t, uitest.Render(t, View(ctx, 0, time.Now())), "mailto:admin@kilonova.ro")
		require.NoError(t, flags.ContactEmail.Update(ctx, ""))
		require.NotContains(t, uitest.Render(t, View(ctx, 0, time.Now())), "mailto:", "contact link shown while empty")
	})

	t.Run("a modified instance links its own source and credits Kilonova", func(t *testing.T) {
		ctx := config.WithFlagset(ctx, config.NewFlagset())
		got := uitest.Render(t, View(ctx, 0, time.Now()))
		require.Contains(t, got, upstreamRepo)
		require.NotContains(t, got, "bazat pe Kilonova", "default instance credits itself")

		require.NoError(t, flags.SourceCodeURL.Update(ctx, "https://example.com/fork"))
		require.NoError(t, flags.NavbarBranding.Update(ctx, "Exemplu"))
		got = uitest.Render(t, View(ctx, 0, time.Now()))
		require.Contains(t, got, `href="https://example.com/fork"`)
		require.Contains(t, got, upstreamRepo, "upstream link dropped")
		require.Contains(t, got, "Exemplu este bazat pe Kilonova")
		require.NotContains(t, got, "Kilonova community")
	})

	t.Run("query count is admin-only", func(t *testing.T) {
		got := uitest.Render(t, View(ctx, 0, time.Now()))
		require.Contains(t, got, "<details", "timings missing")
		require.NotContains(t, got, "~", "query count shown to visitor")
	})
}
