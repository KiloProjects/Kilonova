package sudoapi

import (
	"cmp"
	"context"
	"log/slog"
	"path"
	"slices"
	"strings"

	"github.com/KiloProjects/kilonova/eval/language"
)

// Language returns nil if the language is not supported by grader.
func (s *BaseAPI) Language(name string) language.Lang {
	if name == "ai" {
		return language.AI()
	}
	if s.langMgr == nil {
		return s.AnyLanguage(name)
	}

	return s.langMgr.Language(name)
}

// graderLangs is the grader's language inventory, or the compiled-in one while
// no grader is connected (not yet, never, or KN_EVAL_MODE=off).
func (s *BaseAPI) graderLangs() map[string]language.GraderLang {
	if s.langMgr != nil {
		return s.langMgr.Languages()
	}
	langs := make(map[string]language.GraderLang)
	for _, lang := range language.Langs {
		if !lang.Disabled() {
			langs[lang.GraderLang().InternalName()] = lang.GraderLang()
		}
	}
	return langs
}

// AnyLanguage returns nil if the language was not found
func (s *BaseAPI) AnyLanguage(name string) language.Lang {
	if name == "ai" {
		return language.AI()
	}
	for langName, lang := range language.Langs {
		if langName == name {
			return lang.Lang()
		}
	}

	return nil
}

// TODO: Just use the one from grader.LanguageFromFilename maybe? Reduce code duplication
// NOTE: LanguageFromFilename returns only languages that are gradeable
func (s *BaseAPI) LanguageFromFilename(filename string) string {
	fileExt := path.Ext(filename)
	if fileExt == "" {
		return ""
	}
	// bestLang heuristic to match .cpp to cpp17
	if fileExt == ".cpp" {
		return "cpp17"
	}
	bestLang := ""
	for k := range s.EnabledLanguages() {
		for _, ext := range s.AnyLanguage(k).Extensions() {
			if ext == fileExt && (bestLang == "" || k < bestLang) {
				bestLang = k
			}
		}
	}
	return bestLang
}

func (s *BaseAPI) LanguageFromMOSS(ctx context.Context, mossLang string) language.Lang {
	var lang language.Lang
	for _, elang := range s.graderLangs() {
		if elang.MOSSName() == mossLang && (lang == nil || lang.InternalName() < elang.InternalName()) {
			lang = elang
		}
	}
	if lang == nil {
		slog.WarnContext(ctx, "Could not find language for MOSS language", slog.String("moss_lang", mossLang))
		return nil
	}
	return lang
}

type GraderLanguage struct {
	Name    string
	Version string
	Command string
}

// TODO: Refactor
func (s *BaseAPI) GraderLanguages(ctx context.Context) []*GraderLanguage {
	versions := s.LanguageVersions(ctx)
	langs := make([]*GraderLanguage, 0, len(versions))
	for name := range s.EnabledLanguages() {
		if _, ok := versions[name]; !ok {
			versions[name] = "?"
		}
	}
	for langName, version := range versions {
		name, cmd := langName, "-"

		if lang := s.graderLangs()[langName]; lang != nil {
			name = lang.PrintableName()
			cmds := lang.CompileCommand([]string{lang.DefaultFilename()})
			if !lang.Compiled() {
				cmds = lang.RunCommand([]string{lang.DefaultFilename()}, 512*1024)
			}
			if len(cmds) > 0 {
				cmds[0] = path.Base(cmds[0])
				cmd = strings.Join(cmds, " ")
			}
		}
		langs = append(langs, &GraderLanguage{
			Name:    name,
			Version: version,
			Command: cmd,
		})
	}
	slices.SortFunc(langs, func(a, b *GraderLanguage) int { return cmp.Compare(a.Name, b.Name) })

	return langs
}

func (s *BaseAPI) EnabledLanguages() map[string]string {
	langs := make(map[string]string)
	for _, lang := range s.graderLangs() {
		langs[lang.InternalName()] = lang.PrintableName()
	}
	return langs
}
