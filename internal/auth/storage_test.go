package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/KiloProjects/kilonova/internal/auth"
	"github.com/KiloProjects/kilonova/internal/auth/authpg"
	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

const accessTokenLifetime = 5 * time.Minute

// env is a storage with users 1 (alice) and 2 (bob), and one client, owned by alice.
type env struct {
	*testing.T
	*auth.AuthStorage
	pool         *pgxpool.Pool
	clientID     uuid.UUID
	clientSecret string
}

func setup(t *testing.T, schema string) env {
	conn := testdb.Open(t, schema, 0)
	key, err := auth.GeneratePrivateKey()
	require.NoError(t, err)
	s, err := auth.NewAuthStorage(conn, authpg.Repository{}, auth.StorageConfig{
		PrivateKey: key, KeyID: "kid", HostURL: &url.URL{Scheme: "https", Host: "kn.test"},
		DefaultLanguage: func(context.Context) string { return "ro" },
	})
	require.NoError(t, err)
	e := env{T: t, AuthStorage: s, pool: conn.Pool()}
	e.exec(`INSERT INTO users (id, name, email, password, verified_email, proposer, preferred_language) VALUES
		(1, 'alice', 'alice@x', '', true, true, 'en'), (2, 'bob', 'bob@x', '', false, false, '')`)
	e.clientID, e.clientSecret, err = s.CreateClient(t.Context(), "c", auth.ApplicationTypeWeb, 1, false, []string{"https://x/cb"}, []string{"https://x/out"})
	require.NoError(t, err)
	return e
}

func (e env) exec(query string, args ...any) {
	e.Helper()
	_, err := e.pool.Exec(e.Context(), query, args...)
	require.NoError(e, err)
}

func (e env) count(query string) (n int) {
	e.Helper()
	require.NoError(e, e.pool.QueryRow(e.Context(), "SELECT COUNT(*) FROM "+query).Scan(&n))
	return n
}

// approved is a stored auth request that the user has logged in to and approved.
func (e env) approved(userID int, scopes ...string) *auth.Request {
	e.Helper()
	r, err := e.CreateAuthRequest(e.Context(), &oidc.AuthRequest{ClientID: e.clientID.String(), RedirectURI: "https://x/cb", Scopes: scopes, ResponseType: oidc.ResponseTypeCode}, "")
	require.NoError(e, err)
	require.False(e, r.Done())
	require.NoError(e, e.ApproveAuthRequest(e.Context(), r.GetID(), userID))
	got, err := e.AuthRequestByID(e.Context(), r.GetID())
	require.NoError(e, err)
	require.True(e, got.Done())
	return got.(*auth.Request)
}

func (e env) accessToken(id string) (*auth.Token, error) {
	e.Helper()
	v, err := uuid.Parse(id)
	require.NoError(e, err)
	return e.GetAccessToken(e.Context(), v)
}

func (e env) refreshToken(id string) (*auth.RefreshTokenRequest, error) {
	r, err := e.TokenRequestByRefreshToken(e.Context(), id)
	if err != nil {
		return nil, err
	}
	return r.(*auth.RefreshTokenRequest), nil
}

func (e env) alive(id string, typ auth.TokenType) bool {
	e.Helper()
	var err error
	if typ == auth.TokenTypeAccess {
		_, err = e.accessToken(id)
	} else {
		_, err = e.refreshToken(id)
	}
	return err == nil
}

