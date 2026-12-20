// Package userviews renders the user profile, settings and Discord link pages.
package userviews

import (
	"context"
	"html"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/bwmarrin/discordgo"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// Topbar is the profile header with the overview/submissions/settings tabs. page is
// "overview", "submissions" or "settings".
func Topbar(ctx context.Context, u *kilonova.UserFull, page string) Node {
	authed := user.UserBriefContext(ctx)
	admin := authed.IsAdmin()
	self := authed.IsAuthed() && authed.ID == u.ID
	name := Text(u.Name)
	if u.DisplayName != "" {
		name = Text(u.DisplayName + " (" + u.Name + ")")
	}
	return ui.Panel(
		Img(Class("rounded-lg float-right"), Width("128"), Height("128"), Src("/profile/"+u.Name+"/avatar?s=128"), Alt(ui.TS(ctx, "profilePic")+" "+u.Name)),
		H1(
			If(admin, Group{ui.Badge(ui.Primary, Text("#"+strconv.Itoa(u.ID))), Text(" ")}),
			name,
		),
		P(ui.T(ctx, "created_at"), Text(": "), ui.ServerTimestamp(u.CreatedAt)),
		If(u.Generated, P(Text("!!!"), ui.T(ctx, "generated_acc"))),
		If(admin || self, P(
			ui.T(ctx, "email"), Text(": "+u.Email+" ("), ui.T(ctx, "email.verified"), Text("? "),
			If(u.VerifiedEmail, ui.T(ctx, "yes")),
			If(!u.VerifiedEmail, Group{ui.T(ctx, "no"), Text(" | "), A(Href("#"), Attr("onclick", "resendEmail()"), ui.T(ctx, "resend"))}),
			Text(")"),
		)),
		Script(Raw(`
async function resendEmail() {
	bundled.apiToast(await bundled.postCall('/user/resendEmail'))
}
`)),
		Div(Style("clear: both;")),
		Nav(Class("mt-1"), ui.Tabs(page,
			ui.Tab{Key: "overview", Href: "/profile/" + u.Name, Label: ui.T(ctx, "profile_nav")},
			ui.Tab{Key: "submissions", Href: "/profile/" + u.Name + "/submissions", Label: ui.T(ctx, "submissions")},
			ui.Tab{Key: "settings", Href: "/settings", Label: ui.T(ctx, "settings"), Hide: !self},
		)),
	)
}

type ProfileParams struct {
	User *kilonova.UserFull
	// BioHTML is the rendered markdown of User.Bio.
	BioHTML string

	SolvedProblems    []*sudoapi.FullProblem
	SolvedCount       int
	AttemptedProblems []*sudoapi.FullProblem
	AttemptedCount    int

	ChangeHistory []*kilonova.UsernameChange
}

func Profile(ctx context.Context, params ProfileParams) Node {
	u := params.User
	authed := user.UserBriefContext(ctx)
	admin := authed.IsAdmin()
	self := authed.IsAuthed() && authed.ID == u.ID

	return Group{
		Topbar(ctx, u, "overview"),
		If(admin, manageUser(ctx, u)),
		If(u.Bio != "" || self, ui.Panel(Class("reset-list statement-content enhance-tables"),
			H2(ui.T(ctx, "about_me_bio"),
				If(self && u.Bio != "", Group{Text(" "), A(Href("/settings#bio"), I(Class("fas fa-edit")), Text(" "), ui.T(ctx, "editBio"))}),
			),
			If(self && u.Bio == "", A(Href("/settings#bio"), I(Class("fas fa-edit")), Text(" "), ui.T(ctx, "createBio"))),
			Raw(params.BioHTML),
		)),
		Script(Rawf(profileJS, u.ID, u.ID)),
		If(params.SolvedCount > 0, ui.Panel(
			H2(countHeading(ctx, admin || self, params.SolvedCount, "oneSolvedProblem", "manySolvedProblems", "solvedProblems")),
			El("kn-pb-solvedby", Attr("enc", ui.EncodeJSON(params.SolvedProblems)), Attr("count", strconv.Itoa(params.SolvedCount)), Attr("userid", strconv.Itoa(u.ID))),
		)),
		If(params.AttemptedCount > 0, ui.Panel(
			H2(countHeading(ctx, admin || self, params.AttemptedCount, "oneAttemptedProblem", "manyAttemptedProblems", "attemptedProblems")),
			El("kn-pb-attemptedby", Attr("enc", ui.EncodeJSON(params.AttemptedProblems)), Attr("count", strconv.Itoa(params.AttemptedCount)), Attr("userid", strconv.Itoa(u.ID))),
		)),
		If(len(params.ChangeHistory) > 1, ui.Panel(Class("reset-list"),
			H2(ui.T(ctx, "usernameChangeHistory")),
			Ul(Map(params.ChangeHistory, func(c *kilonova.UsernameChange) Node {
				return Li(Code(Text(c.Name)), Text(" ("), ui.ServerTimestamp(c.ChangedAt), Text(")"))
			})),
		)),
	}
}

func countHeading(ctx context.Context, exact bool, cnt int, oneKey, manyKey, plainKey string) Node {
	switch {
	case !exact:
		return ui.T(ctx, plainKey)
	case cnt == 1:
		return ui.T(ctx, oneKey)
	default:
		return ui.T(ctx, manyKey, cnt)
	}
}

func manageUser(ctx context.Context, u *kilonova.UserFull) Node {
	check := func(id string, checked bool) Node {
		return ui.Checkbox(ui.T(ctx, id), Name(id), ID(id), If(checked, Checked()))
	}
	return Group{
		ui.FormPanel(ID("managerUserForm"), AutoComplete("off"),
			H2(ui.T(ctx, "manageUser")),
			P(ui.LinkButton("/profile/"+u.Name+"/sessions", ui.T(ctx, "manage_sessions_btn"))),
			check("can_login", !u.LockedLogin),
			check("must_change_uname", u.NameChangeForced),
			ui.Field(ui.T(ctx, "change_name"), ui.Input(Type("text"), ID("manage_change_name"), Style("filter: none"), Value(u.Name), AutoComplete("off"))),
			ui.ButtonRow(
				ui.SubmitButton(ui.T(ctx, "button.update")),
				If(!u.Admin, ui.Button(ui.Danger, Attr("onclick", "deleteAccount()"), ui.T(ctx, "deleteAccount"))),
				ui.Button(ui.Danger, Attr("onclick", "pruneBio()"), ui.T(ctx, "purgeBio")),
				ui.Button(ui.Danger, Attr("onclick", "deauthAll()"), ui.T(ctx, "deauthAll")),
				ui.Button(ui.Danger, Attr("onclick", "resetPassword()"), ui.T(ctx, "user_manage.reset_password")),
			),
			// resetPassword writes the generated password here, for the admin to pass on.
			P(ID("reset_password_output"), Class("hidden mt-2"),
				ui.T(ctx, "user_manage.new_password"), Text(" "), Code(ID("reset_password_value"), Class("select-all")),
			),
		),
		Script(Rawf(manageUserJS, u.ID, u.ID, u.ID)),
	}
}

// manageUserJS takes the user ID three times.
const manageUserJS = `
async function updateUserStatus(e) {
	e.preventDefault()
	const data = {
		lockout: !document.getElementById("can_login").checked,
		new_name: document.getElementById("manage_change_name").value,
		force_username_change: document.getElementById("must_change_uname").checked,
	}

	const rez = await bundled.postCall("/user/byID/%d/moderation/manage", data)
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	window.location.assign(` + "`/profile/${data.new_name}`" + `);
}

async function deauthAll() {
	const rez = await bundled.postCall("/user/byID/%d/deauthAll", {})
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	bundled.apiToast(rez)
}

async function resetPassword() {
	if(!(await bundled.confirm(bundled.getText("user_manage.reset_password_confirm")))) {
		return
	}
	const rez = await bundled.postCall("/user/byID/%d/moderation/refreshPassword", {})
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	document.getElementById("reset_password_value").textContent = rez.data
	document.getElementById("reset_password_output").classList.remove("hidden")
}

document.getElementById("managerUserForm").addEventListener("submit", updateUserStatus);
`

// profileJS takes the user ID twice.
const profileJS = `
async function deleteAccount() {
	if(!(await bundled.confirm(bundled.getText("delAccConfirmation")))) {
		return
	}

	let res = await bundled.postCall("/user/byID/%d/moderation/deleteUser", {});
	if(res.status === "success") {
		window.history.back();
	}
	bundled.apiToast(res);
}

async function pruneBio() {
	if(!(await bundled.confirm(bundled.getText("bioPruneConfirmation")))) {
		return
	}

	let res = await bundled.postCall("/user/byID/%d/setBio", {bio: "" });
	if(res.status === "success") {
		window.location.reload();
	}
	bundled.apiToast(res);
}
`

type SettingsParams struct {
	User *kilonova.UserFull
	// AvatarHelpHTML is the rendered markdown explaining the avatar choice
	// (changeAvatarWithDiscord or changeAvatarNoDiscord).
	AvatarHelpHTML string
}

func Settings(ctx context.Context, params SettingsParams) Node {
	u := params.User
	return Group{
		Topbar(ctx, u, "settings"),
		ui.Panel(
			H1(Text(" "), ui.T(ctx, "settingsHeader"), Text(" ")),
			P(
				A(Href("/settings/integrations"), ui.T(ctx, "authorized_apps")),
				If(user.UserBriefContext(ctx).IsAdmin(), Group{Text(" | "), A(Href("/settings/oauth"), ui.T(ctx, "oauth_clients"))}),
			),
			ui.Panel(
				H2(Text(" "), ui.T(ctx, "updateBio"), Text(" ")),
				Form(ID("bio_form"),
					ui.Textarea(ID("newBio"), Class("w-full mb-1"), AutoCapitalize("sentences"), AutoComplete("off"), Placeholder("Bio..."), Text(html.UnescapeString(u.Bio))),
					ui.Help(ID("bio_len_notice"), Class("mb-2"), Span(ID("bio_len"), Text(strconv.Itoa(len(u.Bio)))), Text(" / 10000")),
					ui.SubmitButton(Attr("onclick", "updateBio()"), ui.T(ctx, "button.update")),
				),
				Script(Raw(bioLenJS)),
			),
			ui.Panel(
				H2(Text(" "), ui.T(ctx, "updateLang"), Text(" ")),
				Form(ID("lang_form"), AutoComplete("off"),
					ui.Select(ID("langSelect"), Class("block my-2"),
						Option(Value("ro"), If(u.PreferredLanguage == "ro", Selected()), Text("🇷🇴 Română")),
						Option(Value("en"), If(u.PreferredLanguage == "en", Selected()), Text("🇬🇧 English")),
					),
					ui.SubmitButton(ui.T(ctx, "button.update")),
				),
			),
			ui.FormPanel(ID("name_change_form"), AutoComplete("off"),
				H2(ui.T(ctx, "changeName")),
				ui.Field(ui.T(ctx, "newUsername"), ui.Input(Type("text"), ID("name_change_name"), Required())),
				ui.Field(ui.T(ctx, "pwdConfirmation"), ui.Input(Type("password"), ID("name_change_pwd"))),
				ui.SubmitButton(ui.T(ctx, "button.update")),
			),
			ui.FormPanel(ID("avatar_change_form"), AutoComplete("off"),
				H2(ui.T(ctx, "changeAvatar")),
				ui.Select(ID("avatarSelect"), Class("block my-2"),
					Option(Value("gravatar"), If(u.AvatarType == "gravatar", Selected()), Text("Gravatar")),
					Option(Value("discord"), If(u.AvatarType == "discord", Selected()), Text("Discord")),
				),
				Raw(params.AvatarHelpHTML),
				ui.SubmitButton(ui.T(ctx, "button.update")),
			),
			ui.FormPanel(ID("pwd_change_form"),
				H2(Text(" "), ui.T(ctx, "updatePwd"), Text(" ")),
				ui.Field(ui.T(ctx, "password"), ui.Input(Type("password"), ID("pwd_change_org"))),
				ui.Field(ui.T(ctx, "newPwd"), ui.Input(Type("password"), ID("pwd_change_pwd"), AutoComplete("off"))),
				ui.Field(ui.T(ctx, "newPwdConfirm"), ui.Input(Type("password"), ID("pwd_change_pwd1"), AutoComplete("off"))),
				ui.SubmitButton(ui.T(ctx, "button.update")),
			),
			ui.FormPanel(ID("email_change_form"),
				H2(Text(" "), ui.T(ctx, "updateEmail"), Text(" ")),
				ui.Field(ui.T(ctx, "newEmail"), ui.Input(Type("email"), ID("em_change_email"), AutoComplete("off"))),
				ui.Field(ui.T(ctx, "pwdConfirmation"), ui.Input(Type("password"), ID("em_change_pwd"))),
				ui.SubmitButton(ui.T(ctx, "button.update")),
			),
			Script(Raw(settingsJS)),
		),
	}
}

const bioLenJS = `
const maxSize = 10000
document.getElementById("newBio").addEventListener("input", e => {
	document.getElementById("bio_len").innerText = e.currentTarget.value.length
	document.getElementById("bio_len_notice").classList.toggle("text-muted", !(e.currentTarget.value.length > maxSize))
	document.getElementById("bio_len_notice").classList.toggle("text-danger", e.currentTarget.value.length > maxSize)
})
`

const settingsJS = `
async function updateBio(e) {
	e?.preventDefault()
	var bio = document.getElementById("newBio").value;

	let res = await bundled.postCall("/user/self/setBio", {bio})
	bundled.apiToast(res)
}
async function updateLanguage(e) {
	e.preventDefault()
	var language = document.getElementById("langSelect").value;
	bundled.clearLanguageCookie()

	let res = await bundled.postCall("/user/self/setPreferredLanguage", {language})
	if(res.status === "success") {
		window.location.reload();
		return
	}
	bundled.apiToast(res)
}
async function updateName(e) {
	e.preventDefault()
	const data = {
		newName: document.getElementById("name_change_name").value,
		password: document.getElementById("name_change_pwd").value,
	}
	const rez = await bundled.postCall("/user/updateName", data)
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	window.location.reload()
}
async function updateAvatar(e) {
	e.preventDefault()
	const data = {
		avatarType: document.getElementById("avatarSelect").value
	}
	const rez = await bundled.postCall("/user/self/setAvatarType", data)
	bundled.apiToast(rez)
}
async function updatePassword(e) {
	e.preventDefault()
	let oldpwd = document.getElementById("pwd_change_org").value,
		pwd = document.getElementById("pwd_change_pwd").value,
		pwd1 = document.getElementById("pwd_change_pwd1").value;
	if(pwd != pwd1) {
		bundled.createToast({title: bundled.getText("differentPwds"), status: 'error'});
		return
	}
	let res = await bundled.postCall("/user/changePassword", {password:pwd, old_password:oldpwd})
	bundled.apiToast(res)
}
async function updateEmail(e) {
	e.preventDefault()
	let req = {
		password: document.getElementById("em_change_pwd").value,
		email: document.getElementById("em_change_email").value,
	};
	let res = await bundled.postCall("/user/changeEmail", req)
	if(res.status === "error") {
		bundled.apiToast(res)
		return
	}
	window.location.reload();
}
document.getElementById("bio_form").addEventListener("submit", updateBio)
document.getElementById("lang_form").addEventListener("submit", updateLanguage)
document.getElementById("name_change_form").addEventListener("submit", updateName)
document.getElementById("avatar_change_form").addEventListener("submit", updateAvatar)
document.getElementById("pwd_change_form").addEventListener("submit", updatePassword)
document.getElementById("email_change_form").addEventListener("submit", updateEmail)
`

// DiscordLink shows which Discord account, if any, u is linked to. discordUser is nil when unlinked.
func DiscordLink(ctx context.Context, u *kilonova.UserFull, discordUser *discordgo.User) Node {
	return ui.Panel(
		If(discordUser == nil, P(ui.T(ctx, "noDiscordLink"))),
		Iff(discordUser != nil, func() Node {
			return P(
				A(Href("/profile/"+u.Name),
					Img(Class("rounded-sm inline-block mr-2"), Src("/profile/"+u.Name+"/avatar?s=32"), Width("32"), Height("32"), Alt("Avatar")),
					Text(" "+u.Name),
				),
				Text(" "), ui.T(ctx, "discordLinkStatus"), Text(": "),
				Img(Class("rounded-sm inline-block mr-2"), Src("/profile/"+u.Name+"/discordAvatar?s=32"), Width("32"), Height("32"), Alt("Avatar")),
				Text(" "+discordUser.String()),
				If(user.UserBriefContext(ctx).IsAdmin(), Group{Text(" ("), Code(Text(discordUser.ID)), Text(")")}),
				Text("."),
			)
		}),
		ui.LinkButton("/profile/"+u.Name, Class("my-2"), ui.T(ctx, "backToProfile")),
	)
}
