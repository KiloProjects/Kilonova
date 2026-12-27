package problems

import (
	"context"
	"fmt"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/flashes"
	"github.com/shopspring/decimal"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// ContestDisclaimer is a dismissable warning shown on problems that came from a contest;
// nothing when hidden on this instance.
func ContestDisclaimer(ctx context.Context) Node {
	return flashes.Panel(ctx, flashes.ContestDisclaimer,
		Div(Class("modal-header"),
			H2(Style("margin: 0.25rem;"), I(Class("fas fa-triangle-exclamation")), Text(" "), ui.T(ctx, "contestDisclaimerTitle")),
			flashes.DismissButton(flashes.ContestDisclaimer),
		),
		Div(Class("px-2 py-2"), ui.T(ctx, "contestDisclaimerBody", flags.NavbarBranding.Get(ctx))),
	)
}

type InfoParams struct {
	Problem  *kilonova.Problem
	IsEditor bool
	Editors  []*kilonova.UserBrief
	Viewers  []*kilonova.UserBrief
	Tags     []*kilonova.Tag
	// If viewing user is not authed, MaxScore should be nil
	MaxScore     *decimal.Decimal
	CanViewTests bool
	Contest      *kilonova.Contest // for URL prefix
}

// Solved reports whether the viewer has full score.
func (p *InfoParams) Solved() bool {
	return p.MaxScore != nil && p.MaxScore.Equal(decimal.NewFromInt(100))
}

// InfoSidebar shows a problem's editors, visibility, authors, source, tags and the
// viewer's score. Non-author tags are only in the page if the viewer solved the problem;
// the others load them on request, which the server can then see.
func InfoSidebar(ctx context.Context, params *InfoParams) Node {
	pb := params.Problem
	authorTags, otherTags := splitTags(params.Tags)
	label := func(key string) Node { return Group{ui.T(ctx, key), Text(": ")} }

	return ui.PanelAs(Section, Class("font-semibold"),
		H2(Class("font-normal"), ui.T(ctx, "problemInfo")),
		Div(Class("px-2"),
			P(label("id"), Text(strconv.Itoa(pb.ID))),
			editors(ctx, params),
			If(params.IsEditor && len(params.Viewers) > 0, userList(ctx, "viewers", params.Viewers, false)),
			If(params.IsEditor, P(label("visibility"), visibility(ctx, pb.Visible))),
			If(len(authorTags) > 0, P(label("author"), tagList(authorTags))),
			If(pb.SourceCredits != "", P(label("source"), Text(pb.SourceCredits))),
			If(len(otherTags) > 0 && params.Solved(), OtherTags(ctx, params.Tags)),
			If(len(otherTags) > 0 && !params.Solved(), P(label("tags"),
				A(Href("#"), Attr("hx-post", fmt.Sprintf("/problems/%d/tags", pb.ID)), Attr("hx-target", "closest p"), Attr("hx-swap", "outerHTML"), ui.T(ctx, "view")),
			)),
			If(user.UserBriefContext(ctx).IsAuthed(), P(scoreLabel(ctx, pb), Text(": "), score(params))),
			If(params.CanViewTests, A(Href(archiveURL(params)), ui.T(ctx, "downloadArchive"))),
		),
	)
}

func splitTags(tags []*kilonova.Tag) (author, other []*kilonova.Tag) {
	for _, tag := range tags {
		if tag.Type == kilonova.TagTypeAuthor {
			author = append(author, tag)
		} else {
			other = append(other, tag)
		}
	}
	return author, other
}

func tagList(tags []*kilonova.Tag) Node {
	return Map(tags, func(t *kilonova.Tag) Node { return Tag(t, false, "text-sm") })
}

// OtherTags is the line of InfoSidebar with the non-author ones among tags, which the viewer
// can hide and show again.
func OtherTags(ctx context.Context, tags []*kilonova.Tag) Node {
	_, other := splitTags(tags)
	toggle := func(key string, attrs ...Node) Node {
		return A(Href("#"), Attr("@click.prevent", "open = !open"), Group(attrs), ui.T(ctx, key))
	}
	return P(Attr("x-data", `{"open":true}`),
		ui.T(ctx, "tags"), Text(": "),
		Span(Attr("x-show", "open"), tagList(other), Text(" "), toggle("hide")),
		toggle("view", Attr("x-show", "!open"), Attr("x-cloak")),
	)
}

func editors(ctx context.Context, params *InfoParams) Node {
	if len(params.Editors) == 1 {
		return P(ui.T(ctx, "editor"), Text(": "), profileLink(params.Editors[0]))
	}
	return userList(ctx, "editors", params.Editors, params.IsEditor)
}

func userList(ctx context.Context, key string, users []*kilonova.UserBrief, open bool) Node {
	return Details(Class("reset-list"), If(open, Attr("open")),
		Summary(ui.T(ctx, key), Text(":")),
		Ul(Map(users, func(u *kilonova.UserBrief) Node { return Li(profileLink(u)) })),
	)
}

func profileLink(u *kilonova.UserBrief) Node {
	return A(Href("/profile/"+u.Name), Text(u.Name))
}

func visibility(ctx context.Context, visible bool) Node {
	if visible {
		return ui.Badge(ui.Success, ui.T(ctx, "published"))
	}
	return ui.Badge(ui.Danger, ui.T(ctx, "unpublished"))
}

func scoreLabel(ctx context.Context, pb *kilonova.Problem) Node {
	if pb.ScoringStrategy == kilonova.ScoringTypeICPC {
		return ui.T(ctx, "verdict")
	}
	return ui.T(ctx, "score")
}

// score is reloaded client-side via data-pbid-reload; sum-of-subtasks problems also
// link to a per-subtask breakdown.
func score(params *InfoParams) Node {
	id := strconv.Itoa(params.Problem.ID)
	s := Span(Data("pbid-reload", id), ui.Score(params.Problem, params.MaxScore, true))
	if params.Problem.ScoringStrategy == kilonova.ScoringTypeSumSubtasks {
		return A(Class("max_score_breakdown"), Href("#"), Data("problemid", id), s)
	}
	return s
}

func archiveURL(params *InfoParams) string {
	url := fmt.Sprintf("/problems/%d/archive", params.Problem.ID)
	if params.Contest != nil {
		url = fmt.Sprintf("/contests/%d%s", params.Contest.ID, url)
	}
	return url
}
