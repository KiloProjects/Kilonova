package checkers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"sync"
	"time"

	_ "embed"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/shopspring/decimal"
)

const (
	checkerMemoryLimit = 768 * 1024
)

// checkerPrepareMu guards the preparation of checkers. Running one does not take it: the stored binary is
// replaced atomically, and a speculative run waiting for its turn would hold up everyone else's Prepare.
var checkerPrepareMu sync.RWMutex

var _ Checker = &customChecker{}

//go:embed checkerdata/testlib.h
var testlibFile []byte

type customCheckerInput struct {
	c *customChecker

	subtestID int
	testID    int
}

// note that customChecker should not be used between submissions
type customChecker struct {
	unit     *dispatch.Unit
	langMgr  eval.LanguageManager
	pb       *kilonova.Problem
	filename string
	code     []byte
	subCode  []byte

	// lastUpdatedAt is used to check if the checker needs to be recompiled, in the case it exists
	lastUpdatedAt time.Time

	Logger *slog.Logger

	store *datastore.Manager

	legacy bool
}

// TODO: Remove
func (c *customChecker) Language() language.GraderLang {
	return c.langMgr.LanguageFromFilename(c.filename)
}

func (c *customChecker) CodeFilename() string {
	return c.filename
}

// compiled reports whether the stored binary is that of the checker's current source.
func (c *customChecker) compiled(ctx context.Context) bool {
	modtime, err := c.store.Checkers().Modtime(fmt.Sprintf("%d.bin", c.pb.ID))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.WarnContext(ctx, "Checker stat error", slog.Any("err", err))
		}
		return false
	}
	return !modtime.Before(c.lastUpdatedAt)
}

// Program is a checker's or a manager's source with the headers it may use.
func Program(lang language.GraderLang, filename string, code []byte) *tasks.Program {
	program := &tasks.Program{Lang: lang, Filename: filename, Source: code}
	program.AddHeader("testlib.h", testlibFile)
	return program
}

// Prepare compiles the checker for the submission
func (c *customChecker) Prepare(ctx context.Context) (string, error) {
	checkerPrepareMu.RLock() // the binary has its final modification time only once Prepare is done with it
	compiled := c.compiled(ctx)
	checkerPrepareMu.RUnlock()
	if compiled {
		c.Logger.InfoContext(ctx, "Using cached checker")
		return "", nil
	}

	checkerPrepareMu.Lock()
	defer checkerPrepareMu.Unlock()
	// Another submission to this problem may have compiled it while this one waited for the lock.
	if c.compiled(ctx) {
		c.Logger.InfoContext(ctx, "Using cached checker")
		return "", nil
	}
	slog.DebugContext(ctx, "Compiling problem checker", slog.Any("problem", c.pb))
	c.Logger.InfoContext(ctx, "Compiling checker", slog.Any("problem", c.pb))

	lang := c.Language()
	if lang == nil {
		slog.WarnContext(ctx, "Language not found for custom checker compilation", slog.String("filename", c.filename))
		return "Couldn't compile checker", errors.New("unknown checker language")
	}

	resp, err := tasks.Compile(ctx, c.unit, Program(lang, c.filename, c.code).CompileRequest(&eval.BucketFile{
		Bucket:   datastore.BucketTypeCheckers,
		Filename: fmt.Sprintf("%d.bin", c.pb.ID),
		Mode:     0777,
	}, c.store), c.Logger)
	if err != nil {
		return "Couldn't compile checker", err
	}

	if !resp.Success {
		return fmt.Sprintf("Output:\n%s\nOther:\n%s", resp.Output, resp.Other), kilonova.Statusf(400, "Invalid helper code")
	}

	// Dated like its source: one uploaded while this one was compiling must count as newer.
	if err := c.store.Checkers().SetModtime(fmt.Sprintf("%d.bin", c.pb.ID), c.lastUpdatedAt); err != nil {
		return "Couldn't compile checker", err
	}

	var compileTime time.Duration
	if resp.Stats != nil { // interpreted languages have none
		compileTime = time.Duration(resp.Stats.Time * float64(time.Second))
	}
	c.Logger.InfoContext(ctx, "Compiled checker", slog.Duration("duration", compileTime))

	return "", nil
}

func (c *customChecker) RunChecker(ctx context.Context, chain *dispatch.Chain, subtestID int, testID int) (string, decimal.Decimal) {
	var task = standardCheckerTask
	if c.legacy {
		task = legacyCheckerTask
	}

	lang := c.Language()
	if lang == nil {
		return ErrOut, decimal.Zero
	}
	return runChecker(ctx, chain, task(lang, &customCheckerInput{
		c: c,

		subtestID: subtestID,
		testID:    testID,
	}))
}

func (c *customChecker) Cleanup(_ context.Context) error {
	// Don't clean checkers all the time anymore
	return nil // eval.CleanCompilation(-c.sub.ID)
}

func NewLegacyCustomChecker(unit *dispatch.Unit, langMgr eval.LanguageManager, store *datastore.Manager, logger *slog.Logger, pb *kilonova.Problem, filename string, code []byte, subCode []byte, lastUpdatedAt time.Time) Checker {
	return &customChecker{unit, langMgr, pb, filename, code, subCode, lastUpdatedAt, logger, store, true}
}

func NewStandardCustomChecker(unit *dispatch.Unit, langMgr eval.LanguageManager, store *datastore.Manager, logger *slog.Logger, pb *kilonova.Problem, filename string, code []byte, subCode []byte, lastUpdatedAt time.Time) Checker {
	return &customChecker{unit, langMgr, pb, filename, code, subCode, lastUpdatedAt, logger, store, false}
}

func initRequest(lang language.GraderLang, job *customCheckerInput) *eval.Box2Request {
	return &eval.Box2Request{
		InputBucketFiles: map[string]*eval.BucketFile{
			"/box/program.out": {
				Bucket:   datastore.BucketTypeSubtests,
				Filename: strconv.Itoa(job.subtestID),
				Mode:     0666,
			},
			"/box/correct.in": {
				Bucket:   datastore.BucketTypeTests,
				Filename: strconv.Itoa(job.testID) + ".in",
				Mode:     0666,
			},
			"/box/correct.out": {
				Bucket:   datastore.BucketTypeTests,
				Filename: strconv.Itoa(job.testID) + ".out",
				Mode:     0666,
			},
			lang.CompiledName(job.c.filename): {
				Bucket:   datastore.BucketTypeCheckers,
				Filename: fmt.Sprintf("%d.bin", job.c.pb.ID),
				Mode:     0777,
			},
		},
		InputByteFiles: map[string]*eval.ByteFile{
			"/box/contestant.txt": {
				Data: job.c.subCode,
				Mode: 0666,
			},
		},

		RunConfig: &eval.RunConfig{
			MemoryLimit: checkerMemoryLimit,

			WallTimeLimit: 20,
		},
	}
}
