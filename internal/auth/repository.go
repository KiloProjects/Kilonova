package auth

import (
	"context"
	"time"
	"uuid"

	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/util/opt"
)

// Repository stores what AuthStorage needs. It is an interface because authpg, which
// implements it, imports this package for the row types.
type Repository interface {
	// InsertRequest also sets req.CreatedAt.
	InsertRequest(ctx context.Context, w postgres.Writer, req *Request) error
	// Request returns a request created less than lifetime ago.
	Request(ctx context.Context, r postgres.Reader, id string, lifetime time.Duration) (opt.Option[Request], error)
	// RequestByCode returns a request approved less than lifetime ago.
	RequestByCode(ctx context.Context, r postgres.Reader, code string, lifetime time.Duration) (opt.Option[Request], error)
	SaveRequestCode(ctx context.Context, w postgres.Writer, id, code string) error
	ApproveRequest(ctx context.Context, w postgres.Writer, id string, userID int) error
	DeleteRequest(ctx context.Context, w postgres.Writer, id string) error
	// DeleteOldRequests deletes the requests that are more than a day old.
	DeleteOldRequests(ctx context.Context, w postgres.Writer) error

	// Token only returns live tokens.
	Token(ctx context.Context, r postgres.Reader, id uuid.UUID, tokenType TokenType) (opt.Option[Token], error)
	// InsertToken stores a token that expires after lifetime; t.ExpiresAt is ignored.
	InsertToken(ctx context.Context, w postgres.Writer, t *Token, lifetime time.Duration) error
	// DeleteRefreshToken deletes a live refresh token, with its access tokens, and reports
	// whether there was one.
	DeleteRefreshToken(ctx context.Context, w postgres.Writer, id uuid.UUID) (bool, error)
	DeleteToken(ctx context.Context, w postgres.Writer, id uuid.UUID, userID int, clientID string) error
	// DeleteUserTokens deletes all of the user's tokens for the client.
	DeleteUserTokens(ctx context.Context, w postgres.Writer, userID int, clientID string) error
	// DeleteExpiredTokens deletes the tokens that expired more than grace ago.
	DeleteExpiredTokens(ctx context.Context, w postgres.Writer, grace time.Duration) error

	InsertClient(ctx context.Context, w postgres.Writer, c *Client) error
	Client(ctx context.Context, r postgres.Reader, id string) (opt.Option[Client], error)
	// Clients returns all clients, or only those authored by authorID if it is not nil.
	Clients(ctx context.Context, r postgres.Reader, authorID *int) ([]*Client, error)
	// AuthorizedClients returns the clients that hold live tokens for the user.
	AuthorizedClients(ctx context.Context, r postgres.Reader, userID int) ([]*Client, error)
	DeleteClient(ctx context.Context, w postgres.Writer, id uuid.UUID) error
}
