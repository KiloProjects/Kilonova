package ui

import (
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestBadge(t *testing.T) {
	t.Run("tones differ only in the colour class", func(t *testing.T) {
		pub := uitest.Render(t, Badge(Success, Text("x")))
		unpub := uitest.Render(t, Badge(Danger, Text("x")))
		require.Equal(t, `<span class="badge-lite text-sm badge-green">x</span>`, pub)
		require.Equal(t, strings.Replace(pub, "badge-green", "badge-red", 1), unpub)
	})
	t.Run("a false conditional option leaves the default look", func(t *testing.T) {
		require.Equal(t, `<span class="badge-lite text-sm">ok</span>`, uitest.Render(t, Badge(If(false, Danger), Text("ok"))))
	})
	t.Run("unsupported option panics", func(t *testing.T) {
		require.PanicsWithValue(t, "ui.Badge does not support ui.Warning", func() { Badge(Warning) })
	})
}

func TestPill(t *testing.T) {
	t.Run("rounded, with caller classes and attributes", func(t *testing.T) {
		require.Equal(t, `<span class="score-cell badge badge-blue" data-score="50">50</span>`,
			uitest.Render(t, Pill(Primary, h.Class("score-cell"), h.Data("score", "50"), Text("50"))))
	})
}

func TestAlert(t *testing.T) {
	t.Run("danger is announced and escapes its message", func(t *testing.T) {
		require.Equal(t, `<div role="alert" class="alert alert-red">&lt;b&gt;Wrong password</div>`, uitest.Render(t, Alert(Danger, Text("<b>Wrong password"))))
	})
	t.Run("other looks have no role", func(t *testing.T) {
		require.Equal(t, `<div class="alert">n</div>`, uitest.Render(t, Alert(Text("n"))))
		require.Equal(t, `<div class="alert alert-green">s</div>`, uitest.Render(t, Alert(Success, Text("s"))))
		require.Equal(t, `<div class="alert alert-yellow">w</div>`, uitest.Render(t, Alert(Warning, Text("w"))))
	})
}
