package groups

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/phansen314/jikido/internal/clock"
	"github.com/phansen314/jikido/internal/fault"
)

// Store is the groups file. Several jikido processes may use it at once.
type Store struct {
	File  string
	Lock  string // a file of its own, since each write replaces File
	Clock clock.Clock
	Wait  time.Duration // how long to wait for the lock
}

// Load reads the groups. No file means no groups yet. It takes no lock: a write
// replaces the file whole, so a reader sees the old groups or the new.
func (s *Store) Load() (*Tree, error) {
	t, _, err := s.load()
	if err == nil && t == nil {
		t = newTree(1)
	}
	return t, err
}

// load gives a nil tree when there's no file, and the file's permissions.
func (s *Store) load() (*Tree, fs.FileMode, error) {
	info, err := os.Stat(s.File)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(s.File); err == nil {
			return nil, 0, fault.New("io", fault.Details{"path": s.File}, "%s is a link to a file that doesn't exist", s.File)
		}
		return nil, 0o644, nil
	}
	if err != nil {
		return nil, 0, fault.IO(s.File, err)
	}
	data, err := os.ReadFile(s.File)
	if err != nil {
		return nil, 0, fault.IO(s.File, err)
	}
	t, err := parse(data)
	if err != nil {
		var e *fault.Error
		errors.As(err, &e)
		e.Details["path"] = s.File
		e.Message = "can't read the groups in " + s.File + ", and left it as it is: " + e.Message
		return nil, 0, e
	}
	return t, info.Mode().Perm(), nil
}

// Change applies fn to the groups as they are now and writes the result, with
// no other jikido process changing them meanwhile. When fn fails, nothing is
// written. firstID is asked only when there's no file yet.
func (s *Store) Change(firstID func() (int64, error), fn func(*Tree) error) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()

	t, mode, err := s.load()
	if err != nil {
		return err
	}
	if t == nil {
		id, err := firstID()
		if err != nil {
			return err
		}
		t = newTree(id)
	}
	if err := fn(t); err != nil {
		return err
	}
	return s.write(t, mode)
}

func (s *Store) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.Lock), 0o755); err != nil {
		return nil, fault.IO(s.Lock, err)
	}
	f, err := os.OpenFile(s.Lock, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fault.IO(s.Lock, err)
	}
	deadline := s.Clock.Now().Add(s.Wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil // closing the file lets go of the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fault.IO(s.Lock, err)
		}
		if !s.Clock.Now().Before(deadline) {
			f.Close()
			return nil, fault.New("busy", nil, "another jikido process has been changing the groups for %v: try again", s.Wait)
		}
		s.Clock.Sleep(10 * time.Millisecond)
	}
}

// write replaces the file in one step, so that no reader or crash ever finds
// half of it. When the file is a link, it replaces what the link points to.
func (s *Store) write(t *Tree, mode fs.FileMode) error {
	file := s.File
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fault.IO(file, err)
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fault.IO(dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".groups-*.tmp")
	if err != nil {
		return fault.IO(dir, err)
	}
	defer os.Remove(tmp.Name()) // does nothing once it's renamed
	_, err = tmp.Write(append(data, '\n'))
	err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close())
	if err != nil {
		return fault.IO(tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return fault.IO(file, err)
	}
	return nil
}
