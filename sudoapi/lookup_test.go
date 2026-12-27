package sudoapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

// Absence, a cancelled request and a failed query must stay distinct for every entity.
func TestLookups(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_lookups")
	e.Exec(`INSERT INTO contests (id, name, start_time, end_time) VALUES (1, 'c', NOW(), NOW());
		INSERT INTO blog_posts (id, author_id, title, slug) VALUES (1, 1, 'b', 'b');
		INSERT INTO tags (id, name, type) VALUES (1, 'dp', 'method');
		INSERT INTO problem_lists (id, author_id, title) VALUES (1, 1, 'l');
		INSERT INTO attachments (id, name, data) VALUES (1, 'a', 'x');
		INSERT INTO problem_attachments_m2m (problem_id, attachment_id) VALUES (1, 1);
		INSERT INTO blog_post_attachments_m2m (blog_post_id, attachment_id) VALUES (1, 1);
		INSERT INTO tests (id, score, problem_id, visible_id) VALUES (1, 10, 1, 1);
		INSERT INTO subtasks (id, score, problem_id, visible_id) VALUES (1, 10, 1, 1);
		INSERT INTO contest_questions (id, author_id, contest_id, question) VALUES (1, 3, 1, 'q');`)

	b := e.Base
	type lookup func(ctx context.Context, id int) error
	for _, tc := range []struct {
		name, table string
		get         lookup
	}{
		{"Problem", "problems", func(ctx context.Context, id int) error { _, err := b.Problem(ctx, id); return err }},
		{"Contest", "contests", func(ctx context.Context, id int) error { _, err := b.Contest(ctx, id); return err }},
		{"BlogPost", "blog_posts", func(ctx context.Context, id int) error { _, err := b.BlogPost(ctx, id); return err }},
		{"BlogPostBySlug", "blog_posts", func(ctx context.Context, id int) error { _, err := b.BlogPostBySlug(ctx, name(id, "b")); return err }},
		{"TagByID", "tags", func(ctx context.Context, id int) error { _, err := b.TagByID(ctx, id); return err }},
		{"TagByName", "tags", func(ctx context.Context, id int) error { _, err := b.TagByName(ctx, name(id, "dp")); return err }},
		{"TagByLooseName", "tags", func(ctx context.Context, id int) error { _, err := b.TagByLooseName(ctx, name(id, "DP")); return err }},
		{"ProblemList", "problem_lists", func(ctx context.Context, id int) error { _, err := b.ProblemList(ctx, id); return err }},
		{"ProblemListByName", "problem_lists", func(ctx context.Context, id int) error { _, err := b.ProblemListByName(ctx, name(id, "l")); return err }},
		{"Attachment", "attachments", func(ctx context.Context, id int) error { _, err := b.Attachment(ctx, id); return err }},
		{"ProblemAttachment", "attachments", func(ctx context.Context, id int) error { _, err := b.ProblemAttachment(ctx, 1, id); return err }},
		{"BlogPostAttachment", "attachments", func(ctx context.Context, id int) error { _, err := b.BlogPostAttachment(ctx, 1, id); return err }},
		{"ProblemAttByName", "attachments", func(ctx context.Context, id int) error {
			_, err := b.ProblemAttByName(ctx, 1, name(id, "a"))
			return err
		}},
		{"BlogPostAttByName", "attachments", func(ctx context.Context, id int) error {
			_, err := b.BlogPostAttByName(ctx, 1, name(id, "a"))
			return err
		}},
		{"Test", "tests", func(ctx context.Context, id int) error { _, err := b.Test(ctx, id); return err }},
		{"ProblemTest", "tests", func(ctx context.Context, id int) error { _, err := b.ProblemTest(ctx, 1, id); return err }},
		{"SubTask", "subtasks", func(ctx context.Context, id int) error { _, err := b.SubTask(ctx, id); return err }},
		{"ProblemSubTask", "subtasks", func(ctx context.Context, id int) error { _, err := b.ProblemSubTask(ctx, 1, id); return err }},
		{"UserFull", "users", func(ctx context.Context, id int) error { _, err := b.UserFull(ctx, id); return err }},
		{"UserFullByName", "users", func(ctx context.Context, id int) error {
			_, err := b.UserFullByName(ctx, name(id, "ADMIN"))
			return err
		}},
		{"UserFullByEmail", "users", func(ctx context.Context, id int) error {
			_, err := b.UserFullByEmail(ctx, name(id, "admin@x"))
			return err
		}},
		{"ContestQuestion", "contest_questions", func(ctx context.Context, id int) error { _, err := b.ContestQuestion(ctx, id); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, tc.get(t.Context(), 1))

			err := tc.get(t.Context(), 99)
			require.ErrorIs(t, err, kilonova.ErrNotFound)
			require.Equal(t, http.StatusNotFound, kilonova.ErrorCode(err))
			require.Contains(t, err.Error(), "not found")

			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			err = tc.get(ctx, 1)
			require.ErrorIs(t, err, context.Canceled)
			require.NotErrorIs(t, err, kilonova.ErrNotFound)

			e.Exec("ALTER TABLE " + tc.table + " RENAME TO moved")
			defer e.Exec("ALTER TABLE moved RENAME TO " + tc.table)
			err = tc.get(t.Context(), 1)
			require.ErrorContains(t, err, "does not exist") // the cause, from Postgres
			require.NotErrorIs(t, err, kilonova.ErrNotFound)
			require.Equal(t, http.StatusInternalServerError, kilonova.ErrorCode(err))
		})
	}
}

// name is the existing entity's name for ID 1, and an unknown one otherwise.
func name(id int, existing string) string {
	if id == 1 {
		return existing
	}
	return "unknown"
}
