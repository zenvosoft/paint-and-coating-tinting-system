// Package domain holds the tinting records, rules and calculations.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/store"
)

// Settings apply to the whole shop.
type Settings struct {
	store.Meta
	Shop       string  `json:"shop"`
	MatchTol   float64 `json:"match_tol"`   // largest CIEDE2000 of a trial
	PurgeHours float64 `json:"purge_hours"` // nozzles are purged at least this often
	CalDays    int     `json:"cal_days"`    // a pump check is valid this long
	CalTol     float64 `json:"cal_tol"`     // largest volume error of a pump, %
	K1         float64 `json:"k1"`          // Saunderson constants
	K2         float64 `json:"k2"`
	Ounces     bool    `json:"ounces"` // show doses in Y and 1/48 shots too
}

func defaults() Settings {
	return Settings{MatchTol: 1, PurgeHours: 24, CalDays: 90, CalTol: 2, K1: 0.04, K2: 0.6}
}

func (s Settings) surface() Surface { return Surface{s.K1, s.K2} }

// Colorant is a tinting paste.
type Colorant struct {
	store.Meta
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Hex     string  `json:"hex"`     // for the screen
	Density float64 `json:"density"` // g/ml
	VOC     float64 `json:"voc"`     // g/L
	Price   float64 `json:"price"`   // per litre
	Active  bool    `json:"active"`
}

// Label names the colorant in lists.
func (c Colorant) Label() string { return c.Code + " " + c.Name }

// Size is a can of a base.
type Size struct {
	Label  string  `json:"label"`
	Litres float64 `json:"litres"` // base in the can
	Room   float64 `json:"room"`   // ml that still fit
	Price  float64 `json:"price"`
	Sample bool    `json:"sample"` // may be tinted with a draft formula
}

// Base is an untinted paint in one depth.
type Base struct {
	store.Meta
	Product  string   `json:"product"`
	Depth    string   `json:"depth"`
	MaxTint  float64  `json:"max_tint"`  // ml of colorant per litre
	VOC      float64  `json:"voc"`       // g/L
	VOCLimit float64  `json:"voc_limit"` // g/L, zero: not checked
	Curve    Spectrum `json:"curve"`     // of the untinted dry film
	Sizes    []Size   `json:"sizes"`
	Active   bool     `json:"active"`
}

// Label names the base in lists.
func (b Base) Label() string { return b.Product + ", " + b.Depth }

// Size returns a can size by its label.
func (b Base) Size(label string) (Size, bool) {
	for _, s := range b.Sizes {
		if s.Label == label {
			return s, true
		}
	}
	return Size{}, false
}

// Drawdown is a dried film of a base with a known amount of one colorant. It
// teaches the program what the colorant does in this base.
type Drawdown struct {
	store.Meta
	BaseID     int64    `json:"base_id"`
	ColorantID int64    `json:"colorant_id"`
	Amount     float64  `json:"amount"` // ml per litre
	Curve      Spectrum `json:"curve"`
	By         string   `json:"by"`
}

// Colour kinds.
const (
	Deck  = "deck"  // from a colour card
	Match = "match" // matched for a customer
)

// Colour is a target colour.
type Colour struct {
	store.Meta
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Card     string   `json:"card"` // colour card, for deck colours
	Customer string   `json:"customer"`
	Project  string   `json:"project"`
	Sample   string   `json:"sample"` // what was measured
	Target   Lab      `json:"target"`
	Curve    Spectrum `json:"curve"`
	Notes    string   `json:"notes"`
	Active   bool     `json:"active"`
}

// Label names the colour in lists.
func (c Colour) Label() string { return c.Code + " " + c.Name }

// Formula states.
const (
	Draft    = "draft"
	Approved = "approved"
	Replaced = "replaced"
	Stopped  = "stopped"
)

// Formula is a tint recipe of a colour in one base.
type Formula struct {
	store.Meta
	ColourID   int64     `json:"colour_id"`
	BaseID     int64     `json:"base_id"`
	No         int       `json:"no"`
	State      string    `json:"state"`
	Parts      []Part    `json:"parts"`
	Source     string    `json:"source"`
	CreatedBy  string    `json:"created_by"`
	ApprovedBy string    `json:"approved_by"`
	ApprovedAt time.Time `json:"approved_at"`
	Reason     string    `json:"reason"` // approval without a good trial, or stop
}

// Total is the colorant in ml per litre.
func (f Formula) Total() float64 {
	t := 0.0
	for _, p := range f.Parts {
		t += p.Amount
	}
	return t
}

// Trial is a measured dry film of a formula.
type Trial struct {
	store.Meta
	FormulaID int64   `json:"formula_id"`
	Colour    Lab     `json:"colour"`
	DE        float64 `json:"de"`
	Words     string  `json:"words"`
	Pass      bool    `json:"pass"`
	Note      string  `json:"note"`
	By        string  `json:"by"`
}

// Dispenser is a tinting machine.
type Dispenser struct {
	store.Meta
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Step     float64   `json:"step"`  // ml, smallest difference
	Least    float64   `json:"least"` // ml, smallest dose
	PurgedAt time.Time `json:"purged_at"`
	PurgedBy string    `json:"purged_by"`
	Active   bool      `json:"active"`
}

// Label names the dispenser in lists.
func (d Dispenser) Label() string { return strings.TrimSpace(d.Code + " " + d.Name) }

