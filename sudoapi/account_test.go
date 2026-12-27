package sudoapi_test

import (
	"net/http"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

// breakUserScan makes SELECT * FROM users fail for rows that exist, while updates keep working.
const breakUserScan = "ALTER TABLE users RENAME COLUMN bio TO moved"

func TestUpdateUsername(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_username")
	ctx := e.Ctx()
	alice, err := e.Base.UserFull(ctx, sudoapitest.Alice)
	require.NoError(t, err)
	rename := func(name string) error { return e.Base.UpdateUsername(ctx, alice, name, false, true) }

	require.NoError(t, rename("alice2"))
	require.Equal(t, 1, e.Count("users WHERE id = $1 AND name = 'alice2'", alice.ID))

	// The unique constraint on names is case-sensitive, so only this check protects them.
	err = rename("BOB")
	require.Equal(t, http.StatusBadRequest, kilonova.ErrorCode(err), "%v", err)

	e.Exec(breakUserScan)
	err = rename("BOB")
	require.ErrorContains(t, err, "couldn't check if the name is free")
	require.Equal(t, http.StatusInternalServerError, kilonova.ErrorCode(err))
	require.Equal(t, 1, e.Count("users WHERE id = $1 AND name = 'alice2'", alice.ID))
}

func TestLoginAnswers(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_login")
	ctx := e.Ctx()
	require.NoError(t, e.Base.UpdateUserPassword(ctx, sudoapitest.Alice, "correct horse"))
	for _, name := range []string{"Alice", "ALICE@x"} {
		u, err := e.Base.Login(ctx, name, "correct horse")
		require.NoError(t, err)
		require.Equal(t, sudoapitest.Alice, u.ID)
	}

	_, wrong := e.Base.Login(ctx, "alice", "wrong")
	_, unknown := e.Base.Login(ctx, "nobody", "correct horse")
	e.BreakReads("users")
	_, failed := e.Base.Login(ctx, "alice", "correct horse")
	for _, err := range []error{wrong, unknown, failed} {
		require.EqualError(t, err, "Invalid login details")
		require.Equal(t, http.StatusBadRequest, kilonova.ErrorCode(err))
	}
}

func TestSignupChecksExistingUsers(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_signup")
	ctx := e.Ctx()
	signup := func(name, email string) error {
		_, err := e.Base.Signup(ctx, email, name, "password", "en", kilonova.PreferredThemeNone, nil, nil)
		return err
	}
	generate := func(name string) error {
		_, err := e.Base.GenerateUser(ctx, name, "password", "en", kilonova.PreferredThemeNone, nil, nil, "")
		return err
	}
	for _, err := range []error{signup("ALICE", "new@example.com"), generate("ALICE")} {
		require.ErrorContains(t, err, "already exists!")
		require.Equal(t, http.StatusBadRequest, kilonova.ErrorCode(err))
	}

	// Only the check by name fails; the one by email still finds nobody.
	e.Exec("ALTER TABLE users RENAME COLUMN name TO moved")
	for _, err := range []error{signup("ALICE", "new@example.com"), generate("ALICE")} {
		require.ErrorContains(t, err, "couldn't check if the user already exists")
		require.Equal(t, http.StatusInternalServerError, kilonova.ErrorCode(err))
	}
	require.NotContains(t, signup("ALICE", "new@example.com").Error(), "column", "visitors must not see the cause")
	require.Equal(t, 4, e.Count("users"))
}
