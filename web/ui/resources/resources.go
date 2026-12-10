// Package resources renders a problem's external resources (editorials, videos, ...).
package resources

import (
	"context"
	"strconv"

	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// TODO stands in for the resource listing and resource page, which aren't built yet.
func TODO(_ context.Context) Node {
	return H1(Text("TODO"))
}

// NewForm creates an external resource for problem problemID; only admins may pre-approve it.
func NewForm(ctx context.Context, problemID int) Node {
	opt := func(typ string) Node {
		return Option(Value(typ), ui.T(ctx, "external_resource.type."+typ))
	}
	return ui.FormPanel(ID("externalResourceForm"), Attr("hx-post", "/problems/"+strconv.Itoa(problemID)+"/externalResources/create"),
		H1(ui.T(ctx, "header.external_resources.new")),
		ui.Field(ui.T(ctx, "name"), ui.Input(Type("text"), Name("name"), Required())),
		ui.Field(ui.T(ctx, "description"), ui.Input(Type("text"), Name("description"))),
		ui.Field(ui.T(ctx, "url"), ui.Input(Type("url"), Name("url"), Required())),
		ui.Field(ui.T(ctx, "external_resource.type.label"), ui.Select(Name("type"),
			opt("editorial"), opt("video"), opt("solution"), opt("article"), opt("other"),
		)),
		If(user.UserBriefContext(ctx).IsAdmin(), ui.Checkbox(ui.T(ctx, "preApprovedResource"), Name("preApproved"), Checked())),
		ui.SubmitButton(ui.T(ctx, "button.create")),
	)
}
