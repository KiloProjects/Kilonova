package web

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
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

func parseAnswer(s string) (signals.Answer, error) {
	switch s {
	case "-1":
		return signals.Easier, nil
	case "0":
		return signals.Same, nil
	case "1":
		return signals.Harder, nil
	}
	return 0, kilonova.Statusf(400, "Invalid answer")
}

// parseVersus returns None when the request is not about a comparison.
func parseVersus(r *http.Request) (opt.Option[int], error) {
	if r.FormValue("versus") == "" {
		return opt.None[int](), nil
	}
	id, err := strconv.Atoi(r.FormValue("versus"))
	if err != nil {
		return opt.None[int](), kilonova.Statusf(400, "Invalid problem ID")
	}
	return opt.Some(id), nil
}

// answerDifficulty stores a comparison when `versus` is set, else the answer about the problem itself.
func (rt *Web) answerDifficulty(w http.ResponseWriter, r *http.Request) {
	versus, err := parseVersus(r)
	if err != nil {
		rt.statusPage(w, r, kilonova.ErrorCode(err), err.Error())
		return
	}
	field := "answer"
	var usedHelp opt.Option[bool]
	if versus.IsSome() {
		field = "versus_answer"
	} else if v := r.FormValue("used_help"); v != "" {
		help, err := strconv.ParseBool(v)
		if err != nil {
			rt.statusPage(w, r, 400, "Invalid answer")
			return
		}
		usedHelp = opt.Some(help)
	}
	answer, err := parseAnswer(r.FormValue(field))
	if err == nil {
		err = rt.base.AnswerDifficulty(r.Context(), user.UserBrief(r), util.Problem(r), versus, answer, usedHelp)
	}
	rt.difficultyFragment(w, r, err)
}

func (rt *Web) removeDifficultyAnswer(w http.ResponseWriter, r *http.Request) {
	versus, err := parseVersus(r)
	if err == nil {
		err = rt.base.RemoveDifficultyAnswer(r.Context(), user.UserBrief(r), util.Problem(r), versus)
	}
	rt.difficultyFragment(w, r, err)
}

// difficultyFragment answers with the panel's new content, unless storing the answer failed.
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
	slog.WarnContext(r.Context(), "Couldn't handle difficulty answer", slog.Any("err", err))
	rt.statusPage(w, r, 500, "Couldn't save your answer")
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
