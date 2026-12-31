package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/groups"
	"github.com/phansen314/jikido/internal/sesshin"
)

type changed struct {
	ID int64 `json:"id"`
}

// change opens jikido's files and changes the groups.
func (a *App) change(fn func(*groups.Tree) error) error {
	if err := a.open(); err != nil {
		return err
	}
	return a.store.Change(a.firstID, fn)
}

// firstID is where IDs start in a new groups file: above any group a session
// still names, so that sessions filed before the old file was lost don't turn
// up in unrelated groups.
func (a *App) firstID() (int64, error) {
	sessions, warnings, err := a.sesshin.List(true, true)
	if err != nil {
		return 0, err
	}
	a.warnings = append(a.warnings, warnings...)
	return sesshin.HighestGroup(sessions) + 1, nil
}

type groupView struct {
	ID              int64       `json:"id"`
	Name            string      `json:"name"`
	BookmarkCommand *string     `json:"bookmark_command"`
	Groups          []groupView `json:"groups"`
}

func views(gs []*groups.Group) []groupView {
	out := []groupView{}
	for _, g := range gs {
		v := groupView{ID: g.ID, Name: g.Name, Groups: views(g.Groups)}
		if g.BookmarkCommand != "" {
			v.BookmarkCommand = &g.BookmarkCommand
		}
		out = append(out, v)
	}
	return out
}

func (a *App) groupList() *cobra.Command {
	return a.command("list", "Show the groups, nested", 0, func(*cobra.Command, []string) (any, error) {
		if err := a.open(); err != nil {
			return nil, err
		}
		t, err := a.store.Load()
		if err != nil {
			return nil, err
		}
		return struct {
			Groups []groupView `json:"groups"`
		}{views(t.Groups)}, nil
	})
}

func (a *App) groupCreate() *cobra.Command {
	var parent *idValue
	cmd := a.command("create <name>", "Make a group, last at the top level or in its parent", 1, func(_ *cobra.Command, args []string) (any, error) {
		var made int64
		err := a.change(func(t *groups.Tree) (err error) {
			made, err = t.Create(args[0], int64(*parent))
			return err
		})
		return changed{made}, err
	})
	parent = idFlag(cmd, "parent", "the group to make it in")
	return cmd
}

func (a *App) groupRename() *cobra.Command {
	return a.command("rename <id> <name>", "Rename a group", 2, func(_ *cobra.Command, args []string) (any, error) {
		id, err := id(args[0])
		if err != nil {
			return nil, err
		}
		return changed{id}, a.change(func(t *groups.Tree) error { return t.Rename(id, args[1]) })
	})
}

func (a *App) groupMove() *cobra.Command {
	var into, before, after *idValue
	var top bool
	cmd := a.command("move <id>", "Move a group, with its subgroups and sessions; takes exactly one option", 1, func(cmd *cobra.Command, args []string) (any, error) {
		id, err := id(args[0])
		if err != nil {
			return nil, err
		}
		if err := exactlyOne(cmd, "parent", "top", "before", "after"); err != nil {
			return nil, err
		}
		to := groups.Place{Top: top, Into: int64(*into), Before: int64(*before), After: int64(*after)}
		return changed{id}, a.change(func(t *groups.Tree) error { return t.Move(id, to) })
	})
	into = idFlag(cmd, "parent", "into this group, last")
	cmd.Flags().BoolVar(&top, "top", false, "to the top level, last")
	before = idFlag(cmd, "before", "just before this group, under the same parent")
	after = idFlag(cmd, "after", "just after this group, under the same parent")
	return cmd
}

func (a *App) groupDelete() *cobra.Command {
	var yes bool
	cmd := a.command("delete <id>", "Delete a group, which unfiles its sessions; without --yes, only say how many", 1, func(_ *cobra.Command, args []string) (any, error) {
		id, err := id(args[0])
		if err != nil {
			return nil, err
		}
		if err := a.open(); err != nil {
			return nil, err
		}
		t, err := a.store.Load()
		if err != nil {
			return nil, err
		}
		if err := t.Deletable(id); err != nil {
			return nil, err
		}
		live, ended, err := a.count(t, id)
		if err != nil {
			return nil, err
		}
		if !yes {
			return nil, fault.New("needs-confirmation", fault.Details{"group": id, "live": live, "ended": ended},
				"deleting %q would unfile %d live and %d ended sessions: run it again with --yes", t.Find(id).Name, live, ended)
		}
		// No session is changed: one whose group doesn't exist is unfiled.
		err = a.change(func(t *groups.Tree) error { return t.Delete(id) })
		return struct {
			Deleted int64 `json:"deleted"`
			Live    int   `json:"live"`
			Ended   int   `json:"ended"`
		}{id, live, ended}, err
	})
	cmd.Flags().BoolVar(&yes, "yes", false, "delete it")
	return cmd
}

// count is how many sessions are in a group itself.
func (a *App) count(t *groups.Tree, id int64) (live, ended int, err error) {
	sessions, warnings, err := a.sesshin.List(true, false)
	if err != nil {
		return 0, 0, err
	}
	a.warnings = append(a.warnings, warnings...)
	for i := range sessions {
		if group, _ := sessions[i].Filing(exists(t)); group != id {
			continue
		}
		if sessions[i].Liveness == "ended" {
			ended++
		} else {
			live++
		}
	}
	return live, ended, nil
}

func (a *App) groupSet() *cobra.Command {
	var command string
	cmd := a.command("set <id>", "Set or clear the command that bookmarks a group's sessions", 1, func(cmd *cobra.Command, args []string) (any, error) {
		id, err := id(args[0])
		if err != nil {
			return nil, err
		}
		if err := exactlyOne(cmd, "bookmark-command", "clear"); err != nil {
			return nil, err
		}
		if cmd.Flags().Changed("bookmark-command") && strings.TrimSpace(command) == "" {
			return nil, fault.New("invalid-input", fault.Details{"field": "bookmark_command"}, "the bookmark command is empty: use --clear to remove it")
		}
		return changed{id}, a.change(func(t *groups.Tree) error { return t.SetBookmarkCommand(id, command) })
	})
	cmd.Flags().StringVar(&command, "bookmark-command", "", "the text to send to a session")
	cmd.Flags().Bool("clear", false, "go back to the parent's command, or the default")
	return cmd
}

func exists(t *groups.Tree) func(int64) bool {
	return func(id int64) bool { return t.Find(id) != nil }
}
