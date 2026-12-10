// Package editors holds the markdown statement editor and the attachment manager,
// shared by the problem and blog post edit pages.
package editors

import (
	"context"
	"embed"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

//go:embed js/*.js
var scripts embed.FS

// script renders an embedded js/<name>.js as an inline <script>, prefixed by pre
// (Go values already JSON-encoded with js).
func script(name string, pre ...string) Node {
	body, err := scripts.ReadFile("js/" + name + ".js")
	if err != nil {
		panic(err)
	}
	return Script(Raw(strings.Join(pre, "") + "\n" + string(body)))
}

// js JSON-encodes v for a JS expression context. json.Marshal escapes <, > and &,
// so the result can't close the surrounding <script>.
func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// StatementEditorParams drives the markdown editor for problem statements and blog posts.
type StatementEditorParams struct {
	Variants []*kilonova.StatementVariant // existing variants
	Variant  *kilonova.StatementVariant   // existing or new markdown variant
	Data     string                       // contents of Att
	Att      *kilonova.Attachment         // nil if the variant doesn't exist yet

	APIPrefix string // e.g. /problem/{id} or /blogPosts/{id}, no trailing slash
}

// StatementEditor renders the markdown statement editor.
func StatementEditor(ctx context.Context, p StatementEditorParams) Node {
	attID := "-1"
	if p.Att != nil {
		attID = strconv.Itoa(p.Att.ID)
	}
	langOption := func(lang, label string) Node {
		return Option(Value(lang), If(p.Variant.Language == lang, Selected()), Text(label))
	}
	return Group{
		Iff(len(p.Variants) > 0, func() Node { return variantList(ctx, p.Variants) }),
		ui.Page(
			ui.PageFull(ui.FormPanel(ID("statementUpdForm"), AutoComplete("off"),
				H2(ui.T(ctx, "header.edit.description")),
				ui.Field(ui.T(ctx, "spokenLanguage"),
					ui.Select(ID("variantSelect"), AutoComplete("off"),
						langOption("ro", "🇷🇴 Română"),
						langOption("en", "🇬🇧 English"),
						langOption("de", "🇩🇪 Deutsch"),
					),
				),
				Input(Type("hidden"), ID("attID"), Value(attID)),
				Span(ID("selectedVariant"), Class("block mb-2")),
				Input(Type("hidden"), ID("variantType"), Value("")),
				ui.Checkbox(ui.T(ctx, "private"), Name("private"), ID("private_checkbox"), If(p.Att != nil && p.Att.Private, Checked())),
				Div(Class("mb-2"),
					Textarea(ID("description"), Class("hidden"), AutoFocus(), Text(p.Data)),
				),
				Div(Class("mb-1"),
					ui.SubmitButton(ui.T(ctx, "button.update")),
					ui.Help(Class("mt-2"), ui.T(ctx, "hint.edit.description_save")),
				),
			)),
			ui.PageFull(ui.CollapsiblePanel(ui.T(ctx, "header.edit.advanced_settings"),
				ui.Checkbox(ui.T(ctx, "edit.option.autoformat_paste"), ID("autoformat_paste")),
				Div(Class("block mb-2"),
					ui.Button(ID("formatDocumentButton"), ui.T(ctx, "edit.command.format_document")),
				),
			)),
		),
		script("statement_unload"),
		script("statement_latex"),
		script("statement",
			"const apiPrefix = "+js(p.APIPrefix)+";\n",
			"const initialVariantType = "+js(p.Variant.Type)+";\n",
			"var currentLang = "+js(p.Variant.Language)+";\n",
		),
	}
}

func variantList(ctx context.Context, variants []*kilonova.StatementVariant) Node {
	var md []*kilonova.StatementVariant
	for _, v := range variants {
		if kilonova.StatementFormatOf(v.Format).Editable {
			md = append(md, v)
		}
	}
	return Group{
		ui.Panel(Class("reset-list"), ID("variantDiv"),
			ui.T(ctx, "existingVariants"), Text(":"),
			Ul(ID("variantList"), Map(md, func(v *kilonova.StatementVariant) Node {
				return Li(A(
					Href("?pref_lang="+url.QueryEscape(v.Language)+"&pref_type="+url.QueryEscape(v.Type)), Data("type", v.Type), Data("lang", v.Language),
					Text(ui.StatementVariantName(ctx, v)),
					If(v.Private, Group{Text(" ("), ui.T(ctx, "private"), Text(")")}),
				))
			})),
		),
		// TODO: Remove this hack
		If(len(md) < 2, StyleEl(Raw("#variantDiv {display: none}"))),
	}
}