func TestTokenLifecycle(t *testing.T) {
	s := setup(t, "kn_auth_lifecycle")
	ctx, clientID, alive := t.Context(), s.clientID, s.alive
	count := func() int { return s.count("oauth_tokens") }

	req := s.approved(1, "openid", "api", "offline_access")
	// code expiry
	require.NoError(t, s.SaveAuthCode(ctx, req.GetID(), "code1"))
	_, err := s.AuthRequestByCode(ctx, "code1")
	require.NoError(t, err)
	s.exec("UPDATE oauth_requests SET auth_time = NOW() - interval '9 minutes 50 seconds' WHERE id = $1", req.ID)
	_, err = s.AuthRequestByCode(ctx, "code1")
	require.NoError(t, err)
	s.exec("UPDATE oauth_requests SET auth_time = NOW() - interval '10 minutes 10 seconds' WHERE id = $1", req.ID)
	_, err = s.AuthRequestByCode(ctx, "code1")
	require.Error(t, err, "stale code")

	// request expiry
	s.exec("UPDATE oauth_requests SET created_at = NOW() - interval '59 minutes' WHERE id = $1", req.ID)
	_, err = s.AuthRequestByID(ctx, req.GetID())
	require.NoError(t, err)
	s.exec("UPDATE oauth_requests SET created_at = NOW() - interval '61 minutes' WHERE id = $1", req.ID)
	_, err = s.AuthRequestByID(ctx, req.GetID())
	require.Error(t, err, "stale request")

	// lone access token
	lone, exp, err := s.CreateAccessToken(ctx, req)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(accessTokenLifetime), exp, time.Second)
	require.True(t, alive(lone, auth.TokenTypeAccess))

	// code flow with refresh
	a1, r1, exp, err := s.CreateAccessAndRefreshTokens(ctx, req, "")
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(accessTokenLifetime), exp, time.Second, "expiration is the access token's")
	require.True(t, alive(a1, auth.TokenTypeAccess))
	require.Equal(t, 2, s.count("oauth_tokens WHERE token_type = 'access' AND expires_at - created_at = interval '5 minutes'"))
	require.Equal(t, 1, s.count("oauth_tokens WHERE token_type = 'refresh' AND expires_at - created_at = interval '48 hours'"))

	// rotation with narrowed scopes
	rr, err := s.TokenRequestByRefreshToken(ctx, r1)
	require.NoError(t, err)
	rr.SetCurrentScopes([]string{"openid"})
	a2, r2, _, err := s.CreateAccessAndRefreshTokens(ctx, rr, r1)
	require.NoError(t, err)
	require.False(t, alive(a1, auth.TokenTypeAccess), "old access token goes with its refresh token")
	require.False(t, alive(r1, auth.TokenTypeRefresh))
	at, err := s.accessToken(a2)
	require.NoError(t, err)
	require.Equal(t, []string{"openid"}, at.Scopes)
	rt, err := s.refreshToken(r2)
	require.NoError(t, err)
	require.Equal(t, []string{"openid", "api", "offline_access"}, rt.Scopes)
	require.Equal(t, []string{"pwd"}, rt.AMR)
	require.True(t, rt.AuthTime.IsSome())
	require.Equal(t, req.AuthTime, rt.AuthTime, "the login time survives a refresh")

	// reuse of the rotated token
	before := count()
	_, _, _, err = s.CreateAccessAndRefreshTokens(ctx, rr, r1)
	require.True(t, errors.Is(err, op.ErrInvalidRefreshToken), "%v", err)
	require.Equal(t, before, count(), "failed rotation leaves nothing behind")

	// revocation: refresh token takes its access token with it
	uid, tid, err := s.GetRefreshTokenInfo(ctx, clientID.String(), r2)
	require.NoError(t, err)
	require.Nil(t, s.RevokeToken(ctx, tid, uid, clientID.String()))
	require.False(t, alive(a2, auth.TokenTypeAccess))
	require.Nil(t, s.RevokeToken(ctx, "garbage", "", clientID.String()))

	// expired refresh token
	_, r3, _, err := s.CreateAccessAndRefreshTokens(ctx, req, "")
	require.NoError(t, err)
	s.exec("UPDATE oauth_tokens SET expires_at = NOW() - interval '1 second' WHERE id = $1", r3)
	_, err = s.TokenRequestByRefreshToken(ctx, r3)
	require.Error(t, err)
	_, _, _, err = s.CreateAccessAndRefreshTokens(ctx, rr, r3)
	require.True(t, errors.Is(err, op.ErrInvalidRefreshToken))

	// cleanup
	before = count()
	require.NoError(t, s.Cleanup(ctx))
	require.Equal(t, before, count(), "recently expired rows are kept")
	s.exec("UPDATE oauth_tokens SET expires_at = NOW() - interval '3 days'; UPDATE oauth_requests SET created_at = NOW() - interval '2 days'")
	require.NoError(t, s.Cleanup(ctx))
	require.Zero(t, count())
	_, err = s.AuthRequestByID(ctx, req.GetID())
	require.Error(t, err)
}

