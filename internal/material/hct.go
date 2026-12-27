// Package material computes Material 3 colour schemes from one seed colour.
//
// Material 3 describes colours in HCT: hue and chroma from the CAM16 colour
// appearance model, and tone, which is CIE L*. A role such as "primary" is a
// palette (a hue and a chroma) read at a fixed tone, so contrast between two
// roles depends only on their tones and holds for every seed. The conversions
// here follow Google's material-color-utilities (Apache 2.0), and the tests
// check them against that library's published reference values.
package material

import "math"

// RGB is a colour as 0xRRGGBB.
type RGB uint32

// HCT is a colour as hue (degrees), chroma and tone (0 black to 100 white).
type HCT struct{ Hue, Chroma, Tone float64 }

type vec3 [3]float64
type mat3 [3]vec3

func (m *mat3) mul(v vec3) vec3 {
	var out vec3
	for i := range m {
		out[i] = m[i][0]*v[0] + m[i][1]*v[1] + m[i][2]*v[2]
	}
	return out
}

var (
	rgbToXYZ = mat3{
		{0.41233895, 0.35762064, 0.18051042},
		{0.2126, 0.7152, 0.0722},
		{0.01932141, 0.11916382, 0.95034478},
	}
	xyzToRGB = mat3{
		{3.2413774792388685, -1.5376652402851851, -0.49885366846268053},
		{-0.9691452513005321, 1.8758853451067872, 0.04156585616912061},
		{0.05562093689691305, -0.20395524564742123, 1.0571799111220335},
	}
	xyzToCone = mat3{
		{0.401288, 0.650173, -0.051461},
		{-0.250268, 1.204414, 0.045854},
		{-0.002079, 0.048952, 0.953127},
	}
	coneToXYZ = mat3{
		{1.8620678, -1.0112547, 0.14918678},
		{0.38752654, 0.62144744, -0.00897398},
		{-0.01584150, -0.03412294, 1.0499644},
	}
	whitePoint = vec3{95.047, 100, 108.883}
)

// view holds CAM16's viewing conditions: Material's defaults of an average
// surround, a mid-grey background and about 200 lux.
type view struct {
	n, aw, nbb, c, nc, fl, z float64
	d                        vec3
}

var std = defaultView()

func defaultView() view {
	v := view{c: 0.69, nc: 1}
	adapting := 200 / math.Pi * lumOf(50) / 100
	cone := xyzToCone.mul(whitePoint)
	d := math.Max(0, math.Min(1, 1-1/3.6*math.Exp((-adapting-42)/92)))
	for i := range cone {
		v.d[i] = d*(100/cone[i]) + 1 - d
	}
	k := 1 / (5*adapting + 1)
	k4 := k * k * k * k
	v.fl = k4*adapting + 0.1*(1-k4)*(1-k4)*math.Cbrt(5*adapting)
	v.n = lumOf(50) / whitePoint[1]
	v.z = 1.48 + math.Sqrt(v.n)
	v.nbb = 0.725 / math.Pow(v.n, 0.2)
	a := v.adapt(cone)
	v.aw = (2*a[0] + a[1] + 0.05*a[2]) * v.nbb
	return v
}

// adapt applies the chromatic adaptation and the cone response compression.
func (v *view) adapt(cone vec3) vec3 {
	var out vec3
	for i := range cone {
		x := v.d[i] * cone[i]
		f := math.Pow(v.fl*math.Abs(x)/100, 0.42)
		out[i] = math.Copysign(400*f/(f+27.13), x)
	}
	return out
}

// lumOf is the relative luminance Y (0..100) of a tone; toneOf inverts it.
func lumOf(tone float64) float64 {
	const e, k = 216.0 / 24389, 24389.0 / 27
	f := (tone + 16) / 116
	if c := f * f * f; c > e {
		return 100 * c
	}
	return 100 * (116*f - 16) / k
}

func toneOf(y float64) float64 {
	const e, k = 216.0 / 24389, 24389.0 / 27
	if y /= 100; y <= e {
		return y * k
	}
	return 116*math.Cbrt(y) - 16
}

func linear(b byte) float64 {
	v := float64(b) / 255
	if v <= 0.040449936 {
		return v / 12.92 * 100
	}
	return math.Pow((v+0.055)/1.055, 2.4) * 100
}

