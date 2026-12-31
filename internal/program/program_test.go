package program

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/phansen314/jikido/internal/fault"
)

// The test binary doubles as the program that is run.
func TestMain(m *testing.M) {
	switch os.Getenv("PROGRAM_TEST") {
	case "args":
		os.Stdout.WriteString(strings.Join(os.Args[1:], "\x00"))
		os.Exit(3)
	case "big":
		os.Stdout.WriteString(strings.Repeat("o", 1<<20))
		os.Stderr.WriteString(strings.Repeat("e", 1<<20))
		os.Exit(0)
	case "slow":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func self(t *testing.T, mode string) Command {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Command{Name: exe, Env: []string{"PROGRAM_TEST=" + mode}, Timeout: 10 * time.Second}
}

func TestArgumentsArriveUnchanged(t *testing.T) {
	c := self(t, "args")
	c.Args = []string{"two words", `"quoted" 'too'`, "$HOME `id` ; |", "", "é\n"}
	out, err := Run(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(string(out.Stdout), "\x00"); !reflect.DeepEqual(got, c.Args) {
		t.Errorf("got %q", got)
	}
	if out.Exit != 3 {
		t.Errorf("exit %d", out.Exit)
	}
}

func TestMuchOutputDoesNotHang(t *testing.T) {
	out, err := Run(self(t, "big"))
	if err != nil || len(out.Stdout) != 1<<20 {
		t.Errorf("got %d bytes, %v", len(out.Stdout), err)
	}
}

func TestSlowProgramTimesOut(t *testing.T) {
	c := self(t, "slow")
	c.Timeout = 100 * time.Millisecond
	start := time.Now()
	_, err := Run(c)
	if fault.Kind(err) != "timeout" || !strings.Contains(err.Error(), "outcome is unknown") {
		t.Errorf("got %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestMissingProgram(t *testing.T) {
	for _, name := range []string{"no-such-program", "/no/such/program"} {
		if _, err := Run(Command{Name: name, Env: []string{"PATH=/nowhere"}, Timeout: time.Second}); fault.Kind(err) != "program-missing" {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestExtraPath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(exe, filepath.Join(dir, "found-me")); err != nil {
		t.Fatal(err)
	}
	c := Command{Name: "found-me", Env: []string{"PATH=/nowhere", "PROGRAM_TEST=args"}, Timeout: 10 * time.Second}
	if _, err := Run(c); fault.Kind(err) != "program-missing" {
		t.Errorf("without extra path: %v", err)
	}
	c.ExtraPath = []string{dir}
	if _, err := Run(c); err != nil {
		t.Errorf("with extra path: %v", err)
	}
	if got := withPath(c.Env, c.ExtraPath); !reflect.DeepEqual(got, []string{"PROGRAM_TEST=args", "PATH=" + dir + ":/nowhere"}) {
		t.Errorf("the program's own PATH: %q", got)
	}
}
