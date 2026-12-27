package auth

import (
	"strconv"
	"time"
	"uuid"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type TokenType string

const (
	TokenTypeAccess  TokenType = "access"
	TokenTypeRefresh TokenType = "refresh"
)

type Token struct {
	ID            uuid.UUID             `db:"id"`
	CreatedAt     time.Time             `db:"created_at"`
	ExpiresAt     time.Time             `db:"expires_at"`
	ApplicationID uuid.UUID             `db:"application_id"`
	UserID        opt.Option[int]       `db:"user_id"`
	Scopes        []string              `db:"scopes"`
	Audience      []string              `db:"audience"`
	ParentToken   opt.Option[uuid.UUID] `db:"from_token"`
	TokenType     TokenType             `db:"token_type"`

	AMR      []string              `db:"amr"`
	AuthTime opt.Option[time.Time] `db:"auth_time"`
}

var _ op.RefreshTokenRequest = (*RefreshTokenRequest)(nil)

type RefreshTokenRequest struct {
	*Token
	// narrowed is the subset of scopes this refresh asked for, if any
	narrowed []string
}

func (r *RefreshTokenRequest) GetAMR() []string {
	return r.AMR
}

func (r *RefreshTokenRequest) GetAudience() []string {
	return r.Audience
}

func (r *RefreshTokenRequest) GetAuthTime() time.Time {
	return r.AuthTime.Or(time.Time{})
}

func (r *RefreshTokenRequest) GetClientID() string {
	return r.ApplicationID.String()
}

func (r *RefreshTokenRequest) GetScopes() []string {
	if r.narrowed != nil {
		return r.narrowed
	}
	return r.Scopes
}

func (r *RefreshTokenRequest) GetSubject() string {
	return r.UserID.Map(strconv.Itoa).Or("")
}

func (r *RefreshTokenRequest) SetCurrentScopes(scopes []string) {
	r.narrowed = scopes
}
