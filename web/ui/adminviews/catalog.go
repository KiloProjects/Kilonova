package adminviews

import (
	"context"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// Catalog shows every primitive of package ui with each option it supports. It is
// the visual reference for the design and the canonical set of usage examples;
// its render test is what catches a primitive that panics.
func Catalog(ctx context.Context) Node {
	return Group{
		H1(ui.T(ctx, "panel.ui_catalog")),

		catalogSection("Buttons", "ui.Button, ui.SubmitButton, ui.LinkButton(href, …) · ui.Danger, ui.Neutral · ui.ButtonRow", ui.Panel(
			ui.ButtonRow(Class("my-2"),
				ui.Button(Text("Add problem")),
				ui.Button(ui.Neutral, Text("Cancel")),
				ui.Button(ui.Danger, I(Class("fas fa-trash")), Text(" Delete")),
				ui.Button(Disabled(), Text("Disabled")),
			),
			ui.ButtonRow(Class("my-2"),
				ui.SubmitButton(Text("Save")),
				ui.SubmitButton(ui.Neutral, Text("Preview")),
				ui.SubmitButton(ui.Danger, Text("Delete contest")),
			),
			ui.ButtonRow(Class("my-2"),
				ui.LinkButton("#buttons", Text("View problem")),
				ui.LinkButton("#buttons", ui.Neutral, I(Class("fas fa-download")), Text(" Download archive")),
				ui.LinkButton("#buttons", ui.Danger, Text("Leave contest")),
			),
			ui.ButtonRow(Class("my-2"),
				ui.Checkbox(Text("Include secrets")),
				ui.Button(Text("Export")),
			),
			ui.Help(Text("Buttons have no margin: each row above is a ui.ButtonRow, which also suits a control next to its button.")),
		)),

		catalogSection("Form fields", "ui.Field(label, …), ui.Input, ui.Select, ui.Textarea, ui.Checkbox(label, attrs…), ui.CheckboxInput, ui.Radio, ui.RadioGroup(legend, …), ui.Help", ui.Panel(
			ui.Field(Text("Name"), ui.Input(Type("text"), Name("name"), Value("Sum of two numbers"))),
			ui.Field(Text("Time limit"), ui.Input(Type("number"), Class("w-24"), Value("1"), Step("0.1")), Text(" seconds")),
			ui.Field(Text("Read-only"), ui.Input(Type("text"), Value("sum.in"), Disabled())),
			ui.Field(Text("Language"), ui.Select(Option(Text("C++17")), Option(Selected(), Text("Python 3")), Option(Text("Rust")))),
			ui.Field(Text("Description"), ui.Textarea(Class("block w-full"), Rows("3"), Text("Given two integers, print their sum."))),
			ui.Help(Text("Help text: shown under a control or a heading.")),
			ui.Checkbox(Text("Visible"), Name("visible"), Checked()),
			ui.Checkbox(Text("Per-user time limit")),
			ui.Checkbox(Text("Whitelist (disabled)"), Disabled()),
			ui.RadioGroup(Text("Difficulty"),
				ui.Radio(Text("Easier"), Name("vote"), Value("easier")),
				ui.Radio(Text("Harder"), Name("vote"), Value("harder"), Checked()),
				ui.Radio(Text("No opinion (disabled)"), Name("vote"), Value("none"), Disabled()),
			),
			P(Text("Bare box, for a table cell: "), ui.CheckboxInput(Aria("label", "Select row"))),
		)),

		catalogSection("Panels and collapsibles", "ui.Panel, ui.FormPanel, ui.PanelAs(el, …), ui.Collapsible(title, …), ui.CollapsiblePanel(title, …)",
			ui.Panel(
				H2(Text("Panel")),
				P(Text("Headings are ordinary children.")),
				ui.Panel(P(Text("A panel inside a panel takes the second surface colour."))),
				ui.Collapsible(Text("Collapsible"), P(Text("Closed until Open() is among the children."))),
			),
			ui.FormPanel(Attr("onsubmit", "return false"), // Enter in the field would reload the page
				H2(Text("FormPanel")),
				ui.Field(Text("Username"), ui.Input(Type("text"), AutoComplete("off"))),
				ui.Button(Text("Does not submit")),
			),
			ui.PanelAs(Nav, Text("PanelAs(Nav, …) keeps the semantic element.")),
			ui.CollapsiblePanel(Text("CollapsiblePanel"), Open(), P(Text("Open() and ID() land on the <details>."))),
		),

		catalogSection("Badges", "ui.Badge, ui.Pill · ui.Success, ui.Danger, ui.Primary", ui.Panel(
			Div(Class("flex flex-wrap items-center gap-2 my-2"), ui.Badge(Text("Registered")), ui.Badge(ui.Success, Text("Published")), ui.Badge(ui.Danger, Text("Unpublished")), ui.Badge(ui.Primary, Text("New"))),
			Div(Class("flex flex-wrap items-center gap-2 my-2"), ui.Pill(Text("100")), ui.Pill(ui.Success, Text("Accepted")), ui.Pill(ui.Danger, Text("Wrong answer")), ui.Pill(ui.Primary, Text("3 attempts"))),
		)),

		catalogSection("Alerts", "ui.Alert · ui.Success, ui.Warning, ui.Danger", ui.Panel(
			ui.Alert(Text("The contest starts in two hours.")),
			ui.Alert(ui.Success, Text("Settings saved.")),
			ui.Alert(ui.Warning, Text("Scores below 100 were not published.")),
			ui.Alert(ui.Danger, Text("Invalid username or password.")),
		)),

		catalogSection("Tables", "ui.Table, ui.TableHead(cells…) · ui.Compact", ui.Panel(
			ui.Table(
				ui.TableHead(Text("ID"), Text("Problem"), Text("Notes")),
				TBody(
					Tr(Th(Scope("row"), Text("1")), Td(A(Href("#tables"), Text("sum"))), Td(Text("Plain Tr, Th and Td: no class on any of them."))),
					Tr(Th(Scope("row"), Text("2")), Td(A(Href("#tables"), Text("permutations"))), Td(
						Text("A table nested in a cell is not styled:"),
						Table(TBody(Tr(Td(Text("nested")), Td(Text("cells"))))),
					)),
				),
			),
			ui.Table(ui.Compact,
				ui.TableHead(Text("ID"), Text("Author"), Text("Score")),
				TBody(
					Tr(Td(Text("90211")), Td(Text("AlexVasiluta")), Td(Text("100"))),
					Tr(Td(Text("90210")), Td(Text("guest")), Td(Text("40"))),
				),
			),
		)),

		catalogSection("Page layout", "ui.Page, ui.PageContent, ui.Sidebar, ui.PageFull",
			ui.Page(
				ui.PageContent(ui.Panel(H2(Text("PageContent")), P(Text("Three of four columns on a large screen. The column is not a panel: a panel goes inside.")))),
				ui.Sidebar(ui.Panel(H2(Text("Sidebar")), P(Text("An <aside>; stacks under the content on a small screen.")))),
			),
			ui.Page(
				ui.Sidebar(Class("lg:order-last"), ui.Panel(H2(Text("Sidebar, first in source")), P(Text(`Class("lg:order-last") shows it after the content on a large screen.`)))),
				ui.PageContent(ui.Panel(H2(Text("PageContent")), P(Text("Second in source.")))),
			),
			ui.Page(ui.PageFull(ui.Panel(H2(Text("PageFull")), P(Text("All four columns."))))),
		),
	}
}

// catalogSection is one family: its title, the calls it documents, and the examples.
// The catalog is a developer page, so its content is not translated.
func catalogSection(title, api string, examples ...Node) Node {
	return Section(ID(kilonova.MakeSlug(title)), Class("my-6"), H2(Text(title)), ui.Help(Code(Text(api))), Group(examples))
}
