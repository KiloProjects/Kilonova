package dispatch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"slices"

	"github.com/KiloProjects/kilonova/eval"
)

// stager moves the files of one run between an instance's datastore and an executor's scratch,
// and deletes what it put there. Tasks never touch scratch themselves.
type stager struct {
	scratch eval.Scratch
	store   eval.Store

	inputs []string // scratch identifiers
}

func (s *stager) stage(ctx context.Context, req *eval.Box2Request) (*eval.Box3Request, error) {
	// The scheduler adds to the run config, and a preempted task is staged again from the same request.
	conf := *req.RunConfig
	conf.Directories = slices.Clone(conf.Directories)

	out := &eval.Box3Request{
		InputFiles:      make([]eval.ScratchFile, 0, len(req.InputBucketFiles)+len(req.InputByteFiles)),
		Command:         req.Command,
		RunConfig:       &conf,
		OutputFilePaths: make([]string, 0, len(req.OutputByteFiles)+len(req.OutputBucketFiles)),
	}

	for boxPath, file := range req.InputByteFiles {
		id, err := s.save(ctx, bytes.NewReader(file.Data))
		if err != nil {
			return nil, err
		}
		out.InputFiles = append(out.InputFiles, eval.ScratchFile{Identifier: id, BoxPath: boxPath, Mode: file.Mode})
	}
	for boxPath, file := range req.InputBucketFiles {
		id, err := s.saveBucketFile(ctx, file)
		if err != nil {
			return nil, err
		}
		out.InputFiles = append(out.InputFiles, eval.ScratchFile{Identifier: id, BoxPath: boxPath, Mode: file.Mode})
	}

	out.OutputFilePaths = append(out.OutputFilePaths, req.OutputByteFiles...)
	for path := range req.OutputBucketFiles {
		out.OutputFilePaths = append(out.OutputFilePaths, path)
	}
	return out, nil
}

func (s *stager) save(ctx context.Context, r io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := s.scratch.SaveFile(r)
	if err != nil {
		return "", err
	}
	s.inputs = append(s.inputs, id)
	return id, nil
}

func (s *stager) saveBucketFile(ctx context.Context, file *eval.BucketFile) (string, error) {
	rc, err := s.store.Reader(file.Bucket, file.Filename)
	if err != nil {
		return "", err
	}
	defer func() {
		// The HTTP scratch closes what it sends.
		if err := rc.Close(); err != nil && !errors.Is(err, fs.ErrClosed) {
			slog.WarnContext(ctx, "Could not clean up bucket file read", slog.Any("err", err))
		}
	}()
	return s.save(ctx, rc)
}

// collect brings back the outputs of a run. If the task was cancelled meanwhile it only deletes them.
func (s *stager) collect(ctx context.Context, req *eval.Box2Request, result *eval.Box3Response) (*eval.Box2Response, error) {
	if result == nil {
		return nil, nil
	}
	defer func() {
		for _, id := range result.Files {
			s.delete(ctx, id)
		}
	}()

	resp := &eval.Box2Response{
		Stats:       result.Stats,
		ByteFiles:   make(map[string][]byte),
		BucketFiles: make([]string, 0, len(req.OutputBucketFiles)),
	}
	for path, id := range result.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if slices.Contains(req.OutputByteFiles, path) {
			var data []byte
			if err := s.read(id, func(r io.Reader) (err error) { data, err = io.ReadAll(r); return err }); err != nil {
				slog.WarnContext(ctx, "Could not read byte scratch file", slog.Any("err", err), slog.String("identifier", id))
				return nil, err
			}
			resp.ByteFiles[path] = data
		} else if file, ok := req.OutputBucketFiles[path]; ok {
			if err := s.read(id, func(r io.Reader) error { return s.store.WriteFile(file.Bucket, file.Filename, r) }); err != nil {
				slog.WarnContext(ctx, "Could not read bucket scratch file", slog.Any("err", err), slog.String("identifier", id))
				return nil, err
			}
			resp.BucketFiles = append(resp.BucketFiles, path)
		} else {
			slog.WarnContext(ctx, "Could not recognize scratch file", slog.String("fname", path), slog.String("identifier", id))
		}
	}
	return resp, nil
}

func (s *stager) read(id string, use func(io.Reader) error) error {
	rc, err := s.scratch.ReadFile(id)
	if err != nil {
		return err
	}
	defer rc.Close()
	return use(rc)
}

func (s *stager) clearInputs(ctx context.Context) {
	for _, id := range s.inputs {
		s.delete(ctx, id)
	}
}

func (s *stager) delete(ctx context.Context, id string) {
	if err := s.scratch.DeleteFile(id); err != nil {
		slog.WarnContext(ctx, "Could not clean up scratch file", slog.Any("err", err), slog.String("identifier", id))
	}
}
