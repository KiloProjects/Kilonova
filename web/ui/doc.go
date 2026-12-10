// Package ui is the server-side component layer of the web frontend. It is the
// only place the design classes of web/assets/tailwind.css are written: views in
// the subpackages call the primitives below and add layout utilities (flex, grid,
// gap-*, w-*, hidden, breakpoints) with Class, which every primitive merges into
// its own class attribute. Attributes among a primitive's children land on its
// root element. TestDesignClassBudget fails when a view spells a design class.
//
// Variants are Option values passed among the children, not class strings:
// ui.Button(ui.Danger, …). A primitive panics on an option it does not support;
// a plain html element silently ignores one.
//
//	Concept            Primitive                                Options
//	button             Button, SubmitButton, LinkButton(href)   Danger, Neutral
//	row of buttons     ButtonRow
//	labelled field     Field(label, controls…)
//	control            Input, Select, Textarea
//	checkbox           Checkbox(label, attrs…), CheckboxInput
//	radio              RadioGroup(legend, …) of Radio(label, attrs…)
//	help text          Help
//	panel              Panel, FormPanel, PanelAs(el, …)
//	collapsible        Collapsible(title, …), CollapsiblePanel(title, …)
//	status label       Badge, Pill                              Danger, Success, Primary
//	notice             Alert                                    Danger, Success, Warning
//	table              Table, TableHead(cells…)                 Compact
//	page layout        Page, PageContent, PageFull, Sidebar
//
// The catalog at /admin/ui (adminviews.Catalog) renders all of them with every
// option and is the set of usage examples.
//
// The package also holds the shared pieces that are not primitives: the
// translation helpers T, TRaw and TS, Paginator, Tabs, Score, YesNo,
// ServerTimestamp, UserList, Captcha, PDFViewer, CenteredLayout and the JS and
// EncodeJSON encoders.
package ui
