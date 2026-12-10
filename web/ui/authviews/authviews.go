// Package authviews renders the login, logout and OAuth consent pages.
package authviews

import (
	"context"
	"html"

	"github.com/KiloProjects/kilonova/internal/auth"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/components"
	. "maragu.dev/gomponents/html"
)

func LoginPage(ctx context.Context, oidcID, back, errorMessage string, persistent bool) Node {
	return ui.CenteredLayout(LoginForm(ctx, oidcID, back, errorMessage, persistent, true))
}

// LoginForm is the main login form for users. persistent is the state of "keep me signed in";
// centered centers the heading, which only suits the standalone login page.
func LoginForm(ctx context.Context, oidcID, back, errorMessage string, persistent, centered bool) Node {
	return ui.FormPanel(ID("login_form"), Method("POST"), Action("/login"),
		H1(Classes{"mb-4": true, "text-center": centered}, ui.T(ctx, "authenticate")),
		If(errorMessage != "", ui.Alert(ui.Danger, Text(errorMessage))),
		If(oidcID != "", Input(Type("hidden"), Name("oidcID"), Value(oidcID))),
		If(back != "", Input(Type("hidden"), Name("back"), Value(back))),
		Input(Type("hidden"), Name("form_type"), Value("login")),
		ui.Field(ui.T(ctx, "username_email"), ui.Input(Class("w-full"), Type("text"), ID("login_uname"), Name("username"))),
		ui.Field(ui.T(ctx, "password"), ui.Input(Class("w-full"), Type("password"), ID("login_upwd"), Name("password"))),
		ui.Checkbox(ui.T(ctx, "auth.keep_signed_in"), Name("persistent"), Value("true"), If(persistent, Checked())),
		ui.SubmitButton(Class("block mb-3"), ui.T(ctx, "auth.login")),
		If(flags.SignupEnabled.Get(ctx), P(Class("text-gray-600 dark:text-gray-300"), ui.TRaw(ctx, "signupReminder"))),
		P(Class("text-gray-600 dark:text-gray-300"), ui.TRaw(ctx, "forgot_pwd_announcement")),
	)
}

func OAuthGrant(ctx context.Context, authRequest *auth.Request, client *auth.Client) Node {
	return ui.CenteredLayout(
		ui.FormPanel(ID("login_form"), Method("POST"),
			H1(Class("mb-4 text-center"), ui.T(ctx, "authorize_application")),
			P(ui.TRaw(ctx, "authorize_application.description", html.EscapeString(client.Name))),
			P(Class("reset-list"),
				Strong(ui.T(ctx, "authorize_application.scopes")),
				Ul(Map(authRequest.Scopes, func(scope string) Node { return Li(Text(scope)) })),
			),
			Input(Type("hidden"), Name("form_type"), Value("oauth_grant")),
			Input(Type("hidden"), Name("authRequestID"), Value(authRequest.ID.String())),
			ui.ButtonRow(
				ui.SubmitButton(ui.T(ctx, "button.authorize")),
				ui.LinkButton("/", ui.Neutral, ui.T(ctx, "button.cancel")),
			),
		),
	)
}

func ConfirmLogout(ctx context.Context, back string) Node {
	return ui.CenteredLayout(
		ui.FormPanel(Method("POST"), Action("/logout"),
			H1(Class("mb-4"), ui.T(ctx, "auth.confirm_logout")),
			Input(Type("hidden"), Name("back"), Value(back)),
			ui.SubmitButton(ui.T(ctx, "auth.logout")),
		),
	)
}
