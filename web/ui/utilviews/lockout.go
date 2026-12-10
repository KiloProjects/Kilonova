// Package utilviews holds one-off full pages.
package utilviews

import (
	"context"

	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// UserLockout forces the logged-in user to pick a new username before using the site.
func UserLockout(ctx context.Context) Node {
	name := user.UserBriefContext(ctx).Name
	return Group{
		ui.CenteredLayout(
			Form(ID("logoutForm"), Method("POST"), Action("/logout")),
			ui.FormPanel(ID("forceUpdateForm"), AutoComplete("off"),
				H1(ui.T(ctx, "usernameChangeForced")),
				P(Class("my-2"), ui.T(ctx, "usernameChangeDetails")),
				P(ui.T(ctx, "usernameChangeUniqueRemark")),
				Div(Class("block my-2"),
					Span(Class("form-label"), ui.T(ctx, "currentUsername"), Text(":")), Text(" "),
					Strong(Class("text-lg"), Text(name)),
				),
				ui.Field(ui.T(ctx, "newUsername"), ui.Input(ID("forcedNewUsername"), Type("text"), Required())),
				// Only warn users whose current name is valid, so old-style usernames aren't scared off.
				If(user.ValidUsername(name) == nil, ui.Help(Class("mb-2"), ui.T(ctx, "usernameChangeWarning"))),
				ui.ButtonRow(
					ui.SubmitButton(ui.T(ctx, "button.update")),
					ui.SubmitButton(ui.Neutral, FormAttr("logoutForm"), ui.T(ctx, "auth.logout")),
				),
			),
		),
		// TODO: don't use this JS for updating usernames
		Script(Raw(`async function updateUsername(e) {
	e.preventDefault();
	const data = {
		newName: document.getElementById("forcedNewUsername").value,
	};
	const rez = await bundled.postCall("/user/updateName", data);
	if (rez.status == "error") {
		bundled.apiToast(rez);
		return;
	}
	window.location.reload();
}

document.getElementById("forceUpdateForm").addEventListener("submit", updateUsername);`)),
	}
}
