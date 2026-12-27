package ui

import (
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// Field is a labelled form control: the label, a colon, then the controls.
// Attributes among the children land on the <label>.
func Field(label Node, children ...Node) Node {
	return h.Label(withClass("block my-2", []Node{
		h.Span(h.Class("form-label"), label, Text(":")), Text(" "), Group(children),
	}))
}

// Input, Select and Textarea are the styled controls. Width is a caller class (w-full).
func Input(children ...Node) Node    { return h.Input(withClass("form-input", children)) }
func Select(children ...Node) Node   { return h.Select(withClass("form-select", children)) }
func Textarea(children ...Node) Node { return h.Textarea(withClass("form-textarea", children)) }

// Checkbox is one row: the box, then its label. attrs go on the <input>;
// a disabled box mutes its label through CSS.
func Checkbox(label Node, attrs ...Node) Node { return checkRow(CheckboxInput(attrs...), label) }

// CheckboxInput is the bare box, for table cells and custom labels.
func CheckboxInput(attrs ...Node) Node {
	return h.Input(h.Type("checkbox"), withClass("form-checkbox", attrs))
}

// Radio is a Checkbox-shaped row with a radio input. Put radios in a RadioGroup.
func Radio(label Node, attrs ...Node) Node {
	return checkRow(h.Input(h.Type("radio"), withClass("form-radio", attrs)), label)
}

func checkRow(input, label Node) Node {
	return h.Div(h.Class("block my-2"),
		h.Label(h.Class("inline-flex items-center text-lg"), input, h.Span(h.Class("ml-2"), label)),
	)
}

// RadioGroup names a set of radios for assistive technology. They share a line and wrap when it is full.
func RadioGroup(legend Node, children ...Node) Node {
	return h.FieldSet(withClass("my-2 flex flex-wrap gap-x-6", []Node{h.Legend(h.Class("form-label"), legend), Group(children)}))
}

// Help is small muted text under a control or a heading.
func Help(children ...Node) Node { return h.P(withClass("text-sm text-muted", children)) }
