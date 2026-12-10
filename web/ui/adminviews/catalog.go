package adminviews

import (
	"context"
	"strings"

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

		catalogSection("Colour tokens", "bg-surface, text-fg-muted, border-line, … · values: the token block of web/assets/tailwind.css", ui.Panel(
			Form(ID("token-overrides"), Class("grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-x-4"),
				tokenOverride("hue-brand", Type("range"), Min("0"), Max("360"), Class("w-40 align-middle")),
				tokenOverride("hue-neutral", Type("range"), Min("0"), Max("360"), Class("w-40 align-middle")),
				Map(themeColours, func(name string) Node {
					return tokenOverride(name, Type("color"), Class("h-8 w-12 align-middle"))
				}),
				ui.ButtonRow(Class("my-2"), ui.Button(ui.Neutral, Attr("onclick", "this.form.reset()"), Text("Reset"))),
			),
			ui.Help(Text("Each control sets its token on <html>, for this page only: nothing is saved. A hue moves every colour derived from it; a picked colour replaces one token.")),
			Div(Class("grid grid-cols-2 md:grid-cols-4 lg:grid-cols-7 gap-2 my-2"), Map(colourTokens, func(name string) Node {
				return Div(Class("text-sm"),
					Div(Class("h-10 rounded-md border border-line"), Style("background-color: var(--"+name+")")),
					Text(name))
			})),
			ui.Help(Text("Each pair below has to stay readable in both modes: the number is its measured contrast ratio, and 4.5 is the minimum.")),
			Div(Class("flex flex-wrap gap-2 my-2"), Map(solidFills, func(bg string) Node {
				return Span(Class(bg+" text-on-solid rounded-md px-2 py-1"), Text("on-solid on "+strings.TrimPrefix(bg, "bg-")), ratioSlot())
			})),
			Div(Class("grid grid-cols-1 md:grid-cols-3 gap-2 my-2"), Map(textSurfaces, func(bg string) Node {
				return Div(Class(bg+" rounded-md border border-line p-2"), Map(textTokens, func(fg string) Node {
					return P(Class(fg), Text(strings.TrimPrefix(fg, "text-")+" on "+strings.TrimPrefix(bg, "bg-")), ratioSlot())
				}))
			})),
			ui.Alert(ui.Danger, Text("fg on the danger tint"), ratioSlot()),
			ui.Alert(ui.Success, Text("fg on the success tint"), ratioSlot()),
			ui.Alert(ui.Warning, Text("fg on the warning tint"), ratioSlot()),
			Script(Raw(tokenOverridesJS)),
		)),
	}
}

// colourTokens is every colour token of tailwind.css, in the order of its block.
var colourTokens = []string{
	"page", "surface", "surface-2", "raised", "hover", "field", "code", "line", "line-strong",
	"fg", "fg-soft", "fg-muted", "link",
	"primary", "danger", "success", "warning", "accent", "on-solid",
	"tag-author", "tag-contest", "tag-method", "tag-other",
	"scrim", "on-score", "neutral", "on-neutral",
}

// themeColours are the tokens a theme is expected to set, besides the two hues:
// the catalog has a picker for each.
var themeColours = []string{"primary", "link", "danger", "success", "warning", "accent", "tag-author", "tag-contest", "tag-method", "tag-other"}

// tokenOverride is a control that sets one token while the page is open. The bare
// Input is deliberate: a range or a colour input is a native control, and the
// styles of ui.Input would break it.
func tokenOverride(name string, attrs ...Node) Node {
	return ui.Field(Text(name), Input(Data("token", "--"+name), Group(attrs)))
}

// ratioSlot is where the script writes the contrast ratio of the sample it is in:
// the sample's text colour against the nearest background behind it.
func ratioSlot() Node { return Span(Class("ml-2 font-bold"), Data("ratio", "")) }

// In a block, so that running it again after an htmx swap does not redeclare anything.
const tokenOverridesJS = `{
	const overrides = document.getElementById("token-overrides"), root = document.documentElement
	const px = new OffscreenCanvas(1, 1).getContext("2d", {willReadFrequently: true})
	// Whatever a colour is written in (oklch, color-mix), it is painted and read back as sRGB.
	const rgb = colour => {
		px.fillStyle = colour
		px.fillRect(0, 0, 1, 1)
		return [...px.getImageData(0, 0, 1, 1).data.slice(0, 3)]
	}
	const hex = colour => "#" + rgb(colour).map(v => v.toString(16).padStart(2, "0")).join("")
	// WCAG 2 relative luminance and contrast ratio.
	const luminance = colour => {
		const [r, g, b] = rgb(colour).map(v => v / 255).map(v => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
		return 0.2126 * r + 0.7152 * g + 0.0722 * b
	}
	const ratio = sample => {
		let behind = sample
		while (getComputedStyle(behind).backgroundColor === "rgba(0, 0, 0, 0)") behind = behind.parentElement
		const [light, dark] = [luminance(getComputedStyle(sample).color), luminance(getComputedStyle(behind).backgroundColor)].sort((a, b) => b - a)
		return (light + 0.05) / (dark + 0.05)
	}
	// Every control that is not overridden shows what its token is now, so a
	// picker follows a hue slider and the mode switch; then the pairs are measured again.
	const sync = () => {
		for (const el of overrides.elements) {
			if (!el.dataset.token || root.style.getPropertyValue(el.dataset.token)) continue
			const value = getComputedStyle(root).getPropertyValue(el.dataset.token).trim()
			el.value = el.defaultValue = el.type === "color" ? hex(value) : value
		}
		for (const slot of document.querySelectorAll("#colour-tokens [data-ratio]")) {
			const r = ratio(slot.parentElement)
			slot.textContent = r.toFixed(2) + (r < 4.5 ? " (under 4.5)" : "")
		}
	}
	sync()
	overrides.addEventListener("input", e => {
		root.style.setProperty(e.target.dataset.token, e.target.value)
		sync()
	})
	overrides.addEventListener("reset", () => {
		for (const el of overrides.elements) if (el.dataset.token) root.style.removeProperty(el.dataset.token)
		sync()
	})
	document.addEventListener("kn-theme-change", sync)
}`

// The pairs the readability rule covers. They are whole class names because
// Tailwind only generates a utility it finds spelled out in a source file.
var (
	solidFills   = []string{"bg-primary", "bg-danger", "bg-success", "bg-accent", "bg-tag-author", "bg-tag-contest", "bg-tag-method", "bg-tag-other"}
	textSurfaces = []string{"bg-page", "bg-surface", "bg-surface-2"}
	textTokens   = []string{"text-fg", "text-fg-soft", "text-fg-muted", "text-link"}
)

// catalogSection is one family: its title, the calls it documents, and the examples.
// The catalog is a developer page, so its content is not translated.
func catalogSection(title, api string, examples ...Node) Node {
	return Section(ID(kilonova.MakeSlug(title)), Class("my-6"), H2(Text(title)), ui.Help(Code(Text(api))), Group(examples))
}
