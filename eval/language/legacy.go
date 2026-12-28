package language

import (
	"strings"
)

const (
	magicReplace  = "<REPLACE>"
	memoryReplace = "<MEMORY>"
)

type langer interface {
	Disabled() bool
	Lang() Lang
	GraderLang() GraderLang
}

var _ langer = (*legacyLanguage)(nil)

// NOTE: Last extension MUST be unique (for proper detection of submissions in problem archives)
// TODO: remove Disabled
var Langs = map[string]langer{
	"c": legacyLanguage{
		Extensions:     []string{".c"},
		Compiled:       true,
		PrintableName:  "C",
		InternalName:   "c",
		MOSSName:       "cc", // Treat C as C++. Not necessarily correct but might help
		CompileCommand: []string{"gcc", "-fuse-ld=mold", "-std=gnu23", "-O2", "-lm", "-s", "-static", "-DKNOVA", "-DONLINE_JUDGE", magicReplace, "-o", "/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.c",
		compiledName:   "/box/output",
		SimilarLangs:   []string{"c", "cpp", "cpp11", "cpp14", "cpp17", "cpp20", "cpp23"},

		VersionCommand: []string{"gcc", "--version"},
		VersionParser:  getFirstLine,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"cpp11": legacyLanguage{
		Extensions:    []string{".cpp", ".c++", ".cc", ".cxx", ".cpp11"},
		Compiled:      true,
		PrintableName: "C++11",
		InternalName:  "cpp11",
		MOSSName:      "cc",

		CompileCommand: []string{"g++", "-fuse-ld=mold", "-std=c++11", "-O2", "-s", "-static", "-DKNOVA", "-DONLINE_JUDGE", magicReplace, "-o", "/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.cpp",
		compiledName:   "/box/output",
		SimilarLangs:   []string{"c", "cpp", "cpp11", "cpp14", "cpp17", "cpp20", "cpp23"},

		VersionCommand: []string{"g++", "--version"},
		VersionParser:  getFirstLine,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"cpp14": legacyLanguage{
		Extensions:    []string{".cpp", ".c++", ".cc", ".cxx", ".cpp14"},
		Compiled:      true,
		PrintableName: "C++14",
		InternalName:  "cpp14",
		MOSSName:      "cc",

		CompileCommand: []string{"g++", "-fuse-ld=mold", "-std=c++14", "-O2", "-s", "-static", "-DKNOVA", "-DONLINE_JUDGE", magicReplace, "-o", "/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.cpp",
		compiledName:   "/box/output",
		SimilarLangs:   []string{"c", "cpp", "cpp11", "cpp14", "cpp17", "cpp20", "cpp23"},

		VersionCommand: []string{"g++", "--version"},
		VersionParser:  getFirstLine,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"cpp17": legacyLanguage{
		Extensions:    []string{".cpp", ".c++", ".cc", ".cxx", ".cpp17"},
		Compiled:      true,
		PrintableName: "C++17",
		InternalName:  "cpp17",
		MOSSName:      "cc",

		CompileCommand: []string{"g++", "-fuse-ld=mold", "-std=c++17", "-O2", "-s", "-static", "-DKNOVA", "-DONLINE_JUDGE", magicReplace, "-o", "/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.cpp",
		compiledName:   "/box/output",
		SimilarLangs:   []string{"c", "cpp", "cpp11", "cpp14", "cpp17", "cpp20", "cpp23"},

		VersionCommand: []string{"g++", "--version"},
		VersionParser:  getFirstLine,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"cpp20": legacyLanguage{
		Extensions:    []string{".cpp", ".c++", ".cc", ".cxx", ".cpp20"},
		Compiled:      true,
		PrintableName: "C++20",
		InternalName:  "cpp20",
		MOSSName:      "cc",

		CompileCommand: []string{"g++", "-fuse-ld=mold", "-std=c++20", "-O2", "-s", "-static", "-DKNOVA", "-DONLINE_JUDGE", magicReplace, "-o", "/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.cpp",
		compiledName:   "/box/output",
		SimilarLangs:   []string{"c", "cpp", "cpp11", "cpp14", "cpp17", "cpp20", "cpp23"},

		VersionCommand: []string{"g++", "--version"},
		VersionParser:  getFirstLine,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"cpp23": legacyLanguage{
		Extensions:    []string{".cpp", ".c++", ".cc", ".cxx", ".cpp23"},
		Compiled:      true,
		PrintableName: "C++23",
		InternalName:  "cpp23",
		MOSSName:      "cc",

		CompileCommand: []string{"g++", "-fuse-ld=mold", "-std=c++23", "-O2", "-s", "-static", "-DKNOVA", "-DONLINE_JUDGE", magicReplace, "-o", "/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.cpp",
		compiledName:   "/box/output",
		SimilarLangs:   []string{"c", "cpp", "cpp11", "cpp14", "cpp17", "cpp20", "cpp23"},

		VersionCommand: []string{"g++", "--version"},
		VersionParser:  getFirstLine,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"pascal": legacyLanguage{
		// NOTE: fpc compiler is in the `fp-compiler` package on Ubuntu.
		// The `fpc` package would also install the IDE, which depends on x11 and other unnecessary fluff

		Extensions:    []string{".pas"},
		Compiled:      true,
		PrintableName: "Pascal",
		InternalName:  "pascal",
		MOSSName:      "pascal",

		CompileCommand: []string{"fpc", "-O2", "-XSst", "-Mobjfpc", "-vw", "-dKNOVA", "-dONLINE_JUDGE", magicReplace, "-o/box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.pas",
		compiledName:   "/box/output",

		VersionCommand: []string{"fpc", "-iWDSOSP"},
		VersionParser:  nil,

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"golang": legacyLanguage{
		// Disabled:      true, // Doesn't work
		Extensions:    []string{".go"},
		Compiled:      true,
		PrintableName: "Go",
		InternalName:  "golang",
		MOSSName:      "ascii", // MOSS doesn't support go

		CompileCommand: []string{"/usr/bin/go", "build", magicReplace},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.go",
		compiledName:   "/box/main",

		VersionCommand: []string{"/usr/bin/go", "version"},
		VersionParser:  nil,

		BuildEnv: map[string]string{"GOMAXPROCS": "1", "CGO_ENABLED": "0", "GOCACHE": "/go/cache", "GOPATH": "/box", "GO111MODULE": "off"},
		RunEnv:   map[string]string{"GOMAXPROCS": "1"},

		// TODO: Find way to nicely mount compilation cache so it doesn't take 10 seconds to compile stdlib.
		Mounts: []Directory{{In: "/go", Opts: "tmp", Verbatim: true}},

		Interruptible: true,
	},
	"haskell": legacyLanguage{
		Extensions:    []string{".hs"}, // not .lhs: sources are always written as main.hs
		Compiled:      true,
		PrintableName: "Haskell",
		InternalName:  "haskell",
		MOSSName:      "haskell",

		CompileCommand: []string{"ghc", "-v0", "-O2", "-DKNOVA", "-DONLINE_JUDGE", "-o", "/box/output", magicReplace},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.hs",
		compiledName:   "/box/output",

		VersionCommand: []string{"ghc", "--numeric-version"},
		VersionParser:  nil,

		// Without a UTF-8 locale, reading or printing a non-ASCII character is a runtime error.
		BuildEnv: map[string]string{"LANG": "C.UTF-8"},
		RunEnv:   map[string]string{"LANG": "C.UTF-8"},

		// Debian keeps ghc's package database in /var/lib/ghc, other installs do not have the directory.
		Mounts: []Directory{{In: "/etc"}, {In: "/var/lib/ghc", Opts: "maybe"}},

		Interruptible: true,
	},
	"java": Java{},
	"kotlin": legacyLanguage{
		Extensions:    []string{".kt"},
		Compiled:      true,
		PrintableName: "Kotlin",
		InternalName:  "kotlin",
		MOSSName:      "ascii", // MOSS doesn't support kotlin

		CompileCommand: []string{"kotlinc", magicReplace, "-include-runtime", "-d", "output.jar"},
		RunCommand:     []string{"java", "-Xmx" + memoryReplace + "K", "-DKNOVA", "-DONLINE_JUDGE", "-jar", magicReplace},
		sourceName:     "/box/main.kt",
		compiledName:   "/box/output.jar",

		VersionCommand: []string{"kotlinc", "-version"},
		VersionParser:  func(s string) string { return strings.TrimPrefix(s, "info:") },

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"lean": legacyLanguage{
		Extensions:    []string{".lean"},
		Compiled:      true,
		PrintableName: "Lean 4",
		InternalName:  "lean",
		MOSSName:      "ascii", // MOSS doesn't support lean

		// lean emits C, leanc (the toolchain's bundled clang) links it against the static Lean runtime.
		// Peaks at ~490MB RSS with just Init, ~760MB with `import Std` (mostly mmapped .olean files).
		CompileCommand: []string{"sh", "-c", "lean -c /box/main.c /box/main.lean && leanc -O3 -DNDEBUG -DKNOVA /box/main.c -o /box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.lean",
		compiledName:   "/box/output",

		VersionCommand: []string{"lean", "--version"},
		VersionParser:  nil,

		Interruptible: true,
	},
	"nasm": legacyLanguage{
		Extensions:    []string{".asm"},
		Compiled:      true,
		PrintableName: "NASM (x86-64)",
		InternalName:  "nasm",
		MOSSName:      "a8086",

		// Linked through gcc, so the entry point is `main` (not `_start`) and libc is available.
		CompileCommand: []string{"sh", "-c", "nasm -f elf64 -DKNOVA -DONLINE_JUDGE /box/main.asm -o /box/main.o && gcc -fuse-ld=mold -static -s /box/main.o -o /box/output"},
		RunCommand:     []string{magicReplace},
		sourceName:     "/box/main.asm",
		compiledName:   "/box/output",

		VersionCommand: []string{"nasm", "--version"},
		VersionParser:  nil,

		Mounts: []Directory{{In: "/etc"}},
	},
	"python3": legacyLanguage{
		Extensions:    []string{".py", ".py3"},
		Compiled:      false,
		PrintableName: "Python 3",
		InternalName:  "python3",
		MOSSName:      "python",

		RunCommand:   []string{"python3", magicReplace},
		sourceName:   "/box/main.py",
		compiledName: "/box/main.py",

		TimeLimitMultiplier: 2.0,

		VersionCommand: []string{"python3", "--version"},
		VersionParser:  nil,

		Interruptible: true,
	},
	"julia": legacyLanguage{
		Extensions:    []string{".jl"},
		Compiled:      false,
		PrintableName: "Julia",
		InternalName:  "julia",
		MOSSName:      "ascii", // MOSS doesn't support julia

		RunCommand: []string{"julia", "--startup-file=no", "--history-file=no",
			"--heap-size-hint=" + memoryReplace + "K",
			magicReplace,
		},
		sourceName:   "/box/main.jl",
		compiledName: "/box/main.jl",

		// Julia JIT-compiles everything on first call, startup alone is ~0.2s
		TimeLimitMultiplier: 2.0,

		// The depot (compile caches, logs) must be writable and the sandbox has no $HOME.
		// The trailing ':' keeps the bundled depot with the precompiled stdlib.
		RunEnv: map[string]string{"JULIA_DEPOT_PATH": "/tmp/julia:", "JULIA_NUM_THREADS": "1"},

		VersionCommand: []string{"julia", "--version"},
		VersionParser:  nil,

		Interruptible: true,
	},
	"nodejs": legacyLanguage{
		// Disabled: true, // For now

		Extensions:    []string{".js"},
		Compiled:      true,
		PrintableName: "Node.js",
		InternalName:  "nodejs",
		MOSSName:      "javascript",

		CompileCommand: []string{"node", "-c", magicReplace},
		RunCommand:     []string{"node", magicReplace},
		sourceName:     "/box/index.js",
		compiledName:   "/box/index.js",

		VersionCommand: []string{"node", "--version"},
		VersionParser:  nil,

		Interruptible: true,
	},
	"php": legacyLanguage{
		// NOTE: Requires the php-cli package
		Extensions:    []string{".php"},
		Compiled:      true,
		PrintableName: "PHP",
		InternalName:  "php",
		MOSSName:      "ascii", // MOSS doesn't support php

		CompileCommand: []string{"php", "-l", magicReplace},
		RunCommand: []string{"php", "-n",
			"-d", "ONLINE_JUDGE=true", "-d", "KNOVA=true", "-d", "display_errors=Off", "-d", "error_reporting=0",
			"-d", "memory_limit=" + memoryReplace + "K",
			magicReplace,
		},
		sourceName:   "/box/index.php",
		compiledName: "/box/index.php",

		VersionCommand: []string{"php", "--version"},
		VersionParser:  getFirstLine,

		Interruptible: true,
	},
	"rust": legacyLanguage{
		Extensions: []string{".rs"},

		Compiled:      true,
		PrintableName: "Rust",
		InternalName:  "rust",
		MOSSName:      "ascii", // MOSS doesn't support rust

		CompileCommand: []string{"rustc", "--edition", "2021", "-O", "-C", "strip=symbols",
			"--cfg", "ONLINE_JUDGE", "--cfg", "KNOVA", magicReplace, "-o", "/box/output",
		},
		RunCommand:   []string{magicReplace},
		sourceName:   "/box/main.rs",
		compiledName: "/box/output",

		VersionCommand: []string{"rustc", "--version"},

		Mounts: []Directory{{In: "/etc"}},

		Interruptible: true,
	},
	"outputOnly": legacyLanguage{
		Extensions:    []string{".output_only"},
		Compiled:      false,
		PrintableName: "Output Only",
		InternalName:  "outputOnly",
		MOSSName:      "ascii", // Though MOSS isn't required for output only problems

		RunCommand:   []string{"cat", magicReplace},
		sourceName:   "/box/output_src",
		compiledName: "/box/output",

		VersionCommand: []string{"echo", "N/A"},
		VersionParser:  nil,
	},
}

// legacyLanguage is the data available for a language
type legacyLanguage struct {
	disabled bool

	// Useful to categorize by file upload
	Extensions []string `json:"extensions"`
	Compiled   bool     `json:"compiled"`

	// SimilarLangs is used on resolution of grader files during evaluation
	// to decide which of the grader files to include for interactive problems
	SimilarLangs []string `json:"-"`

	PrintableName string `json:"printable_name"`
	InternalName  string `json:"internal_name"`

	// Reference: http://moss.stanford.edu/general/scripts/mossnet
	MOSSName string `json:"-"`

	CompileCommand []string `json:"compile_command"`
	RunCommand     []string `json:"run_command"`

	VersionCommand []string `json:"-"`
	// Function to process the output of the VersionCommand output.
	// If nil, command output will be returned as is
	VersionParser func(string) string `json:"-"`

	BuildEnv map[string]string `json:"-"`
	RunEnv   map[string]string `json:"-"`

	// Mounts represents all directories to be mounted
	Mounts     []Directory `json:"-"`
	sourceName string

	// If 0, then the default value is 1
	TimeLimitMultiplier   float64 `json:"time_limit_multiplier"`
	MemoryLimitMultiplier float64 `json:"memory_limit_multiplier"`

	// Interruptible is described on GraderLang.
	Interruptible bool `json:"-"`

	compiledName string
}

// SourceName ignores the submitted filename: compilers infer the language from
// the extension, so e.g. "checker.cpp17" must still be written as main.cpp.
func (l legacyLanguage) SourceName(_ string) string {
	return l.sourceName
}

func (l legacyLanguage) CompiledName(_ string) string {
	return l.compiledName
}

func (l legacyLanguage) ExecuteName(userFilename string) string {
	if l.InternalName == "java" {
		return strings.ReplaceAll(userFilename, ".java", "")
	}
	return l.CompiledName(userFilename)
}

func (l legacyLanguage) Disabled() bool {
	return l.disabled
}

func (l legacyLanguage) Lang() Lang {
	return legacyLanguageAdapter{&l}
}

func (l legacyLanguage) GraderLang() GraderLang {
	return legacyLanguageAdapter{&l}
}

// Directory represents a directory rule
type Directory struct {
	In      string `toml:"in"`
	Out     string `toml:"out"`
	Opts    string `toml:"opts"`
	Removes bool   `toml:"removes"`

	// Verbatim doesn't set Out to In implicitly if it isn't set
	Verbatim bool `toml:"verbatim"`
}

func getFirstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}
