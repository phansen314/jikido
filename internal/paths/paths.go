// Package paths says where jikido's files go.
package paths

import (
	"path/filepath"

	"github.com/phansen314/jikido/internal/fault"
)

// Dirs are jikido's own directories. On macOS both are the same one.
type Dirs struct {
	Config string
	State  string
}

// Resolve finds them for an operating system (a GOOS) and an environment.
func Resolve(goos string, getenv func(string) string) (Dirs, error) {
	home := getenv("HOME")
	if !filepath.IsAbs(home) {
		return Dirs{}, fault.New("environment", fault.Details{"variable": "HOME"}, "HOME isn't set to an absolute path")
	}
	if goos == "darwin" {
		dir := filepath.Join(home, "Library", "Application Support", "jikido")
		return Dirs{Config: dir, State: dir}, nil
	}
	// The XDG specification says to ignore a relative path.
	base := func(variable, fallback string) string {
		if dir := getenv(variable); filepath.IsAbs(dir) {
			return dir
		}
		return filepath.Join(home, fallback)
	}
	return Dirs{
		Config: filepath.Join(base("XDG_CONFIG_HOME", ".config"), "jikido"),
		State:  filepath.Join(base("XDG_STATE_HOME", ".local/state"), "jikido"),
	}, nil
}
