package pbedit

import (
	"context"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/problems"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type TestsParams struct {
	Problem *kilonova.Problem
	Topbar  *problems.TopbarParams
	Tests   []*kilonova.Test

	NextVID int            // TestAdd only
	Test    *kilonova.Test // TestEdit only
	Data    TestData       // TestEdit only
}

// TestData is a test's input and output, possibly replaced by a message when too large or unreadable.
type TestData struct {
	In, Out     string
	OkIn, OkOut bool
}

func testSidebar(ctx context.Context, p TestsParams) Node {
	items := make([]sidebarItem, 0, len(p.Tests))
	for _, t := range p.Tests {
		items = append(items, sidebarItem{t.ID, t.VisibleID})
	}
	return sidebar(ctx, p.Topbar, sidebarParams{
		page: "tests", path: "test",
		headKey: "tests", addKey: "createTest", nthKey: "nthTest",
		items: items,
	})
}

// TestScores lists the tests with editable scores and the test archive upload form.
func TestScores(ctx context.Context, p TestsParams) Node {
	pb := p.Problem
	return Group{page(ctx, p.Topbar,
		testSidebar(ctx, p),
		ui.PageContent(
			If(len(p.Tests) > 0, ui.Panel(
				H2(Text("Actualizare teste")),
				ui.Table(Class("my-2"),
					THead(Tr(
						Th(Scope("col"), Class("w-1/4"), ui.CheckboxInput(ID("selectAllBox"), AutoComplete("off"))),
						Th(Scope("col"), Class("w-1/4"), Text("ID")),
						Th(Scope("col"), Class("w-1/2"), ui.T(ctx, "score")),
					)),
					TBody(
						Map(p.Tests, func(t *kilonova.Test) Node {
							id := strconv.Itoa(t.ID)
							return Tr(ID("row-test-"+id),
								Td(ui.CheckboxInput(ID("pb-test-"+id), AutoComplete("off"))),
								Td(Text(strconv.Itoa(t.VisibleID))),
								Td(ui.Input(Type("number"), ID("score-test-"+id), Value(t.Score.String()),
									Min("0"), Max("100"), Step(scoreStep(pb)), AutoComplete("off"))),
							)
						}),
						Tr(Td(ColSpan("2")), Td(ID("scoreOutput"))),
					),
				),
				ui.ButtonRow(Class("mb-2"),
					ui.Button(ui.Danger, Attr("onclick", "deleteTests()"), ui.T(ctx, "deleteTests")),
					ui.Button(Attr("onclick", "updateTests()"), ui.T(ctx, "updateTestScores")),
				),
			)),
			ui.FormPanel(ID("test_add_form"),
				H2(ui.T(ctx, "testArchive"), Text(" (200MB max)")),
				ui.Field(ui.T(ctx, "archive"), ui.Input(ID("tests"), Type("file"), Accept(".zip"), Required())),
				ui.Field(ui.T(ctx, "scoreParams"), ui.Input(ID("scoreParams"), Type("text"), AutoComplete("off"))),
				ui.Checkbox(ui.T(ctx, "forceStringIDs"), ID("forceStringIDs")),
				ui.SubmitButton(Class("mb-2"), ui.T(ctx, "button.upload")),
				ui.Help(ui.TRaw(ctx, "polygonArchiveWarn")),
			),
		),
	), script("test_scores.js", map[string]any{
		"PBID":           pb.ID,
		"PRECISION":      pb.ScorePrecision,
		"DEFAULT_POINTS": pb.DefaultPoints,
		"NO_FILES":       ui.TS(ctx, "noFiles"),
	})}
}

