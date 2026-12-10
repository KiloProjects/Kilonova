package ui

import (
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestOption(t *testing.T) {
	t.Run("found inside nested groups and removed from the children", func(t *testing.T) {
		opt, rest := splitOption("X", []Node{h.ID("a"), Group{Group{Danger}, Text("Delete")}}, Danger, Neutral)
		require.Equal(t, Danger, opt)
		require.Equal(t, `<p id="a">Delete</p>`, uitest.Render(t, h.P(Group(rest))))
	})
	t.Run("a nil child from If(false, …) is ignored", func(t *testing.T) {
		opt, rest := splitOption("X", []Node{If(false, Danger), Text("ok")}, Danger)
		require.Zero(t, opt)
		require.Equal(t, "ok", uitest.Render(t, Group(rest)))
	})
	t.Run("an unsupported option panics with the primitive's name", func(t *testing.T) {
		require.PanicsWithValue(t, "ui.X does not support ui.Compact", func() { splitOption("X", []Node{Compact}, Danger) })
	})
	t.Run("two options panic", func(t *testing.T) {
		require.PanicsWithValue(t, "ui.X got both ui.Danger and ui.Neutral", func() { splitOption("X", []Node{Danger, Neutral}, Danger, Neutral) })
	})
	t.Run("a primitive without variants panics on any option", func(t *testing.T) {
		require.PanicsWithValue(t, `ui.primitive with class "segment-panel" does not support ui.Danger`, func() { Panel(Danger) })
		require.PanicsWithValue(t, `ui.primitive with class "block my-2" does not support ui.Warning`, func() { Field(Text("Name"), Warning) })
		require.PanicsWithValue(t, "ui.Collapsible does not support ui.Compact", func() { Collapsible(Text("More"), Compact) })
		require.PanicsWithValue(t, "ui.TableHead does not support ui.Compact", func() { TableHead(Compact, Text("ID")) })
		require.PanicsWithValue(t, "ui.TableHead takes cells, not attributes", func() { TableHead(h.Class("w-1/4"), Text("ID")) })
	})
	t.Run("renders nothing on a plain element", func(t *testing.T) {
		require.Equal(t, "<p>x</p>", uitest.Render(t, h.P(Danger, Text("x"))))
	})
}
