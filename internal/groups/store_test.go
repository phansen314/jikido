package groups

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/phansen314/jikido/internal/clock"
	"github.com/phansen314/jikido/internal/fault"
	"github.com/phansen314/jikido/internal/testenv"
)

// The test binary doubles as other jikido processes using the same file.
func TestMain(m *testing.M) {
	if dir := os.Getenv("STORE_TEST_DIR"); dir != "" {
		s := storeIn(dir)
		if os.Getenv("STORE_TEST_HOLD") != "" {
			s.Change(first(1), func(*Tree) error {
				os.Stdout.WriteString("held\n")
				time.Sleep(time.Minute)
				return nil
			})
			os.Exit(1)
		}
		n, _ := strconv.Atoi(os.Getenv("STORE_TEST_ADD"))
		for range n {
			if err := s.Change(first(1), func(t *Tree) error { _, err := t.Create("g", 0); return err }); err != nil {
				os.Stderr.WriteString(err.Error())
				os.Exit(1)
			}
		}
		os.Exit(0)
	}
	testenv.Main(m)
}

func first(id int64) func() (int64, error) { return func() (int64, error) { return id, nil } }

func storeIn(dir string) *Store {
	return &Store{
		File:  filepath.Join(dir, "config", "groups.json"),
		Lock:  filepath.Join(dir, "state", "lock"),
		Clock: clock.System{},
		Wait:  30 * time.Second,
	}
}

func other(t *testing.T, dir string, env ...string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(exe)
	c.Env = append(env, "STORE_TEST_DIR="+dir)
	c.Stderr = os.Stderr
	return c
}

func put(t *testing.T, s *Store, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(s.File), 0o755)
	if err := os.WriteFile(s.File, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func create(name string) func(*Tree) error {
	return func(t *Tree) error { _, err := t.Create(name, 0); return err }
}

func TestMissingFileIsNoGroups(t *testing.T) {
	s := storeIn(t.TempDir())
	tree, err := s.Load()
	if err != nil || len(tree.Groups) != 0 {
		t.Fatalf("got %+v, %v", tree, err)
	}
	if _, err := os.Stat(filepath.Dir(s.File)); !errors.Is(err, os.ErrNotExist) {
		t.Error("reading made the directory")
	}
}

func TestFirstID(t *testing.T) {
	s := storeIn(t.TempDir())
	if err := s.Change(first(42), create("a")); err != nil {
		t.Fatal(err)
	}
	never := func() (int64, error) { t.Error("asked for a first ID though the file exists"); return 1, nil }
	if err := s.Change(never, create("b")); err != nil {
		t.Fatal(err)
	}
	tree, _ := s.Load()
	if shape(tree.Groups) != "[42,43]" || tree.NextID != 44 {
		t.Errorf("got %s, next %d", shape(tree.Groups), tree.NextID)
	}

	fresh := storeIn(t.TempDir())
	boom := errors.New("boom")
	if err := fresh.Change(func() (int64, error) { return 0, boom }, create("a")); !errors.Is(err, boom) {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(fresh.File); !errors.Is(err, os.ErrNotExist) {
		t.Error("a file was made without a first ID")
	}
}

func TestFailedChangeWritesNothing(t *testing.T) {
	s := storeIn(t.TempDir())
	text := `{"format":1, "next_id":2, "groups":[{"id":1,"name":"a","groups":[]}]}`
	put(t, s, text)
	s.Change(first(1), func(tree *Tree) error { tree.Rename(1, "b"); return errors.New("no") })
	if got, _ := os.ReadFile(s.File); string(got) != text {
		t.Errorf("got %s", got)
	}
}

func TestCorruptFileStopsAndIsLeftAlone(t *testing.T) {
	s := storeIn(t.TempDir())
	text := `{"format":1,"next_id":2,"groups":[{"id":1,`
	put(t, s, text)
	if _, err := s.Load(); fault.Kind(err) != "corrupt" {
		t.Errorf("load: %v", err)
	}
	if err := s.Change(first(1), create("a")); fault.Kind(err) != "corrupt" {
		t.Errorf("change: %v", err)
	}
	if got, _ := os.ReadFile(s.File); string(got) != text {
		t.Errorf("the file changed: %s", got)
	}
}

func TestSymlinkIsKept(t *testing.T) {
	s := storeIn(t.TempDir())
	put(t, s, `{"format":1,"next_id":1,"groups":[]}`)
	real := filepath.Join(t.TempDir(), "dotfiles.json")
	if err := os.Rename(s.File, real); err != nil {
		t.Fatal(err)
	}
	os.Symlink(real, s.File)
	if err := s.Change(first(1), create("a")); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(s.File); err != nil || target != real {
		t.Errorf("the link is gone: %q, %v", target, err)
	}
	info, _ := os.Stat(real)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("permissions became %v", info.Mode())
	}
	if tree, err := s.Load(); err != nil || len(tree.Groups) != 1 {
		t.Errorf("got %+v, %v", tree, err)
	}

	os.Remove(real)
	if _, err := s.Load(); fault.Kind(err) != "io" {
		t.Errorf("a link to nothing: %v", err)
	}
	if err := s.Change(first(1), create("a")); fault.Kind(err) != "io" {
		t.Errorf("a change through a link to nothing: %v", err)
	}
}

func TestUnwritableDirectory(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	s := storeIn(t.TempDir())
	text := `{"format":1,"next_id":1,"groups":[]}`
	put(t, s, text)
	dir := filepath.Dir(s.File)
	os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	if err := s.Change(first(1), create("a")); fault.Kind(err) != "io" {
		t.Errorf("got %v", err)
	}
	if got, _ := os.ReadFile(s.File); string(got) != text {
		t.Errorf("the file changed: %s", got)
	}
}

func TestSeveralProcessesAtOnce(t *testing.T) {
	dir := t.TempDir()
	var procs []*exec.Cmd
	for range 6 {
		c := other(t, dir, "STORE_TEST_ADD=25")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		procs = append(procs, c)
	}
	for _, c := range procs {
		if err := c.Wait(); err != nil {
			t.Error(err)
		}
	}
	tree, err := storeIn(dir).Load() // Load also refuses a repeated ID
	if err != nil || len(tree.Groups) != 150 || tree.NextID != 151 {
		t.Fatalf("got %d groups, next %d, %v", len(tree.Groups), tree.NextID, err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "config")); len(left) != 1 {
		t.Errorf("files left behind: %v", left)
	}
}

func TestHeldLockIsBusyUntilItsHolderDies(t *testing.T) {
	dir := t.TempDir()
	holder := other(t, dir, "STORE_TEST_HOLD=1")
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("got %q, %v", line, err)
	}

	s := storeIn(dir)
	fake := clock.NewFake(time.Unix(0, 0))
	s.Clock, s.Wait = fake, 5*time.Second
	if err := s.Change(first(1), create("a")); fault.Kind(err) != "busy" {
		t.Errorf("while held: %v", err)
	}
	if waited := fake.Now().Sub(time.Unix(0, 0)); waited < 5*time.Second || waited > 6*time.Second {
		t.Errorf("waited %v", waited)
	}

	holder.Process.Kill()
	holder.Wait()
	if err := s.Change(first(1), create("a")); err != nil {
		t.Errorf("after the holder died: %v", err)
	}
}
