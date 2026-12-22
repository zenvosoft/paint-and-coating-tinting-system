package domain

import (
	"math"
	"testing"
)

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if math.Abs(got-want) > within {
		t.Errorf("%s = %.4f, want %.4f", what, got, want)
	}
}

// Test pairs published by Sharma, Wu and Dalal for CIEDE2000.
func TestDeltaE(t *testing.T) {
	near(t, "blue", DeltaE(Lab{50, 2.6772, -79.7751}, Lab{50, 0, -82.7485}), 2.0425, 0.0001)
	near(t, "grey", DeltaE(Lab{50, 0, 0}, Lab{50, -1, 2}), 2.3669, 0.0001)
	near(t, "far", DeltaE(Lab{50, 2.5, 0}, Lab{73, 25, -18}), 27.1492, 0.0001)
	near(t, "green", DeltaE(Lab{60.2574, -34.0099, 36.2677}, Lab{60.4626, -34.1751, 39.4387}), 1.2644, 0.0001)
}

func flat(v float64) (r Spectrum) {
	for i := range r {
		r[i] = v
	}
	return r
}

// The white points of D65 and A for the 10 degree observer are 94.81, 107.32
// and 111.14, 35.20. Sampling each 20 nm is up to 1 % off; the calculation divides by its own white, so most of this cancels.
func TestWhitePoints(t *testing.T) {
	w := flat(1)
	d, a := daylight.xyz(&w), lamp.xyz(&w)
	near(t, "D65 X", d[0], 94.81, 0.5)
	near(t, "D65 Y", d[1], 100, 1e-9)
	near(t, "D65 Z", d[2], 107.32, 1.2)
	near(t, "A X", a[0], 111.14, 0.3)
	near(t, "A Z", a[2], 35.20, 0.3)
	g := flat(0.1842).Lab()
	near(t, "grey L", g.L, 50, 0.02)
	near(t, "grey a", g.A, 0, 1e-9)
}

func TestKubelkaMunk(t *testing.T) {
	s := Surface{0.04, 0.6}
	near(t, "K/S without surface", Surface{}.ks(0.5), 0.25, 1e-12)
	for _, r := range []float64{0.06, 0.2, 0.55, 0.93} {
		near(t, "round trip", s.back(s.ks(r)), r, 1e-9)
	}
}

// shape makes a colorant drawdown that absorbs around a wavelength.
func shape(centre, width, depth float64) (r Spectrum) {
	for i := range r {
		w := 400 + 20*float64(i)
		r[i] = 0.90 - depth*math.Exp(-sq((w-centre)/width))
	}
	return r
}

func testMixer() *Mixer {
	m := newMixer(Surface{0.04, 0.6}, flat(0.91), 60)
	m.learn(1, 10, shape(430, 55, 0.70), 0.02) // yellow
	m.learn(2, 10, shape(530, 50, 0.65), 0.03) // red
	m.learn(3, 10, shape(630, 60, 0.70), 0.03) // blue
	m.learn(4, 10, flat(0.25), 0.01)           // black
	return m
}

func TestPredictReturnsDrawdown(t *testing.T) {
	m := testMixer()
	got, ok := m.predict([]Part{{2, 10}})
	want := shape(530, 50, 0.65)
	for i := range got {
		near(t, "band", got[i], want[i], 1e-9)
	}
	if _, known := m.predict([]Part{{9, 1}}); !ok || known {
		t.Error("an unknown colorant must be reported")
	}
}

func TestMatchFindsOwnRecipe(t *testing.T) {
	m := testMixer()
	target, _ := m.predict([]Part{{1, 4}, {3, 2.5}, {4, 1.2}})
	list := m.match(target.Lab(), target, 5)
	if len(list) == 0 {
		t.Fatal("no recipe")
	}
	r := list[0]
	near(t, "difference", r.DE, 0, 0.01)
	near(t, "lamp difference", r.LampDE, 0, 0.01)
	if len(r.Parts) != 3 {
		t.Fatalf("parts = %+v", r.Parts)
	}
	near(t, "yellow", r.Parts[0].Amount, 4, 0.01)
	near(t, "blue", r.Parts[1].Amount, 2.5, 0.01)
	near(t, "black", r.Parts[2].Amount, 1.2, 0.01)
}

func TestCorrect(t *testing.T) {
	m := testMixer()
	start := []Part{{1, 4}, {3, 2.5}}
	s, _ := m.predict([]Part{{1, 5}, {3, 3}})
	target := s.Lab()
	p, _ := m.predict(start)
	// The real paint is a little redder than the model says.
	measured := p.Lab()
	measured.A += 0.4
	r, ok := m.correct(start, target, measured, true)
	if !ok || r.Parts[0].Amount < 4 || r.Parts[1].Amount < 2.5 {
		t.Fatalf("addition = %+v", r)
	}
	if before := DeltaE(target, measured); r.DE > before/3 {
		t.Errorf("difference %.2f was only improved to %.2f", before, r.DE)
	}
	// A grey that came out too dark: a new can needs less black, and nothing
	// can be added to the old one.
	g, _ := m.predict([]Part{{4, 2}})
	grey := g.Lab()
	dark := Lab{grey.L - 5, grey.A, grey.B}
	if r, _ = m.correct([]Part{{4, 2}}, grey, dark, false); r.Parts[0].Amount > 1.5 || r.DE > 0.3 {
		t.Errorf("new can = %+v", r)
	}
	r, _ = m.correct([]Part{{4, 2}}, grey, dark, true)
	near(t, "nothing to add", r.Parts[0].Amount, 2, 1e-9)
}
func TestParseSpectrum(t *testing.T) {
	if _, err := ParseSpectrum("r", "10 20 30"); err == nil {
		t.Error("three values must be refused")
	}
	r, err := ParseSpectrum("r", "10,5 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25")
	if err != nil || r[0] != 0.105 || r[15] != 0.25 {
		t.Errorf("%v %v", r, err)
	}
	r, err = ParseSpectrum("r", "10,1,11,1,12,1,13,1,14,1,15,1,16,1,17,1,18,1,19,1,20,1,21,1,22,1,23,1,24,1,25")
	if err != nil || r[1] != 0.11 || r[15] != 0.25 {
		t.Errorf("31 values: %v %v", r, err)
	}
	if _, err = ParseSpectrum("r", "0.1 0.2 0.3 0.4 0.5 0.6 0.7 0.8 0.9 0.8 0.7 0.6 0.5 0.4 0.3 0.2"); err == nil {
		t.Error("fractions must be refused")
	}
}
