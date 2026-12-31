package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/phansen314/jikido/internal/clock"
	"github.com/phansen314/jikido/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

type fixture struct {
	t       *testing.T
	home    string
	sesshin *testenv.Sesshin
	env     []string
}

func session(id int, liveness string, extra any) map[string]any {
	uuid := strings.Repeat("0", 7) + string(rune('0'+id)) + "-0000-4000-8000-000000000000"
	return map[string]any{"id": id, "session_id": uuid, "name": "s" + string(rune('0'+id)), "liveness": liveness, "extra": extra, "headless": false}
}

func in(group any) map[string]any {
	return map[string]any{"ticket": "auth-3", "jikido": map[string]any{"group": group}}
}

func setup(t *testing.T, sessions ...map[string]any) *fixture {
	t.Helper()
	f := &fixture{t: t, home: t.TempDir(), sesshin: testenv.NewSesshin(t, sessions...)}
	f.env = append(f.sesshin.Env(), "HOME="+f.home, "PATH="+filepath.Dir(testenv.FakeSesshin))
	return f
}

func (f *fixture) file(name string) string { return filepath.Join(f.home, ".config", "jikido", name) }

func (f *fixture) put(name, text string) {
	f.t.Helper()
	os.MkdirAll(filepath.Dir(f.file(name)), 0o755)
	if err := os.WriteFile(f.file(name), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

type reply struct {
	OK     bool `json:"ok"`
	Result any  `json:"result"`
	Error  struct {
		Kind    string         `json:"kind"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
	} `json:"error"`
	Warnings []struct{ Kind, Message string } `json:"warnings"`
}

// run runs one command, and checks that its output is one line, one envelope.
func (f *fixture) run(args ...string) (reply, int) {
	f.t.Helper()
	var out bytes.Buffer
	app := &App{Env: f.env, GOOS: "linux", Clock: clock.System{}, Stdout: &out, SesshinTimeout: 10 * time.Second}
	code := app.Run(args)
	line := out.String()
	if strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") {
		f.t.Fatalf("%q printed %q", args, line)
	}
	var keys map[string]json.RawMessage
	var r reply
	if err := json.Unmarshal([]byte(line), &keys); err != nil {
		f.t.Fatalf("%q printed %q: %v", args, line, err)
	}
	json.Unmarshal([]byte(line), &r)
	want := []string{"ok", "result", "warnings"}
	if !r.OK {
		want = []string{"error", "ok", "warnings"}
	}
	var got []string
	for k := range keys {
		got = append(got, k)
	}
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) || string(keys["warnings"]) == "null" {
		f.t.Fatalf("%q printed %s", args, line)
	}
	if r.OK != (code == 0) || (r.Error.Kind == "usage") != (code == 2) {
		f.t.Fatalf("%q exited %d and printed %s", args, code, line)
	}
	return r, code
}

func (f *fixture) ok(want string, args ...string) {
	f.t.Helper()
	r, _ := f.run(args...)
	got, _ := json.Marshal(r.Result)
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		f.t.Fatal(err)
	}
	if !r.OK || !reflect.DeepEqual(r.Result, w) {
		f.t.Fatalf("%q: got %s %+v\nwant %s", args, got, r.Error, want)
	}
}

func (f *fixture) fails(kind string, args ...string) reply {
	f.t.Helper()
	r, _ := f.run(args...)
	if r.OK || r.Error.Kind != kind || r.Error.Message == "" || r.Error.Details == nil {
		f.t.Fatalf("%q: want %s, got %+v", args, kind, r)
	}
	return r
}

func TestGroups(t *testing.T) {
	f := setup(t)
	f.ok(`{"groups":[]}`, "group", "list")
	f.ok(`{"id":1}`, "group", "create", "Work & <play>")
	f.ok(`{"id":2}`, "group", "create", "One-offs")
	f.ok(`{"id":3}`, "group", "create", "API", "--parent", "1")
	f.ok(`{"id":3}`, "group", "rename", "3", "API v2")
	f.ok(`{"id":2}`, "group", "set", "2", "--bookmark-command", "/shingi:bookmark /one-offs")
	f.ok(`{"id":2}`, "group", "move", "2", "--before", "3")
	f.ok(`{"groups":[{"id":1,"name":"Work & <play>","bookmark_command":null,"groups":[
		{"id":2,"name":"One-offs","bookmark_command":"/shingi:bookmark /one-offs","groups":[]},
		{"id":3,"name":"API v2","bookmark_command":null,"groups":[]}]}]}`, "group", "list")
	f.ok(`{"id":2}`, "group", "set", "2", "--clear")
	f.ok(`{"id":3}`, "group", "move", "3", "--top")
	f.ok(`{"id":2}`, "group", "move", "2", "--parent", "3")
	f.ok(`{"id":1}`, "group", "move", "1", "--after", "3")
	f.ok(`{"groups":[{"id":3,"name":"API v2","bookmark_command":null,"groups":[
		{"id":2,"name":"One-offs","bookmark_command":null,"groups":[]}]},
		{"id":1,"name":"Work & <play>","bookmark_command":null,"groups":[]}]}`, "group", "list")

	before, _ := os.ReadFile(f.file("groups.json"))
	f.fails("conflict", "group", "move", "3", "--parent", "2")
	f.fails("not-found", "group", "move", "3", "--parent", "99")
	f.fails("not-found", "group", "rename", "99", "x")
	f.fails("not-found", "group", "create", "x", "--parent", "99")
	f.fails("not-found", "group", "set", "99", "--clear")
	f.fails("invalid-input", "group", "create", " ")
	f.fails("invalid-input", "group", "set", "2", "--bookmark-command", " ")
	if after, _ := os.ReadFile(f.file("groups.json")); !bytes.Equal(before, after) {
		t.Errorf("a refused change was written: %s", after)
	}
}

func TestUsage(t *testing.T) {
	f := setup(t)
	f.ok(`{"id":1}`, "group", "create", "a")
	before, _ := os.ReadFile(f.file("groups.json"))
	for _, args := range [][]string{
		{},
		{"nonsense"},
		{"group"},
		{"group", "nonsense"},
		{"group", "list", "extra"},
		{"group", "create"},
		{"group", "create", "two", "words"},
		{"group", "create", "x", "--parent", "one"},
		{"group", "create", "x", "--parent", "0"},
		{"group", "rename", "one", "x"},
		{"group", "move", "1"},
		{"group", "move", "1", "--top", "--parent", "1"},
		{"group", "move", "1", "--before", "1", "--after", "1"},
		{"group", "move", "1", "--top=false"},
		{"group", "set", "1"},
		{"group", "set", "1", "--clear", "--bookmark-command", "x"},
		{"file", "1"},
		{"file", "1", "--group", "1", "--none"},
		{"file", "--none"},
		{"sessions", "--unfiled", "--group", "1"},
		{"sessions", "--what"},
		{"due"}, {"bookmark", "1"}, {"new"},
	} {
		if r, code := f.run(args...); code != 2 {
			t.Errorf("%q: got %+v", args, r)
		}
	}
	if after, _ := os.ReadFile(f.file("groups.json")); !bytes.Equal(before, after) {
		t.Error("a usage error changed the groups")
	}
	if n := len(f.sesshin.Calls()); n != 1 { // the first create's
		t.Errorf("sesshin was called %d times", n)
	}
}

func TestDelete(t *testing.T) {
	headless := session(6, "ended", in(1))
	headless["headless"] = true
	f := setup(t, session(1, "live", in(1)), session(2, "unknown", in(1)), session(3, "ended", in(1)),
		session(4, "live", in(2)), session(5, "live", map[string]any{}), headless)
	f.put("groups.json", `{"format":1,"next_id":4,"groups":[{"id":1,"name":"API","groups":[]},{"id":2,"name":"B","groups":[{"id":3,"name":"C","groups":[]}]}]}`)
	before, _ := os.ReadFile(f.file("groups.json"))

	r := f.fails("needs-confirmation", "group", "delete", "1")
	if r.Error.Details["live"] != 2.0 || r.Error.Details["ended"] != 1.0 {
		t.Errorf("counts: %v", r.Error.Details)
	}
	if !strings.Contains(r.Error.Message, "2 live and 1 ended") || !strings.Contains(r.Error.Message, "--yes") {
		t.Errorf("message: %s", r.Error.Message)
	}
	f.fails("conflict", "group", "delete", "2", "--yes")
	f.fails("not-found", "group", "delete", "99", "--yes")
	f.sesshin.Misbehave("fail")
	f.fails("sesshin", "group", "delete", "1", "--yes")
	f.sesshin.Misbehave("")
	if after, _ := os.ReadFile(f.file("groups.json")); !bytes.Equal(before, after) {
		t.Fatal("a refused delete was written")
	}

	f.ok(`{"deleted":1,"live":2,"ended":1}`, "group", "delete", "1", "--yes")
	for _, call := range f.sesshin.Calls() {
		if call[0] == "update" {
			t.Errorf("a delete changed a session: %q", call)
		}
	}
	if got := f.ids("--unfiled", "--all"); got != "1 2 3 5" {
		t.Errorf("unfiled after the delete: %s", got)
	}
}

func TestIDsAfterTheFileIsLost(t *testing.T) {
	headless := session(3, "ended", in(9))
	headless["headless"] = true
	f := setup(t, session(1, "live", in(4)), session(2, "ended", in(7)), headless, session(4, "live", in("50")),
		session(5, "live", in(int64(9223372036854775807))))
	f.sesshin.Misbehave("fail")
	f.fails("sesshin", "group", "create", "a")
	if _, err := os.Stat(f.file("groups.json")); err == nil {
		t.Fatal("a file was made without asking sesshin")
	}
	f.sesshin.Misbehave("")
	f.ok(`{"id":10}`, "group", "create", "a")
	f.sesshin.Misbehave("fail") // not needed again
	f.ok(`{"id":11}`, "group", "create", "b")
}

func (f *fixture) ids(args ...string) string {
	f.t.Helper()
	r, _ := f.run(append([]string{"sessions"}, args...)...)
	if !r.OK {
		f.t.Fatalf("%q: %+v", args, r.Error)
	}
	var ids []string
	for _, s := range r.Result.(map[string]any)["sessions"].([]any) {
		n, _ := json.Marshal(s.(map[string]any)["id"])
		ids = append(ids, string(n))
	}
	return strings.Join(ids, " ")
}

func TestSessions(t *testing.T) {
	headless := session(9, "live", in(1))
	headless["headless"] = true
	f := setup(t, session(1, "live", in(1)), session(2, "unknown", in(2)), session(3, "ended", in(1)), session(4, "live", in(nil)),
		session(5, "live", map[string]any{"ticket": "a"}), session(6, "live", nil), session(7, "live", in(99)), session(8, "ended", nil), headless)
	f.put("groups.json", `{"format":1,"next_id":3,"groups":[{"id":1,"name":"A","groups":[{"id":2,"name":"B","groups":[]}]}]}`)

	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "1 2 4 5 6 7"},
		{[]string{"--all"}, "1 2 3 4 5 6 7 8"},
		{[]string{"--unfiled"}, "4 5 6 7"},
		{[]string{"--unfiled", "--all"}, "4 5 6 7 8"},
		{[]string{"--group", "1"}, "1"},
		{[]string{"--group", "1", "--all"}, "1 3"},
		{[]string{"--group", "2"}, "2"},
	} {
		if got := f.ids(c.args...); got != c.want {
			t.Errorf("%q: got %s, want %s", c.args, got, c.want)
		}
	}
	f.fails("not-found", "sessions", "--group", "99")

	r, _ := f.run("sessions")
	got := map[float64][3]any{}
	for _, s := range r.Result.(map[string]any)["sessions"].([]any) {
		s := s.(map[string]any)
		got[s["id"].(float64)] = [3]any{s["group"], s["filing"], s["can_file"]}
	}
	want := map[float64][3]any{
		1: {1.0, "filed", true},
		2: {2.0, "filed", true},
		4: {nil, "none", true},
		5: {nil, "never", true},
		6: {nil, "never", false},
		7: {nil, "missing-group", true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestFile(t *testing.T) {
	pending := session(3, "live", nil)
	pending["_file"] = "pending"
	f := setup(t, session(1, "live", map[string]any{"ticket": "auth-3", "n": 1}), session(2, "ended", in(1)), pending)
	f.env = append(f.env, "FAKE_SESSHIN_SELF=1")
	f.put("groups.json", `{"format":1,"next_id":3,"groups":[{"id":1,"name":"A","groups":[]},{"id":2,"name":"B","groups":[]}]}`)

	f.ok(`{"id":1,"session_id":"00000001-0000-4000-8000-000000000000","name":"s1","group":2}`, "file", "self", "--group", "2")
	if got := f.sesshin.Extra(1); got != `{"jikido":{"group":2},"n":1,"ticket":"auth-3"}` {
		t.Errorf("extra: %s", got)
	}
	f.ok(`{"id":2,"session_id":"00000002-0000-4000-8000-000000000000","name":"s2","group":null}`, "file", "2", "--none")
	if got := f.sesshin.Extra(2); got != `{"jikido":{"group":null},"ticket":"auth-3"}` {
		t.Errorf("extra: %s", got)
	}
	want := [][]string{
		{"update", "self", "--extra-merge", `{"jikido":{"group":2}}`},
		{"update", "2", "--extra-merge", `{"jikido":{"group":null}}`},
	}
	if got := f.sesshin.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls: %q", got)
	}

	f.fails("not-found", "file", "1", "--group", "99")
	if n := len(f.sesshin.Calls()); n != 2 {
		t.Error("filing into a group that doesn't exist reached sesshin")
	}
	f.fails("not-found", "file", "77", "--none")
	if r := f.fails("conflict", "file", "3", "--group", "1"); !strings.Contains(r.Error.Message, "can't be filed yet") {
		t.Errorf("message: %s", r.Error.Message)
	}
}

func TestSessionThatLooksLikeAnOption(t *testing.T) {
	f := setup(t)
	f.fails("invalid-input", "file", "--none", "--", "--extra-replace-all")
	if n := len(f.sesshin.Calls()); n != 0 {
		t.Error("an option was passed to sesshin as a session")
	}
}

func TestCorruptGroupsStopEverything(t *testing.T) {
	f := setup(t, session(1, "live", in(1)))
	text := `{"format":1,"next_id":2,"gro`
	f.put("groups.json", text)
	for _, args := range [][]string{
		{"group", "list"}, {"group", "create", "x"}, {"group", "rename", "1", "x"}, {"group", "move", "1", "--top"},
		{"group", "delete", "1", "--yes"}, {"group", "set", "1", "--clear"}, {"sessions"}, {"file", "1", "--group", "1"},
	} {
		if r := f.fails("corrupt", args...); !strings.Contains(r.Error.Message, "groups.json") {
			t.Errorf("%q: %s", args, r.Error.Message)
		}
	}
	if got, _ := os.ReadFile(f.file("groups.json")); string(got) != text {
		t.Errorf("the file changed: %s", got)
	}
}

func TestConfig(t *testing.T) {
	f := setup(t, session(1, "live", nil))
	f.env = append(f.sesshin.Env(), "HOME="+f.home, "PATH=/nowhere")
	f.fails("program-missing", "sessions")
	f.put("config.toml", `extra_path = ["`+filepath.Dir(testenv.FakeSesshin)+`"]`)
	if got := f.ids(); got != "1" {
		t.Errorf("extra_path: %s", got)
	}
	f.put("config.toml", "colour = 'red'\nsesshin = \""+testenv.FakeSesshin+`"`)
	r, _ := f.run("sessions")
	if !r.OK || len(r.Warnings) != 1 || r.Warnings[0].Kind != "unknown-setting" {
		t.Errorf("got %+v", r)
	}
	f.put("config.toml", "lead_secs = ")
	f.fails("corrupt", "group", "list")
}

func TestNoHome(t *testing.T) {
	f := setup(t)
	f.env = []string{"PATH=/nowhere"}
	f.fails("environment", "group", "list")
}

func TestHelpIsText(t *testing.T) {
	var out bytes.Buffer
	app := &App{Env: []string{"HOME=/nowhere"}, GOOS: "linux", Clock: clock.System{}, Stdout: &out}
	if code := app.Run([]string{"group", "move", "--help"}); code != 0 || !strings.Contains(out.String(), "--before") {
		t.Errorf("exit %d: %s", code, out.String())
	}
}
