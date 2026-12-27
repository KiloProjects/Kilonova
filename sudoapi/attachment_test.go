package sudoapi_test

import (
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

func TestAttachmentNames(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_attachments")
	e.Exec("INSERT INTO blog_posts (id, author_id, title, slug) VALUES (1, 1, 'a', 'a'), (2, 1, 'b', 'b')")
	problem := func(id int, name string) error {
		return e.Base.CreateProblemAttachment(t.Context(), &kilonova.Attachment{Name: name}, id, strings.NewReader("x"), nil)
	}
	post := func(id int, name string) error {
		return e.Base.CreateBlogPostAttachment(t.Context(), &kilonova.Attachment{Name: name}, id, strings.NewReader("x"), nil)
	}
	for _, create := range []func(int, string) error{problem, post} {
		require.NoError(t, create(1, "a.txt"))
		require.ErrorIs(t, create(1, "a.txt"), kilonova.ErrAttachmentExists)
		require.NoError(t, create(1, "b.txt"))
		require.NoError(t, create(2, "a.txt"), "names are per problem or post")
	}
	require.Equal(t, 6, e.Count("attachments"))

	e.Exec("ALTER TABLE attachments RENAME COLUMN data_size TO moved")
	err := problem(1, "c.txt")
	require.Error(t, err)
	require.NotErrorIs(t, err, kilonova.ErrAttachmentExists)
}
