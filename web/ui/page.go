package ui

import (
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// Page is the page grid: a PageContent (three quarters) next to a Sidebar, or a PageFull.
// A column is not a panel itself: put a Panel inside it.
// Sidebar order is a caller class (lg:order-last).
func Page(children ...Node) Node        { return h.Div(withClass("page-holder", children)) }
func PageContent(children ...Node) Node { return h.Div(withClass("page-content-wrapper", children)) }
func PageFull(children ...Node) Node    { return h.Div(withClass("page-content-full-wrapper", children)) }
func Sidebar(children ...Node) Node     { return h.Aside(withClass("page-sidebar", children)) }
