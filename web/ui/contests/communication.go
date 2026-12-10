package contests

import (
	"context"
	"fmt"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/web/ui"
	"github.com/KiloProjects/kilonova/web/ui/problems"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// CommunicationParams is the announcements and questions page.
type CommunicationParams struct {
	PageParams
	Announcements []*kilonova.ContestAnnouncement
	AllQuestions  []*kilonova.ContestQuestion // editors only
	CanSubmit     bool
	UserQuestions []*kilonova.ContestQuestion // the viewer's own, when CanSubmit
}

// Communication shows announcements, lets editors post them and answer questions, and
// lets contestants ask questions.
func Communication(ctx context.Context, p CommunicationParams) Node {
	id := strconv.Itoa(p.Contest.ID)
	return Group{
		problems.Topbar(ctx, p.Topbar),
		ui.Page(
			ui.PageFull(
				ui.Panel(
					El("kn-announcements", Attr("contestid", id), Attr("encoded", ui.EncodeJSON(p.Announcements)),
						Attr("canedit", strconv.FormatBool(p.IsEditor && !p.Contest.Ended()))),
				),
				If(p.IsEditor, Group{
					ui.FormPanel(ID("announcement_create_form"), AutoComplete("off"),
						H2(ui.T(ctx, "create_announcement")),
						ui.Field(ui.T(ctx, "contestAnnouncement"), ui.Textarea(ID("announcement_area"), Class("w-full my-2"))),
						ui.SubmitButton(ui.T(ctx, "create")),
					),
					ui.Panel(
						H2(ui.T(ctx, "received_questions")),
						El("kn-question-mgr", Attr("contestid", id), Attr("encoded", ui.EncodeJSON(p.AllQuestions))),
					),
				}),
				If(p.CanSubmit, Group{
					ui.FormPanel(ID("question_submit_form"), AutoComplete("off"),
						H2(ui.T(ctx, "ask_question")),
						ui.Field(ui.T(ctx, "question_text"),
							ui.Textarea(ID("question_area"), Class("w-full my-2"), MaxLength(strconv.Itoa(kilonova.MaxContestQuestionLen))),
						),
						ui.SubmitButton(ui.T(ctx, "button.add")),
					),
					El("kn-questions", Attr("contestid", id), Attr("encoded", ui.EncodeJSON(p.UserQuestions))),
				}),
			),
		),
		Script(Raw(fmt.Sprintf(communicationScript, p.Contest.ID, p.Contest.ID))),
	}
}

const communicationScript = `
    async function createAnnouncement(e) {
        e.preventDefault()
        const data = {text: document.getElementById("announcement_area").value};
        let res = await bundled.postCall("/contest/%d/createAnnouncement", data)
        bundled.apiToast(res);
        if(res.status === "success") {
            bundled.reloadAnnouncements();
            return
        }
    }

    async function askQuestion(e) {
        e.preventDefault()
        const data = {text: document.getElementById("question_area").value};
        let res = await bundled.postCall("/contest/%d/askQuestion", data)
        bundled.apiToast(res);
        if(res.status === "success") {
            bundled.reloadQuestions();
            return
        }
    }

    document.getElementById("announcement_create_form")?.addEventListener("submit", createAnnouncement)
    document.getElementById("question_submit_form")?.addEventListener("submit", askQuestion)
`
