package ui

import (
	"context"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/internal/util"
)

func TestStatementVariantName(t *testing.T) {
	ctx := context.WithValue(context.Background(), util.LangKey, "en")
	for _, tc := range []struct {
		v    kilonova.StatementVariant
		want string
	}{
		{kilonova.StatementVariant{Language: "ro", Format: "md"}, "🇷🇴 Română - Markdown"},
		{kilonova.StatementVariant{Language: "ro", Format: "pdf"}, "🇷🇴 Română - PDF"},
		{kilonova.StatementVariant{Language: "en", Format: "tex"}, "🇬🇧 English - LaTeX"},
		{kilonova.StatementVariant{Language: "ro", Format: "docx"}, "🇷🇴 Română - docx"},
		{kilonova.StatementVariant{Language: "en", Format: "md", Type: "foo"}, "🇬🇧 English - Foo - Markdown"},
	} {
		if got := StatementVariantName(ctx, &tc.v); got != tc.want {
			t.Errorf("StatementVariantName(%+v) = %q, want %q", tc.v, got, tc.want)
		}
	}
}
