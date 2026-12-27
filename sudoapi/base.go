package sudoapi

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"uuid"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/db"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/domain/signals/signalspg"
	"github.com/KiloProjects/kilonova/domain/user/userpg"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/customrun"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/internal/auth"
	"github.com/KiloProjects/kilonova/internal/auth/authpg"
	"github.com/KiloProjects/kilonova/net/discord"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/mdrenderer"
	"github.com/Yiling-J/theine-go"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type Submissions struct {
	Submissions []*kilonova.Submission `json:"submissions"`
	Count       int                    `json:"count"`
	Truncated   bool                   `json:"truncated_count"`

	Users    map[int]*kilonova.UserBrief `json:"users"`
	Problems map[int]*kilonova.Problem   `json:"problems"`
}

type Grader interface {
	Wake()
	// Cancel interrupts the evaluation of a submission and reports whether there was one.
	// It does not wait for it to end, but whatever it had left to store is dropped.
	Cancel(subID int) bool
}

type BaseAPI struct {
	pgx    *postgres.DB
	db     *db.DB
	mailer kilonova.Mailer
	rd     *mdrenderer.Renderer
	// stmtRenderers binds an HTML renderer to each statement format whose view is HTML.
	stmtRenderers map[string]statementRenderer

	userRepo   userpg.Repository
	signalRepo signalspg.Repository
	focusClock *focusClock

	mgr *datastore.Manager

	sessionUserCache *theine.LoadingCache[string, *kilonova.UserFull]

	grader  Grader
	langMgr eval.LanguageManager
	runs    *customrun.Service // nil without a grader

	logChan chan *logEntry

	discord discord.Provider

	evictionLogger        *slog.Logger
	testBucket            datastore.Bucket
	attachmentCacheBucket datastore.Bucket
	subtestBucket         datastore.Bucket
	avatarBucket          datastore.Bucket

	oidcProvider *op.Provider
	authStorage  *auth.AuthStorage

	flagset *config.Flagset
	hostURL *url.URL
}

// HostURL is this instance's public URL.
func (s *BaseAPI) HostURL() *url.URL {
	return s.hostURL.Clone()
}

// Flagset is this instance's runtime flag values. Request and job contexts carry it
// through config.WithFlagset.
func (s *BaseAPI) Flagset() *config.Flagset {
	return s.flagset
}

func (s *BaseAPI) Start(ctx context.Context) {
	if err := s.discord.Open(); err != nil {
		slog.WarnContext(ctx, "Could not connect to Discord", slog.Any("err", err))
	}
	go s.ingestAuditLogs(ctx)
	go s.cleanupBucketsJob(ctx, 30*time.Minute)
	go s.refreshProblemStatsJob(ctx, 5*time.Minute)
	go s.refreshHotProblemsJob(ctx, 4*time.Hour)
	go s.cleanupOAuthJob(ctx, time.Hour)
	go s.signalsRetentionJob(ctx, 24*time.Hour)
}

// PingDB reports whether the database is reachable. Used by the health endpoint,
// which must not reach past sudoapi into the pool itself.
func (s *BaseAPI) PingDB(ctx context.Context) error {
	return s.pgx.Pool().Ping(ctx)
}

func (s *BaseAPI) Close() error {
	if err := s.pgx.Close(); err != nil {
		return fmt.Errorf("couldn't close DB: %w", err)
	}

	if err := s.discord.Close(); err != nil {
		return fmt.Errorf("couldn't close Discord session: %w", err)
	}

	return nil
}

func GetBaseAPI(ctx context.Context, pgx *postgres.DB, mgr *datastore.Manager, mailer kilonova.Mailer, dc discord.Provider, flagset *config.Flagset, hostURL *url.URL) (*BaseAPI, error) {
	rd := mdrenderer.NewRenderer()
	base := &BaseAPI{
		pgx:           pgx,
		db:            db.NewPSQL(pgx),
		mailer:        mailer,
		rd:            rd,
		stmtRenderers: newStatementRenderers(rd),
		discord:       dc,
		flagset:       flagset,
		hostURL:       hostURL,

		mgr: mgr,

		focusClock: newFocusClock(),

		sessionUserCache: nil,

		grader:  nil,
		logChan: make(chan *logEntry, 50),

		testBucket:            mgr.Tests(),
		attachmentCacheBucket: mgr.Attachments(),
		subtestBucket:         mgr.Subtests(),
		avatarBucket:          mgr.Avatars(),
	}
	sUserCache, err := theine.NewBuilder[string, *kilonova.UserFull](500).BuildWithLoader(func(ctx context.Context, sid string) (theine.Loaded[*kilonova.UserFull], error) {
		user, err := base.sessionUser(ctx, sid)
		if err != nil {
			return theine.Loaded[*kilonova.UserFull]{}, err
		}
		return theine.Loaded[*kilonova.UserFull]{
			Value: user,
			Cost:  1,
			TTL:   20 * time.Second,
		}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("could not build session user cache: %w", err)
	}
	base.sessionUserCache = sUserCache

	if err := base.ensureOIDCKeys(ctx); err != nil {
		return nil, fmt.Errorf("couldn't set up OIDC keys: %w", err)
	}
	authStorage, err := auth.NewAuthStorage(base.pgx, authpg.Repository{}, auth.StorageConfig{
		PrivateKey: flags.AuthRSAPrivateKey.Of(base.flagset),
		KeyID:      flags.AuthRSAPrivateKeyID.Of(base.flagset),

		DefaultLanguage: flags.DefaultLanguage,
		HostURL:         base.hostURL,
	})
	if err != nil {
		return nil, err
	}
	provider, err := auth.GetProvider(auth.OauthProviderConfig{
		Storage:    authStorage,
		Debug:      kilonova.DebugMode(),
		HostPrefix: base.hostURL.String(),

		CryptoKey: []byte(flags.AuthCryptoKey.Of(base.flagset)),
	})
	if err != nil {
		return nil, err
	}
	base.oidcProvider = provider
	base.authStorage = authStorage
	return base, nil
}

// ensureOIDCKeys generates and persists any missing OIDC secret.
func (s *BaseAPI) ensureOIDCKeys(ctx context.Context) error {
	ctx = config.WithFlagset(ctx, s.flagset)
	if flags.AuthRSAPrivateKey.Of(s.flagset) == "" {
		key, err := auth.GeneratePrivateKey()
		if err != nil {
			return fmt.Errorf("couldn't generate RSA key: %w", err)
		}
		if err := flags.AuthRSAPrivateKey.Update(ctx, key); err != nil {
			return err
		}
	}
	if flags.AuthRSAPrivateKeyID.Of(s.flagset) == "" {
		if err := flags.AuthRSAPrivateKeyID.Update(ctx, uuid.NewV7().String()); err != nil {
			return err
		}
	}
	if flags.AuthCryptoKey.Of(s.flagset) == "" {
		if err := flags.AuthCryptoKey.Update(ctx, rand.Text()); err != nil {
			return err
		}
	}
	return nil
}

func InitQueryCounter(ctx context.Context) context.Context {
	return postgres.InitContextCounter(ctx)
}

func GetQueryCounter(ctx context.Context) int64 {
	return postgres.GetContextQueryCount(ctx)
}
