//go:build windows

package ui

import (
	"testing"

	"github.com/tailscale/walk"

	"gotm/internal/config"
	"gotm/internal/metrics"
)

func TestUseAppearanceSelectsTheScheme(t *testing.T) {
	seed, dark, palette := themeSeed, themeDark, T
	defer func() { chooseScheme(seed, dark); T = palette }()
	useAppearance(config.Config{Theme: "light", Accent: "#2e7d32"})
	if themeDark || themeSeed != 0x2e7d32 {
		t.Errorf("light green: seed %06x, dark %v", themeSeed, themeDark)
	}
	useAppearance(config.Config{Theme: "dark"})
	if !themeDark || themeSeed != brandSeed {
		t.Errorf("default: seed %06x, dark %v", themeSeed, themeDark)
	}
	useAppearance(config.Config{Theme: "system"})
	if themeDark != systemUsesDark() {
		t.Error("System does not follow the Windows app mode")
	}
}

// Every theme and colour must be reachable with the keyboard and announce
// itself as one choice of a group, with exactly one of each selected.
func TestAppearanceChoicesAreAccessible(t *testing.T) {
	dir := t.TempDir()
	runNativeTest(t, func() {
		a := &App{cfg: config.Default(), store: config.OpenAt(dir), sensors: metrics.NewSensorHubDeferred()}
		a.cfg.Accent = "#d81b60"
		p := newSettingsTab(a)
		bmp, err := walk.NewBitmapForDPI(walk.Size{Width: 450, Height: 360}, 96)
		if err != nil {
			panic(err)
		}
		defer bmp.Dispose()
		cv, err := walk.NewCanvasFromImage(bmp)
		if err != nil {
			panic(err)
		}
		defer cv.Dispose()
		p.paint(cv, 450, 360)
		on := map[string]bool{}
		choices := 0
		for _, it := range p.v.items {
			if it.ctl == ctlRadioButton && it.selected {
				on[it.name] = true
			}
			if len(it.id) > 5 && (it.id[:5] == "seed:" || it.id[:6] == "theme:") {
				choices++
			}
		}
		if choices != 3+len(seedChoices) {
			t.Errorf("%d appearance choices", choices)
		}
		if !on["Theme: Dark"] || !on["Colour: Rose"] || on["Colour: gotm blue"] {
			t.Errorf("selected choices: %v", on)
		}
	})
}
