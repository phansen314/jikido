package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func write(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaults(t *testing.T) {
	want := Config{
		BookmarkCommand:  "/shingi:bookmark",
		LeadSecs:         90,
		MinRecacheTokens: 50000,
		Notifications:    true,
		Sesshin:          "sesshin",
	}
	for name, path := range map[string]string{
		"missing file": filepath.Join(t.TempDir(), "config.toml"),
		"empty file":   write(t, "# nothing set\n"),
	} {
		got, warnings, err := Load(path)
		if err != nil || len(warnings) != 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v, %v", name, got, warnings, err)
		}
	}
}

func TestEverySetting(t *testing.T) {
	got, warnings, err := Load(write(t, `
bookmark_command = "/b"
bookmarks_command = "/x/bookmarks.sh"
lead_secs = 30
min_recache_tokens = 0
notifications = false
sesshin = "/opt/sesshin"
extra_path = ["/a", "/b c"]
`))
	want := Config{"/b", "/x/bookmarks.sh", 30, 0, false, "/opt/sesshin", []string{"/a", "/b c"}}
	if err != nil || len(warnings) != 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v, %v", got, warnings, err)
	}
}

func TestUnknownSettingOnlyWarns(t *testing.T) {
	got, warnings, err := Load(write(t, "lead_sec = 30\n"))
	if err != nil || got.LeadSecs != 90 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if len(warnings) != 1 || warnings[0].Kind != "unknown-setting" || !strings.Contains(warnings[0].Message, "lead_sec") {
		t.Errorf("warnings: %+v", warnings)
	}
}

func TestDamagedFileStops(t *testing.T) {
	for name, text := range map[string]string{
		"not TOML":            "lead_secs = = 3",
		"wrong type":          `lead_secs = "soon"`,
		"negative":            "lead_secs = -1",
		"relative extra_path": `extra_path = ["bin"]`,
		"home shorthand":      `sesshin = "~/bin/sesshin"`,
		"empty sesshin":       `sesshin = ""`,
	} {
		_, _, err := Load(write(t, text))
		if fault.Kind(err) != "corrupt" {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
