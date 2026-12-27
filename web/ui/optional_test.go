package ui_test

import (
	"testing"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

func TestOptionHelpers(t *testing.T) {
	name := func(o opt.Option[string]) string {
		return uitest.Render(t, P(ui.IfSome(o, Text)))
	}
	require.Equal(t, "<p>&lt;b&gt;</p>", name(opt.Some("<b>")))
	require.Equal(t, "<p></p>", name(opt.None[string]()))

	box := func(o opt.Option[bool], value bool) string {
		return uitest.Render(t, Input(ui.IfEqual(o, value, Checked())))
	}
	require.Equal(t, "<input checked>", box(opt.Some(false), false))
	require.Equal(t, "<input>", box(opt.Some(true), false))
	require.Equal(t, "<input>", box(opt.None[bool](), false), "None is not the zero value")
}
