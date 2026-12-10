package proposer

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/web/ui"
	. "maragu.dev/gomponents"
	. "maragu.dev/gomponents/html"
)

// Panel is the proposer panel: create or import problems, create lists and contests.
func Panel(ctx context.Context) Node {
	return Group{
		H1(ui.T(ctx, "panel.proposer")),
		createProblem(ctx),
		ui.Panel(
			H2(ui.T(ctx, "createPbList")),
			CreateProblemList(ctx, nil),
		),
		ui.Panel(CreateContestForm(ctx)),
		importProblem(ctx),
	}
}

func statementOptions(ctx context.Context, defaultLang string) Node {
	opt := func(val, label string) Node {
		return Option(Value(val), If(val == defaultLang, Selected()), Text(label))
	}
	return Group{
		Option(Value(""), If(defaultLang == "", Selected()), ui.T(ctx, "dontCreate")),
		opt("ro", "🇷🇴 Română"),
		opt("en", "🇬🇧 English"),
		opt("de", "🇩🇪 Deutsch"),
	}
}

func createProblem(ctx context.Context) Node {
	var userID int
	if u := user.UserBriefContext(ctx); u != nil {
		userID = u.ID
	}
	return ui.Panel(
		H2(ui.T(ctx, "createPb")),
		Form(ID("problem_create_form"), AutoComplete("off"),
			ui.Field(ui.T(ctx, "problemName"),
				ui.Input(Type("text"), Class("w-full"), Placeholder(ui.TS(ctx, "name")+"..."), ID("pbname"), Name("pbname"), Required()),
			),
			ui.Field(ui.T(ctx, "createDefaultStatement"),
				ui.Select(Class("w-full"), ID("pbstatement"), Name("pbstatement"), statementOptions(ctx, "ro")),
			),
			ui.Field(ui.T(ctx, "addToPblist"),
				ui.Input(Type("number"), Class("w-full"), Placeholder(ui.TS(ctx, "pblist_id")+"..."), ID("pb_pblist"), Name("pb_pblist"), Value("")),
			),
			ui.Checkbox(ui.T(ctx, "consoleInput"), ID("cInputSwitch")),
			ui.SubmitButton(Class("mb-2"), ui.T(ctx, "button.create")),
			ui.Panel(Class("reset-list"),
				H3(Text("NEW (2023-07-08): "), A(Href("https://kilonova.ro/posts/problem-guide"), Text("The definitive problem guide")), Text(" was published.")),
				P(Text("It merges all the older guides into a single, comprehensive document, along with new information such as the Kilonova style guide. "), B(Text("Everyone")), Text(" should take a look at it (including veteran proposers), most importantly the style guide!")),
			),
			ui.LinkButton("/problems?editor_user="+strconv.Itoa(userID), ui.T(ctx, "created_problems")),
		),
		Script(Raw(`
	async function createProblem(e) {
		e.preventDefault();
        let data = {
            title: document.getElementById("pbname").value,
            consoleInput: document.getElementById("cInputSwitch").checked,
            statementLang: document.getElementById("pbstatement").value,
        }
        const pblistID = parseInt(document.getElementById("pb_pblist").value);
        if(!isNaN(pblistID)) {
            data.pblistID = pblistID
        }
		const res = await bundled.postCall('/problem/create', data)
		if(res.status == "error") {
			bundled.apiToast(res)
			return
		}
		window.location.assign(`+"`/problems/${res.data}`"+`)
	}
	document.getElementById("problem_create_form").addEventListener("submit", createProblem)
`)),
	)
}

func importProblem(ctx context.Context) Node {
	noFiles, _ := json.Marshal(ui.TS(ctx, "noFiles"))
	return ui.Panel(ID("problem_import"),
		H2(ui.T(ctx, "importProblem")),
		Form(ID("problem_import_form"), AutoComplete("off"),
			ui.Field(ui.T(ctx, "file"), ui.Input(ID("importArchiveFile"), Type("file"), Accept(".zip"), Required(), Multiple())),
			ui.Field(ui.T(ctx, "scoreParams"), ui.Input(ID("importScoreParams"), Type("text"), AutoComplete("off"))),
			ui.Field(ui.T(ctx, "createDefaultStatement"), ui.Select(ID("statementImport"), statementOptions(ctx, ""))),
			ui.Field(ui.T(ctx, "addToPblist"),
				ui.Input(Type("number"), Placeholder(ui.TS(ctx, "pblist_id")+"..."), ID("pb_import_pblist"), Value("")),
			),
			ui.SubmitButton(Class("mb-2"), ui.T(ctx, "button.upload")),
			ui.Help(ui.T(ctx, "importProblemWarn")),
		),
		Script(Raw(`
async function importProblem(e) {
	e.preventDefault()
	var files = document.getElementById("importArchiveFile").files;
	if(files === null || files.length === 0) {
		bundled.createToast({status: "error", title: `+string(noFiles)+`})
		return
	}
	for(const file of files) {
		var form = new FormData();
		form.append("testArchive", file);
	    form.append("statementLang", document.getElementById("statementImport").value);
	    const scoreParams = document.getElementById("importScoreParams").value;
	    if(scoreParams.length > 0) {
	        form.append("scoreParameters", scoreParams);
	    }
	    const pblistID = parseInt(document.getElementById("pb_import_pblist").value);
	    if(!isNaN(pblistID)) {
	        form.append("pblistID", pblistID);
	    }

		let res = await bundled.multipartProgressCall("/problem/import", form)
		if(res.status === "success" && files.length === 1) {
			window.location.assign(`+"`/problems/${res.data}`"+`);
			return
		}
		bundled.apiToast(res)
	}
}

document.getElementById("problem_import_form").addEventListener("submit", importProblem)
`)),
	)
}
