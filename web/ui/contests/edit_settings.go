package contests

import (
	"context"
	"fmt"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// settingsForm is the main contest settings form: general options, limits and leaderboard.
func settingsForm(ctx context.Context, p EditParams) Node {
	c := p.Contest
	return ui.FormPanel(ID("contest_update_form"), AutoComplete("off"),
		H2(ui.T(ctx, "header.contest.main")),
		Div(Class("grid grid-cols-1 lg:grid-cols-2"),
			generalSettings(ctx, c, p.IsAdmin),
			limitSettings(ctx, c, p.IsAdmin),
			leaderboardSettings(ctx, c),
		),
		ui.ButtonRow(
			ui.SubmitButton(ui.T(ctx, "button.update")),
			ui.Button(ID("cloneContestButton"), ui.T(ctx, "cloneContest")),
		),
		If(!c.Started(), Div(Class("my-2"),
			ui.Button(ui.Danger, ID("deleteContestButton"), ui.T(ctx, "deleteContest")),
		)),
	)
}

func generalSettings(ctx context.Context, c *kilonova.Contest, admin bool) Node {
	return ui.Panel(
		H2(ui.T(ctx, "header.contest.general")),
		ui.Field(ui.T(ctx, "name"), ui.Input(ID("contest_name_upd"), Name("name"), Type("text"), Value(c.Name), Required())),
		ui.Field(ui.T(ctx, "startTime"), ui.Input(ID("start_time"), Name("start_time"), Type("datetime-local"), Required())),
		ui.Field(ui.T(ctx, "endTime"), ui.Input(ID("end_time"), Name("end_time"), Type("datetime-local"), Required())),
		// Only admins may change the type: for everyone else the field is muted and disabled.
		ui.Field(Span(If(!admin, Class("text-muted")), ui.T(ctx, "contest_type")),
			ui.Select(ID("contest_type"), Type("text"), If(!admin, Class("text-muted")), Value("virtual"), If(!admin, Disabled()), AutoComplete("off"),
				Option(Value("official"), If(c.Type == kilonova.ContestTypeOfficial, Selected()), ui.T(ctx, "official")),
				Option(Value("virtual"), If(c.Type == kilonova.ContestTypeVirtual, Selected()), ui.T(ctx, "virtual")),
			),
			ui.Help(ui.T(ctx, "contest_type_warn")),
		),
		ui.Checkbox(ui.T(ctx, "publicJoin"), ID("c_public_join"), Name("public_join"), If(c.PublicJoin, Checked())),
		ui.Checkbox(Group{
			ui.T(ctx, "register_during_contest"), Text(" "),
			Span(Class("text-sm text-muted"), Text(" ("), ui.T(ctx, "register_during_contest_warning"), Text(")")),
		}, ID("c_reg"), Name("register_during_contest"), If(c.RegisterDuringContest, Checked())),
		ui.Checkbox(ui.T(ctx, "visible"), ID("c_visible"), Name("visible"), If(c.Visible, Checked())),
		ui.Field(ui.T(ctx, "per_user_time"),
			ui.Input(Name("per_user_time"), Type("number"), Value(strconv.Itoa(c.PerUserTime)), Required()),
			Text(" "),
			Span(Class("form-label"), ui.T(ctx, "seconds")),
			ui.Help(ui.T(ctx, "per_user_time_warning")),
		),
	)
}

func limitSettings(ctx context.Context, c *kilonova.Contest, admin bool) Node {
	seconds := func(key, name string, extra ...Node) Node {
		return ui.Field(ui.T(ctx, key),
			ui.Input(Name(name), Type("number"), Group(extra), Required()),
			Text(" "),
			Span(Class("form-label"), ui.T(ctx, "seconds")),
		)
	}
	return ui.Panel(
		H2(ui.T(ctx, "header.contest.limits")),
		ui.Field(ui.T(ctx, "maxSubs"), ui.Input(Name("max_subs"), Type("number"), Value(strconv.Itoa(c.MaxSubs)), Required())),
		seconds("questionCooldown", "question_cooldown", Min("0"), Value(fmt.Sprint(c.QuestionCooldown.Seconds()))),
		seconds("submissionCooldown", "submission_cooldown", Min("0"), Step("1"), Value(fmt.Sprint(c.SubmissionCooldown.Seconds()))),
		ui.Checkbox(ui.T(ctx, "ip_management_enabled"), ID("c_ip_mgmt"), Name("ip_management_enabled"), If(c.IPManagementEnabled, Checked()), If(!admin, Disabled())),
		ui.Checkbox(ui.T(ctx, "whitelist_enabled"), ID("c_whitelist"), Name("whitelist_enabled"), If(c.WhitelistEnabled, Checked()), If(!admin, Disabled())),
		ui.Help(ui.T(ctx, "whitelist_enabled_explanation")),
	)
}

func leaderboardSettings(ctx context.Context, c *kilonova.Contest) Node {
	icpc := c.LeaderboardStyle == kilonova.LeaderboardTypeICPC
	return ui.Panel(Class("lg:col-span-2"),
		H2(ui.T(ctx, "header.contest.leaderboard")),
		ui.Field(ui.T(ctx, "leaderboard.style"),
			ui.Select(Name("leaderboard_style"), ID("leaderboard_style"), Required(),
				Option(Value("classic"), Attr("default"), If(c.LeaderboardStyle == kilonova.LeaderboardTypeClassic, Selected()), ui.T(ctx, "leaderboard.classic")),
				Option(Value("acm-icpc"), If(icpc, Selected()), ui.T(ctx, "leaderboard.icpc")),
			),
		),
		// The edit page's toggle script shows and hides the two labels below by id.
		ui.Field(ui.T(ctx, "icpc_submission_penalty"), ID("icpcPenaltyLabel"), If(!icpc, Class("hidden")),
			ui.Input(Name("icpc_submission_penalty"), Type("number"), Value(strconv.Itoa(c.ICPCSubmissionPenalty)), Required()),
		),
		ui.Checkbox(ui.T(ctx, "public_leaderboard"), ID("c_public_leaderboard"), Name("public_leaderboard"), If(c.PublicLeaderboard, Checked())),
		ui.Checkbox(ui.T(ctx, "enable_freeze"), ID("c_freeze_enabled"), Name("freeze_enabled"), If(c.LeaderboardFreeze != nil, Checked())),
		ui.Field(ui.T(ctx, "freeze_time"), ID("freezeLabel"), If(c.LeaderboardFreeze == nil, Class("hidden")),
			ui.Input(ID("freeze_time"), Name("freeze_time"), Type("datetime-local")),
		),
		ui.Checkbox(ui.T(ctx, "advanced_filters"), ID("c_advanced_filters"), Name("advanced_filters"), If(c.LeaderboardAdvancedFilter, Checked())),
	)
}
