package domain

import (
	"math"
	"strconv"
	"strings"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/fault"
)

// Bands is the number of wavelengths: 400 to 700 nm in steps of 20 nm.
const Bands = 16

// Spectrum is a reflectance curve, 0 to 1.
type Spectrum [Bands]float64

// Lab is a colour in CIELAB for the 10 degree observer.
type Lab struct {
	L float64 `json:"l"`
	A float64 `json:"a"`
	B float64 `json:"b"`
}

type light [Bands][3]float64 // weights for X, Y, Z

// CIE 1964 standard observer, 400 to 700 nm.
var observer = [Bands][3]float64{
	{0.0191, 0.0020, 0.0860}, {0.2045, 0.0214, 0.9725}, {0.3837, 0.0621, 1.9673}, {0.3023, 0.1282, 1.7454},
	{0.0805, 0.2536, 0.7721}, {0.0038, 0.4608, 0.2185}, {0.1177, 0.7618, 0.0607}, {0.3768, 0.9620, 0.0137},
	{0.7052, 0.9973, 0}, {1.0142, 0.8689, 0}, {1.1240, 0.6583, 0}, {0.8563, 0.3981, 0},
	{0.4316, 0.1798, 0}, {0.1526, 0.0603, 0}, {0.0409, 0.0159, 0}, {0.0096, 0.0037, 0},
}

// Daylight D65 and lamp light A, relative power at the same wavelengths.
var (
	daylight = weigh([Bands]float64{82.75, 93.43, 104.86, 117.81, 115.92, 109.35, 104.79, 104.41, 100, 95.79, 90.01, 87.70, 83.70, 80.21, 78.28, 71.61})
	lamp     = weigh([Bands]float64{14.71, 20.99, 28.70, 37.81, 48.24, 59.86, 72.50, 85.95, 100, 114.44, 129.04, 143.62, 157.98, 171.96, 185.43, 198.26})
)

// weigh multiplies light and observer, so that a perfect white has Y = 100.
func weigh(power [Bands]float64) light {
	var w light
	sum := 0.0
	for i := range power {
		sum += power[i] * observer[i][1]
	}
	for i := range power {
		for k := range w[i] {
			w[i][k] = power[i] * observer[i][k] * 100 / sum
		}
	}
	return w
}

func (w *light) xyz(r *Spectrum) (out [3]float64) {
	for i := range w {
		for k := range out {
			out[k] += w[i][k] * r[i]
		}
	}
	return out
}

func (w *light) lab(r *Spectrum) Lab {
	white := Spectrum{}
	for i := range white {
		white[i] = 1
	}
	v, n := w.xyz(r), w.xyz(&white)
	f := func(t float64) float64 {
		if t > 216.0/24389 {
			return math.Cbrt(t)
		}
		return (24389.0/27*t + 16) / 116
	}
	x, y, z := f(v[0]/n[0]), f(v[1]/n[1]), f(v[2]/n[2])
	return Lab{116*y - 16, 500 * (x - y), 200 * (y - z)}
}

// Lab is the colour in daylight.
func (r Spectrum) Lab() Lab { return daylight.lab(&r) }

// Zero reports whether no spectrum was entered.
func (r Spectrum) Zero() bool { return r == Spectrum{} }

// Text prints the values in %, for a form.
func (r Spectrum) Text() string {
	if r.Zero() {
		return ""
	}
	parts := make([]string, Bands)
	for i, v := range r {
		parts[i] = strconv.FormatFloat(math.Round(v*1e4)/100, 'f', -1, 64)
	}
	return strings.Join(parts, " ")
}

