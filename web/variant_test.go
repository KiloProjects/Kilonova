package web

import (
	"testing"

	"github.com/KiloProjects/kilonova"
)

func TestGetFinalVariant(t *testing.T) {
	rt := &Web{}
	v := func(lang, format, typ string) *kilonova.StatementVariant {
		return &kilonova.StatementVariant{Language: lang, Format: format, Type: typ}
	}
	for _, tc := range []struct {
		name               string
		prefLang, prefType string
		variants           []*kilonova.StatementVariant
		want               *kilonova.StatementVariant
	}{
		{"mixed formats", "ro", "", []*kilonova.StatementVariant{v("ro", "pdf", ""), v("ro", "md", "")}, v("ro", "md", "")},
		{"preferred type", "ro", "short", []*kilonova.StatementVariant{v("ro", "md", ""), v("ro", "md", "short")}, v("ro", "md", "short")},
		{"other language", "ro", "", []*kilonova.StatementVariant{v("en", "md", "")}, v("en", "md", "")},
		{"nothing editable", "ro", "", []*kilonova.StatementVariant{v("ro", "pdf", ""), v("ro", "docx", "")}, v("ro", "md", "")},
	} {
		if got := rt.getFinalVariant(tc.prefLang, tc.prefType, tc.variants); !got.Equals(tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
