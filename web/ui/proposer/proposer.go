// Package proposer renders the forms proposers use to create contests and problem lists.
package proposer

import (
	"context"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// CreateContestForm lets proposers create a virtual contest; only admins may pick official.
func CreateContestForm(ctx context.Context) Node {
	admin := user.UserBriefContext(ctx).IsAdmin()
	return Group{
		H2(ui.T(ctx, "createContest")),
		Form(ID("contest_form"),
			ui.Field(ui.T(ctx, "name"), ui.Input(ID("contest_title"), Type("text"), Required())),
			ui.Field(Span(If(!admin, Class("text-muted")), ui.T(ctx, "contest_type")),
				ui.Select(ID("contest_type"), Required(), AutoComplete("off"),
					Option(Value("official"), If(!admin, Disabled()), ui.T(ctx, "official")),
					Option(Value("virtual"), Selected(), ui.T(ctx, "virtual")),
				),
				ui.Help(ui.T(ctx, "contest_type_warn")),
			),
			ui.SubmitButton(ui.T(ctx, "button.create")),
		),
		// TODO: Remove and use htmx instead
		Script(Raw(`async function createContest(e) {
	e.preventDefault();
	let name = document.getElementById("contest_title").value;
	let type = document.getElementById("contest_type").value;
	let res = await bundled.postCall("/contest/create", {name, type})
	if(res.status === "error") {
		bundled.apiToast(res)
		return
	}
	window.location.assign(` + "`/contests/${res.data}`" + `)
}
document.getElementById("contest_form").addEventListener("submit", createContest)`)),
	}
}

// CreateProblemList creates a list, nested under parentList when it isn't nil.
func CreateProblemList(ctx context.Context, parentList *kilonova.ProblemList) Node {
	var parent Node
	if parentList != nil {
		parent = Input(ID("cr_pblist_parent_id"), Type("hidden"), Value(strconv.Itoa(parentList.ID)))
	} else {
		parent = ui.Field(ui.T(ctx, "list_parent_id"), ui.Input(ID("cr_pblist_parent_id"), Type("number")))
	}
	return Group{
		Form(ID("cr_pblist_form"),
			ui.Field(ui.T(ctx, "name"), ui.Input(ID("cr_pblist_title"), Type("text"), Required())),
			ui.Field(ui.T(ctx, "desc"), Textarea(ID("cr_pblist_desc_tarea"), Class("hidden"))),
			ui.Field(ui.T(ctx, "sublist_label"), ui.Input(Type("text"), ID("cr_pblist_sublists"), Pattern("([0-9]+,?)+"))),
			ui.Field(ui.T(ctx, "pbs"), ui.Input(ID("cr_pblist_pbs"), Type("text"), Pattern("([0-9]+,?)+"))),
			parent,
			ui.Checkbox(ui.T(ctx, "sidebar_hidable"), Name("sidebar_hidable"), ID("cr_sidebar_hidable")),
			ui.SubmitButton(ui.T(ctx, "button.create")),
		),
		Script(Raw(`var cr_pblist_cm = new vendored.KNEditor({
	textArea: document.getElementById("cr_pblist_desc_tarea"),
	language: "md",
	dynamicSize: true,
})

async function createProblemList(e) {
	e.preventDefault()

	const parentID = parseInt(document.getElementById("cr_pblist_parent_id").value);

	let data = {
		title: document.getElementById("cr_pblist_title").value,
		description: cr_pblist_cm.getText(),
		ids: bundled.stringIntToNumber(document.getElementById("cr_pblist_pbs").value.split(',')),
		sublists: bundled.stringIntToNumber(document.getElementById("cr_pblist_sublists").value.split(',')),
		sidebar_hidable: document.getElementById("cr_sidebar_hidable").checked,
	};

	if(!isNaN(parentID)) {
		data.parent_id = parentID
	}

	let res = await bundled.bodyCall("/problemList/create", data)
	if(res.status === "success") {
		if(res.data.nested) {
			// go to parent instead
			window.location.assign(` + "`/problem_lists/${parentID}`" + `);
			return
		}
		window.location.assign(` + "`/problem_lists/${res.data.id}`" + `);
		return
	}
	bundled.apiToast(res)
}

document.getElementById("cr_pblist_form").addEventListener("submit", createProblemList)`)),
	}
}
