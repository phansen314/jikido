// Package cli is jikido's command line: thin commands over the other packages,
// each printing one line of JSON.
package cli

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/phansen314/jikido/internal/clock"
	"github.com/phansen314/jikido/internal/config"
	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/groups"
	"github.com/phansen314/jikido/internal/paths"
	"github.com/phansen314/jikido/internal/sesshin"
)

// App is the world a command runs in.
type App struct {
	Env            []string
	GOOS           string
	Clock          clock.Clock
	Stdout         io.Writer
	SesshinTimeout time.Duration

	store    *groups.Store
	sesshin  *sesshin.Client
	result   any
	warnings []fault.Warning
}

const lockWait = 5 * time.Second

// Run runs one command, prints its envelope, and gives the exit code: 0, 1 for
// a failure, 2 for a usage error.
func (a *App) Run(args []string) int {
	root := a.commands()
	root.SetArgs(args)
	root.SetOut(a.Stdout)
	root.SetErr(io.Discard)
	err := root.Execute()

	if a.warnings == nil {
		a.warnings = []fault.Warning{}
	}
	if err != nil {
		var e *fault.Error
		if !errors.As(err, &e) {
			e = usage("%s", err) // cobra's own: it couldn't read the command line
		}
		a.print(struct {
			OK       bool            `json:"ok"`
			Error    *fault.Error    `json:"error"`
			Warnings []fault.Warning `json:"warnings"`
		}{false, e, a.warnings})
		if e.Kind == "usage" {
			return 2
		}
		return 1
	}
	if a.result == nil {
		return 0 // --help, which printed text
	}
	if err := a.print(struct {
		OK       bool            `json:"ok"`
		Result   any             `json:"result"`
		Warnings []fault.Warning `json:"warnings"`
	}{true, a.result, a.warnings}); err != nil {
		return 1
	}
	return 0
}

func (a *App) print(envelope any) error {
	enc := json.NewEncoder(a.Stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(envelope)
}

func usage(format string, args ...any) *fault.Error { return fault.New("usage", nil, format, args...) }

// open finds jikido's files and reads its settings. Every command that does
// anything starts here.
func (a *App) open() error {
	dirs, err := paths.Resolve(a.GOOS, a.getenv)
	if err != nil {
		return err
	}
	settings, warnings, err := config.Load(filepath.Join(dirs.Config, "config.toml"))
	if err != nil {
		return err
	}
	a.warnings = append(a.warnings, warnings...)
	a.store = &groups.Store{
		File:  filepath.Join(dirs.Config, "groups.json"),
		Lock:  filepath.Join(dirs.State, "lock"),
		Clock: a.Clock,
		Wait:  lockWait,
	}
	a.sesshin = &sesshin.Client{Program: settings.Sesshin, Env: a.Env, ExtraPath: settings.ExtraPath, Timeout: a.SesshinTimeout}
	return nil
}

func (a *App) getenv(name string) string {
	for i := len(a.Env) - 1; i >= 0; i-- { // the last one wins, as for a program that is run
		if value, ok := strings.CutPrefix(a.Env[i], name+"="); ok {
			return value
		}
	}
	return ""
}

// action is a command's work, once its arguments are read and files are open.
type action func(cmd *cobra.Command, args []string) (any, error)

func (a *App) commands() *cobra.Command {
	root := parent("jikido", "Organize Claude Code sessions into nested groups")
	root.SilenceErrors, root.SilenceUsage = true, true
	root.CompletionOptions.DisableDefaultCmd = true
	group := parent("group", "Make, change and list the groups")
	group.AddCommand(a.groupList(), a.groupCreate(), a.groupRename(), a.groupMove(), a.groupDelete(), a.groupSet())
	root.AddCommand(group, a.sessions(), a.file())
	return root
}

// parent is a command that only holds others.
func parent(name, short string) *cobra.Command {
	return &cobra.Command{
		Use: name, Short: short,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usage("%s needs a command: see %s --help", cmd.CommandPath(), cmd.CommandPath())
			}
			return usage("%s has no command %q: see %s --help", cmd.CommandPath(), args[0], cmd.CommandPath())
		},
	}
}

func (a *App) command(use, short string, args int, do action) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short,
		Args: cobra.ExactArgs(args),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := do(cmd, args)
			a.result = result
			return err
		},
	}
}

// id reads a group ID from the command line.
func id(text string) (int64, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 {
		return 0, usage("%q isn't a group ID: jikido group list shows them", text)
	}
	return n, nil
}

// idValue is an option holding a group ID, 0 when it isn't given.
type idValue int64

func (v *idValue) String() string { return strconv.FormatInt(int64(*v), 10) }
func (v *idValue) Type() string   { return "id" }
func (v *idValue) Set(text string) error {
	n, err := id(text)
	*v = idValue(n)
	return err
}

func idFlag(cmd *cobra.Command, name, use string) *idValue {
	v := new(idValue)
	cmd.Flags().Var(v, name, use)
	cmd.Flags().Lookup(name).DefValue = ""
	return v
}

// exactlyOne checks that one of a command's options was given, and no more.
func exactlyOne(cmd *cobra.Command, names ...string) error {
	given := 0
	for _, name := range names {
		f := cmd.Flags().Lookup(name)
		if f.Changed && f.Value.String() != "false" {
			given++
		}
	}
	if given != 1 {
		return usage("%s needs exactly one of --%s", cmd.CommandPath(), strings.Join(names, ", --"))
	}
	return nil
}
