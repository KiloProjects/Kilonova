package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/urfave/cli/v3"
)

// flagCmd reads and writes the flags table directly. A running platform loads
// flags at startup, so it sees a `set` only after POST /api/admin/v2/flags/reload
// or a restart.
var flagCmd = &cli.Command{
	Name:  "flag",
	Usage: "Read and change runtime flags in the database (a running platform picks a change up on POST /api/admin/v2/flags/reload, or at its next start)",
	Commands: []*cli.Command{
		{
			Name:  "list",
			Usage: "Print every flag: name, default, current value, description (values are JSON; secrets are masked)",
			Flags: []cli.Flag{&cli.BoolFlag{Name: "json", Usage: "Print a JSON array instead of a table"}},
			Action: func(ctx context.Context, command *cli.Command) error {
				fs, done, err := flagset(ctx)
				if err != nil {
					return err
				}
				defer done()
				infos := fs.Info()
				for i := range infos {
					if infos[i].Secret {
						infos[i].Default, infos[i].Value = json.RawMessage(`"***"`), json.RawMessage(`"***"`)
					}
				}
				if command.Bool("json") {
					enc := json.NewEncoder(os.Stdout)
					enc.SetIndent("", "\t")
					return enc.Encode(infos)
				}
				w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
				fmt.Fprintln(w, "NAME\tDEFAULT\tVALUE\tDESCRIPTION")
				for _, f := range infos {
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", f.Name, f.Default, f.Value, f.Description)
				}
				return w.Flush()
			},
		},
		{
			Name:      "get",
			Usage:     "Print one flag's current value as JSON",
			ArgsUsage: "NAME",
			Action: func(ctx context.Context, command *cli.Command) error {
				if command.Args().Len() != 1 {
					return errors.New("usage: kn flag get NAME")
				}
				fs, done, err := flagset(ctx)
				if err != nil {
					return err
				}
				defer done()
				for _, f := range fs.Info() {
					if f.Name == command.Args().First() {
						if f.Secret {
							return fmt.Errorf("flag %q is secret and is not printed; export it from /api/admin/v2/flags/export?secrets=true", f.Name)
						}
						fmt.Println(string(f.Value))
						return nil
					}
				}
				return fmt.Errorf("unknown flag %q", command.Args().First())
			},
		},
		{
			Name:      "set",
			Usage:     `Store a flag's value. VALUE is JSON (true, 10, [1,2], "text"); a string flag also takes bare text`,
			ArgsUsage: "NAME VALUE",
			Action: func(ctx context.Context, command *cli.Command) error {
				if command.Args().Len() != 2 {
					return errors.New("usage: kn flag set NAME VALUE")
				}
				name, value := command.Args().Get(0), command.Args().Get(1)
				fs, done, err := flagset(ctx)
				if err != nil {
					return err
				}
				defer done()

				res := fs.Import(ctx, map[string]json.RawMessage{name: json.RawMessage(value)})
				if strings.HasPrefix(res.Skipped[name], "invalid value") {
					// Not JSON of the flag's type: take it as the text of a string flag.
					quoted, _ := json.Marshal(value)
					res = fs.Import(ctx, map[string]json.RawMessage{name: quoted})
				}
				if reason, skipped := res.Skipped[name]; skipped {
					return fmt.Errorf("flag %q not set: %s", name, reason)
				}
				if len(res.Errors) > 0 {
					return errors.New(strings.Join(res.Errors, "; "))
				}
				return nil
			},
		},
	},
}

// flagset loads the instance's flags the way the platform does at startup.
// Logs move to stderr, so stdout carries only the command's answer.
func flagset(ctx context.Context) (*config.Flagset, func(), error) {
	slog.SetDefault(slog.New(kilonova.GetSlogHandler(kilonova.DebugMode(), os.Stderr)))
	_, base, err := initBase(ctx)
	if err != nil {
		return nil, nil, err
	}
	return base.Flagset(), func() { base.Close() }, nil
}
