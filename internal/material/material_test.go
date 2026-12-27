package material

import (
	"math"
	"testing"
)

// Reference values from material-color-utilities' own hct_test.
func TestHCTMatchesReference(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RGB
		want HCT
	}{
		{"red", 0xff0000, HCT{27.408, 113.358, 53.24}},
		{"green", 0x00ff00, HCT{142.139, 108.410, 87.737}},
		{"blue", 0x0000ff, HCT{282.788, 87.230, 32.302}},
		{"white", 0xffffff, HCT{209.492, 2.869, 100}},
	} {
		got := FromRGB(c.in)
		if math.Abs(got.Hue-c.want.Hue) > 0.01 || math.Abs(got.Chroma-c.want.Chroma) > 0.01 || math.Abs(got.Tone-c.want.Tone) > 0.01 {
			t.Errorf("%s = %+v, want %+v", c.name, got, c.want)
		}
	}
	for name, got := range map[string][2]float64{
		"n": {std.n, 0.184}, "aw": {std.aw, 29.981}, "nbb": {std.nbb, 1.017}, "fl": {std.fl, 0.388}, "z": {std.z, 1.909},
		"rgbD0": {std.d[0], 1.021}, "rgbD1": {std.d[1], 0.986}, "rgbD2": {std.d[2], 0.934},
	} {
		if math.Abs(got[0]-got[1]) > 0.0006 {
			t.Errorf("viewing condition %s = %.4f, want %.3f", name, got[0], got[1])
		}
	}
	// Blue cannot keep its chroma at tone 90: the reference clips it to 19.144.
	clipped := FromRGB(HCT{282.788, 87.230, 90}.RGB())
	if math.Abs(clipped.Chroma-19.144) > 0.8 || math.Abs(clipped.Tone-90.035) > 0.3 {
		t.Errorf("blue at tone 90 = %+v, want chroma 19.144 and tone 90.035", clipped)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, c := range []RGB{0xff0000, 0x00ff00, 0x0000ff, 0x2152e5, 0x6750a4, 0x386a20, 0x808080, 0x010203} {
		got := FromRGB(c).RGB()
		for shift := 0; shift < 24; shift += 8 {
			if d := int(got>>shift&255) - int(c>>shift&255); d < -1 || d > 1 {
				t.Errorf("%06x came back as %06x", c, got)
				break
			}
		}
	}
}

// Contrast comes from the tones alone, so it must hold for every seed.
func TestTonesHoldForEverySeed(t *testing.T) {
	tone := func(c RGB) float64 { return FromRGB(c).Tone }
	for _, seed := range []RGB{0x2152e5, 0xff0000, 0xffee00, 0x00aa55, 0x7f3fbf, 0x777777} {
		for _, dark := range []bool{true, false} {
			s := New(seed, dark)
			want := map[string][2]float64{"primary": {tone(s.Primary), 40}, "surface": {tone(s.Surface), 98}, "container": {tone(s.Container), 94}, "on surface": {tone(s.OnSurface), 10}}
			if dark {
				want = map[string][2]float64{"primary": {tone(s.Primary), 80}, "surface": {tone(s.Surface), 6}, "container": {tone(s.Container), 12}, "on surface": {tone(s.OnSurface), 90}}
			}
			for name, v := range want {
				if math.Abs(v[0]-v[1]) > 0.6 {
					t.Errorf("seed %06x dark=%v: %s has tone %.2f, want %.0f", seed, dark, name, v[0], v[1])
				}
			}
		}
	}
}

func BenchmarkNew(b *testing.B) {
	for b.Loop() {
		New(0x2152e5, true)
	}
}
