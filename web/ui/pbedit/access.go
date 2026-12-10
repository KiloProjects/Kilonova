package pbedit

import (
	"context"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/problems"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type AccessParams struct {
	Problem      *kilonova.Problem
	Topbar       *problems.TopbarParams
	Editors      []*kilonova.UserBrief
	Viewers      []*kilonova.UserBrief
	AuthedUserID int
}

// Access is the problem's access control page.
func Access(ctx context.Context, p AccessParams) Node {
	return Group{page(ctx, p.Topbar,
		ui.PageContent(
			ui.Panel(
				H2(ui.T(ctx, "header.edit.access_control")),
				Div(ID("access_lists"),
					ui.UserList(ctx, ui.UserListParams{ID: "editors_list", Title: ui.T(ctx, "editors"), Users: p.Editors, Open: true, Action: ui.StripAccessAction(ctx, p.AuthedUserID)}),
					ui.UserList(ctx, ui.UserListParams{ID: "viewers_list", Title: ui.T(ctx, "viewers"), Users: p.Viewers, Open: true, Action: ui.StripAccessAction(ctx, p.AuthedUserID)}),
				),
			),
		),
		ui.Sidebar(
			ui.Panel(
				H2(ui.T(ctx, "add_user")),
				ui.Field(ui.T(ctx, "username"),
					ui.Input(Class("my-1"), Type("text"), ID("userToAdd"), Placeholder("AlexVasiluta"), AutoComplete("off")),
				),
				ui.ButtonRow(Class("my-2"),
					ui.Button(Attr("onclick", "addEditor()"), ui.T(ctx, "add_editor")),
					ui.Button(Attr("onclick", "addViewer()"), ui.T(ctx, "add_viewer")),
				),
			),
		),
	), script("access.js", map[string]any{"PBID": p.Problem.ID})}
}
