// Package config reads jikido's settings, which the user edits by hand.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/phansen314/jikido/internal/fault"
)

type Config struct {
	BookmarkCommand  string   `toml:"bookmark_command"`
	BookmarksCommand string   `toml:"bookmarks_command"` // "" is unset
	LeadSecs         int      `toml:"lead_secs"`
	MinRecacheTokens int      `toml:"min_recache_tokens"`
	Notifications    bool     `toml:"notifications"`
	Sesshin          string   `toml:"sesshin"`    // a name to find on PATH, or an absolute path
	ExtraPath        []string `toml:"extra_path"` // searched before PATH
}

// Load reads the settings at path. A missing file means the defaults, and an
// unknown setting is only a warning.
func Load(path string) (Config, []fault.Warning, error) {
	c := Config{
		BookmarkCommand:  "/shingi:bookmark",
		LeadSecs:         90,
		MinRecacheTokens: 50000,
		Notifications:    true,
		Sesshin:          "sesshin",
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil, nil
	}
	if err != nil {
		return Config{}, nil, fault.IO(path, err)
	}
	meta, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, nil, corrupt(path, err.Error())
	}
	if problem := c.problem(); problem != "" {
		return Config{}, nil, corrupt(path, problem)
	}
	var warnings []fault.Warning
	for _, key := range meta.Undecoded() {
		warnings = append(warnings, fault.Warning{
			Kind:    "unknown-setting",
			Message: path + " has a setting jikido doesn't know: " + key.String(),
		})
	}
	return c, warnings, nil
}

func (c Config) problem() string {
	switch {
	case c.LeadSecs < 0:
		return "lead_secs is negative"
	case c.MinRecacheTokens < 0:
		return "min_recache_tokens is negative"
	case c.Sesshin == "", strings.Contains(c.Sesshin, "/") && !filepath.IsAbs(c.Sesshin):
		return "sesshin must be a program's name or its absolute path"
	}
	for _, dir := range c.ExtraPath {
		if !filepath.IsAbs(dir) {
			return "extra_path has " + dir + ", which isn't an absolute path"
		}
	}
	return ""
}

func corrupt(path, detail string) *fault.Error {
	return fault.New("corrupt", fault.Details{"path": path, "detail": detail}, "can't read the settings in %s: %s", path, detail)
}