// ParseSpectrum reads 16 values (400 to 700 nm, each 20 nm) or 31 values
// (each 10 nm, of which every second one is used), in %.
func ParseSpectrum(field, text string) (Spectrum, error) {
	var r Spectrum
	list := strings.FieldsFunc(text, func(c rune) bool { return strings.ContainsRune(" \t\r\n;", c) })
	if len(list) == 1 {
		list = strings.Split(text, ",")
	}
	step := 1
	switch len(list) {
	case Bands:
	case 2*Bands - 1:
		step = 2
	default:
		return r, fault.Invalid(field, "Enter 16 values (400 to 700 nm, each 20 nm) or 31 values (each 10 nm). There are %d.", len(list))
	}
	for i := range r {
		cell := strings.TrimSpace(strings.TrimSuffix(list[i*step], ","))
		v, err := strconv.ParseFloat(strings.ReplaceAll(cell, ",", "."), 64)
		if err != nil || !(v > 0 && v <= 120) {
			return Spectrum{}, fault.Invalid(field, "%d nm: %q is not a reflectance in %%, above 0 and up to 120.", 400+20*i, cell)
		}
		r[i] = v / 100
	}
	if peak(r) < 0.02 {
		return Spectrum{}, fault.Invalid(field, "All values are below 2 %%. Enter percent, not fractions.")
	}
	return r, nil
}

func peak(r Spectrum) float64 {
	m := 0.0
	for _, v := range r {
		m = max(m, v)
	}
	return m
}

// Surface holds the Saunderson constants. K1 is the part of the light that is
// reflected at the surface, K2 the part that is reflected back inside.
type Surface struct{ K1, K2 float64 }

// ks turns a measured reflectance into absorption / scattering of the paint
// film (Kubelka and Munk, opaque film).
//
//	R = (Rm - K1) / (1 - K1 - K2 (1 - Rm));  K/S = (1 - R)^2 / 2R
func (s Surface) ks(rm float64) float64 {
	r := (rm - s.K1) / (1 - s.K1 - s.K2*(1-rm))
	r = min(max(r, 0.0005), 0.9999)
	return (1 - r) * (1 - r) / (2 * r)
}

// back is the inverse of ks.
func (s Surface) back(ks float64) float64 {
	ks = max(ks, 0)
	r := 1 + ks - math.Sqrt(ks*ks+2*ks)
	return s.K1 + (1-s.K1)*(1-s.K2)*r/(1-s.K2*r)
}

// Ink is a colorant in one base: the K/S that 1 ml per litre adds.
type Ink struct {
	ColorantID int64
	Unit       [Bands]float64
	Price      float64 // per ml
}

// Mixer predicts the colour of a tinted base. It adds the K/S of the
// colorants to the K/S of the base (single-constant theory):
//
//	K/S(mix) = K/S(base) + sum of ml per litre x unit K/S
type Mixer struct {
	Surface Surface
	Base    [Bands]float64
	Inks    []Ink
	Max     float64 // ml per litre
}

func newMixer(s Surface, base Spectrum, limit float64) *Mixer {
	m := &Mixer{Surface: s, Max: limit}
	for i, r := range base {
		m.Base[i] = s.ks(r)
	}
	return m
}

// learn adds a colorant from a drawdown with a known amount.
func (m *Mixer) learn(id int64, perLitre float64, r Spectrum, price float64) {
	ink := Ink{ColorantID: id, Price: price}
	for i, v := range r {
		ink.Unit[i] = (m.Surface.ks(v) - m.Base[i]) / perLitre
	}
	m.Inks = append(m.Inks, ink)
}

func (m *Mixer) mix(idx []int, x []float64) Spectrum {
	ks := m.Base
	for n, i := range idx {
		for b := range ks {
			ks[b] += x[n] * m.Inks[i].Unit[b]
		}
	}
	var r Spectrum
	for b := range ks {
		r[b] = m.Surface.back(ks[b])
	}
	return r
}

// Part is an amount of a colorant in ml per litre of base.
type Part struct {
	ColorantID int64   `json:"colorant_id"`
	Amount     float64 `json:"amount"`
}

