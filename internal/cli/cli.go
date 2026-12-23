// Package cli defines the terminote command and its subcommands.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/bugloper/terminote/internal/app"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/infrastructure/markdown"
	tui "github.com/bugloper/terminote/internal/tui/app"
)

// options are the flags shared by every command.
type options struct {
	configPath string
	json       bool
}

// call is one running command with the application open.
type call struct {
	*app.App
	ctx  context.Context
	cmd  *cobra.Command
	args []string
	json bool
}

// New returns the root command. Run without a subcommand it opens the TUI.
func New(version string) *cobra.Command {
	o := &options{}
	root := &cobra.Command{
		Use:           "terminote",
		Short:         "Projects, tasks and notes in your terminal",
		Version:       version,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true, // main prints the error once
	}
	root.PersistentFlags().StringVar(&o.configPath, "config", "", "config file (default: config.yaml in the user config directory)")
	root.PersistentFlags().BoolVar(&o.json, "json", false, "print JSON")
	openTUI := o.run(runTUI)
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
			return errors.New("the interface needs an interactive terminal; see 'terminote --help' for commands usable in scripts")
		}
		return openTUI(cmd, args)
	}
	root.AddCommand(
		projectCommand(o), taskCommand(o), noteCommand(o), dailyCommand(o), tagCommand(o), searchCommand(o),
		backupCommand(o), exportCommand(o), importCommand(o), doctorCommand(o),
	)
	return root
}

// run opens the application around fn and always closes it.
func (o *options) run(fn func(*call) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) (err error) {
		cfg, err := o.config()
		if err != nil {
			return err
		}
		a, err := app.Open(cmd.Context(), cfg)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, a.Close()) }()
		return fn(&call{App: a, ctx: cmd.Context(), cmd: cmd, args: args, json: o.json})
	}
}

func (o *options) config() (config.Config, error) {
	if o.configPath != "" {
		return config.Load(o.configPath, true)
	}
	path, err := config.DefaultPath()
	if err != nil {
		return config.Config{}, err
	}
	return config.Load(path, false)
}

// command builds a subcommand that needs the application.
func (o *options) command(use, short string, args cobra.PositionalArgs, fn func(*call) error) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: args, RunE: o.run(fn)}
}

// group builds a command that only holds subcommands.
func group(use, short string, children ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		// Without RunE, Cobra skips Args and a mistyped subcommand exits 0.
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(children...)
	return cmd
}

type systemClipboard struct{}

func (systemClipboard) Read() (string, error) { return clipboard.ReadAll() }
func (systemClipboard) Write(s string) error  { return clipboard.WriteAll(s) }

func runTUI(c *call) error {
	return tui.Run(c.ctx, tui.Options{
		Projects: c.Projects, Milestones: c.Milestones, Tasks: c.Tasks, Notes: c.Notes, Tags: c.Tags,
		Library: c.Library, Search: c.Search, Backup: c.Backup,
		Workspace: c.Workspace, Config: c.Config, Logger: c.Logger,
		Clipboard: systemClipboard{}, Render: markdown.Render, Now: time.Now,
	})
}

// show prints value as JSON when asked to, and otherwise calls text.
func (c *call) show(value any, text func(w io.Writer)) error {
	out := bufio.NewWriter(c.cmd.OutOrStdout())
	if c.json {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(value); err != nil {
			return err
		}
	} else {
		text(out)
	}
	return out.Flush() // reports any earlier write error too
}

// say is show for a single line.
func (c *call) say(value any, format string, args ...any) error {
	return c.show(value, func(w io.Writer) { _, _ = fmt.Fprintf(w, format+"\n", args...) })
}

// table prints rows under a header, or empty when there are none.
func table(w io.Writer, empty, header string, rows [][]string) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(w, empty)
		return
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(t, header)
	for _, r := range rows {
		_, _ = fmt.Fprintln(t, strings.Join(r, "\t"))
	}
	_ = t.Flush() // w remembers the error
}

// confirm asks before something that cannot be undone. Scripts must pass --yes.
func (c *call) confirm(yes bool, question string) error {
	if yes {
		return nil
	}
	if f, ok := c.cmd.InOrStdin().(*os.File); !ok || !term.IsTerminal(f.Fd()) {
		return fmt.Errorf("%s Pass --yes to confirm", question)
	}
	_, _ = fmt.Fprintf(c.cmd.ErrOrStderr(), "%s [y/N] ", question)
	answer, err := bufio.NewReader(c.cmd.InOrStdin()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return errors.New("cancelled")
	}
	return nil
}

// shortID is the part of an id shown in lists. The end of a UUIDv7 is random;
// its start is a timestamp shared by items created together.
func shortID(id string) string { return id[len(id)-8:] }

// match finds the one item whose id ends with ref, or that is called ref.
func match[T any](kind, ref string, items []T, id func(T) string, names ...func(T) string) (T, error) {
	var zero T
	var byID, byName []T
	for _, it := range items {
		if len(ref) >= 4 && strings.HasSuffix(id(it), strings.ToLower(ref)) {
			byID = append(byID, it)
		}
		for _, name := range names {
			if strings.EqualFold(name(it), ref) {
				byName = append(byName, it)
				break
			}
		}
	}
	found := byName
	if len(found) == 0 {
		found = byID
	}
	switch len(found) {
	case 0:
		return zero, fmt.Errorf("there is no %s %q", kind, ref)
	case 1:
		return found[0], nil
	}
	var ids []string
	for _, it := range found {
		ids = append(ids, shortID(id(it)))
	}
	return zero, fmt.Errorf("%q matches several %ss; use one of these ids: %s", ref, kind, strings.Join(ids, ", "))
}
