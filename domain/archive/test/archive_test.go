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

	// Lookups fail from here on while inserts work: scanning rejects a column it does not know.
	e.Exec("ALTER TABLE tags ADD COLUMN unknown int")
	require.ErrorContains(t, load(`"trees"`), "couldn't get tag")
	require.Equal(t, 2, e.Count("tags"), "a failed lookup must not create a tag")
}
