package language

import (
	"cmp"
	"strings"
)

// Lang provides the base metadata for an evaluation language.
// It is safe to be used anywhere, not just the grader.
type Lang interface {
	// InternalName is the unique name for the given language
	InternalName() string
	// PrintableName is the human-readable name of the language
	PrintableName() string

	// Extensions lists all matching extensions for a language.
	// The last extension is unique to the language,
	// the rest can overlap with others.
	Extensions() []string

	// DefaultFilename is the sample name to use for files,
	// when no other info is provided.
	DefaultFilename() string

	// MOSSName is the language ID to be used for MOSS submissions
	// Multiple distinct languages can have the same MOSS name
	MOSSName() string
}

type GraderLang interface {
	Lang

	Compiled() bool
	CompileCommand(files []string) []string
	RunCommand(files []string, memoryLimit int) []string

	SourceName(userFilename string) string
	CompiledName(userFilename string) string
	ExecuteName(userFilename string) string

	VersionCommand() []string
	ParseVersion(version []byte) string

	// BuildEnv returns the environment variables to be set when compiling
	// These are safe to modify
	BuildEnv() map[string]string
	RunEnv() map[string]string
	Mounts() []Directory

	TimeLimitMultiplier() float64
	MemoryLimitMultiplier() float64

	// Interruptible tells whether a running program can be interrupted at any moment without leaving
	// processes or a dirty sandbox behind. Only such programs run speculatively. Before setting it for
	// a language, add a program to TestSandboxInterrupt and see it pass.
	Interruptible() bool

	// SimilarLanguages returns the list of recognized similar languages to this one
	SimilarLanguages() []string
}

func Extension(lang Lang) string {
	if lang == nil || len(lang.Extensions()) == 0 {
		return ".txt"
	}
	return lang.Extensions()[len(lang.Extensions())-1]
}

func FirstExtension(lang Lang) string {
	if lang == nil || len(lang.Extensions()) == 0 {
		return ".txt"
	}
	return lang.Extensions()[0]
}

// TakesExtraSources tells whether a program in the language can be split over several source files.
// The other languages compile, or run, a single one.
func TakesExtraSources(lang GraderLang) bool {
	switch lang.InternalName() {
	case "java", "golang", "kotlin", "haskell", "pascal":
		return true
	default:
		return TakesHeaders(lang)
	}
}

// TakesHeaders tells whether C headers mean anything to the language.
func TakesHeaders(lang GraderLang) bool {
	return lang.InternalName() == "c" || strings.HasPrefix(lang.InternalName(), "cpp")
}

// TimeLimit is the sandbox time limit (seconds) for a problem limit of problemLimit seconds.
func TimeLimit(lang GraderLang, problemLimit float64) float64 {
	return problemLimit * cmp.Or(lang.TimeLimitMultiplier(), 1.0)
}

// MemoryLimit is the sandbox memory limit (KB) for a problem limit of problemLimit KB.
func MemoryLimit(lang GraderLang, problemLimit int) int {
	limit := int(float64(problemLimit) * cmp.Or(lang.MemoryLimitMultiplier(), 1.0))
	switch lang.InternalName() {
	case "python3":
		limit = max(limit, 8*1024)
	case "julia":
		// The runtime alone peaks at ~105MB (sysimage pages count against the cgroup),
		// so it gets a fixed allowance on top of the problem limit, not a multiplier.
		limit += 128 * 1024
	}
	return limit
}