// predict returns false when a colorant has no drawdown in this base.
func (m *Mixer) predict(parts []Part) (Spectrum, bool) {
	var idx []int
	var x []float64
	for _, p := range parts {
		found := false
		for i, k := range m.Inks {
			if k.ColorantID == p.ColorantID {
				idx, x, found = append(idx, i), append(x, p.Amount), true
				break
			}
		}
		if !found {
			return Spectrum{}, false
		}
	}
	return m.mix(idx, x), true
}

// Recipe is a calculated tint recipe.
type Recipe struct {
	Parts   []Part
	Colour  Lab
	DE      float64 // to the target in daylight
	LampDE  float64 // to the target in lamp light, when the target has a spectrum
	HasLamp bool
	Total   float64 // ml per litre
	Cost    float64 // of the colorants per litre
}

// fit finds amounts of the given inks between low and the limit of the base
// that come closest to the target. It is a damped least squares search
// (Levenberg and Marquardt) in L*, a*, b*.
func (m *Mixer) fit(idx []int, low []float64, target Lab, start float64) ([]float64, float64) {
	n := len(idx)
	x := make([]float64, n)
	for i := range x {
		x[i] = low[i] + start
	}
	miss := func(x []float64) ([3]float64, float64) {
		s := m.mix(idx, x)
		c := s.Lab()
		d := [3]float64{c.L - target.L, c.A - target.A, c.B - target.B}
		return d, d[0]*d[0] + d[1]*d[1] + d[2]*d[2]
	}
	r, best := miss(x)
	damp := 0.01
	for step := 0; step < 80 && best > 1e-8; step++ {
		var jac [3][6]float64 // jac[k][j] = change of coordinate k with ink j
		for j := range x {
			h := max(x[j]*1e-4, 1e-5)
			y := append([]float64(nil), x...)
			y[j] += h
			q, _ := miss(y)
			for k := range q {
				jac[k][j] = (q[k] - r[k]) / h
			}
		}
		eq := make([][]float64, n)
		for i := range eq {
			eq[i] = make([]float64, n+1)
			for j := 0; j < n; j++ {
				for k := range jac {
					eq[i][j] += jac[k][i] * jac[k][j]
				}
			}
			for k := range jac {
				eq[i][n] -= jac[k][i] * r[k]
			}
			eq[i][i] *= 1 + damp
			eq[i][i] += 1e-12
		}
		dx, ok := solve(eq)
		if !ok {
			break
		}
		y, moved := make([]float64, n), 0.0
		for i := range y {
			y[i] = min(max(x[i]+dx[i], low[i]), m.Max)
			moved += math.Abs(y[i] - x[i])
		}
		if q, e := miss(y); e < best {
			gain := best - e
			x, r, best = y, q, e
			damp = max(damp/4, 1e-9)
			if gain < 1e-10 {
				break
			}
		} else {
			damp *= 5
			if damp > 1e8 || moved < 1e-9 {
				break
			}
		}
	}
	return x, best
}

func (m *Mixer) recipe(idx []int, x []float64, target Lab, spectrum Spectrum) Recipe {
	var out Recipe
	var used []int
	var amounts []float64
	for n, i := range idx {
		v := math.Round(x[n]*1e4) / 1e4
		if v < 0.001 {
			continue
		}
		used, amounts = append(used, i), append(amounts, v)
		out.Parts = append(out.Parts, Part{m.Inks[i].ColorantID, v})
		out.Total += v
		out.Cost += v * m.Inks[i].Price
	}
	s := m.mix(used, amounts)
	out.Colour = s.Lab()
	out.DE = DeltaE(target, out.Colour)
	if !spectrum.Zero() {
		out.HasLamp, out.LampDE = true, DeltaE(lamp.lab(&spectrum), lamp.lab(&s))
	}
	return out
}

