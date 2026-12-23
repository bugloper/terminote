// Package cli defines the terminote command and its subcommands.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/bugloper/terminote/internal/app"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
	tui "github.com/bugloper/terminote/internal/tui/app"
)

// New returns the root command. Run without a subcommand it opens the TUI.
func New(version string) *cobra.Command {
	var configPath string
	root := &cobra.Command{
		Use:           "terminote",
		Short:         "Projects, tasks and notes in your terminal",
		Version:       version,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true, // main prints the error once
	}
	root.PersistentFlags().StringVar(&configPath, "config", "", "config file (default: config.yaml in the user config directory)")

	// run opens the application around fn and always closes it.
	run := func(fn func(context.Context, *app.App) error) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) (err error) {
			cfg, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			a, err := app.Open(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, a.Close()) }()
			return fn(cmd.Context(), a)
		}
	}

	openTUI := run(runTUI)
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
			return errors.New("the interface needs an interactive terminal; see 'terminote --help' for commands usable in scripts")
		}
		return openTUI(cmd, args)
	}
	root.AddCommand(projectCommand(run))
	return root
}

func loadConfig(path string) (config.Config, error) {
	if path != "" {
		return config.Load(path, true)
	}
	path, err := config.DefaultPath()
	if err != nil {
		return config.Config{}, err
	}
	return config.Load(path, false)
}

func runTUI(ctx context.Context, a *app.App) error {
	return tui.Run(ctx, tui.Options{
		Projects: a.Projects, Workspace: a.Workspace, Logger: a.Logger,
		DatabasePath: a.Config.Database.Path, Location: a.Config.Location(),
		Theme: a.Config.Theme, DefaultView: a.Config.DefaultView, Mouse: a.Config.Mouse,
	})
}

type runner func(func(context.Context, *app.App) error) func(*cobra.Command, []string) error

func projectCommand(run runner) *cobra.Command {
	cmd := &cobra.Command{
		Use: "project", Short: "Manage projects", Args: cobra.NoArgs,
		// Without RunE, Cobra skips Args and a mistyped subcommand exits 0.
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var asJSON bool
	cmd.PersistentFlags().BoolVar(&asJSON, "json", false, "print JSON")

	var description string
	create := &cobra.Command{Use: "create NAME", Short: "Create a project", Args: cobra.ExactArgs(1)}
	create.Flags().StringVarP(&description, "description", "d", "", "project description")
	create.RunE = func(cmd *cobra.Command, args []string) error {
		return run(func(ctx context.Context, a *app.App) error {
			p, err := a.Projects.Create(ctx, args[0], description)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd, toJSON(p))
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created %s (%s)\n", p.Name, p.Slug)
			return err
		})(cmd, args)
	}

	list := &cobra.Command{Use: "list", Short: "List projects", Args: cobra.NoArgs}
	list.RunE = func(cmd *cobra.Command, args []string) error {
		return run(func(ctx context.Context, a *app.App) error {
			ps, err := a.Projects.List(ctx)
			if err != nil {
				return err
			}
			if asJSON {
				out := make([]projectJSON, len(ps))
				for i, p := range ps {
					out[i] = toJSON(p)
				}
				return printJSON(cmd, out)
			}
			if len(ps) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), `No projects yet. Create one with: terminote project create "Name"`)
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(w, "SLUG\tNAME\tSTATUS\tPRIORITY\tDUE") // errors surface in Flush
			for _, p := range ps {
				due := "-"
				if p.DueDate != nil {
					due = p.DueDate.String()
				}
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", p.Slug, p.Name, p.Status.Label(), p.Priority, due)
			}
			return w.Flush()
		})(cmd, args)
	}
	cmd.AddCommand(create, list)
	return cmd
}

// projectJSON is the stable scripting format, independent of the domain type.
type projectJSON struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description"`
	Color       string     `json:"color"`
	Status      string     `json:"status"`
	Priority    int        `json:"priority"`
	StartDate   *string    `json:"start_date"`
	DueDate     *string    `json:"due_date"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ArchivedAt  *time.Time `json:"archived_at"`
}

func toJSON(p project.Project) projectJSON {
	date := func(d *domain.Date) *string {
		if d == nil {
			return nil
		}
		s := d.String()
		return &s
	}
	return projectJSON{
		ID: p.ID, Name: p.Name, Slug: p.Slug, Description: p.Description, Color: p.Color,
		Status: string(p.Status), Priority: int(p.Priority),
		StartDate: date(p.StartDate), DueDate: date(p.DueDate),
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ArchivedAt: p.ArchivedAt,
	}
}

func printJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
