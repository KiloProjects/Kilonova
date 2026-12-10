package editors

import (
	"context"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// AttachmentEditorParams drives the attachment manager. Exactly one of Problem and BlogPost is set.
type AttachmentEditorParams struct {
	Attachments []*kilonova.Attachment
	Problem     *kilonova.Problem
	BlogPost    *kilonova.BlogPost

	// Updaters maps Attachment.LastUpdatedBy to the user; missing users render as "-".
	Updaters map[int]*kilonova.UserBrief

	APIPrefix string // e.g. /problem/{id} or /blogPosts/{id}, no trailing slash
}

// AttachmentEditor renders the attachment manager.
func AttachmentEditor(ctx context.Context, p AttachmentEditorParams) Node {
	// attName is the <kn-att-name> web component, which links to the attachment.
	attName := func(a *kilonova.Attachment, editable string) Node {
		var owner Node
		switch {
		case p.Problem != nil:
			owner = Attr("pbid", strconv.Itoa(p.Problem.ID))
		case p.BlogPost != nil:
			owner = Group{Attr("postid", strconv.Itoa(p.BlogPost.ID)), Attr("postslug", p.BlogPost.Slug)}
		}
		return El("kn-att-name", owner, Attr("attid", strconv.Itoa(a.ID)), Attr("orgname", a.Name), Attr("editable", editable))
	}
	hasAtts := len(p.Attachments) > 0

	return Group{
		If(p.Problem == nil && p.BlogPost == nil, ui.Panel(Text("ERROR"))),
		script("att_flags", "const apiPrefix = "+js(p.APIPrefix)+";"),
		ui.Page(
			ui.PageContent(
				ui.Panel(
					H2(ui.T(ctx, "header.edit.attachments")),
					If(hasAtts, Group{
						ui.Table(Class("my-2"),
							THead(Tr(
								Th(Scope("col"), Class("w-1/12"), ui.CheckboxInput(ID("selectAllBox"), AutoComplete("off"))),
								Th(Scope("col"), Class("w-1/2"), ui.T(ctx, "name")),
								Th(Scope("col"), Class("w-1/12"), ui.T(ctx, "size")),
								Th(Scope("col"), Class("w-1/12"), ui.T(ctx, "visible")),
								Th(Scope("col"), Class("w-1/12"), ui.T(ctx, "private")),
								Th(Scope("col"), Class("w-1/12"), ui.T(ctx, "exec")),
								Th(Scope("col"), Class("w-1/12")),
							)),
							TBody(ID("att-body"), Map(p.Attachments, func(a *kilonova.Attachment) Node {
								id := strconv.Itoa(a.ID)
								return Tr(ID("row-att-"+id),
									Td(ui.CheckboxInput(ID("pb-att-"+id), AutoComplete("off"))),
									Td(ID("name-att-"+id), attName(a, "true")),
									Td(ID("size-att-"+id), Text(strconv.Itoa(a.Size))),
									Td(ui.CheckboxInput(ID("visible-att-"+id), If(a.Visible, Checked()))),
									Td(ui.CheckboxInput(ID("private-att-"+id), If(a.Private, Checked()))),
									Td(ui.CheckboxInput(ID("exec-att-"+id), If(a.Exec, Checked()))),
									Td(ui.ButtonRow(Class("justify-center"),
										ui.Button(Attr("onclick", "toggleEdit("+id+")"), I(Class("fas fa-edit"))),
										If(p.Problem != nil && (a.Name == "statement-ro.pdf" || a.Name == "statement-en.pdf"),
											ui.Button(Attr("onclick", "transcribeStatement("+js(a.Name)+")"), Text("Transcribe"))),
									)),
								)
							})),
						),
						ui.ButtonRow(Class("my-2"),
							ui.Button(ui.Danger, Attr("onclick", "deleteAttachments()"), ui.T(ctx, "deleteAttachments")),
							ui.Button(Attr("onclick", "updateAttachments()"), ui.T(ctx, "updateAttachments")),
						),
					}),
					If(!hasAtts, ui.T(ctx, "noAttachments")),
				),
				script("att_table"),
				ui.Panel(Class("hidden"), ID("editAttView"),
					H2(Class("inline-block mb-2"), ui.T(ctx, "edit_attachment"), Text(" "), Code(ID("ediAttNameView"))),
					Form(ID("editAttForm"), AutoComplete("off"),
						Input(Type("hidden"), ID("editAttID")),
						Input(Type("hidden"), ID("editAttName")),
						ui.Field(ui.T(ctx, "contents"), Textarea(ID("attEditContent"), Class("hidden"))),
						ui.SubmitButton(ui.T(ctx, "button.update")),
					),
				),
				ui.CollapsiblePanel(ui.T(ctx, "create_attachment"), ID("addDetails"),
					Form(ID("addAttForm"), AutoComplete("off"),
						ui.Field(ui.T(ctx, "name"),
							ui.Input(Type("text"), Class("w-full"), Placeholder(ui.TS(ctx, "name")+"..."), ID("attCreateName"), Required()),
						),
						ui.Field(ui.T(ctx, "contents"), Textarea(ID("attCreateContent"), Class("hidden"))),
						ui.Checkbox(ui.T(ctx, "private"), ID("attCreatePrivate")),
						// att_upload.js hides this row while the attachment is private
						Div(ID("visibleCreateLabel"), ui.Checkbox(ui.T(ctx, "visible"), ID("attCreateVisible"))),
						ui.Checkbox(ui.T(ctx, "exec"), ID("attCreateExec")),
						ui.SubmitButton(ui.T(ctx, "button.add")),
					),
				),
				script("att_edit"),
				script("att_add"),
				ui.Panel(
					H2(ui.T(ctx, "header.edit.attachment_history")),
					If(hasAtts, ui.Table(Class("my-2"),
						THead(Tr(
							Th(Scope("col"), Class("w-1/2"), ui.T(ctx, "name")),
							Th(Scope("col"), Class("w-1/4"), ui.T(ctx, "last_updated_at")),
							Th(Scope("col"), Class("w-1/4"), ui.T(ctx, "last_updated_by")),
						)),
						TBody(ID("att-body"), Map(p.Attachments, func(a *kilonova.Attachment) Node {
							return Tr(
								Td(attName(a, "false")),
								Td(ui.ServerTimestamp(a.LastUpdatedAt)),
								Td(updater(p.Updaters, a.LastUpdatedBy)),
							)
						})),
					)),
					If(!hasAtts, ui.T(ctx, "noAttachments")),
				),
			),
			ui.Sidebar(
				ui.FormPanel(ID("attCreate"), AutoComplete("off"),
					H2(ui.T(ctx, "header.edit.attachment_create")),
					ui.Field(ui.T(ctx, "file"), ui.Input(ID("attFile"), Type("file"), Required(), Multiple())),
					// att_upload.js shows the name only for a single file
					ui.Field(ui.T(ctx, "name"), ID("attUploadNameLabel"), ui.Input(ID("attUploadName"), Type("text"))),
					ui.Checkbox(ui.T(ctx, "private"), ID("attUploadPrivate")),
					// att_upload.js hides this row while the attachment is private
					Div(ID("visibleUploadLabel"), ui.Checkbox(ui.T(ctx, "visible"), ID("attUploadVisible"))),
					ui.Checkbox(ui.T(ctx, "exec"), ID("attUploadExec")),
					ui.SubmitButton(ui.T(ctx, "button.upload")),
				),
				script("att_upload"),
			),
		),
	}
}

func updater(users map[int]*kilonova.UserBrief, id *int) Node {
	if id == nil || users[*id] == nil {
		return Text("-")
	}
	u := users[*id]
	return A(Href("/profile/"+u.Name),
		Img(Class("rounded-sm inline-block mr-2"), Src("/profile/"+u.Name+"/avatar?s=32"), Width("32"), Height("32"), Alt("Avatar")),
		Text(" "+u.Name),
	)
}