// Canister is one colorant in a dispenser.
type Canister struct {
	store.Meta
	DispenserID int64     `json:"dispenser_id"`
	ColorantID  int64     `json:"colorant_id"`
	Capacity    float64   `json:"capacity"` // ml
	Level       float64   `json:"level"`    // ml
	Reserve     float64   `json:"reserve"`  // ml that must stay, or the pump draws air
	Lot         string    `json:"lot"`
	CheckedAt   time.Time `json:"checked_at"`
	Error       float64   `json:"error"` // of the last pump check, %
}

// Percent is the filling.
func (c Canister) Percent() float64 {
	if c.Capacity <= 0 {
		return 0
	}
	return min(c.Level/c.Capacity*100, 100)
}

// Low reports whether less than a tenth is usable.
func (c Canister) Low() bool { return c.Level-c.Reserve < c.Capacity/10 }

// Dose is the volume of one colorant for one can.
type Dose struct {
	ColorantID int64   `json:"colorant_id"`
	Exact      float64 `json:"exact"`
	Volume     float64 `json:"volume"` // rounded to the step of the dispenser
}

// Error is the rounding error in %.
func (d Dose) Error() float64 {
	if d.Exact == 0 {
		return 0
	}
	return (d.Volume - d.Exact) / d.Exact * 100
}

// Shots prints the volume as Y (US fluid ounces) and 1/48 shots.
func (d Dose) Shots() string {
	total := math.Round(d.Volume/29.5735*48*10) / 10
	y := math.Floor(total / 48)
	return fmt.Sprintf("%.0fY %s", y, Num(total-y*48))
}

// Job states.
const (
	Waiting   = "waiting"
	Tinted    = "tinted" // all cans, not checked
	Ready     = "ready"
	Collected = "collected"
	Cancelled = "cancelled"
)

// StateLabel is the text for a job state.
func StateLabel(s string) string {
	switch s {
	case Waiting:
		return "To tint"
	case Tinted:
		return "To shake and check"
	case Ready:
		return "Ready"
	case Collected:
		return "Collected"
	case Cancelled:
		return "Cancelled"
	}
	return s
}

// Job is an order to tint cans.
type Job struct {
	store.Meta
	FormulaID   int64     `json:"formula_id"`
	DispenserID int64     `json:"dispenser_id"`
	Customer    string    `json:"customer"`
	Note        string    `json:"note"`
	Size        Size      `json:"size"`
	Doses       []Dose    `json:"doses"` // for one can
	Count       int       `json:"count"`
	Done        int       `json:"done"`
	State       string    `json:"state"`
	By          string    `json:"by"`
	CheckedBy   string    `json:"checked_by"`
	FinishedAt  time.Time `json:"finished_at"`
	ShiftDE     float64   `json:"shift_de"` // colour change by rounding
	HasShift    bool      `json:"has_shift"`
	Price       float64   `json:"price"` // of one can
	Cost        float64   `json:"cost"`  // of the colorant in one can
	VOC         float64   `json:"voc"`   // g/L
}

// Number is the job number.
func (j Job) Number() string { return fmt.Sprintf("T-%05d", j.ID) }

// StateText is the text for the state.
func (j Job) StateText() string { return StateLabel(j.State) }

// Left is the number of cans to tint.
func (j Job) Left() int { return j.Count - j.Done }

// Tint is the colorant for one can in ml.
func (j Job) Tint() float64 {
	t := 0.0
	for _, d := range j.Doses {
		t += d.Volume
	}
	return t
}

// Mistint fates.
const (
	OnShelf  = "shelf"
	Sold     = "sold"
	Disposed = "disposed"
)

// Mistint is a can with a wrong or refused colour. It can still be sold.
type Mistint struct {
	store.Meta
	JobID   int64     `json:"job_id"`
	BaseID  int64     `json:"base_id"`
	Size    Size      `json:"size"`
	Count   int       `json:"count"`
	Colour  Lab       `json:"colour"`
	Reason  string    `json:"reason"`
	Loss    float64   `json:"loss"` // price of the cans
	State   string    `json:"state"`
	EndedAt time.Time `json:"ended_at"`
	By      string    `json:"by"`
}

// doses calculates the volume for a can and rounds it to the dispenser.
//
//	ml = ml per litre x litres of base in the can
func doses(parts []Part, litres, step float64) []Dose {
	out := make([]Dose, len(parts))
	for i, p := range parts {
		exact := p.Amount * litres
		v := exact
		if step > 0 {
			v = math.Round(exact/step) * step
		}
		out[i] = Dose{p.ColorantID, round4(exact), round4(v)}
	}
	return out
}

// voc is the content of the tinted paint in g/L. Volumes are added.
func voc(baseVOC, litres float64, list []Dose, of func(int64) float64) float64 {
	grams, volume := baseVOC*litres, litres
	for _, d := range list {
		grams += d.Volume / 1000 * of(d.ColorantID)
		volume += d.Volume / 1000
	}
	if volume == 0 {
		return 0
	}
	return grams / volume
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Num prints a number with at most three decimals.
func Num(v float64) string {
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// VolumeText prints the volume.
func (d Dose) VolumeText() string { return Num(d.Volume) }

// TintText prints the colorant for one can.
func (j Job) TintText() string { return Num(j.Tint()) }

// StepText prints the step.
func (d Dispenser) StepText() string { return Num(d.Step) }
