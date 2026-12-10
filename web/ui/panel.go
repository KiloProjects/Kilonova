package ui

import (
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// Panel is the boxed container most page content sits in. Headings are ordinary children.
func Panel(children ...Node) Node     { return PanelAs(h.Div, children...) }
func FormPanel(children ...Node) Node { return PanelAs(h.Form, children...) }

// PanelAs is a panel on another element: ui.PanelAs(Nav, …).
func PanelAs(el func(...Node) Node, children ...Node) Node {
	return el(withClass("segment-panel", children))
}

// Collapsible is a <details> whose summary shows title as a heading.
// Attributes among the children (Open, ID) land on the <details>.
func Collapsible(title Node, children ...Node) Node {
	_, children = splitOption("Collapsible", children)
	return h.Details(collapsible(title, children))
}

func CollapsiblePanel(title Node, children ...Node) Node {
	return PanelAs(h.Details, collapsible(title, children))
}

func collapsible(title Node, children []Node) Node {
	return Group{h.Summary(h.H2(h.Class("inline-block"), title)), Group(children)}
}