// match calculates recipes with one, two and three colorants and returns the
// best different ones. A recipe with a colorant less wins when it is as good.
func (m *Mixer) match(target Lab, spectrum Spectrum, keep int) []Recipe {
	var all []Recipe
	try := func(idx ...int) {
		low := make([]float64, len(idx))
		best, bestErr := []float64(nil), math.Inf(1)
		for _, start := range []float64{0.3, m.Max / 8} {
			if x, e := m.fit(idx, low, target, start); e < bestErr {
				best, bestErr = x, e
			}
		}
		r := m.recipe(idx, best, target, spectrum)
		// A colorant that fell to zero repeats a smaller recipe.
		if len(r.Parts) == len(idx) && r.Total <= m.Max {
			all = append(all, r)
		}
	}
	n := len(m.Inks)
	for a := 0; a < n; a++ {
		try(a)
		for b := a + 1; b < n; b++ {
			try(a, b)
			for c := b + 1; c < n; c++ {
				try(a, b, c)
			}
		}
	}
	return rank(all, keep)
}

// score orders recipes: colour first, then the change between daylight and
// lamp light, then the number of colorants.
func (r Recipe) score() float64 {
	s := math.Round(r.DE*10)/10 + 0.05*float64(len(r.Parts)) + 0.01*r.Total
	if r.HasLamp {
		s += 0.3 * r.LampDE
	}
	return s
}

func rank(all []Recipe, keep int) []Recipe {
	for i := range all { // selection sort of the first few
		if i >= keep {
			break
		}
		for j := i + 1; j < len(all); j++ {
			if all[j].score() < all[i].score() {
				all[i], all[j] = all[j], all[i]
			}
		}
	}
	return all[:min(keep, len(all))]
}

// correct improves a recipe after a trial. The model is wrong by the
// difference between the measured and the predicted trial, so the search aims
// at target + predicted - measured. With onlyAdd the amounts cannot go down,
// because colorant cannot be taken out of a can.
func (m *Mixer) correct(parts []Part, target, measured Lab, onlyAdd bool) (Recipe, bool) {
	s, ok := m.predict(parts)
	if !ok || len(parts) == 0 || len(parts) > 6 {
		return Recipe{}, false
	}
	p := s.Lab()
	aim := Lab{target.L + p.L - measured.L, target.A + p.A - measured.A, target.B + p.B - measured.B}
	idx, low := make([]int, len(parts)), make([]float64, len(parts))
	for n, q := range parts {
		for i, k := range m.Inks {
			if k.ColorantID == q.ColorantID {
				idx[n] = i
			}
		}
		if onlyAdd {
			low[n] = q.Amount
		}
	}
	x, _ := m.fit(idx, low, aim, 0.01)
	if y, e := m.fit(idx, low, aim, 1); e < errorOf(m, idx, x, aim) {
		x = y
	}
	r := m.recipe(idx, x, aim, Spectrum{})
	// Report the colour that is expected in the can, not the shifted aim.
	r.Colour = Lab{r.Colour.L - p.L + measured.L, r.Colour.A - p.A + measured.A, r.Colour.B - p.B + measured.B}
	r.DE = DeltaE(target, r.Colour)
	return r, r.Total <= m.Max
}

func errorOf(m *Mixer, idx []int, x []float64, t Lab) float64 {
	s := m.mix(idx, x)
	c := s.Lab()
	return (c.L-t.L)*(c.L-t.L) + (c.A-t.A)*(c.A-t.A) + (c.B-t.B)*(c.B-t.B)
}

// solve is Gaussian elimination with pivoting on an n x (n+1) matrix.
func solve(m [][]float64) ([]float64, bool) {
	n := len(m)
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(m[r][c]) > math.Abs(m[p][c]) {
				p = r
			}
		}
		if math.Abs(m[p][c]) < 1e-14 {
			return nil, false
		}
		m[c], m[p] = m[p], m[c]
		for r := 0; r < n; r++ {
			if r != c {
				f := m[r][c] / m[c][c]
				for k := c; k <= n; k++ {
					m[r][k] -= f * m[c][k]
				}
			}
		}
	}
	x := make([]float64, n)
	for i := range x {
		x[i] = m[i][n] / m[i][i]
	}
	return x, true
}
