package web

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/KiloProjects/kilonova/web/ui/problempages"
	"github.com/KiloProjects/kilonova/web/ui/problems"
)

// reportActivity is called by the statement page's script (problempages/scripts/activity.js).
func (rt *Web) reportActivity(w http.ResponseWriter, r *http.Request) {
	if !user.UserBrief(r).IsAuthed() {
		// Not mustBeAuthed: the script would follow its redirect and post to /login.
		http.Error(w, "You must be logged in", http.StatusUnauthorized)
		return
	}
	seconds, err := strconv.Atoi(r.FormValue("seconds"))
	if err != nil || util.Contest(r).Running() {
		seconds = 0 // still a first view
	}
	rt.base.ReportActivity(r.Context(), user.UserFull(r), util.Problem(r), seconds)
	w.WriteHeader(http.StatusNoContent)
}

// problemTags is the fragment that shows a problem's non-author tags on request.
func (rt *Web) problemTags(w http.ResponseWriter, r *http.Request) {
	pb := util.Problem(r)
	tags, err := rt.base.ProblemTags(r.Context(), pb.ID)
	if err != nil {
		slog.WarnContext(r.Context(), "Couldn't get tags", slog.Any("err", err))
		rt.statusPage(w, r, 500, "Couldn't get tags")
		return
	}
	rt.base.RecordReveal(r.Context(), user.UserFull(r), pb, signals.KindTags)
	rt.componentModal(w, r, problems.OtherTags(r.Context(), tags))
}

// followExternalResource sends the browser to a resource shown on the problem's page.
func (rt *Web) followExternalResource(w http.ResponseWriter, r *http.Request) {
	res, pb := util.ExternalResource(r), util.Problem(r)
	if res.ProblemID != pb.ID || !res.Accepted {
		rt.statusPage(w, r, 404, "")
		return
	}
	rt.base.RecordReveal(r.Context(), user.UserFull(r), pb, signals.KindResource)
	http.Redirect(w, r, problempages.ResourceURL(res.URL), http.StatusFound)
}

// parseAnswer returns None for "no answer".
func parseAnswer(s string) (opt.Option[signals.Answer], error) {
	switch s {
	case "":
		return opt.None[signals.Answer](), nil
	case "-1":
		return opt.Some(signals.Easier), nil
	case "0":
		return opt.Some(signals.Same), nil
	case "1":
		return opt.Some(signals.Harder), nil
	}
	return opt.None[signals.Answer](), kilonova.Statusf(400, "Invalid answer")
}

// parseDifficultyAnswers reads the panel's form. A question that is not in it is left alone.
func parseDifficultyAnswers(r *http.Request) ([]sudoapi.DifficultyAnswer, error) {
	if err := r.ParseForm(); err != nil {
		return nil, kilonova.Statusf(400, "Invalid form")
	}
	var usedHelp opt.Option[bool]
	if v := r.PostForm.Get("used_help"); v != "" {
		help, err := strconv.ParseBool(v)
		if err != nil {
			return nil, kilonova.Statusf(400, "Invalid answer")
		}
		if r.PostForm.Get("answer") == "" {
			return nil, kilonova.Statusf(400, "%s", kilonova.GetText(util.Language(r), "difficulty.help_needs_answer"))
		}
		usedHelp = opt.Some(help)
	}
	var answers []sudoapi.DifficultyAnswer
	for _, field := range slices.Sorted(maps.Keys(r.PostForm)) {
		var a sudoapi.DifficultyAnswer
		if versus, ok := strings.CutPrefix(field, problempages.VersusPrefix); ok {
			id, err := strconv.Atoi(versus)
			if err != nil {
				return nil, kilonova.Statusf(400, "Invalid problem ID")
			}
			a.Versus = opt.Some(id)
		} else if field == "answer" {
			a.UsedHelp = usedHelp
		} else {
			continue
		}
		var err error
		if a.Answer, err = parseAnswer(r.PostForm.Get(field)); err != nil {
			return nil, err
		}
		answers = append(answers, a)
	}
	if len(answers) == 0 {
		return nil, kilonova.Statusf(400, "Invalid answer")
	}
	return answers, nil
}

func (rt *Web) answerDifficulty(w http.ResponseWriter, r *http.Request) {
	answers, err := parseDifficultyAnswers(r)
	if err == nil {
		err = rt.base.AnswerDifficulty(r.Context(), user.UserBrief(r), util.Problem(r), answers)
	}
	rt.difficultyFragment(w, r, err)
}

// difficultyFragment answers with the panel's new content, unless storing the answers failed.
func (rt *Web) difficultyFragment(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		questions, err2 := rt.base.DifficultyQuestions(r.Context(), user.UserBrief(r), util.Problem(r))
		if questions != nil {
			rt.componentModal(w, r, problempages.DifficultyVote(r.Context(), questions))
			return
		}
		if err2 == nil {
			// Saved, but the panel stopped being offered in the meantime: leave it as it is.
			htmxInfoToast(w, r, kilonova.GetText(util.Language(r), "difficulty.no_longer_offered"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		err = err2
	}
	if code := kilonova.ErrorCode(err); code < 500 {
		rt.statusPage(w, r, code, err.Error())
		return
	}
	slog.WarnContext(r.Context(), "Couldn't handle difficulty answers", slog.Any("err", err))
	rt.statusPage(w, r, 500, "Couldn't save your answers")
}

func (rt *Web) updateActivitySetting(w http.ResponseWriter, r *http.Request) {
	if err := rt.base.SetActivityOptOut(r.Context(), user.UserBrief(r).ID, r.FormValue("opt_out") == "true"); err != nil {
		slog.WarnContext(r.Context(), "Couldn't update activity data setting", slog.Any("err", err))
		rt.statusPage(w, r, 500, "Couldn't update the setting")
		return
	}
	http.Redirect(w, r, "/settings#activity", http.StatusSeeOther)
}

func (rt *Web) deleteDifficultyAnswers(w http.ResponseWriter, r *http.Request) {
	if err := rt.base.DeleteDifficultyAnswers(r.Context(), user.UserBrief(r).ID); err != nil {
		slog.WarnContext(r.Context(), "Couldn't delete difficulty answers", slog.Any("err", err))
		rt.statusPage(w, r, 500, "Couldn't delete your answers")
		return
	}
	http.Redirect(w, r, "/settings#activity", http.StatusSeeOther)
}

// exportSignals only ever serves the caller's own data.
func (rt *Web) exportSignals(w http.ResponseWriter, r *http.Request) {
	export, err := rt.base.ExportSignals(r.Context(), user.UserBrief(r).ID)
	if err != nil {
		slog.WarnContext(r.Context(), "Couldn't export activity data", slog.Any("err", err))
		rt.statusPage(w, r, 500, "Couldn't get your data")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="activity.json"`)
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "\t")
	if err := enc.Encode(export); err != nil {
		slog.WarnContext(r.Context(), "Couldn't write activity data", slog.Any("err", err))
	}
}
