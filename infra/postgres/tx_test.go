package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestUnitOfWork(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t, "kn_postgres_tx", 1)
	pool := db.Pool()
	_, err := pool.Exec(ctx, "CREATE TABLE things (id int)")
	require.NoError(t, err)

	insert := func(ctx context.Context, w postgres.Writer, id int) (string, error) {
		_, err := w.Exec(ctx, "INSERT INTO things VALUES ($1)", id)
		return fmt.Sprint("inserted ", id), err
	}
	ids := func(r postgres.Reader) []int {
		rows, _ := r.Query(ctx, "SELECT id FROM things ORDER BY id")
		got, err := pgx.CollectRows(rows, pgx.RowTo[int])
		require.NoError(t, err)
		return got
	}

	t.Run("commit", func(t *testing.T) {
		resp, err := db.ReadWrite(ctx, []int{1, 2}, func(ctx context.Context, tx postgres.Writer, req []int) (int, error) {
			for _, id := range req {
				_, err := insert(ctx, tx, id)
				require.NoError(t, err)
			}
			require.Empty(t, ids(pool), "not visible before the commit")
			return len(req), nil
		})
		require.NoError(t, err)
		require.Equal(t, 2, resp)
		require.Equal(t, []int{1, 2}, ids(pool))
	})

	t.Run("a repository method as the whole unit of work", func(t *testing.T) {
		resp, err := db.ReadWrite(ctx, 3, insert)
		require.NoError(t, err)
		require.Equal(t, "inserted 3", resp)
		require.Equal(t, []int{1, 2, 3}, ids(pool))
	})

	t.Run("rollback on error", func(t *testing.T) {
		failure := errors.New("later step")
		resp, err := db.ReadWrite(ctx, 4, func(ctx context.Context, tx postgres.Writer, id int) (string, error) {
			resp, err := insert(ctx, tx, id)
			require.NoError(t, err)
			return resp, failure
		})
		require.Equal(t, failure, err)
		require.Empty(t, resp)
		require.Equal(t, []int{1, 2, 3}, ids(pool))
	})

	t.Run("without a response", func(t *testing.T) {
		remove := func(ctx context.Context, tx postgres.Writer, id int) error {
			_, err := tx.Exec(ctx, "DELETE FROM things WHERE id = $1", id)
			return err
		}
		failure := errors.New("later step")
		require.Equal(t, failure, db.ReadWriteExec(ctx, 3, func(ctx context.Context, tx postgres.Writer, id int) error {
			require.NoError(t, remove(ctx, tx, id))
			return failure
		}))
		require.Equal(t, []int{1, 2, 3}, ids(pool))

		_, err := insert(ctx, pool, 5)
		require.NoError(t, err)
		require.NoError(t, db.ReadWriteExec(ctx, 5, remove))
		require.Equal(t, []int{1, 2, 3}, ids(pool))
	})

	t.Run("failed commit", func(t *testing.T) {
		_, err := pool.Exec(ctx, "CREATE TABLE late (id int UNIQUE DEFERRABLE INITIALLY DEFERRED)")
		require.NoError(t, err)
		resp, err := db.ReadWrite(ctx, 4, func(ctx context.Context, tx postgres.Writer, id int) (string, error) {
			_, err := tx.Exec(ctx, "INSERT INTO late VALUES (1), (1)")
			require.NoError(t, err, "the constraint is checked at commit")
			return insert(ctx, tx, id)
		})
		requireCode(t, err, "23505") // unique_violation
		require.Empty(t, resp)
		require.Equal(t, []int{1, 2, 3}, ids(pool))
	})

	t.Run("rollback on panic", func(t *testing.T) {
		require.PanicsWithValue(t, "boom", func() {
			db.ReadWrite(ctx, 4, func(ctx context.Context, tx postgres.Writer, id int) (string, error) {
				_, err := insert(ctx, tx, id)
				require.NoError(t, err)
				panic("boom")
			})
		})
		require.Zero(t, pool.Stat().AcquiredConns())
		require.Equal(t, []int{1, 2, 3}, ids(pool))
	})

	t.Run("read-only rejects writes", func(t *testing.T) {
		_, err := db.ReadOnly(ctx, 4, func(ctx context.Context, tx postgres.Reader, id int) (int, error) {
			_, isWriter := tx.(postgres.Writer)
			require.False(t, isWriter)
			var got int
			err := tx.QueryRow(ctx, "INSERT INTO things VALUES ($1) RETURNING id", id).Scan(&got)
			return got, err
		})
		requireCode(t, err, "25006") // read_only_sql_transaction
		require.Equal(t, []int{1, 2, 3}, ids(pool))
	})

	t.Run("read-only sees one snapshot", func(t *testing.T) {
		seen, err := db.ReadOnly(ctx, 4, func(ctx context.Context, tx postgres.Reader, id int) ([]int, error) {
			require.Equal(t, []int{1, 2, 3}, ids(tx))
			_, err := insert(ctx, pool, id)
			require.NoError(t, err)
			return ids(tx), nil
		})
		require.NoError(t, err)
		require.Equal(t, []int{1, 2, 3}, seen)
		require.Equal(t, []int{1, 2, 3, 4}, ids(pool))
	})
}

func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, code, pgErr.Code)
}
