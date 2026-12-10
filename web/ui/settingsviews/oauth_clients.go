// Package settingsviews renders OAuth client management and authorized-app pages.
package settingsviews

import (
	"context"
	"fmt"
	"strings"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/internal/auth"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type OAuthClientsParams struct {
	Clients []*auth.Client
	// Authors is only set on the admin overview, where the author column is shown
	Authors map[int]*kilonova.UserBrief
	// ShowCreate enables the creation form (settings page)
	ShowCreate bool

	// Set right after creation, the secret is shown only once
	CreatedID     string
	CreatedSecret string
	Error         string
}

func appTypeName(t auth.ApplicationType) string {
	switch t {
	case auth.ApplicationTypeWeb:
		return "Web"
	case auth.ApplicationTypeNative:
		return "Native"
	case auth.ApplicationTypeUserAgent:
		return "User Agent (SPA)"
	default:
		return "?"
	}
}

func OAuthClients(ctx context.Context, params OAuthClientsParams) Node {
	admin := params.Authors != nil
	return ui.Panel(
		H1(ui.T(ctx, "oauth_clients")),
		If(params.Error != "", ui.Alert(ui.Danger, Text(params.Error))),
		If(params.CreatedSecret != "", ui.Panel(
			H2(ui.T(ctx, "oauth_clients.created")),
			P(ui.T(ctx, "oauth_clients.secret_warning")),
			P(Text("Client ID: "), Code(Text(params.CreatedID))),
			P(Text("Client Secret: "), Code(Text(params.CreatedSecret))),
		)),
		If(params.ShowCreate, createForm(ctx)),
		If(len(params.Clients) > 0, ui.Table(
			ui.TableHead(
				ui.T(ctx, "name"),
				Text("Client ID"),
				ui.T(ctx, "oauth_clients.app_type"),
				ui.T(ctx, "oauth_clients.redirects"),
				If(admin, ui.T(ctx, "author")),
				ui.T(ctx, "created_at"),
				Text(""), // actions
			),
			TBody(Map(params.Clients, func(c *auth.Client) Node {
				return Tr(
					Td(Text(c.Name), If(c.DeveloperMode, Group{Text(" "), ui.Badge(Text("dev"))})),
					Td(Code(Text(c.ID.String()))),
					Td(Text(appTypeName(c.AppType))),
					Td(Text(strings.Join(c.AllowedRedirects, ", "))),
					If(admin, Td(author(c, params.Authors))),
					Td(ui.ServerTimestamp(c.CreatedAt)),
					Td(confirmForm(fmt.Sprintf("/settings/oauth/%s/delete", c.ID), ui.TS(ctx, "oauth_clients.delete_confirm"),
						If(admin, Input(Type("hidden"), Name("back"), Value("admin"))),
						ui.SubmitButton(ui.Danger, ui.T(ctx, "button.delete")),
					)),
				)
			})),
		)),
		If(len(params.Clients) == 0, Div(Class("text-2xl text-center my-6"), ui.T(ctx, "oauth_clients.none"))),
	)
}

func createForm(ctx context.Context) Node {
	return ui.FormPanel(Method("POST"), Action("/settings/oauth"), AutoComplete("off"),
		H2(ui.T(ctx, "oauth_clients.create")),
		ui.Field(ui.T(ctx, "name"), ui.Input(Class("block w-full"), Type("text"), Name("name"), Required())),
		ui.Field(ui.T(ctx, "oauth_clients.app_type"), ui.Select(Class("block"), Name("app_type"),
			Option(Value("web"), Selected(), Text(appTypeName(auth.ApplicationTypeWeb))),
			Option(Value("native"), Text(appTypeName(auth.ApplicationTypeNative))),
			Option(Value("userAgent"), Text(appTypeName(auth.ApplicationTypeUserAgent))),
		)),
		ui.Field(ui.T(ctx, "oauth_clients.redirects"), ui.Textarea(Class("block w-full"), Name("redirects"), Rows("3"), Required(), Placeholder("https://example.com/callback"))),
		ui.Field(ui.T(ctx, "oauth_clients.post_logout_redirects"), ui.Textarea(Class("block w-full"), Name("post_logout_redirects"), Rows("2"))),
		ui.Checkbox(ui.T(ctx, "oauth_clients.dev_mode"), Name("dev_mode"), Value("true")),
		Div(ui.SubmitButton(ui.T(ctx, "button.create"))),
	)
}

func author(c *auth.Client, authors map[int]*kilonova.UserBrief) Node {
	if c.AuthorID == nil || authors[*c.AuthorID] == nil {
		return Text("-")
	}
	name := authors[*c.AuthorID].Name
	return A(Href("/profile/"+name), Text(name))
}

func AuthorizedApps(ctx context.Context, clients []*auth.Client) Node {
	return ui.Panel(
		H1(ui.T(ctx, "authorized_apps")),
		If(len(clients) > 0, ui.Table(
			ui.TableHead(ui.T(ctx, "name"), Text("")),
			TBody(Map(clients, func(c *auth.Client) Node {
				return Tr(
					Td(Text(c.Name)),
					Td(confirmForm(fmt.Sprintf("/settings/integrations/%s/revoke", c.ID), ui.TS(ctx, "authorized_apps.revoke_confirm"),
						ui.SubmitButton(ui.Danger, ui.T(ctx, "button.revoke")),
					)),
				)
			})),
		)),
		If(len(clients) == 0, Div(Class("text-2xl text-center my-6"), ui.T(ctx, "authorized_apps.none"))),
	)
}

// confirmForm POSTs to action after the browser confirms message.
func confirmForm(action, message string, children ...Node) Node {
	return Form(Method("POST"), Action(action), Data("confirm", message), Attr("onsubmit", "return confirm(this.dataset.confirm)"), Group(children))
}
