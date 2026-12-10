// Package adminviews renders admin-only pages.
package adminviews

import (
	"context"
	"fmt"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type UsersListParams struct {
	Users      []*kilonova.UserBrief
	Name       string
	Pagination Node // nil when there's a single page
}

func UsersList(ctx context.Context, params UsersListParams) Node {
	return ui.Panel(
		H1(ui.T(ctx, "users")),
		// autocomplete=off: Back/Forward reload the page, and Firefox would restore the form values of the page left behind.
		Form(Method("GET"), Attr("hx-boost", "true"), AutoComplete("off"), ui.ButtonRow(
			ui.Field(ui.T(ctx, "name"), ui.Input(Class("my-1"), Type("text"), Name("name"), Placeholder("AlexVasiluta"), AutoComplete("off"), Value(params.Name))),
			ui.SubmitButton(ui.T(ctx, "search_user")),
		)),
		params.Pagination,
		If(len(params.Users) > 0, ui.Table(
			THead(Tr(
				Th(Class("w-1/12"), Scope("col"), ui.T(ctx, "id")),
				Th(Scope("col"), Text("User")),
				Th(Scope("col"), ui.T(ctx, "admin")),
				Th(Scope("col"), ui.T(ctx, "proposer")),
			)),
			TBody(Map(params.Users, userRow)),
		)),
		If(len(params.Users) == 0, Div(Class("text-4xl mx-auto my-auto w-full mt-10 mb-10 text-center"), ui.T(ctx, "noUserFound"))),
	)
}

func userRow(u *kilonova.UserBrief) Node {
	return Tr(
		Td(Text(strconv.Itoa(u.ID))),
		Td(
			A(Href("/profile/"+u.Name), Class("inline-flex align-middle items-center"),
				Img(Width("32"), Height("32"), Class("flex-none mr-2 rounded-sm"), Src(fmt.Sprintf("/profile/%s/avatar?s=32", u.Name)), Loading("lazy")),
				Text(" "+u.Name),
				If(u.DisplayName != "", Text(" ("+u.DisplayName+")")),
			),
		),
		Td(ui.YesNo(u.Admin)),
		Td(ui.YesNo(u.Proposer)),
	)
}
