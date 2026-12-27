package tasks

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
)

const outputPath = "/box/compilation.out"

type CompileRequest struct {
	File        *eval.BucketFile
	CodeFiles   map[string][]byte
	MainFile    string // the code file that comes first; some compilers name the program after it
	HeaderFiles map[string][]byte
	Lang        language.GraderLang
	Store       *datastore.Manager

	OriginalFilename string
}

// Program is a source file and the files it is compiled with, by their path in the sandbox.
type Program struct {
	Lang     language.GraderLang
	Filename string
	Source   []byte

	// Standalone means that Source is the main program. In a problem the graders are, by convention,
	// where it makes a difference.
	Standalone bool

	Graders map[string][]byte // compiled together with the source
	Headers map[string][]byte // only there to be included
}

// AddGrader adds a file written in lang. It reports false, and adds nothing, if
// the program's language cannot be compiled together with it.
func (p *Program) AddGrader(lang language.GraderLang, name string, data []byte) bool {
	if lang == nil || (lang.InternalName() != p.Lang.InternalName() && !slices.Contains(p.Lang.SimilarLanguages(), lang.InternalName())) {
		return false
	}
	if p.Graders == nil {
		p.Graders = make(map[string][]byte)
	}
	name = strings.Replace(path.Base(name), path.Ext(name), language.FirstExtension(lang), 1)
	p.Graders[path.Join("/box", name)] = data
	return true
}

func (p *Program) AddHeader(name string, data []byte) {
	if p.Headers == nil {
		p.Headers = make(map[string][]byte)
	}
	p.Headers[path.Join("/box", path.Base(name))] = data
}

// CompileRequest is the request that compiles the program into file.
func (p *Program) CompileRequest(file *eval.BucketFile, store *datastore.Manager) *CompileRequest {
	req := &CompileRequest{
		File:             file,
		CodeFiles:        make(map[string][]byte),
		HeaderFiles:      make(map[string][]byte),
		Lang:             p.Lang,
		Store:            store,
		OriginalFilename: p.Filename,
	}
	maps.Copy(req.CodeFiles, p.Graders)
	maps.Copy(req.HeaderFiles, p.Headers)
	source := p.Lang.SourceName(p.Filename)
	req.MainFile = source
	req.CodeFiles[source] = p.Source
	switch p.Lang.InternalName() {
	case "pascal":
		// The fpc compiler allows only one file as parameter, which uses the others.
		if p.Standalone {
			maps.Copy(req.HeaderFiles, p.Graders)
			req.CodeFiles = map[string][]byte{source: p.Source}
		} else if len(p.Graders) > 0 {
			delete(req.CodeFiles, source)
			req.HeaderFiles[source] = p.Source
		}
	case "java":
		// The main class is that of the first file.
		if !p.Standalone {
			for _, name := range slices.Sorted(maps.Keys(p.Graders)) {
				if bytes.Contains(p.Graders[name], []byte("void main")) {
					req.MainFile = name
					break
				}
			}
		}
	}
	return req
}

type CompileResponse struct {
	Output  string
	Success bool
	Other   string

	Stats *eval.RunStats
}

const (
	compileOutputLimit = 4500        // runes
	compileMemoryLimit = 1024 * 1024 // KB
)

// Compile turns the sources into req.File. Only compiled languages need a sandbox.
func Compile(ctx context.Context, unit *dispatch.Unit, req *CompileRequest, logger *slog.Logger) (*CompileResponse, error) {
	resp := &CompileResponse{}

	// TODO: I don't think we need this anymore
	if req.Lang == nil {
		slog.WarnContext(ctx, "Could not find language for submission", slog.Any("sub_file", req.File), slog.Any("lang", req.Lang))
		return resp, errors.New("no language found")
	}

	if req.File == nil {
		slog.WarnContext(ctx, "Could not find file for submission")
		return resp, errors.New("no file found")
	}

	// If the language is interpreted, just save the code and leave
	if !req.Lang.Compiled() {
		resp.Success = true
		// It should only be one file here anyway
		if len(req.CodeFiles) > 1 {
			slog.WarnContext(ctx, "More than one file specified for non-compiled language. This is not properly supported")
		}
		for _, fData := range req.CodeFiles {
			b, err := req.Store.Get(req.File.Bucket)
			if err != nil {
				resp.Other = err.Error()
				resp.Success = false
			} else if err := b.WriteFile(req.File.Filename, bytes.NewBuffer(fData)); err != nil {
				resp.Other = err.Error()
				resp.Success = false
			}
		}
		return resp, nil
	}

	logger.InfoContext(ctx, "Compiling file", slog.Any("req_file", req.File))
	return unit.Submit(ctx, dispatch.Needed, compileTask(ctx, req)).Wait(ctx)
}

