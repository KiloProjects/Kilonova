// Package authpg stores internal/auth in PostgreSQL.
//
// Expiry is written and compared with the database clock only: the timestamp columns have no
// time zone.
package authpg

import (
	"context"
	"time"
	"uuid"

	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/internal/auth"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/jackc/pgx/v5"
)

type Repository struct{}

var _ auth.Repository = Repository{}

func (Repository) InsertRequest(ctx context.Context, w postgres.Writer, req *auth.Request) error {
	return w.QueryRow(ctx, `
		INSERT INTO oauth_requests (id, application_id, callback_uri, transfer_state, user_id, scopes, response_type, response_mode, nonce, code_challenge, code_challenge_method, prompt, ui_locales, login_hint, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING created_at
	`, req.ID, req.ApplicationID, req.CallbackURI, req.TransferState, req.UserID, req.Scopes, req.ResponseType, req.ResponseMode, req.Nonce, req.CodeChallenge, req.CodeChallengeMethod, req.Prompt, req.UILocales, req.LoginHint, req.ExpiresAt).Scan(&req.CreatedAt)
}

func (Repository) Request(ctx context.Context, r postgres.Reader, id string, lifetime time.Duration) (opt.Option[auth.Request], error) {
	rows, _ := r.Query(ctx, "SELECT * FROM oauth_requests WHERE id = $1 AND created_at > NOW() - $2::interval", id, lifetime)
	return postgres.Optional(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[auth.Request]))
}

func (Repository) RequestByCode(ctx context.Context, r postgres.Reader, code string, lifetime time.Duration) (opt.Option[auth.Request], error) {
	rows, _ := r.Query(ctx, "SELECT * FROM oauth_requests WHERE request_code = $1 AND auth_time > NOW() - $2::interval", code, lifetime)
	return postgres.Optional(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[auth.Request]))
}

func (Repository) SaveRequestCode(ctx context.Context, w postgres.Writer, id, code string) error {
	_, err := w.Exec(ctx, "UPDATE oauth_requests SET request_code = $1 WHERE id = $2", code, id)
	return err
}

func (Repository) ApproveRequest(ctx context.Context, w postgres.Writer, id string, userID int) error {
	_, err := w.Exec(ctx, `
		UPDATE oauth_requests
		SET request_done = true, user_id = $2, auth_time = NOW()
		WHERE id = $1
	`, id, userID)
	return err
}

func (Repository) DeleteRequest(ctx context.Context, w postgres.Writer, id string) error {
	_, err := w.Exec(ctx, "DELETE FROM oauth_requests WHERE id = $1", id)
	return err
}

func (Repository) DeleteOldRequests(ctx context.Context, w postgres.Writer) error {
	_, err := w.Exec(ctx, "DELETE FROM oauth_requests WHERE created_at < NOW() - interval '1 day'")
	return err
}

func (Repository) Token(ctx context.Context, r postgres.Reader, id uuid.UUID, tokenType auth.TokenType) (opt.Option[auth.Token], error) {
	rows, _ := r.Query(ctx, "SELECT * FROM oauth_tokens WHERE id = $1 AND token_type = $2 AND expires_at > NOW()", id, tokenType)
	return postgres.Optional(pgx.CollectOneRow(rows, pgx.RowToStructByName[auth.Token]))
}

func (Repository) InsertToken(ctx context.Context, w postgres.Writer, t *auth.Token, lifetime time.Duration) error {
	_, err := w.Exec(ctx, `
		INSERT INTO oauth_tokens (id, expires_at, application_id, from_token, user_id, audience, scopes, token_type, amr, auth_time)
		VALUES ($1, NOW() + $2::interval, $3, $4, $5, $6, $7, $8, $9, $10)
	`, t.ID, lifetime, t.ApplicationID, t.ParentToken, t.UserID, t.Audience, t.Scopes, t.TokenType, t.AMR, t.AuthTime)
	return err
}

func (Repository) DeleteRefreshToken(ctx context.Context, w postgres.Writer, id uuid.UUID) (bool, error) {
	tag, err := w.Exec(ctx, "DELETE FROM oauth_tokens WHERE id = $1 AND token_type = $2 AND expires_at > NOW()", id, auth.TokenTypeRefresh)
	return tag.RowsAffected() > 0, err
}

func (Repository) DeleteToken(ctx context.Context, w postgres.Writer, id uuid.UUID, userID int, clientID string) error {
	_, err := w.Exec(ctx, "DELETE FROM oauth_tokens WHERE id = $1 AND user_id = $2 AND application_id = $3", id, userID, clientID)
	return err
}

func (Repository) DeleteUserTokens(ctx context.Context, w postgres.Writer, userID int, clientID string) error {
	_, err := w.Exec(ctx, "DELETE FROM oauth_tokens WHERE user_id = $1 AND application_id = $2", userID, clientID)
	return err
}

func (Repository) DeleteExpiredTokens(ctx context.Context, w postgres.Writer, grace time.Duration) error {
	_, err := w.Exec(ctx, "DELETE FROM oauth_tokens WHERE expires_at < NOW() - $1::interval", grace)
	return err
}

func (Repository) InsertClient(ctx context.Context, w postgres.Writer, c *auth.Client) error {
	_, err := w.Exec(ctx, `
		INSERT INTO oauth_clients (id, app_type, author_id, secret_hash, allowed_redirects, allowed_post_logout_redirects, developer_mode, name)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, c.ID, c.AppType, c.AuthorID, c.SecretHash, c.AllowedRedirects, c.AllowedPostLogoutRedirects, c.DeveloperMode, c.Name)
	return err
}

func (Repository) Client(ctx context.Context, r postgres.Reader, id string) (opt.Option[auth.Client], error) {
	rows, _ := r.Query(ctx, "SELECT * FROM oauth_clients WHERE id = $1", id)
	return postgres.Optional(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[auth.Client]))
}

func (Repository) Clients(ctx context.Context, r postgres.Reader, authorID *int) ([]*auth.Client, error) {
	return postgres.CollectPtr[auth.Client](ctx, r, "SELECT * FROM oauth_clients WHERE ($1::bigint IS NULL OR author_id = $1) ORDER BY created_at DESC", authorID)
}

func (Repository) AuthorizedClients(ctx context.Context, r postgres.Reader, userID int) ([]*auth.Client, error) {
	return postgres.CollectPtr[auth.Client](ctx, r, `
		SELECT * FROM oauth_clients WHERE id IN (
			SELECT application_id FROM oauth_tokens WHERE user_id = $1 AND expires_at > NOW()
		) ORDER BY name`, userID)
}

func (Repository) DeleteClient(ctx context.Context, w postgres.Writer, id uuid.UUID) error {
	_, err := w.Exec(ctx, "DELETE FROM oauth_clients WHERE id = $1", id)
	return err
}
