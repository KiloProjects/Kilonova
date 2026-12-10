package ui

import (
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html" // not dot-imported: h.Button would collide with Button
)

// Buttons take any children: text, icons, and attributes (h.Class, hx-*, x-*).
// They are primary by default; Danger and Neutral select the other looks.
// A button has no margin: put adjacent ones in a ButtonRow.

// Button does not submit the form it is in.
func Button(children ...Node) Node { return button("Button", h.Button, h.Type("button"), children) }

func SubmitButton(children ...Node) Node {
	return button("SubmitButton", h.Button, h.Type("submit"), children)
}

// LinkButton is a link that looks like a button.
func LinkButton(href string, children ...Node) Node {
	return button("LinkButton", h.A, h.Href(href), children)
}

// ButtonRow lays buttons out in a wrapping row with the standard gap between them.
// It also suits a control next to its button. Vertical margin is a caller class (my-2).
func ButtonRow(children ...Node) Node {
	return h.Div(withClass("flex flex-wrap items-center gap-2", children))
}

func button(name string, el func(...Node) Node, attr Node, children []Node) Node {
	opt, rest := splitOption(name, children, Danger, Neutral)
	class := "btn btn-blue"
	switch opt {
	case Danger:
		class = "btn btn-red"
	case Neutral:
		class = "btn"
	}
	return el(attr, withClass(class, rest))
}
