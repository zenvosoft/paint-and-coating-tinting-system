package domain

import "testing"

func TestDoses(t *testing.T) {
	d := doses([]Part{{1, 4.0375}, {2, 0.31}}, 2.4, 0.05)
	near(t, "exact", d[0].Exact, 9.69, 1e-9)
	near(t, "rounded", d[0].Volume, 9.7, 1e-9)
	near(t, "small dose", d[1].Volume, 0.75, 1e-9)
	near(t, "error", d[1].Error(), 0.8065, 0.001)
	near(t, "zero", Dose{}.Error(), 0, 0)
	if s := (Dose{Volume: 29.5735 * 1.5}).Shots(); s != "1Y 24" {
		t.Errorf("shots = %q", s)
	}
}

func TestVOC(t *testing.T) {
	list := []Dose{{ColorantID: 1, Volume: 100}}
	near(t, "voc", voc(20, 0.9, list, func(int64) float64 { return 50 }), 23, 1e-9)
	near(t, "empty can", voc(20, 0, nil, nil), 0, 0)
}
