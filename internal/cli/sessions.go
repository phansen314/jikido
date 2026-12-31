package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/sesshin"
)

type sessionView struct {
	ID          *int64               `json:"id"`
	SessionID   string               `json:"session_id"`
	Name        string               `json:"name"`
	Group       *int64               `json:"group"`
	Filing      sesshin.Filing       `json:"filing"`
	CanFile     bool                 `json:"can_file"`
	Liveness    string               `json:"liveness"`
	Attention   *string              `json:"attention"`
	Cwd         *string              `json:"cwd"`
	GitBranch   *string              `json:"git_branch"`
	LastSeen    *string              `json:"last_seen"`
	PromptCache *sesshin.PromptCache `json:"prompt_cache"`
}

func (a *App) sessions() *cobra.Command {
	var unfiled, all bool
	var group *idValue
	cmd := a.command("sessions", "List the live sessions, each with its group", 0, func(*cobra.Command, []string) (any, error) {
		if unfiled && *group != 0 {
			return nil, usage("--unfiled and --group can't be used together")
		}
		if err := a.open(); err != nil {
			return nil, err
		}
		t, err := a.store.Load()
		if err != nil {
			return nil, err
		}
		if *group != 0 {
			if _, err := t.Need(int64(*group)); err != nil {
				return nil, err
			}
		}
		found, warnings, err := a.sesshin.List(all, false)
		if err != nil {
			return nil, err
		}
		a.warnings = append(a.warnings, warnings...)
		out := []sessionView{}
		for i := range found {
			s := &found[i]
			in, filing := s.Filing(exists(t))
			if unfiled && in != 0 || *group != 0 && in != int64(*group) {
				continue
			}
			v := sessionView{
				ID: s.ID, SessionID: s.SessionID, Name: s.Name, Filing: filing, CanFile: s.CanFile(), Liveness: s.Liveness,
				Attention: s.Attention, Cwd: s.Cwd, GitBranch: s.GitBranch, LastSeen: s.LastSeen, PromptCache: s.PromptCache,
			}
			if in != 0 {
				v.Group = &in
			}
			out = append(out, v)
		}
		return struct {
			Sessions []sessionView `json:"sessions"`
		}{out}, nil
	})
	cmd.Flags().BoolVar(&unfiled, "unfiled", false, "only sessions in no group")
	group = idFlag(cmd, "group", "only this group's own sessions, not its subgroups'")
	cmd.Flags().BoolVar(&all, "all", false, "ended sessions too")
	return cmd
}

func (a *App) file() *cobra.Command {
	var group *idValue
	cmd := a.command("file <session>", "Put a session in a group, or in none; <session> is as sesshin takes it, self included", 1, func(cmd *cobra.Command, args []string) (any, error) {
		if err := exactlyOne(cmd, "group", "none"); err != nil {
			return nil, err
		}
		if strings.HasPrefix(args[0], "-") {
			return nil, fault.New("invalid-input", fault.Details{"field": "session"}, "%q isn't a session", args[0])
		}
		if err := a.open(); err != nil {
			return nil, err
		}
		if *group != 0 {
			t, err := a.store.Load()
			if err != nil {
				return nil, err
			}
			if _, err := t.Need(int64(*group)); err != nil {
				return nil, err
			}
		}
		s, warnings, err := a.sesshin.File(args[0], int64(*group))
		if err != nil {
			return nil, err
		}
		a.warnings = append(a.warnings, warnings...)
		filed := struct {
			ID        *int64 `json:"id"`
			SessionID string `json:"session_id"`
			Name      string `json:"name"`
			Group     *int64 `json:"group"`
		}{ID: s.ID, SessionID: s.SessionID, Name: s.Name}
		if *group != 0 {
			filed.Group = (*int64)(group)
		}
		return filed, nil
	})
	group = idFlag(cmd, "group", "the group to put it in")
	cmd.Flags().Bool("none", false, "put it in no group")
	return cmd
}
