package ui

import (
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestPanel(t *testing.T) {
	t.Run("caller id and layout class on one div", func(t *testing.T) {
		got := uitest.Render(t, Panel(h.ID("x"), h.Class("lg:col-span-2"), Text("body")))
		require.Equal(t, `<div id="x" class="lg:col-span-2 segment-panel">body</div>`, got)
		require.Equal(t, 1, strings.Count(got, "class="))
	})
}

func TestFormPanel(t *testing.T) {
	t.Run("keeps form attributes", func(t *testing.T) {
		require.Equal(t, `<form id="f" method="POST" action="/x" class="segment-panel"></form>`,
			uitest.Render(t, FormPanel(h.ID("f"), h.Method("POST"), h.Action("/x"))))
	})
}

func TestPanelAs(t *testing.T) {
	t.Run("semantic element", func(t *testing.T) {
		require.Equal(t, `<nav class="segment-panel">x</nav>`, uitest.Render(t, PanelAs(h.Nav, Text("x"))))
	})
}

func TestCollapsible(t *testing.T) {
	t.Run("open, with the title as a heading", func(t *testing.T) {
		require.Equal(t, `<details open><summary><h2 class="inline-block">Advanced</h2></summary><p>…</p></details>`,
			uitest.Render(t, Collapsible(Text("Advanced"), h.Open(), h.P(Text("…")))))
	})
}

func TestCollapsiblePanel(t *testing.T) {
	t.Run("details with the panel look", func(t *testing.T) {
		require.Equal(t, `<details id="d" class="segment-panel"><summary><h2 class="inline-block">More</h2></summary>x</details>`,
			uitest.Render(t, CollapsiblePanel(Text("More"), h.ID("d"), Text("x"))))
	})
}
