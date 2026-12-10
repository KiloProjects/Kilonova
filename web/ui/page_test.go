package ui

import (
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestPage(t *testing.T) {
	t.Run("content with a panel inside, next to a sidebar", func(t *testing.T) {
		require.Equal(t, `<div class="page-holder"><div class="page-content-wrapper"><div class="segment-panel">c</div></div><aside class="page-sidebar">s</aside></div>`,
			uitest.Render(t, Page(PageContent(Panel(Text("c"))), Sidebar(Text("s")))))
	})
}

func TestPageContent(t *testing.T) {
	t.Run("is not a panel itself", func(t *testing.T) {
		require.Equal(t, `<div id="c" class="page-content-wrapper"></div>`, uitest.Render(t, PageContent(h.ID("c"))))
	})
}

func TestPageFull(t *testing.T) {
	t.Run("full-width column", func(t *testing.T) {
		require.Equal(t, `<div class="page-content-full-wrapper">x</div>`, uitest.Render(t, PageFull(Text("x"))))
	})
}

func TestSidebar(t *testing.T) {
	t.Run("order is a caller class", func(t *testing.T) {
		require.Equal(t, `<aside class="lg:order-last page-sidebar">s</aside>`, uitest.Render(t, Sidebar(h.Class("lg:order-last"), Text("s"))))
	})
}