// Of two clients that present the same refresh token at once, only one may get new tokens.
func TestConcurrentRefresh(t *testing.T) {
	s := setup(t, "kn_auth_concurrent")
	ctx := t.Context()
	_, refresh, _, err := s.CreateAccessAndRefreshTokens(ctx, s.approved(1, "openid", "offline_access"), "")
	require.NoError(t, err)

	// Holding the row makes both exchanges reach their delete before either can finish.
	holder, err := s.pool.Begin(ctx)
	require.NoError(t, err)
	defer holder.Rollback(context.Background())
	_, err = holder.Exec(ctx, "SELECT 1 FROM oauth_tokens WHERE id = $1 FOR UPDATE", refresh)
	require.NoError(t, err)
	type result struct {
		access, refresh string
		err             error
	}
	results := make(chan result, 2)
	for range 2 {
		req, err := s.refreshToken(refresh)
		require.NoError(t, err)
		go func() {
			var r result
			r.access, r.refresh, _, r.err = s.CreateAccessAndRefreshTokens(ctx, req, refresh)
			results <- r
		}()
	}
	for start := time.Now(); s.count("pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE 'DELETE FROM oauth_tokens WHERE id = $1 AND token_type%'") < 2; time.Sleep(5 * time.Millisecond) {
		require.Less(t, time.Since(start), 10*time.Second, "the exchanges never reached the delete")
	}
	require.NoError(t, holder.Rollback(ctx))

	won, lost := <-results, <-results
	if won.err != nil {
		won, lost = lost, won
	}
	require.NoError(t, won.err)
	require.ErrorIs(t, lost.err, op.ErrInvalidRefreshToken)
	require.True(t, s.alive(won.access, auth.TokenTypeAccess))
	require.True(t, s.alive(won.refresh, auth.TokenTypeRefresh))
	require.False(t, s.alive(refresh, auth.TokenTypeRefresh))
	require.Equal(t, 2, s.count("oauth_tokens"))
}

// A client whose refresh fails halfway must be able to try again with the same token.
func TestFailedRefresh(t *testing.T) {
	s := setup(t, "kn_auth_failed")
	ctx := t.Context()
	access, refresh, _, err := s.CreateAccessAndRefreshTokens(ctx, s.approved(1, "openid", "offline_access"), "")
	require.NoError(t, err)
	req, err := s.refreshToken(refresh)
	require.NoError(t, err)

	// The access token is the last thing stored, after the delete and the new refresh token.
	s.exec("ALTER TABLE oauth_tokens ADD CONSTRAINT refuse CHECK (token_type <> 'access') NOT VALID")
	_, _, _, err = s.CreateAccessAndRefreshTokens(ctx, req, refresh)
	require.ErrorContains(t, err, "refuse")
	require.True(t, s.alive(refresh, auth.TokenTypeRefresh))
	require.True(t, s.alive(access, auth.TokenTypeAccess))
	require.Equal(t, 2, s.count("oauth_tokens"))

	s.exec("ALTER TABLE oauth_tokens DROP CONSTRAINT refuse")
	_, _, _, err = s.CreateAccessAndRefreshTokens(ctx, req, refresh)
	require.NoError(t, err)
}

// What a connected app learns about a user is decided by the scopes of its token.
func TestUserClaims(t *testing.T) {
	s := setup(t, "kn_auth_claims")
	ctx := t.Context()
	const (
		email   = `"email": "alice@x", "email_verified": true`
		profile = `"preferred_username": "alice", "picture": "https://kn.test/profile/alice/avatar?s=128", "locale": "en", "admin": false, "proposer": true`
	)
	for _, tc := range []struct {
		userID int
		scopes []string
		want   string
	}{
		{1, []string{"api"}, `{}`},
		{1, []string{"openid"}, `{"sub": "1"}`},
		{1, []string{"openid", "email"}, `{"sub": "1", ` + email + `}`},
		{1, []string{"openid", "profile"}, `{"sub": "1", ` + profile + `}`},
		{1, []string{"openid", "email", "profile"}, `{"sub": "1", ` + email + `, ` + profile + `}`},
		// Not verified, and without a language of his own
		{2, []string{"openid", "email", "profile"}, `{"sub": "2", "email": "bob@x", "preferred_username": "bob",
			"picture": "https://kn.test/profile/bob/avatar?s=128", "locale": "ro", "admin": false, "proposer": false}`},
	} {
		req := s.approved(tc.userID, tc.scopes...)
		access, _, err := s.CreateAccessToken(ctx, req)
		require.NoError(t, err)

		var fromToken, fromRequest oidc.UserInfo
		require.NoError(t, s.SetUserinfoFromToken(ctx, &fromToken, access, "", ""))
		require.NoError(t, s.SetUserinfoFromRequest(ctx, &fromRequest, req, tc.scopes))
		for _, info := range []*oidc.UserInfo{&fromToken, &fromRequest} {
			got, err := json.Marshal(info)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(got), "%v", tc.scopes)
		}

		var intro oidc.IntrospectionResponse
		require.NoError(t, s.SetIntrospectionFromToken(ctx, &intro, access, "", s.clientID.String()))
		require.Equal(t, s.clientID.String(), intro.ClientID)
		require.EqualValues(t, tc.scopes, intro.Scope)
		require.Error(t, s.SetIntrospectionFromToken(ctx, &intro, access, "", uuid.NewV7().String()), "another client's token")
	}
	require.Error(t, s.SetUserinfoFromToken(ctx, new(oidc.UserInfo), uuid.NewV7().String(), "", ""), "unknown token")
}

