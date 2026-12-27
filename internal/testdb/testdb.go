// Package testdb gives tests a migrated database of their own.
package testdb

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova/db"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// Open connects to the server in KN_TEST_DSN, skipping the test when it is not set, and runs
// the migrations up to and including lastMigration (0 for all) in a fresh schema, dropped
// at the end. Packages are tested in parallel, so each caller needs its own schema name.
func Open(t testing.TB, schema string, lastMigration int) *postgres.DB {
	t.Helper()
	dsn := os.Getenv("KN_TEST_DSN")
	if dsn == "" {
		t.Skip("KN_TEST_DSN not set")
	}
	ctx := t.Context()

	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer admin.Close(ctx)
	// In public, or the first schema to be migrated would take the extension with it.
	// The lock is for parallel tests: IF NOT EXISTS alone still fails when two create it at once.
	_, err = admin.Exec(ctx, "SELECT pg_advisory_xact_lock(7205); CREATE EXTENSION IF NOT EXISTS unaccent SCHEMA public")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE; CREATE SCHEMA "+schema)
	require.NoError(t, err)

	conn, err := postgres.NewDB(ctx, postgres.Config{DSN: withSearchPath(t, dsn, schema+",public")})
	require.NoError(t, err)
	t.Cleanup(func() {
		conn.Pool().Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		conn.Close()
	})
	Migrate(t, conn, 0, lastMigration)
	return conn
}

// Migrate runs the migrations with IDs above after, up to and including last (0 for all).
func Migrate(t testing.TB, conn *postgres.DB, after, last int) {
	t.Helper()
	migrations := db.Migrations.Migrations
	if last == 0 {
		migrations = append(migrations[:len(migrations):len(migrations)], db.Migrations.SpecialMigrations...)
	}
	for _, m := range migrations {
		if m.ID <= after || (last != 0 && m.ID > last) {
			continue
		}
		require.NoError(t, pgx.BeginFunc(t.Context(), conn.Pool(), func(tx pgx.Tx) error { return m.Handler(t.Context(), tx) }), m.Name)
	}
}

func withSearchPath(t testing.TB, dsn, path string) string {
	if !strings.Contains(dsn, "://") {
		return dsn + " search_path=" + path
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", path)
	u.RawQuery = q.Encode()
	return u.String()
}