func delinear(v float64) byte {
	v /= 100
	if v <= 0.0031308 {
		v *= 12.92
	} else {
		v = 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	return byte(math.Max(0, math.Min(255, math.Round(v*255))))
}

// FromRGB converts a colour to HCT.
func FromRGB(c RGB) HCT {
	xyz := rgbToXYZ.mul(vec3{linear(byte(c >> 16)), linear(byte(c >> 8)), linear(byte(c))})
	r := std.adapt(xyzToCone.mul(xyz))
	a := (11*r[0] - 12*r[1] + r[2]) / 11
	b := (r[0] + r[1] - 2*r[2]) / 9
	u := (20*r[0] + 20*r[1] + 21*r[2]) / 20
	hue := math.Mod(math.Atan2(b, a)*180/math.Pi+360, 360)
	ac := (40*r[0] + 20*r[1] + r[2]) / 20 * std.nbb
	j := 100 * math.Pow(ac/std.aw, std.c*std.z)
	around := hue
	if around < 20.14 {
		around += 360
	}
	eHue := 0.25 * (math.Cos(around*math.Pi/180+2) + 3.8)
	t := 50000.0 / 13 * eHue * std.nc * std.nbb * math.Hypot(a, b) / (u + 0.305)
	alpha := math.Pow(t, 0.9) * math.Pow(1.64-math.Pow(0.29, std.n), 0.73)
	return HCT{Hue: hue, Chroma: alpha * math.Sqrt(j/100), Tone: toneOf(xyz[1])}
}

// linearRGB is the CAM16 inverse: lightness J, chroma and hue to linear sRGB
// (0..100 per channel when the colour can be shown).
func linearRGB(j, chroma, hue float64) vec3 {
	if j <= 0 {
		return vec3{}
	}
	alpha := chroma / math.Sqrt(j/100)
	t := math.Pow(alpha/math.Pow(1.64-math.Pow(0.29, std.n), 0.73), 1/0.9)
	h := hue * math.Pi / 180
	eHue := 0.25 * (math.Cos(h+2) + 3.8)
	p2 := std.aw * math.Pow(j/100, 1/std.c/std.z) / std.nbb
	sin, cos := math.Sincos(h)
	g := 23 * (p2 + 0.305) * t / (23*eHue*50000/13*std.nc*std.nbb + 11*t*cos + 108*t*sin)
	a, b := g*cos, g*sin
	cone := vec3{
		(460*p2 + 451*a + 288*b) / 1403,
		(460*p2 - 891*a - 261*b) / 1403,
		(460*p2 - 220*a - 6300*b) / 1403,
	}
	for i, x := range cone {
		base := math.Max(0, 27.13*math.Abs(x)/(400-math.Abs(x)))
		cone[i] = math.Copysign(100/std.fl*math.Pow(base, 1/0.42), x) / std.d[i]
	}
	return xyzToRGB.mul(coneToXYZ.mul(cone))
}

// atTone finds the lightness J at which this hue and chroma have the wanted
// luminance, and reports whether the resulting colour fits in sRGB.
func atTone(hue, chroma, y float64) (vec3, bool) {
	lo, hi := 0.0, 100.0
	var c vec3
	for range 32 {
		mid := (lo + hi) / 2
		c = linearRGB(mid, chroma, hue)
		if rgbToXYZ[1][0]*c[0]+rgbToXYZ[1][1]*c[1]+rgbToXYZ[1][2]*c[2] < y {
			lo = mid
		} else {
			hi = mid
		}
	}
	const slack = 0.02
	for _, v := range c {
		if math.IsNaN(v) || v < -slack || v > 100+slack {
			return c, false
		}
	}
	return c, true
}

// RGB converts to the sRGB colour of this hue and tone whose chroma is as
// close to the wanted one as the screen can show.
func (c HCT) RGB() RGB {
	if c.Tone <= 0.0001 {
		return 0
	}
	if c.Tone >= 99.9999 {
		return 0xffffff
	}
	y := lumOf(c.Tone)
	best, ok := atTone(c.Hue, c.Chroma, y)
	if !ok {
		gray := vec3{y, y, y}
		best = gray
		lo, hi := 0.0, math.Min(c.Chroma, 150)
		for range 20 {
			mid := (lo + hi) / 2
			if v, fits := atTone(c.Hue, mid, y); fits {
				lo, best = mid, v
			} else {
				hi = mid
			}
		}
	}
	return RGB(delinear(best[0]))<<16 | RGB(delinear(best[1]))<<8 | RGB(delinear(best[2]))
}
