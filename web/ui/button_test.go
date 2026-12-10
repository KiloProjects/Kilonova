package ui

import (
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestButton(t *testing.T) {
	t.Run("defaults to primary and type=button", func(t *testing.T) {
		require.Equal(t, `<button type="button" class="btn btn-blue">Go</button>`, uitest.Render(t, Button(Text("Go"))))
	})
	t.Run("option inside a group", func(t *testing.T) {
		require.Equal(t, `<button type="button" class="btn btn-red">Delete</button>`, uitest.Render(t, Button(Group{Danger, Text("Delete")})))
	})
	t.Run("unsupported option panics", func(t *testing.T) {
		require.PanicsWithValue(t, "ui.Button does not support ui.Compact", func() { Button(Compact, Text("x")) })
	})
}

func TestSubmitButton(t *testing.T) {
	t.Run("danger submit", func(t *testing.T) {
		require.Equal(t, `<button type="submit" class="btn btn-red">Delete</button>`, uitest.Render(t, SubmitButton(Danger, Text("Delete"))))
	})
	t.Run("merges caller classes into one attribute", func(t *testing.T) {
		got := uitest.Render(t, SubmitButton(h.Class("w-full"), h.ID("x"), Text("Go")))
		require.Equal(t, 1, strings.Count(got, "class="), "classes not merged: %s", got)
		uitest.Contains(t, got, "w-full", "btn btn-blue", `type="submit"`, `id="x"`, ">Go</button>")
	})
}

func TestButtonRow(t *testing.T) {
	t.Run("wrapping row with a caller margin", func(t *testing.T) {
		require.Equal(t, `<div class="my-2 flex flex-wrap items-center gap-2"><button type="button" class="btn btn-blue">A</button><button type="button" class="btn btn-red">B</button></div>`,
			uitest.Render(t, ButtonRow(h.Class("my-2"), Button(Text("A")), Button(Danger, Text("B")))))
	})
}

func TestLinkButton(t *testing.T) {
	t.Run("neutral link", func(t *testing.T) {
		require.Equal(t, `<a href="/" class="btn">Cancel</a>`, uitest.Render(t, LinkButton("/", Neutral, Text("Cancel"))))
	})
}