func TestClients(t *testing.T) {
	s := setup(t, "kn_auth_clients")
	ctx := t.Context()
	names := func(clients []*auth.Client, err error) []string {
		t.Helper()
		require.NoError(t, err)
		out := []string{}
		for _, c := range clients {
			out = append(out, c.Name)
		}
		return out
	}
	second, _, err := s.CreateClient(ctx, "a", auth.ApplicationTypeNative, 2, true, []string{}, []string{})
	require.NoError(t, err)
	s.exec("UPDATE oauth_clients SET created_at = created_at + interval '1 minute' WHERE id = $1", second)

	c, err := s.GetClientByClientID(ctx, s.clientID.String())
	require.NoError(t, err)
	require.Equal(t, []string{"https://x/cb"}, c.RedirectURIs())
	require.Equal(t, []string{"https://x/out"}, c.PostLogoutRedirectURIs())
	require.Equal(t, op.ApplicationTypeWeb, c.ApplicationType())
	require.False(t, c.DevMode())
	_, err = s.GetClientByClientID(ctx, uuid.NewV7().String())
	require.ErrorIs(t, err, oidc.ErrInvalidClient())

	require.NoError(t, s.AuthorizeClientIDSecret(ctx, s.clientID.String(), s.clientSecret))
	require.ErrorIs(t, s.AuthorizeClientIDSecret(ctx, s.clientID.String(), "wrong"), oidc.ErrInvalidClient())
	require.ErrorIs(t, s.AuthorizeClientIDSecret(ctx, uuid.NewV7().String(), s.clientSecret), oidc.ErrInvalidClient(), "unknown client")

	alice := 1
	require.Equal(t, []string{"a", "c"}, names(s.ListClients(ctx, nil)), "newest first")
	require.Equal(t, []string{"c"}, names(s.ListClients(ctx, &alice)))

	// Each way to end a user's tokens leaves the other user's alone.
	issue := func(userID int) {
		_, _, _, err := s.CreateAccessAndRefreshTokens(ctx, s.approved(userID, "openid", "offline_access"), "")
		require.NoError(t, err)
	}
	issue(2)
	for name, end := range map[string]func() error{
		"revoke": func() error { return s.RevokeClientTokens(ctx, 1, s.clientID) },
		"logout": func() error { return s.TerminateSession(ctx, "1", s.clientID.String()) },
	} {
		issue(1)
		require.Equal(t, []string{"c"}, names(s.ListAuthorizedClients(ctx, 1)), name)
		require.NoError(t, end(), name)
		require.Empty(t, names(s.ListAuthorizedClients(ctx, 1)), name)
		require.Equal(t, 2, s.count("oauth_tokens WHERE user_id = 2"), name)
	}

	req := s.approved(1, "openid")
	require.NoError(t, s.DeleteAuthRequest(ctx, req.GetID()))
	_, err = s.AuthRequestByID(ctx, req.GetID())
	require.Error(t, err)

	require.NoError(t, s.DeleteClient(ctx, s.clientID))
	require.Equal(t, []string{"a"}, names(s.ListClients(ctx, nil)))
	require.Zero(t, s.count("oauth_tokens"), "a client's tokens go with it")
	require.NoError(t, s.Health(ctx))
}
