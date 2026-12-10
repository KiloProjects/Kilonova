package ui

import (
	"testing"

	"github.com/KiloProjects/kilonova/web/ui/uitest"
	"github.com/stretchr/testify/require"
	. "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func TestTable(t *testing.T) {
	t.Run("rows and cells carry no class", func(t *testing.T) {
		require.Equal(t, `<table class="kn-table kn-table-auto"><thead><tr><th scope="col">ID</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table>`,
			uitest.Render(t, Table(TableHead(Text("ID")), h.TBody(h.Tr(h.Td(Text("1")))))))
	})
	t.Run("compact, with a caller class", func(t *testing.T) {
		require.Equal(t, `<table class="mt-4 kn-table kn-table-auto kn-table-compact"></table>`, uitest.Render(t, Table(Compact, h.Class("mt-4"))))
	})
}

func TestTableHead(t *testing.T) {
	t.Run("a nil cell adds no column", func(t *testing.T) {
		require.Equal(t, `<thead><tr><th scope="col">A</th><th scope="col">C</th></tr></thead>`,
			uitest.Render(t, TableHead(Text("A"), If(false, Text("B")), Text("C"))))
	})
}
