package ui

import (
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// Badge is a small rectangular status label; Pill is the rounded one, used for scores.
// Both take Danger, Success or Primary and default to the accent colour.
func Badge(children ...Node) Node { return badge("Badge", "badge-lite text-sm", children) }
func Pill(children ...Node) Node  { return badge("Pill", "badge", children) }

func badge(name, class string, children []Node) Node {
	opt, rest := splitOption(name, children, Danger, Success, Primary)
	tone := map[Option]string{Danger: " badge-red", Success: " badge-green", Primary: " badge-blue"}[opt]
	return h.Span(withClass(class+tone, rest))
}

// Alert is a boxed notice: neutral by default, or Danger, Success, Warning.
// A Danger alert is announced by assistive technology when it appears.
func Alert(children ...Node) Node {
	opt, rest := splitOption("Alert", children, Danger, Success, Warning)
	tone := map[Option]string{Danger: " alert-red", Success: " alert-green", Warning: " alert-yellow"}[opt]
	return h.Div(If(opt == Danger, h.Role("alert")), withClass("alert"+tone, rest))
}

// YesNo shows a boolean as a check mark or a cross.
func YesNo(ok bool) Node {
	if ok {
		return h.Span(h.Class("text-lg"), Text("✅"))
	}
	return h.Span(h.Class("text-lg"), Text("❌"))
}
