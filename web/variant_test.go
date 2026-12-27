package web

import (
	"net/http/httptest"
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

func TestProblemPageVariant(t *testing.T) {
	rt := &Web{}
	statement := &kilonova.StatementVariant{Language: "en", Format: "pdf"}
	editorial := &kilonova.StatementVariant{Language: "ro", Format: "md", Type: "editorial"}
	both, only := []*kilonova.StatementVariant{editorial, statement}, []*kilonova.StatementVariant{editorial}
	for _, tc := range []struct {
		query    string
		variants []*kilonova.StatementVariant
		want     *kilonova.StatementVariant
	}{
		{"", both, statement},
		{"?var=ro-md", both, statement},
		{"?pref_lang=ro&pref_format=md", both, statement},
		{"?var=ro-md-editorial", both, editorial},
		{"", only, &kilonova.StatementVariant{}},
		{"?var=ro-md-editorial", only, editorial},
	} {
		r := httptest.NewRequest("GET", "/problems/1"+tc.query, nil)
		if got := rt.appropriateDescriptionVariant(r, withoutUnaskedEditorials(r, tc.variants)); !got.Equals(tc.want) {
			t.Errorf("%q of %d variants: got %+v, want %+v", tc.query, len(tc.variants), got, tc.want)
		}
	}
	if len(both) != 2 || both[0] != editorial {
		t.Error("the variants listed on the page must not change")
	}
}
