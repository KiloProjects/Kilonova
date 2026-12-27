package test

import (
	"archive/zip"
	"bytes"
	"testing"
	"testing/fstest"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

func TestArchiveTags(t *testing.T) {
	e := sudoapitest.New(t, "kn_archive_tags")
	e.Exec("INSERT INTO tags (name, type) VALUES ('dp', 'method')")
	pb, err := e.Base.Problem(e.Ctx(), sudoapitest.Problem)
	require.NoError(t, err)
	admin, err := e.Base.UserFull(e.Ctx(), sudoapitest.Admin)
	require.NoError(t, err)
	load := func(tags string) error {
		ar := fstest.MapFS{"grader.properties": {Data: []byte("tags=" + tags)}}
		return ProcessTestArchive(e.Ctx(), pb, ar, e.Base, &TestProcessParams{Requestor: admin, MaxMemoryKB: 1 << 20})
	}

	require.NoError(t, load(`"DP","greedy"`))
	require.Equal(t, 2, e.Count("tags"))
	require.Equal(t, 2, e.Count("problem_tags WHERE problem_id = 1"))

	e.BreakReads("tags")
	require.ErrorContains(t, load(`"trees"`), "couldn't get tag")
	require.Equal(t, 2, e.Count("tags_real"), "a failed lookup must not create a tag")
}

func TestArchiveEditors(t *testing.T) {
	e := sudoapitest.New(t, "kn_archive_editors")
	pb, err := e.Base.Problem(e.Ctx(), sudoapitest.Problem)
	require.NoError(t, err)
	admin, err := e.Base.UserFull(e.Ctx(), sudoapitest.Admin)
	require.NoError(t, err)
	load := func(editors string) error {
		ar := fstest.MapFS{"grader.properties": {Data: []byte("editors=" + editors)}}
		return ProcessTestArchive(e.Ctx(), pb, ar, e.Base, &TestProcessParams{Requestor: admin, MaxMemoryKB: 1 << 20})
	}

	require.NoError(t, load("alice,nobody"), "unknown names are skipped")
	require.Equal(t, 1, e.Count("problem_user_access WHERE problem_id = 1"))
	require.Equal(t, 1, e.Count("problem_user_access WHERE user_id = $1", sudoapitest.Alice))

	e.BreakReads("users")
	require.ErrorContains(t, load("bob"), "couldn't get user")
	require.Equal(t, 1, e.Count("problem_user_access WHERE user_id = $1", sudoapitest.Alice), "the editors stay")
}

func TestArchiveSkipFailedSubtasks(t *testing.T) {
	e := sudoapitest.New(t, "kn_archive_skip_subtasks")
	admin, err := e.Base.UserFull(e.Ctx(), sudoapitest.Admin)
	require.NoError(t, err)
	src, err := e.Base.Problem(e.Ctx(), sudoapitest.Problem)
	require.NoError(t, err)
	require.True(t, src.SkipFailedSubtasks, "on by default")

	for _, on := range []bool{false, true} {
		require.NoError(t, e.Base.UpdateProblem(e.Ctx(), src.ID, kilonova.ProblemUpdate{SkipFailedSubtasks: &on}, nil))
		src, err = e.Base.Problem(e.Ctx(), src.ID)
		require.NoError(t, err)
		require.Equal(t, on, src.SkipFailedSubtasks)

		var buf bytes.Buffer
		require.NoError(t, GenerateArchive(e.Ctx(), src, &buf, e.Base, &ArchiveGenOptions{ProblemDetails: true}))
		ar, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		require.NoError(t, err)

		// The target starts with the opposite value, so the import has to change it.
		require.NoError(t, e.Base.UpdateProblem(e.Ctx(), sudoapitest.Other, kilonova.ProblemUpdate{SkipFailedSubtasks: new(!on)}, nil))
		dst, err := e.Base.Problem(e.Ctx(), sudoapitest.Other)
		require.NoError(t, err)
		require.NoError(t, ProcessTestArchive(e.Ctx(), dst, ar, e.Base, &TestProcessParams{Requestor: admin, MaxMemoryKB: 1 << 20}))
		dst, err = e.Base.Problem(e.Ctx(), dst.ID)
		require.NoError(t, err)
		require.Equal(t, on, dst.SkipFailedSubtasks)
	}
}
