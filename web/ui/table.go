package ui

import (
	"fmt"

	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

// Table styles its header cells, body rows and cells from the table element:
// plain Tr, Th and Td need no class. Compact selects the dense cell padding.
func Table(children ...Node) Node {
	opt, rest := splitOption("Table", children, Compact)
	class := "kn-table kn-table-auto"
	if opt == Compact {
		class += " kn-table-compact"
	}
	return h.Table(withClass(class, rest))
}

// TableHead is a header row with each cell in a <th scope="col">; a nil cell is skipped.
// A header cell that needs a width or a colspan writes its THead by hand:
// an option or an attribute here would become an empty column, so it panics.
func TableHead(cells ...Node) Node {
	return h.THead(h.Tr(Map(cells, func(c Node) Node {
		if c == nil {
			return nil
		}
		if _, ok := c.(Option); ok {
			panic(fmt.Sprintf("ui.TableHead does not support ui.%s", c))
		}
		if a, ok := c.(interface{ Type() NodeType }); ok && a.Type() == AttributeType {
			panic("ui.TableHead takes cells, not attributes")
		}
		return h.Th(h.Scope("col"), c)
	})))
}
