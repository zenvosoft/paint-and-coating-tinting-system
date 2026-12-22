package domain

import (
	"fmt"
	"math"
	"strings"
)

// String prints the three coordinates.
func (x Lab) String() string { return fmt.Sprintf("L* %.1f  a* %.1f  b* %.1f", x.L, x.A, x.B) }

func (x Lab) chroma() float64 { return math.Hypot(x.A, x.B) }

func (x Lab) hue() float64 {
	h := math.Atan2(x.B, x.A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return h
}

func sq(v float64) float64 { return v * v }

// Direction says in words how a sample differs from the target.
func Direction(target, sample Lab) string {
	var out []string
	for _, d := range []struct {
		v        float64
		up, down string
	}{
		{sample.L - target.L, "lighter", "darker"}, {sample.A - target.A, "redder", "greener"}, {sample.B - target.B, "yellower", "bluer"},
	} {
		if d.v >= 0.3 {
			out = append(out, d.up)
		} else if d.v <= -0.3 {
			out = append(out, d.down)
		}
	}
	if len(out) == 0 {
		return "no visible direction"
	}
	return strings.Join(out, ", ")
}

// Hex is an approximate screen colour (sRGB, D65). It is a hint for people,
// never a basis for a decision.
func (x Lab) Hex() string {
	fy := (x.L + 16) / 116
	inv := func(t float64) float64 {
		if t > 6.0/29 {
			return t * t * t
		}
		return 3 * 36.0 / 841 * (t - 4.0/29)
	}
	X, Y, Z := 0.95047*inv(fy+x.A/500), inv(fy), 1.08883*inv(fy-x.B/200)
	channel := func(v float64) int {
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		return int(math.Round(min(max(v, 0), 1) * 255))
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(3.2406*X-1.5372*Y-0.4986*Z), channel(-0.9689*X+1.8758*Y+0.0415*Z), channel(0.0557*X-0.2040*Y+1.0570*Z))
}

// DeltaE is the colour difference CIEDE2000 with all weights 1 (ISO/CIE 11664-6).
func DeltaE(x, y Lab) float64 {
	rad := math.Pi / 180
	pow7 := func(v float64) float64 { return math.Pow(v, 7) }
	mean := (x.chroma() + y.chroma()) / 2
	g := 0.5 * (1 - math.Sqrt(pow7(mean)/(pow7(mean)+pow7(25))))
	x.A, y.A = x.A*(1+g), y.A*(1+g)
	c1, c2 := x.chroma(), y.chroma()
	h1, h2 := x.hue(), y.hue()
	if c1 == 0 {
		h1 = 0
	}
	if c2 == 0 {
		h2 = 0
	}
	dh := 0.0
	if c1*c2 != 0 {
		dh = h2 - h1
		if dh > 180 {
			dh -= 360
		} else if dh < -180 {
			dh += 360
		}
	}
	dl, dc, dH := y.L-x.L, c2-c1, 2*math.Sqrt(c1*c2)*math.Sin(dh/2*rad)
	lm, cm, hm := (x.L+y.L)/2, (c1+c2)/2, h1+h2
	if c1*c2 != 0 {
		switch {
		case math.Abs(h1-h2) <= 180:
			hm /= 2
		case h1+h2 < 360:
			hm = (hm + 360) / 2
		default:
			hm = (hm - 360) / 2
		}
	}
	t := 1 - 0.17*math.Cos((hm-30)*rad) + 0.24*math.Cos(2*hm*rad) + 0.32*math.Cos((3*hm+6)*rad) - 0.20*math.Cos((4*hm-63)*rad)
	sl := 1 + 0.015*sq(lm-50)/math.Sqrt(20+sq(lm-50))
	sc := 1 + 0.045*cm
	sh := 1 + 0.015*cm*t
	rt := -math.Sin(60*math.Exp(-sq((hm-275)/25))*rad) * 2 * math.Sqrt(pow7(cm)/(pow7(cm)+pow7(25)))
	return math.Sqrt(sq(dl/sl) + sq(dc/sc) + sq(dH/sh) + rt*dc/sc*dH/sh)
}
