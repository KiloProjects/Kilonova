package web

import (
	"cmp"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/web/ui/adminviews"
	"github.com/KiloProjects/kilonova/web/ui/executions"
	g "maragu.dev/gomponents"
)

func (rt *Web) mustUseExecutionsPage(next http.Handler) http.Handler {
	return rt.mustBeAuthed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rt.base.CanUseExecutionsPage(user.UserBrief(r)) {
			rt.statusPage(w, r, http.StatusForbidden, kilonova.GetText(util.Language(r), "executions.forbidden"))
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (rt *Web) executionsPage(w http.ResponseWriter, r *http.Request) {
	var langs []executions.Language
	for name, printable := range rt.base.EnabledLanguages() {
		if name != "outputOnly" && rt.base.CanUseLanguage(user.UserBrief(r), name) {
			langs = append(langs, executions.Language{Name: name, PrintableName: printable})
		}
	}
	slices.SortFunc(langs, func(a, b executions.Language) int { return cmp.Compare(a.PrintableName, b.PrintableName) })
	admin := user.UserBrief(r).IsAdmin()
	rt.runLayout(w, r, &LayoutParams{
		Title: kilonova.GetText(util.Language(r), "executions.title"),
		Content: g.Group{g.If(admin, adminviews.Tabs(r.Context(), "/executions")), executions.Page(r.Context(), executions.PageParams{
			Enabled: flags.CustomRunsEnabled.Get(r.Context()), Admin: admin, Languages: langs,
		})},
	})
}

func (rt *Web) createExecution(w http.ResponseWriter, r *http.Request) {
	id, err := rt.newExecution(w, r)
	if err != nil {
		rt.executionError(w, r, err)
		return
	}
	rt.showExecution(w, r, id)
}

func (rt *Web) execution(w http.ResponseWriter, r *http.Request) {
	exec, err := rt.base.Execution(user.UserBrief(r), r.PathValue("execID"))
	if err != nil {
		// Not an error status: that would not be swapped, and the page would go on asking.
		rt.componentModal(w, r, executions.Gone(r.Context(), err.Error()))
		return
	}
	rt.componentModal(w, r, executions.Result(r.Context(), r.PathValue("execID"), exec))
}

func (rt *Web) cancelExecution(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("execID")
	if err := rt.base.CancelExecution(user.UserBrief(r), id); err != nil {
		rt.executionError(w, r, err)
		return
	}
	rt.showExecution(w, r, id)
}

func (rt *Web) showExecution(w http.ResponseWriter, r *http.Request, id string) {
	exec, err := rt.base.Execution(user.UserBrief(r), id)
	if err != nil {
		rt.executionError(w, r, err)
		return
	}
	rt.componentModal(w, r, executions.Result(r.Context(), id, exec))
}

func (rt *Web) executionError(w http.ResponseWriter, r *http.Request, err error) {
	if _, ok := kilonova.MaybeErrorCode(err); !ok {
		slog.WarnContext(r.Context(), "Custom execution request failed", slog.Any("err", err))
	}
	rt.statusPage(w, r, kilonova.ErrorCode(err), err.Error())
}

// newExecution creates the execution described by the form of [executions.Page].
func (rt *Web) newExecution(w http.ResponseWriter, r *http.Request) (string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		return "", kilonova.Statusf(http.StatusBadRequest, "Could not read the form")
	}
	// Browsers send the lines of a textarea with CRLF endings.
	text := func(s string) []byte { return []byte(strings.ReplaceAll(s, "\r\n", "\n")) }
	lang, source := r.PostFormValue("language"), text(r.PostFormValue("source"))
	var inputs [][]byte
	for _, input := range r.PostForm["input"] {
		inputs = append(inputs, text(input))
	}

	if pid := r.PostFormValue("problem_id"); pid != "" {
		id, err := strconv.Atoi(pid)
		if err != nil {
			return "", kilonova.Statusf(http.StatusBadRequest, "Invalid problem ID")
		}
		problem, err := rt.base.Problem(r.Context(), id)
		if err != nil {
			return "", err
		}
		return rt.base.CreateProblemExecution(r.Context(), user.UserBrief(r), problem, lang, r.PostFormValue("filename"), source, inputs)
	}

	timeLimit, err := strconv.ParseFloat(r.PostFormValue("time_limit"), 64)
	if err != nil {
		return "", kilonova.Statusf(http.StatusBadRequest, "Invalid time limit")
	}
	memoryLimit, err := strconv.Atoi(r.PostFormValue("memory_limit"))
	if err != nil {
		return "", kilonova.Statusf(http.StatusBadRequest, "Invalid memory limit")
	}
	req := &sudoapi.ExecutionRequest{
		Language: lang, Filename: r.PostFormValue("filename"), Source: source, Files: make(map[string][]byte),
		TimeLimit: timeLimit, MemoryLimit: memoryLimit,
		InputName: r.PostFormValue("input_name"), OutputName: r.PostFormValue("output_name"), Inputs: inputs,
	}
	for _, file := range r.MultipartForm.File["files"] {
		if req.Files[file.Filename], err = readUpload(file); err != nil {
			return "", err
		}
	}
	if managers := r.MultipartForm.File["manager"]; len(managers) > 0 {
		processes, err := strconv.Atoi(r.PostFormValue("processes"))
		if err != nil {
			return "", kilonova.Statusf(http.StatusBadRequest, "Invalid number of processes")
		}
		code, err := readUpload(managers[0])
		if err != nil {
			return "", err
		}
		req.Communication = &sudoapi.ExecutionCommunication{
			ManagerName: managers[0].Filename, ManagerSource: code,
			Processes: processes, UseStdin: r.PostFormValue("stdio") == "true",
		}
	}
	return rt.base.CreateExecution(r.Context(), user.UserBrief(r), req)
}

func readUpload(header *multipart.FileHeader) ([]byte, error) {
	f, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
