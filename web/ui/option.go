package ui

import (
	"fmt"
	"io"
	"slices"

	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/components"
	h "maragu.dev/gomponents/html"
)

// Option selects a variant of a primitive: ui.Button(ui.Danger, …). It is passed
// among the children, at any position or Group depth, and renders nothing.
// A primitive panics on an option it does not support; a plain html element
// silently ignores one.
type Option int

const (
	Danger Option = iota + 1
	Success
	Warning
	Primary
	Neutral
	Compact
)

func (o Option) String() string {
	switch o {
	case Danger:
		return "Danger"
	case Success:
		return "Success"
	case Warning:
		return "Warning"
	case Primary:
		return "Primary"
	case Neutral:
		return "Neutral"
	case Compact:
		return "Compact"
	default:
		return fmt.Sprintf("Option(%d)", o)
	}
}

func (Option) Render(io.Writer) error { return nil }

// splitOption takes the Option out of children, looking through nested Groups, and
// returns it (0 for none) with the remaining children. It panics, naming the
// primitive, on an option outside allowed and on a second option.
func splitOption(primitive string, children []Node, allowed ...Option) (Option, []Node) {
	var opt Option
	var rest []Node
	var walk func([]Node)
	walk = func(nodes []Node) {
		for _, n := range nodes {
			switch n := n.(type) {
			case Group:
				walk(n)
			case Option:
				if !slices.Contains(allowed, n) {
					panic(fmt.Sprintf("ui.%s does not support ui.%s", primitive, n))
				}
				if opt != 0 {
					panic(fmt.Sprintf("ui.%s got both ui.%s and ui.%s", primitive, opt, n))
				}
				opt = n
			default:
				rest = append(rest, n)
			}
		}
	}
	walk(children)
	return opt, rest
}

// withClass merges the primitive's own classes with any class among the children
// into one attribute, the caller's first. A primitive with variants takes its
// option out before calling, so one still among the children is unsupported: it panics.
func withClass(class string, children []Node) Node {
	_, children = splitOption(fmt.Sprintf("primitive with class %q", class), children)
	return JoinAttrs("class", Group(children), h.Class(class))
}
