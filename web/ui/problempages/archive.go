package problempages

import (
	"context"
	"fmt"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/problems"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

type ArchiveParams struct {
	Topbar   *problems.TopbarParams
	Tests    []*kilonova.Test
	Settings *kilonova.ProblemEvalSettings // may be nil
	// CaptchaID is set when the user must solve a captcha before downloading.
	CaptchaID string
}

// Archive lets the user download the problem archive, choosing what goes in it,
// and lists individual test downloads for users who can view tests.
func Archive(ctx context.Context, p ArchiveParams) Node {
	t := p.Topbar
	pbID := t.Problem.ID
	return Group{
		problems.Topbar(ctx, t),
		ui.FormPanel(ID("problemArchiveForm"), Method("GET"), Action(fmt.Sprintf("/assets/problem/%d/problemArchive", pbID)),
			H2(ui.T(ctx, "gen_title")),
			// Each option's name is its query parameter, left out when unchecked.
			If(t.CanViewTests, Group{
				ui.Checkbox(ui.T(ctx, "tests"), Name("tests"), Value("true"), Checked()),
				If(p.Settings != nil && !t.IsProblemEditor && p.Settings.CheckerName != "", ui.Help(ui.T(ctx, "gen_checker_warning"))),
			}),
			ui.Checkbox(ui.T(ctx, "attachments"), Name("attachments"), Value("true"), Checked()),
			If(t.IsProblemEditor, ui.Checkbox(ui.T(ctx, "privateAttachments"), Name("private_attachments"), Value("true"), Checked())),
			ui.Checkbox(ui.T(ctx, "gen_details"), Name("details"), Value("true"), Checked()),
			ui.Checkbox(ui.T(ctx, "gen_tags"), Name("tags"), Value("true"), Checked()),
			ui.Checkbox(ui.T(ctx, "gen_editors"), Name("editors"), Value("true"), Checked()),
			ui.Checkbox(ui.T(ctx, "gen_submissions"), Name("submissions"), Value("true"), Checked()),
			If(t.IsProblemEditor, ui.Checkbox(ui.T(ctx, "gen_all_submissions"), Name("all_submissions"), Value("true"))),
			// Not an archive option: the endpoint refuses the download without it.
			Div(Class("block my-4"), ui.Checkbox(ui.T(ctx, "gen_license_ack"), Name("license_ack"), Value("true"), Required())),
			Iff(p.CaptchaID != "", func() Node { return ui.Captcha(ctx, p.CaptchaID) }),
			ui.SubmitButton(ui.T(ctx, "download")),
		),
		If(len(p.Tests) > 0, ui.Panel(
			H2(ui.T(ctx, "individual_tests")),
			ui.Table(Class("w-auto"),
				ui.TableHead(ui.T(ctx, "id"), ui.T(ctx, "input"), ui.T(ctx, "output"), ui.T(ctx, "score")),
				TBody(Map(p.Tests, func(test *kilonova.Test) Node {
					url := fmt.Sprintf("/assets/problem/%d/test/%d/", pbID, test.ID)
					return Tr(
						Th(Scope("row"), Textf("%d.", test.VisibleID)),
						Td(ui.LinkButton(url+"input", Download(""), Text("Download input"))),
						Td(ui.LinkButton(url+"output", Download(""), Text("Download output"))),
						Td(Text(test.Score.String())),
					)
				})),
			),
		)),
	}
}
