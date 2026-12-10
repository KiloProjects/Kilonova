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

func invitations(ctx context.Context, invs []*kilonova.ContestInvitation, inviters map[int]*kilonova.UserBrief) Node {
	table := P(ui.T(ctx, "noInvitations"))
	if len(invs) > 0 {
		table = ui.Table(
			ui.TableHead(ui.T(ctx, "id"), ui.T(ctx, "created_at"), ui.T(ctx, "author"), ui.T(ctx, "inviteUses"), ui.T(ctx, "expired")),
			TBody(ID("invitationsTableBody"), Map(invs, func(inv *kilonova.ContestInvitation) Node {
				return invitationRow(ctx, inv, inviters)
			})),
		)
	}
	return ui.Panel(
		H2(ui.T(ctx, "header.contest.invitations")),
		table,
		ui.ButtonRow(Class("my-2"),
			ui.Button(Attr("onclick", "createInvite(-1)"), ui.T(ctx, "createInvitation")),
			ui.Button(Attr("onclick", "createInvite(1)"), ui.T(ctx, "createSingleUseInvitation")),
		),
	)
}

func invitationRow(ctx context.Context, inv *kilonova.ContestInvitation, inviters map[int]*kilonova.UserBrief) Node {
	id := ui.JS(inv.ID)
	author := Text("-")
	if inv.CreatorID != nil {
		if u := inviters[*inv.CreatorID]; u != nil {
			author = A(Href("/profile/"+u.Name),
				Img(Class("rounded-sm inline-block mr-2"), Src("/profile/"+u.Name+"/avatar?s=32"), Width("32"), Height("32"), Alt("Avatar")),
				Text(" "+u.Name),
			)
		}
	}
	maxUses := "-"
	if inv.MaxCount != nil {
		maxUses = strconv.Itoa(*inv.MaxCount)
	}
	invalid := inv.Invalid()
	idText := Text(inv.ID)
	if invalid {
		idText = S(idText)
	}
	return Tr(
		Th(Scope("row"),
			A(Href("/contests/invite/"+inv.ID), idText),
			Text(" "),
			Button(Attr("onclick", "copyInvitationURL("+id+")"), Class("ml-2 tag tag-other"), I(Class("fas fa-copy"))),
			Text(" "),
			Button(Attr("onclick", "bundled.inviteQRCode("+id+")"), Class("ml-1 tag tag-author"), I(Class("fas fa-qrcode"))),
		),
		Td(ui.ServerTimestamp(inv.CreatedAt)),
		Td(author),
		Td(Text(fmt.Sprintf("%d / %s", inv.RedeemCount, maxUses))),
		Td(
			Text(strconv.FormatBool(invalid)),
			If(!invalid, Group{
				Text(" "),
				ui.Button(ui.Danger, Attr("onclick", "invalidateInvite("+id+")"), Class("ml-2"), ui.T(ctx, "invalidate")),
			}),
		),
	)
}

func mossResults(ctx context.Context, subs []*kilonova.MOSSSubmission, pbs []*kilonova.ScoredProblem) Node {
	names := make(map[int]string, len(pbs))
	for _, pb := range pbs {
		names[pb.ID] = pb.Name
	}
	table := P(ui.T(ctx, "noMOSSHistory"))
	if len(subs) > 0 {
		table = ui.Table(
			ui.TableHead(ui.T(ctx, "id"), ui.T(ctx, "created_at"), ui.T(ctx, "problemSingle"), ui.T(ctx, "subcount"), Text("")),
			// Duplicate id kept from the template.
			TBody(ID("invitationsTableBody"), Map(subs, func(s *kilonova.MOSSSubmission) Node {
				name, ok := names[s.ProblemID]
				if !ok {
					name = "???"
				}
				var link Node = Group{I(Class("fas fa-spinner animate-spin")), Text(" "), ui.T(ctx, "waiting")}
				if s.URL != "" {
					link = ui.LinkButton(s.URL, ui.T(ctx, "view"))
				}
				return Tr(
					Th(Scope("row"), Text(strconv.Itoa(s.ID))),
					Td(ui.ServerTimestamp(s.CreatedAt)),
					Td(
						A(Href(fmt.Sprintf("/problems/%d", s.ProblemID)), Text(name)),
						Text(" - "+s.Language),
					),
					Td(Text(strconv.Itoa(s.SubCount))),
					Td(link),
				)
			})),
		)
	}
	return ui.Panel(
		H2(Class("inline-block mb-2"), ui.T(ctx, "header.contest.moss")),
		table,
		ui.Button(Attr("onclick", "createMOSS()"), Class("my-2"), ui.T(ctx, "createMOSS")),
	)
}
