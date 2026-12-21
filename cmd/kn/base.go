package main

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/db"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/net/discord"
	"github.com/KiloProjects/kilonova/net/email"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/spf13/afero"
)

// initBase is the composition root for the platform stack: everything that
// comes from the environment contract is turned into a dependency here and
// handed to sudoapi. The returned context carries the instance's flagset; callers
// must use it from then on.
func initBase(ctx context.Context) (context.Context, *sudoapi.BaseAPI, error) {
	if err := config.RequireDataDir(); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(config.Common.DataDir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("couldn't create data dir: %w", err)
	}
	mgr, err := datastore.New(afero.NewBasePathFs(afero.NewOsFs(), config.Common.DataDir))
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't initialize data store: %w", err)
	}

	// A nil mailer means mail is not configured.
	var mailer kilonova.Mailer
	switch {
	case config.Email.Dir != "":
		mailer, err = email.NewFileMailer(config.Email.Dir, cmp.Or(config.Email.SendAs, config.Email.Username))
	case config.Email.Enabled():
		mailer, err = email.NewMailer(config.Email.Host, config.Email.Username, config.Email.Password, config.Email.SendAs)
	}
	if err != nil {
		slog.WarnContext(ctx, "Couldn't initialize mailer. Make sure you entered the correct information", slog.Any("err", err))
	}

	pgxDB, err := postgres.NewDB(ctx, postgres.Config{
		DSN:          config.DB.DSN,
		CountQueries: config.DB.CountQueries,
		LogQueries:   config.DB.LogQueries,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't connect to DB: %w", err)
	}
	slog.InfoContext(ctx, "Connected to DB")
	if config.DB.RunMigrations {
		if err := postgres.RunMigrations(ctx, pgxDB, db.Migrations); err != nil {
			return nil, nil, fmt.Errorf("couldn't run migrations: %w", err)
		}
	}

	// A failure to read the flag store is fatal on purpose: continuing on compiled-in
	// defaults would silently undo every setting an admin ever changed.
	flagset := config.NewFlagset()
	if err := flagset.InitializeFlags(ctx, db.NewPSQL(pgxDB)); err != nil {
		return nil, nil, fmt.Errorf("couldn't load flags: %w", err)
	}

	hostURL, err := url.Parse(hostPrefix)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid KN_HOST_PREFIX: %w", err)
	}
	dc, err := discord.New(discord.Config{
		Token:        config.Integrations.DiscordToken,
		ClientID:     config.Integrations.DiscordClientID,
		ClientSecret: config.Integrations.DiscordClientSecret,
		RedirectURL:  hostURL.JoinPath("api/webhook/discord_callback").String(),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("discord: %w", err)
	}

	base, err := sudoapi.GetBaseAPI(ctx, pgxDB, mgr, mailer, dc, flagset, hostURL)
	if err != nil {
		return nil, nil, err
	}
	return instanceContext(ctx, base), base, nil
}

// instanceContext attaches everything that is per instance (currently the flagset) to ctx.
// Used for the root context and for every request, so both see the same instance.
func instanceContext(ctx context.Context, base *sudoapi.BaseAPI) context.Context {
	return config.WithFlagset(ctx, base.Flagset())
}