// compileTask uses ctx only for logging.
func compileTask(ctx context.Context, req *CompileRequest) dispatch.Task[*CompileResponse] {
	bReq := &eval.Box2Request{
		InputByteFiles: make(map[string]*eval.ByteFile),

		// Compilation output
		OutputBucketFiles: map[string]*eval.BucketFile{
			req.Lang.CompiledName(req.OriginalFilename): req.File,
		},
		OutputByteFiles: []string{outputPath},

		// Run config
		RunConfig: &eval.RunConfig{
			// Never the whole environment: it holds secrets, and some languages can read it while compiling.
			EnvToInherit: []string{"PATH"},
			EnvToSet:     req.Lang.BuildEnv(),
			Directories:  req.Lang.Mounts(),

			TimeLimit:     20, // 20 seconds
			WallTimeLimit: 30, // 30 seconds
			MemoryLimit:   compileMemoryLimit,

			StderrToStdout: true,
			OutputPath:     outputPath,

			AllowINode: req.Lang.InternalName() == "golang", // go build locks its cache
		},
	}

	// File environment
	for fName, fData := range req.CodeFiles {
		bReq.InputByteFiles[fName] = &eval.ByteFile{
			Data: fData,
			Mode: 0666,
		}
	}
	for fName, fData := range req.HeaderFiles {
		bReq.InputByteFiles[fName] = &eval.ByteFile{
			Data: fData,
			Mode: 0666,
		}
	}

	// Init compilation command
	sourceFiles := slices.SortedFunc(maps.Keys(req.CodeFiles), func(a, b string) int {
		if a == req.MainFile {
			return -1
		}
		if b == req.MainFile {
			return 1
		}
		return strings.Compare(a, b)
	})
	bReq.Command = req.Lang.CompileCommand(sourceFiles)

	return dispatch.Task[*CompileResponse]{
		// Several submissions compile at the same time, so the memory must come out of the grader's budget.
		Request: dispatch.Request{Box: bReq, MemQuota: compileMemoryLimit},
		Resolve: func(res dispatch.Result, err error) (*CompileResponse, error) {
			if err != nil || res.Box == nil {
				// Contestants see the response, and the error can name the grader's address.
				slog.WarnContext(ctx, "Could not run compiler", slog.Any("err", err), slog.Any("file", req.File))
				return &CompileResponse{Output: "Internal runner error"}, nil
			}
			resp := &CompileResponse{Output: compilationOutput(res.Box), Stats: res.Box.Stats}
			if res.Box.Stats.ExitCode > 0 {
				return resp, nil
			}
			if !slices.Contains(res.Box.BucketFiles, req.Lang.CompiledName(req.OriginalFilename)) {
				resp.Other = "Could not save compilation output"
				return resp, nil
			}
			resp.Success = true
			return resp, nil
		},
	}
}

func compilationOutput(resp *eval.Box2Response) string {
	if resp == nil {
		return ""
	}
	val, ok := resp.ByteFiles[outputPath]
	if !ok {
		return ""
	}
	combinedOutRunes := []rune(string(val))

	if len(combinedOutRunes) > compileOutputLimit { // Truncate output on error
		combinedOutRunes = append(combinedOutRunes[:compileOutputLimit], []rune("... (compilation output trimmed)")...)
	}
	return string(combinedOutRunes)
}
