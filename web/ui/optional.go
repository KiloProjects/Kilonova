package ui

import (
	"github.com/KiloProjects/kilonova/util/opt"
	. "maragu.dev/gomponents"
)

// IfSome is Iff for an optional value: render gets the value, and runs only when there is one.
// When None should render something too, use the value's own Match.
func IfSome[T any](o opt.Option[T], render func(T) Node) Node {
	v, ok := o.Get()
	return Iff(ok, func() Node { return render(v) })
}

// IfEqual is n when o holds value: IfEqual(current, choice, Checked()).
func IfEqual[T comparable](o opt.Option[T], value T, n Node) Node {
	v, ok := o.Get()
	return If(ok && v == value, n)
}
