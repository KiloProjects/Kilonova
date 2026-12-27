package postgres_test

import (
	"context"
	"testing"

	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestOptional(t *testing.T) {
	pool := testdb.Open(t, "kn_postgres_optional", 1).Pool()
	get := func(ctx context.Context, query string) (opt.Option[int], error) {
		rows, _ := pool.Query(ctx, query)
		return postgres.Optional(pgx.CollectOneRow(rows, pgx.RowTo[int]))
	}

	v, err := get(t.Context(), "SELECT 0")
	require.NoError(t, err)
	require.Equal(t, opt.Some(0), v)

	v, err = get(t.Context(), "SELECT 1 WHERE false")
	require.NoError(t, err)
	require.Equal(t, opt.None[int](), v)

	v, err = get(t.Context(), "SELECT 1/0")
	require.ErrorContains(t, err, "division by zero")
	require.Equal(t, opt.None[int](), v)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v, err = get(ctx, "SELECT 1")
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, opt.None[int](), v)
}
