package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppearanceSettings(t *testing.T) {
	for _, c := range []struct {
		json, theme, accent string
	}{
		{`{}`, "dark", ""},
		{`{"theme":"light","accent":"#2e7d32"}`, "light", "#2e7d32"},
		{`{"theme":"system"}`, "system", ""},
		{`{"theme":"neon","accent":"red"}`, "dark", ""},
		{`{"theme":"dark","accent":"#12345g"}`, "dark", ""},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(c.json), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := OpenAt(dir).Get(); got.Theme != c.theme || got.Accent != c.accent {
			t.Errorf("%s: theme %q accent %q, want %q %q", c.json, got.Theme, got.Accent, c.theme, c.accent)
		}
	}
	if rgb, ok := (Config{Accent: "#2152e5"}).AccentRGB(); !ok || rgb != 0x2152e5 {
		t.Errorf("AccentRGB = %06x, %v", rgb, ok)
	}
}
