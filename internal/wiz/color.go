package wiz

import "math"

// Port of pywizlight's rgbcw.py. WiZ bulbs mix r/g/b LEDs with white, so a hue/saturation
// colour is sent as saturated RGB plus a warm white amount: above 50% saturation the white
// fades out, below it the RGB fades out leaving white.

const (
	maxWarmWhite = 128 // highest white value pywizlight sends alongside a colour
	epsilon      = 1e-5
)

// HueSat is a colour: Hue in degrees (0–359) and Saturation from 0 (white) to 100.
type HueSat struct {
	Hue        int `json:"hue"`
	Saturation int `json:"saturation"`
}

// RGBW holds setPilot channel values: R, G, B 0–255 and warm white W 0–128.
type RGBW struct{ R, G, B, W int }

// vec's products are wrapped in float64() so the compiler can't fuse them into FMAs, whose
// different rounding could change a truncated channel value on some architectures.
type vec struct{ x, y float64 }

func (v vec) add(o vec) vec       { return vec{v.x + o.x, v.y + o.y} }
func (v vec) sub(o vec) vec       { return vec{v.x - o.x, v.y - o.y} }
func (v vec) scale(s float64) vec { return vec{float64(v.x * s), float64(v.y * s)} }
func (v vec) dot(o vec) float64   { return float64(v.x*o.x) + float64(v.y*o.y) }

// length treats near-zero vectors as length 0, like pywizlight's vecLen.
func (v vec) length() float64 {
	if sq := v.dot(v); sq > epsilon {
		return math.Sqrt(sq)
	}
	return 0
}

func vecFromAngle(radians float64) vec { return vec{math.Cos(radians), math.Sin(radians)} }

// basis holds the directions of red, green and blue on the hue plane, 120° apart.
var basis = [3]vec{
	vecFromAngle(0),
	vecFromAngle(2 * math.Pi / 3),
	vecFromAngle(4 * math.Pi / 3),
}

// RGBW converts the colour to the channel values that show it.
func (c HueSat) RGBW() RGBW {
	hue := vecFromAngle(float64(c.Hue%360) / 360 * 2 * math.Pi)
	saturation := float64(c.Saturation) / 100

	var rgb [3]float64
	if saturation > epsilon {
		rgb = saturatedRGB(hue)
	}
	white, fade := 1-(saturation-0.5)*2, 1.0
	if saturation < 0.5 {
		white, fade = 1, saturation*2
	}
	channel := func(i int) int { return int(rgb[i] * fade * 255) }
	return RGBW{channel(0), channel(1), channel(2), int(max(0, white) * maxWarmWhite)}
}

// saturatedRGB returns fully saturated r, g, b (0–1 each) for a hue direction, as a mix of
// its two nearest basis colours scaled so the larger is 1.
func saturatedRGB(hue vec) [3]float64 {
	var near []int
	for i, b := range basis {
		if hue.dot(b) > math.Cos(2*math.Pi/3-epsilon) {
			near = append(near, i)
		}
	}
	var rgb [3]float64
	if len(near) == 1 {
		rgb[near[0]] = 1
		return rgb
	}
	first, second := basis[near[0]], basis[near[1]]
	// Intersect the ray from the hue point back along first with the line through second.
	normal := vec{second.y, -second.x}
	c0 := hue.dot(normal) / first.dot(normal)
	c1 := hue.sub(first.scale(c0)).dot(second)
	largest := max(c0, c1)
	rgb[near[0]] = min(c0/largest, 1)
	rgb[near[1]] = min(c1/largest, 1)
	return rgb
}

// HueSat reads a colour back from channel values. It isn't an exact inverse of
// [HueSat.RGBW], so values don't always round-trip.
func (c RGBW) HueSat() HueSat {
	hue := basis[0].scale(float64(c.R) / 255).
		add(basis[1].scale(float64(c.G) / 255)).
		add(basis[2].scale(float64(c.B) / 255))
	white := float64(min(c.W, maxWarmWhite)) / maxWarmWhite
	// At full white the RGB part was scaled down with saturation; otherwise it's saturated
	// and the white amount encodes how far above 50% the saturation is.
	saturation := 1 - white/2
	if white == 1 {
		saturation = hue.length() * 0.5
	}
	degrees := roundHalfUp(math.Atan2(hue.y, hue.x) * 180 / math.Pi)
	return HueSat{
		Hue:        (degrees%360 + 360) % 360,
		Saturation: min(max(roundHalfUp(saturation*100), 0), 100),
	}
}

func roundHalfUp(x float64) int { return int(math.Floor(x + 0.5)) }
