// Package sesshin reads and files sessions through the sesshin command, never
// through its files.
package sesshin

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/program"
)

type Client struct {
	Program   string
	Env       []string
	ExtraPath []string
	Timeout   time.Duration
}

// Session is what jikido uses of sesshin's session view.
type Session struct {
	ID          *int64                     `json:"id"`
	SessionID   string                     `json:"session_id"`
	Name        string                     `json:"name"`
	Liveness    string                     `json:"liveness"`
	Attention   *string                    `json:"attention"` // null for an ended session
	Cwd         *string                    `json:"cwd"`
	GitBranch   *string                    `json:"git_branch"`
	LastSeen    *string                    `json:"last_seen"`
	PromptCache *PromptCache               `json:"prompt_cache"`
	Extra       map[string]json.RawMessage `json:"extra"` // nil until sesshin has recorded the session
}

type PromptCache struct {
	State         string  `json:"state"`
	ExpiresAt     *string `json:"expires_at"`
	RecacheTokens *int64  `json:"recache_tokens"`
}

const fields = "name,liveness,attention,cwd,git_branch,last_seen,prompt_cache,extra"

// Filing is how a session stands with jikido's groups. All but Filed are
// unfiled.
type Filing string

const (
	Filed        Filing = "filed"
	None         Filing = "none"          // the user chose no group
	Never        Filing = "never"         // never filed
	MissingGroup Filing = "missing-group" // its group is gone
	Invalid      Filing = "invalid"       // jikido's key holds something else
)

// Filing is the session's group, 0 when unfiled, and why.
func (s *Session) Filing(exists func(int64) bool) (int64, Filing) {
	id, filing := s.named()
	if filing == Filed && !exists(id) {
		return 0, MissingGroup
	}
	return id, filing
}

// maxGroup is the largest integer every JSON reader keeps exact. jikido never
// gets near it, so a larger one isn't jikido's.
const maxGroup = 1<<53 - 1

// named is the group the session names, whether or not it exists.
func (s *Session) named() (int64, Filing) {
	raw, ok := s.Extra["jikido"]
	if !ok {
		return 0, Never
	}
	var own map[string]json.RawMessage
	if json.Unmarshal(raw, &own) != nil {
		return 0, Invalid
	}
	group, ok := own["group"]
	if !ok {
		return 0, Invalid
	}
	if string(group) == "null" {
		return 0, None
	}
	var id int64
	if json.Unmarshal(group, &id) != nil || id < 1 || id > maxGroup {
		return 0, Invalid
	}
	return id, Filed
}

// CanFile is whether sesshin can store the session's group yet.
func (s *Session) CanFile() bool { return s.Extra != nil }

// HighestGroup is the highest group ID any session names, or 0.
func HighestGroup(sessions []Session) int64 {
	var highest int64
	for i := range sessions {
		id, _ := sessions[i].named()
		highest = max(highest, id)
	}
	return highest
}

// List gives the live sessions, or with all, ended ones too, in sesshin's order.
func (c *Client) List(all, headless bool) ([]Session, []fault.Warning, error) {
	args := []string{"list", "--fields", fields}
	if all {
		args = append(args, "--liveness", "all")
	}
	if headless {
		args = append(args, "--include-headless")
	}
	var result struct {
		Sessions *[]Session `json:"sessions"`
	}
	warnings, err := c.call(args, &result)
	if err != nil {
		return nil, nil, err
	}
	if result.Sessions == nil {
		return nil, nil, unexpected("it has no sessions")
	}
	for i := range *result.Sessions {
		(*result.Sessions)[i].normalize()
	}
	return *result.Sessions, warnings, nil
}

// File puts a session in a group, or in none with 0. The session is any of
// sesshin's selectors, self included.
func (c *Client) File(session string, group int64) (Session, []fault.Warning, error) {
	value := "null"
	if group != 0 {
		value = fmt.Sprint(group)
	}
	var result struct {
		Session *Session `json:"session"`
	}
	warnings, err := c.call([]string{"update", session, "--extra-merge", `{"jikido":{"group":` + value + `}}`}, &result)
	if err != nil {
		return Session{}, nil, err
	}
	if result.Session == nil {
		return Session{}, nil, unexpected("it has no session")
	}
	result.Session.normalize()
	return *result.Session, warnings, nil
}

// normalize turns values this jikido doesn't know into "unknown".
func (s *Session) normalize() {
	known := func(v string, values ...string) string {
		if slices.Contains(values, v) {
			return v
		}
		return "unknown"
	}
	s.Liveness = known(s.Liveness, "live", "ended")
	if s.Attention != nil {
		*s.Attention = known(*s.Attention, "blocked", "stalled", "self_waking", "your_turn", "idle", "working")
	}
	if s.PromptCache != nil {
		s.PromptCache.State = known(s.PromptCache.State, "warm", "cold")
	}
}

type envelope struct {
	OK     *bool           `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Kind    string        `json:"kind"`
		Message string        `json:"message"`
		Details fault.Details `json:"details"`
	} `json:"error"`
	Warnings []fault.Warning `json:"warnings"`
}

func (c *Client) call(args []string, result any) ([]fault.Warning, error) {
	out, err := program.Run(program.Command{Name: c.Program, Args: args, Env: c.Env, ExtraPath: c.ExtraPath, Timeout: c.Timeout})
	if err != nil {
		return nil, err
	}
	if out.Exit < 0 || out.Exit > 2 {
		return nil, fault.New("sesshin", fault.Details{"exit": out.Exit}, "sesshin stopped before it finished (exit %d): the outcome is unknown", out.Exit)
	}
	var e envelope
	if err := json.Unmarshal(out.Stdout, &e); err != nil {
		return nil, unexpected(err.Error())
	}
	if e.OK == nil || !*e.OK && e.Error == nil {
		return nil, unexpected("it isn't sesshin's envelope")
	}
	if !*e.OK {
		return nil, translate(e.Error.Kind, e.Error.Message, e.Error.Details)
	}
	if err := json.Unmarshal(e.Result, result); err != nil {
		return nil, unexpected(err.Error())
	}
	var warnings []fault.Warning
	for _, w := range e.Warnings {
		warnings = append(warnings, fault.Warning{Kind: "sesshin", Message: "sesshin: " + w.Message})
	}
	return warnings, nil
}

// translate turns sesshin's error into jikido's. Its message for a session it
// can't change already says why, and what to do.
func translate(kind, message string, details fault.Details) error {
	switch {
	case kind == "conflict" && details["rule"] == "no-sesshin-file":
		return fault.New("conflict", fault.Details{"rule": "cannot-file-yet", "file": details["file"]}, "this session can't be filed yet: %s", message)
	case kind == "not-found", kind == "invalid-input", kind == "ambiguous", kind == "busy":
		return fault.New(kind, details, "sesshin: %s", message)
	}
	return fault.New("sesshin", fault.Details{"kind": kind, "details": details}, "sesshin failed: %s", message)
}

func unexpected(detail string) error {
	return fault.New("sesshin", fault.Details{"detail": detail}, "sesshin's output isn't what jikido expects: %s", detail)
}
