package kilonova

import "testing"

func TestStatementFormatOf(t *testing.T) {
	for ext, want := range map[string]StatementFormat{
		"md":   {Ext: "md", Label: "Markdown", Editable: true, View: StatementViewHTML},
		"pdf":  {Ext: "pdf", Label: "PDF", View: StatementViewPDF},
		"tex":  {Ext: "tex", Label: "LaTeX", View: StatementViewLink},
		"docx": {Ext: "docx", Label: "docx", View: StatementViewLink},
	} {
		if got := StatementFormatOf(ext); got != want {
			t.Errorf("StatementFormatOf(%q) = %+v, want %+v", ext, got, want)
		}
	}
}