// TestAdd is the form for creating a single test from text or files.
func TestAdd(ctx context.Context, p TestsParams) Node {
	pb := p.Problem
	ioPanel := func(typ string) Node {
		return ui.Panel(
			H2(ui.T(ctx, typ)),
			ui.Field(ui.T(ctx, "upload_method"),
				ui.Select(ID(typ+"_submit_style"), AutoComplete("off"),
					Option(Value("text"), ui.T(ctx, "text_insert")),
					Option(Value("file"), ui.T(ctx, "file")),
				),
			),
			Label(ID(typ+"_textarea_label"), Class("block mb-2"),
				ui.Textarea(ID(typ+"_textarea"), Rows("15"), Style("width: 80%;")),
			),
			ui.Field(ui.T(ctx, "upload_file"), ID(typ+"_file_label"), Class("hidden"),
				ui.Input(ID(typ+"_file"), Type("file"), AutoComplete("off")),
			),
		)
	}
	return Group{page(ctx, p.Topbar,
		testSidebar(ctx, p),
		ui.PageContent(Class("flex flex-col"), ui.Panel(Class("grow"),
			Form(ID("test_create_form"),
				H2(ui.T(ctx, "createTest")),
				ui.Field(ui.T(ctx, "id"), ui.Input(ID("vID"), Type("number"), Value(strconv.Itoa(p.NextVID)), Required())),
				ui.Field(ui.T(ctx, "score"),
					ui.Input(ID("score"), Type("number"), Min("0"), Max("100"), Step(scoreStep(pb)), Value("0"), Required()),
				),
				ioPanel("input"),
				ioPanel("output"),
				ui.SubmitButton(Class("mb-2"), ui.T(ctx, "button.add")),
			),
		)),
	), script("test_add.js", map[string]any{"PBID": pb.ID})}
}

// TestEdit edits one test's ID, score and data.
func TestEdit(ctx context.Context, p TestsParams) Node {
	pb, t := p.Problem, p.Test
	assetURL := "/assets/problem/" + strconv.Itoa(pb.ID) + "/test/" + strconv.Itoa(t.ID)
	ioArea := func(key, id, val string) Node {
		return Div(Class("mb-3"),
			H3(ui.T(ctx, key), Text(":")),
			ui.Textarea(Style("width:80%;"), Rows("15"), ID(id), Text(val)),
		)
	}
	reupload := func(name, key string) Node {
		// The checkbox enables the file input (test_edit.js); each control has its own name.
		return ui.ButtonRow(
			ui.Checkbox(Span(ID(name+"Label"), Class("text-muted"), ui.T(ctx, key)), ID(name+"Checkbox")),
			ui.Input(ID(name), Type("file"), Disabled(), Aria("label", ui.TS(ctx, key))),
		)
	}
	// The original value is only compared against when it was replaced by a message.
	var origIn, origOut *string
	if !p.Data.OkIn {
		origIn = &p.Data.In
	}
	if !p.Data.OkOut {
		origOut = &p.Data.Out
	}
	return Group{page(ctx, p.Topbar,
		testSidebar(ctx, p),
		ui.PageContent(
			ui.Panel(
				H2(ui.T(ctx, "updateTest", t.VisibleID)),
				Form(ID("test_id_edit_form"),
					ui.Field(Text("ID"), ui.Input(ID("vID"), Type("number"), Value(strconv.Itoa(t.VisibleID)), Min("0"), Required())),
					ui.Field(ui.T(ctx, "score"),
						ui.Input(ID("score"), Type("number"), Value(t.Score.String()), Min("0"), Max("100"), Step(scoreStep(pb)), Required()),
					),
					ui.ButtonRow(
						ui.SubmitButton(ui.T(ctx, "button.update")),
						ui.Button(ui.Danger, ID("test_del_button"), ui.T(ctx, "button.delete")),
					),
				),
				ui.ButtonRow(Class("my-2"),
					ui.LinkButton(assetURL+"/input", Attr("download"), Text("Download input")),
					ui.LinkButton(assetURL+"/output", Attr("download"), Text("Download output")),
				),
				Form(ID("test_edit_form"),
					ioArea("input", "input", p.Data.In),
					ioArea("output", "output", p.Data.Out),
					ui.SubmitButton(Class("mb-2"), ui.T(ctx, "button.update")),
				),
			),
			ui.Panel(
				H2(ui.T(ctx, "updateTestFiles")),
				Form(ID("test_reupload_form"), AutoComplete("off"),
					reupload("newInput", "input"),
					reupload("newOutput", "output"),
					ui.SubmitButton(ui.T(ctx, "button.update")),
				),
			),
		),
	), script("test_edit.js", map[string]any{
		"URL_PREFIX": p.Topbar.URLPrefix,
		"PBID":       pb.ID,
		"TEST_ID":    t.ID,
		"TEST_VID":   t.VisibleID,
		"OK_IN":      p.Data.OkIn,
		"OK_OUT":     p.Data.OkOut,
		"ORIG_IN":    origIn,
		"ORIG_OUT":   origOut,
	})}
}
