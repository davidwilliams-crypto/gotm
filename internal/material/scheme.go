package material

import "math"

// Scheme is the set of Material 3 colour roles gotm uses, for one theme.
type Scheme struct {
	Primary, OnPrimary, PrimaryContainer, OnPrimaryContainer         RGB
	Secondary, OnSecondary, SecondaryContainer, OnSecondaryContainer RGB
	Tertiary, OnTertiary, TertiaryContainer, OnTertiaryContainer     RGB
	Error, OnError, ErrorContainer, OnErrorContainer                 RGB

	Surface, OnSurface, OnSurfaceVariant     RGB
	ContainerLowest, ContainerLow, Container RGB
	ContainerHigh, ContainerHighest          RGB
	Outline, OutlineVariant                  RGB
	InverseSurface, InverseOnSurface         RGB
}

// Palette is a hue and chroma from which roles pick a tone.
type Palette struct{ Hue, Chroma float64 }

func (p Palette) Tone(t float64) RGB { return HCT{p.Hue, p.Chroma, t}.RGB() }

// The Vibrant variant turns the secondary and tertiary hues away from the
// seed by an amount that depends on where the seed sits on the wheel.
var (
	hueBreaks       = [...]float64{0, 41, 61, 101, 131, 181, 251, 301, 360}
	secondaryRotate = [...]float64{18, 15, 10, 12, 15, 18, 15, 12, 12}
	tertiaryRotate  = [...]float64{35, 30, 20, 25, 30, 35, 30, 25, 25}
)

func rotate(hue float64, by []float64) float64 {
	for i := 0; i < len(hueBreaks)-1; i++ {
		if hueBreaks[i] <= hue && hue < hueBreaks[i+1] {
			return math.Mod(hue+by[i]+360, 360)
		}
	}
	return hue
}

// New derives the Material 3 "Vibrant" scheme for a seed colour. Vibrant keeps
// the accent as saturated as the screen allows, so the app's own blue stays
// recognisable where the default (Tonal Spot) variant would mute it.
func New(seed RGB, dark bool) Scheme {
	hue := FromRGB(seed).Hue
	primary := Palette{hue, 200}
	secondary := Palette{rotate(hue, secondaryRotate[:]), 24}
	tertiary := Palette{rotate(hue, tertiaryRotate[:]), 32}
	neutral, variant := Palette{hue, 10}, Palette{hue, 12}
	errorP := Palette{25, 84}
	pick := func(p Palette, darkTone, lightTone float64) RGB {
		if dark {
			return p.Tone(darkTone)
		}
		return p.Tone(lightTone)
	}
	return Scheme{
		Primary: pick(primary, 80, 40), OnPrimary: pick(primary, 20, 100),
		PrimaryContainer: pick(primary, 30, 90), OnPrimaryContainer: pick(primary, 90, 30),
		Secondary: pick(secondary, 80, 40), OnSecondary: pick(secondary, 20, 100),
		SecondaryContainer: pick(secondary, 30, 90), OnSecondaryContainer: pick(secondary, 90, 30),
		Tertiary: pick(tertiary, 80, 40), OnTertiary: pick(tertiary, 20, 100),
		TertiaryContainer: pick(tertiary, 30, 90), OnTertiaryContainer: pick(tertiary, 90, 30),
		Error: pick(errorP, 80, 40), OnError: pick(errorP, 20, 100),
		ErrorContainer: pick(errorP, 30, 90), OnErrorContainer: pick(errorP, 90, 30),
		Surface: pick(neutral, 6, 98), OnSurface: pick(neutral, 90, 10), OnSurfaceVariant: pick(variant, 80, 30),
		ContainerLowest: pick(neutral, 4, 100), ContainerLow: pick(neutral, 10, 96), Container: pick(neutral, 12, 94),
		ContainerHigh: pick(neutral, 17, 92), ContainerHighest: pick(neutral, 22, 90),
		Outline: pick(variant, 60, 50), OutlineVariant: pick(variant, 30, 80),
		InverseSurface: pick(neutral, 90, 20), InverseOnSurface: pick(neutral, 20, 95),
	}
}
