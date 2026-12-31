// Package testenv keeps tests away from the user's real sessions, config and
// state, and builds the fake sesshin they use instead.
package testenv

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// FakeSesshin is the path of the built fake, set by Main.
var FakeSesshin string

// Main runs a package's tests with HOME and PATH pointing at a decoy, and fails
// the run if anything was written there or a sesshin was run from there: both
// mean that code under test reached for the real thing.
func Main(m *testing.M) { os.Exit(run(m)) }

func run(m *testing.M) int {
	root, err := os.MkdirTemp("", "jikido-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(root)

	bin := filepath.Join(root, "bin")
	FakeSesshin = filepath.Join(bin, "sesshin")
	build := exec.Command("go", "build", "-o", FakeSesshin, "github.com/phansen314/jikido/internal/fakes/sesshin")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building the fake sesshin: %v\n%s", err, out)
		return 1
	}

	home := filepath.Join(root, "decoy-home")
	path := filepath.Join(root, "decoy-path")
	tripped := filepath.Join(root, "tripped")
	os.Mkdir(home, 0o755)
	os.Mkdir(path, 0o755)
	trap := "#!/bin/sh\necho \"$0 $*\" >> '" + tripped + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(path, "sesshin"), []byte(trap), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	os.Setenv("HOME", home)
	os.Setenv("PATH", path)
	os.Unsetenv("XDG_CONFIG_HOME")
	os.Unsetenv("XDG_STATE_HOME")

	code := m.Run()

	filepath.WalkDir(home, func(p string, _ fs.DirEntry, _ error) error {
		if p != home {
			fmt.Fprintln(os.Stderr, "ISOLATION: a test wrote under HOME:", p)
			code = 1
		}
		return nil
	})
	if calls, err := os.ReadFile(tripped); err == nil {
		fmt.Fprintf(os.Stderr, "ISOLATION: a test ran the sesshin on PATH:\n%s", calls)
		code = 1
	}
	return code
}

// Sesshin is one test's fake sesshin: its sessions, and the calls made to it.
type Sesshin struct {
	t   testing.TB
	dir string
}

// NewSesshin makes a fake holding the given sessions, each a whole session view
// or as much of one as the test needs.
func NewSesshin(t testing.TB, sessions ...map[string]any) *Sesshin {
	t.Helper()
	s := &Sesshin{t: t, dir: t.TempDir()}
	s.Set(sessions...)
	return s
}

// Env is what the fake needs in its environment.
func (s *Sesshin) Env() []string { return []string{"FAKE_SESSHIN_DIR=" + s.dir} }

// Set replaces the sessions.
func (s *Sesshin) Set(sessions ...map[string]any) {
	s.t.Helper()
	if sessions == nil {
		sessions = []map[string]any{}
	}
	data, err := json.Marshal(sessions)
	if err != nil {
		s.t.Fatal(err)
	}
	s.write("sessions.json", string(data))
}

// Misbehave makes every later call go wrong: "slow", "big", "garbage", "fail"
// or "crash" (see the fake). "" makes it behave again.
func (s *Sesshin) Misbehave(mode string) { s.t.Helper(); s.write("mode", mode) }

// Extra is a session's extra now, as raw JSON.
func (s *Sesshin) Extra(id int) string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "sessions.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var all []struct {
		ID    int             `json:"id"`
		Extra json.RawMessage `json:"extra"`
	}
	if err := json.Unmarshal(data, &all); err != nil {
		s.t.Fatal(err)
	}
	for _, one := range all {
		if one.ID == id {
			return string(one.Extra)
		}
	}
	s.t.Fatalf("the fake has no session %d", id)
	return ""
}

// Calls is the argument list of each call so far.
func (s *Sesshin) Calls() [][]string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "calls"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	var calls [][]string
	for line := range strings.Lines(string(data)) {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			s.t.Fatal(err)
		}
		calls = append(calls, args)
	}
	return calls
}

func (s *Sesshin) write(name, text string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
}
