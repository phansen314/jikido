package sesshin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func client(s *testenv.Sesshin) *Client {
	return &Client{Program: testenv.FakeSesshin, Env: s.Env(), Timeout: 10 * time.Second}
}

func TestFilingOf(t *testing.T) {
	exists := func(id int64) bool { return id == 41 }
	for _, c := range []struct {
		extra  string
		group  int64
		filing Filing
	}{
		{`{"jikido":{"group":41},"ticket":"a"}`, 41, Filed},
		{`{"jikido":{"group":42}}`, 0, MissingGroup},
		{`{"jikido":{"group":null}}`, 0, None},
		{`{"ticket":"a"}`, 0, Never},
		{`{}`, 0, Never},
		{`null`, 0, Never},
		{`{"jikido":null}`, 0, Invalid},
		{`{"jikido":{}}`, 0, Invalid},
		{`{"jikido":"41"}`, 0, Invalid},
		{`{"jikido":[41]}`, 0, Invalid},
		{`{"jikido":{"group":"41"}}`, 0, Invalid},
		{`{"jikido":{"group":4.5}}`, 0, Invalid},
		{`{"jikido":{"group":-1}}`, 0, Invalid},
		{`{"jikido":{"group":1e99}}`, 0, Invalid},
		{`{"jikido":{"group":9223372036854775807}}`, 0, Invalid},
	} {
		var s Session
		if err := json.Unmarshal([]byte(`{"extra":`+c.extra+`}`), &s); err != nil {
			t.Fatal(err)
		}
		if group, filing := s.Filing(exists); group != c.group || filing != c.filing {
			t.Errorf("%s: got %d, %s", c.extra, group, filing)
		}
		if s.CanFile() != (c.extra != "null") {
			t.Errorf("%s: CanFile is %v", c.extra, s.CanFile())
		}
	}
}

func TestUnknownValues(t *testing.T) {
	fake := testenv.NewSesshin(t,
		map[string]any{"id": 1, "session_id": "u1", "liveness": "live", "attention": "levitating", "new_field": 1,
			"prompt_cache": map[string]any{"state": "lukewarm", "other": true}},
		map[string]any{"id": nil, "session_id": "u2", "liveness": "undead", "attention": nil, "prompt_cache": nil},
		map[string]any{"id": 3, "session_id": "u3", "liveness": "live", "attention": "your_turn",
			"prompt_cache": map[string]any{"state": "warm", "expires_at": "2027-01-01T00:00:00Z", "recache_tokens": 7}},
	)
	got, _, err := client(fake).List(true, false)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if *got[0].Attention != "unknown" || got[0].PromptCache.State != "unknown" {
		t.Errorf("got %+v", got[0])
	}
	if got[1].ID != nil || got[1].Liveness != "unknown" || got[1].Attention != nil || got[1].PromptCache != nil {
		t.Errorf("got %+v", got[1])
	}
	if *got[2].Attention != "your_turn" || got[2].PromptCache.State != "warm" || *got[2].PromptCache.RecacheTokens != 7 {
		t.Errorf("got %+v", got[2])
	}
}

func TestMuchOutput(t *testing.T) {
	fake := testenv.NewSesshin(t, map[string]any{"id": 1, "session_id": "u1", "liveness": "live"})
	fake.Misbehave("big")
	if got, _, err := client(fake).List(false, false); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestFailures(t *testing.T) {
	for _, c := range []struct{ mode, kind, says string }{
		{"garbage", "sesshin", "isn't what jikido expects"},
		{"fail", "sesshin", "told to fail"},
		{"crash", "sesshin", "outcome is unknown"},
		{"slow", "timeout", "outcome is unknown"},
	} {
		fake := testenv.NewSesshin(t)
		fake.Misbehave(c.mode)
		cl := client(fake)
		if c.mode == "slow" {
			cl.Timeout = 100 * time.Millisecond
		}
		if _, _, err := cl.List(false, false); fault.Kind(err) != c.kind || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v", c.mode, err)
		}
	}
	missing := &Client{Program: "/no/such/sesshin", Timeout: time.Second}
	if _, _, err := missing.List(false, false); fault.Kind(err) != "program-missing" {
		t.Errorf("missing: got %v", err)
	}
}

func TestWarningsArePassedOn(t *testing.T) {
	script := filepath.Join(t.TempDir(), "sesshin")
	text := "#!/bin/sh\necho '" + `{"ok":true,"result":{"sessions":[]},"warnings":[{"kind":"unusable-file","message":"bad file","x":1}]}` + "'\n"
	if err := os.WriteFile(script, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	_, warnings, err := (&Client{Program: script, Timeout: 10 * time.Second}).List(false, false)
	if err != nil || len(warnings) != 1 || warnings[0].Kind != "sesshin" || !strings.Contains(warnings[0].Message, "bad file") {
		t.Errorf("got %+v, %v", warnings, err)
	}
}

func TestCannotFile(t *testing.T) {
	for _, why := range []string{"missing", "unusable", "other-format", "pending"} {
		fake := testenv.NewSesshin(t, map[string]any{"id": nil, "session_id": "u1", "extra": nil, "_file": why})
		_, _, err := client(fake).File("u1", 3)
		if fault.Kind(err) != "conflict" || !strings.Contains(err.Error(), "can't be filed yet") || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: got %v", why, err)
			continue
		}
		if d := err.(*fault.Error).Details; d["rule"] != "cannot-file-yet" || d["file"] != why {
			t.Errorf("%s: details %v", why, d)
		}
	}
}
