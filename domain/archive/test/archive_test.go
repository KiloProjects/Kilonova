package test

import (
	"testing"
	"testing/fstest"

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
