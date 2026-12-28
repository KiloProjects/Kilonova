// Package sudoapitest builds a BaseAPI over a test database, for handler tests.
package sudoapitest

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/KiloProjects/kilonova/db"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/KiloProjects/kilonova/net/discord"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/jackc/pgx/v5"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// Env is an instance with a few users and problems and every flag at its default.
type Env struct {
	testing.TB
	Base *sudoapi.BaseAPI
	conn *postgres.DB
}

// Users and problems of a new Env. All problems are visible, and Editor edits Problem.
const (
	Admin, Editor, Alice, Bob = 1, 2, 3, 4
	Problem, Other, Third     = 1, 2, 3
)

// New needs KN_TEST_DSN, like testdb.Open. schema must be unique to the test.
func New(t testing.TB, schema string) *Env {
	conn := testdb.Open(t, schema, 0)
	ctx := t.Context()
	mgr, err := datastore.New(afero.NewMemMapFs())
	require.NoError(t, err)
	dc, err := discord.New(discord.Config{})
	require.NoError(t, err)
	flagset := config.NewFlagset()
	require.NoError(t, flagset.InitializeFlags(ctx, db.NewPSQL(conn)))
	base, err := sudoapi.GetBaseAPI(ctx, conn, mgr, nil, dc, flagset, &url.URL{Scheme: "https", Host: "kn.test"})
	require.NoError(t, err)

	e := &Env{TB: t, Base: base, conn: conn}
	e.Exec(`INSERT INTO users (id, name, email, password, admin, verified_email) VALUES
			(1, 'admin', 'admin@x', '', true, true), (2, 'editor', 'editor@x', '', false, true),
			(3, 'alice', 'alice@x', '', false, true), (4, 'bob', 'bob@x', '', false, true);
		INSERT INTO problems (id, name, test_name, visible) VALUES (1, 'Sum', 'sum', true), (2, 'Other', 'other', true), (3, 'Third', 'third', true);
		INSERT INTO problem_user_access (problem_id, user_id, access) VALUES (1, 2, 'editor');`)
	return e
}

// Ctx carries the instance's flags, as every request's context does.
func (e *Env) Ctx() context.Context { return config.WithFlagset(e.Context(), e.Base.Flagset()) }

func (e *Env) SetFlag[T any](flag config.Flag[T], value T) {
	e.Helper()
	require.NoError(e, flag.Update(e.Ctx(), value))
}

func (e *Env) Exec(query string, args ...any) {
	e.Helper()
	_, err := e.conn.Pool().Exec(e.Context(), query, args...)
	require.NoError(e, err)
}

// Begin starts a transaction on a connection of its own, rolled back at the end of the test
// unless it is committed.
func (e *Env) Begin() pgx.Tx {
	e.Helper()
	tx, err := e.conn.Pool().Begin(e.Context())
	require.NoError(e, err)
	e.Cleanup(func() { tx.Rollback(context.Background()) })
	return tx
}

// BreakReads makes every SELECT from table fail from now on, while inserts keep working. The
// rows stay readable in table_real.
func (e *Env) BreakReads(table string) {
	e.Helper()
	e.Exec("ALTER TABLE " + table + " RENAME TO " + table + "_real")
	e.Exec("CREATE VIEW " + table + " AS SELECT * FROM " + table + "_real WHERE 1/0 = 1")
}

// Count is SELECT COUNT(*) FROM query.
func (e *Env) Count(query string, args ...any) (n int) {
	e.Helper()
	require.NoError(e, e.conn.Pool().QueryRow(e.Context(), "SELECT COUNT(*) FROM "+query, args...).Scan(&n))
	return n
}

// Submit stores an evaluated submission and returns its ID.
func (e *Env) Submit(userID, problemID, score int) (id int) {
	e.Helper()
	require.NoError(e, e.conn.Pool().QueryRow(e.Context(), `WITH sub AS (
		INSERT INTO submissions (user_id, problem_id, language, status, compile_error, score) VALUES ($1, $2, 'cpp17', 'finished', false, $3) RETURNING id
	) INSERT INTO submission_files (submission_id, filename, data) SELECT id, 'a.cpp', 'int main(){}' FROM sub RETURNING submission_id`,
		userID, problemID, score).Scan(&id))
	return id
}

// Session logs a user in and returns the session ID.
func (e *Env) Session(userID int) string {
	e.Helper()
	sid, err := e.Base.CreateSession(e.Context(), userID, false)
	require.NoError(e, err)
	return sid
}

// Login adds userID's session cookie to r, and the flags to its context; userID 0 is a visitor.
func (e *Env) Login(r *http.Request, userID int) *http.Request {
	e.Helper()
	if userID != 0 {
		r.AddCookie(&http.Cookie{Name: "kn-sessionid", Value: e.Session(userID)})
	}
	return r.WithContext(config.WithFlagset(r.Context(), e.Base.Flagset()))
}
