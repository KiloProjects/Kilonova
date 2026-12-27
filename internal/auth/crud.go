package auth

import (
	"context"
	"crypto/rand"

	"uuid"

	"golang.org/x/crypto/bcrypt"
)

func (s *AuthStorage) CreateClient(ctx context.Context, name string, appType ApplicationType, authorID int, devMode bool, allowedRedirects []string, allowedPostLogoutRedirects []string) (uuid.UUID, string, error) {
	secret := rand.Text()
	id := uuid.NewV7()

	hash, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
	if err != nil {
		return uuid.Nil(), "", err
	}

	if err := s.repo.InsertClient(ctx, s.db.Pool(), &Client{
		ID:                         id,
		AppType:                    appType,
		AuthorID:                   &authorID,
		SecretHash:                 string(hash),
		AllowedRedirects:           allowedRedirects,
		AllowedPostLogoutRedirects: allowedPostLogoutRedirects,
		DeveloperMode:              devMode,
		Name:                       name,
	}); err != nil {
		return uuid.Nil(), "", err
	}

	return id, secret, nil
}

func (s *AuthStorage) ApproveAuthRequest(ctx context.Context, reqID string, userID int) error {
	return s.repo.ApproveRequest(ctx, s.db.Pool(), reqID, userID)
}

func (s *AuthStorage) GetAccessToken(ctx context.Context, tokenID uuid.UUID) (*Token, error) {
	return s.getAccessToken(ctx, tokenID)
}

// ListClients returns all clients, or only those authored by authorID if it is not nil
func (s *AuthStorage) ListClients(ctx context.Context, authorID *int) ([]*Client, error) {
	return s.repo.Clients(ctx, s.db.Pool(), authorID)
}

func (s *AuthStorage) DeleteClient(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteClient(ctx, s.db.Pool(), id)
}

// ListAuthorizedClients returns the clients that still hold live tokens for the user
func (s *AuthStorage) ListAuthorizedClients(ctx context.Context, userID int) ([]*Client, error) {
	return s.repo.AuthorizedClients(ctx, s.db.Pool(), userID)
}

// RevokeClientTokens deletes all of the user's tokens for the client
func (s *AuthStorage) RevokeClientTokens(ctx context.Context, userID int, clientID uuid.UUID) error {
	return s.repo.DeleteUserTokens(ctx, s.db.Pool(), userID, clientID.String())
}
