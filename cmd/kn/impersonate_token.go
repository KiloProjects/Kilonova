package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/KiloProjects/kilonova"
	"github.com/urfave/cli/v3"
)

var impersonateToken = &cli.Command{
	Name:  "impersonate-token",
	Usage: "Create a session for a user and print its ID (the kn-sessionid cookie / Authorization header value)",
	MutuallyExclusiveFlags: []cli.MutuallyExclusiveFlags{{
		Required: true,
		Flags: [][]cli.Flag{
			{&cli.IntFlag{Name: "user-id", Aliases: []string{"i"}, Usage: "ID of the user to sign in as"}},
			{&cli.StringFlag{Name: "username", Aliases: []string{"u"}, Usage: "Name of the user to sign in as"}},
		},
	}},
	Action: func(ctx context.Context, command *cli.Command) error {
		// Logs move to stderr, so stdout carries nothing but the session ID.
		slog.SetDefault(slog.New(kilonova.GetSlogHandler(kilonova.DebugMode(), os.Stderr)))

		ctx, base, err := initBase(ctx)
		if err != nil {
			return err
		}
		defer base.Close()

		var user *kilonova.UserBrief
		if command.IsSet("username") {
			user, err = base.UserBriefByName(ctx, command.String("username"))
		} else {
			user, err = base.UserBrief(ctx, command.Int("user-id"))
		}
		if err != nil {
			return err
		}

		// Not persistent: 24 hours, extended while the session is in use.
		sid, err := base.CreateSession(ctx, user.ID, false)
		if err != nil {
			return err
		}
		slog.InfoContext(ctx, "Created session", slog.Int("user_id", user.ID), slog.String("username", user.Name))
		fmt.Println(sid)
		return nil
	},
}
