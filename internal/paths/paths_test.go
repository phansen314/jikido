package paths

import "testing"

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		name, goos    string
		env           map[string]string
		config, state string
	}{
		{"linux defaults", "linux", map[string]string{"HOME": "/h"}, "/h/.config/jikido", "/h/.local/state/jikido"},
		{"linux xdg", "linux", map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "/c", "XDG_STATE_HOME": "/s"}, "/c/jikido", "/s/jikido"},
		{"linux relative xdg is ignored", "linux", map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "c", "XDG_STATE_HOME": "./s"}, "/h/.config/jikido", "/h/.local/state/jikido"},
		{"macos ignores xdg", "darwin", map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "/c", "XDG_STATE_HOME": "/s"}, "/h/Library/Application Support/jikido", "/h/Library/Application Support/jikido"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Resolve(c.goos, func(k string) string { return c.env[k] })
			if err != nil || got.Config != c.config || got.State != c.state {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestResolveNeedsHome(t *testing.T) {
	for _, home := range []string{"", "relative"} {
		if _, err := Resolve("linux", func(k string) string { return map[string]string{"HOME": home}[k] }); err == nil {
			t.Errorf("HOME=%q: no error", home)
		}
	}
}
