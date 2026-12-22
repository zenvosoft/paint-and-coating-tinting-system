package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/audit"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/fault"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/store"
)

// Service is the entry point to all operations.
type Service struct {
	db         *store.DB
	log        *audit.Log
	settings   *store.Table[Settings, *Settings]
	colorants  *store.Table[Colorant, *Colorant]
	bases      *store.Table[Base, *Base]
	drawdowns  *store.Table[Drawdown, *Drawdown]
	colours    *store.Table[Colour, *Colour]
	formulas   *store.Table[Formula, *Formula]
	trials     *store.Table[Trial, *Trial]
	dispensers *store.Table[Dispenser, *Dispenser]
	canisters  *store.Table[Canister, *Canister]
	jobs       *store.Table[Job, *Job]
	mistints   *store.Table[Mistint, *Mistint]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, log: log,
		settings:   store.NewTable[Settings](db, "settings"),
		colorants:  store.NewTable[Colorant](db, "colorants"),
		bases:      store.NewTable[Base](db, "bases"),
		drawdowns:  store.NewTable[Drawdown](db, "drawdowns"),
		colours:    store.NewTable[Colour](db, "colours"),
		formulas:   store.NewTable[Formula](db, "formulas"),
		trials:     store.NewTable[Trial](db, "trials"),
		dispensers: store.NewTable[Dispenser](db, "dispensers"),
		canisters:  store.NewTable[Canister](db, "canisters"),
		jobs:       store.NewTable[Job](db, "jobs"),
		mistints:   store.NewTable[Mistint](db, "mistints"),
	}
}

func (s *Service) rules(tx *store.Tx) Settings {
	if v, ok := s.settings.First(tx, nil); ok {
		return v
	}
	return defaults()
}

// Settings returns the settings.
func (s *Service) Settings() (v Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error { v = s.rules(tx); return nil })
	return v, err
}

// SaveSettings replaces the settings.
func (s *Service) SaveSettings(actor string, v Settings) error {
	return s.db.Update(func(tx *store.Tx) error {
		old, exists := s.settings.First(tx, nil)
		var err error
		if exists {
			v.Meta = old.Meta
			err = s.settings.Update(tx, &v)
		} else {
			err = s.settings.Insert(tx, &v)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "settings", v.ID, fmt.Sprintf("Match %s, purge %s h, pump check %d days and %s %%, K1 %s, K2 %s", Num(v.MatchTol), Num(v.PurgeHours), v.CalDays, Num(v.CalTol), Num(v.K1), Num(v.K2)))
	})
}

// SaveColorant adds a colorant when c.ID is zero and changes it otherwise.
func (s *Service) SaveColorant(actor string, c Colorant) error {
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.colorants.First(tx, func(x Colorant) bool { return x.ID != c.ID && same(x.Code, c.Code) }); dup {
			return fault.Invalid("code", "Colorant %s already exists.", c.Code)
		}
		action := "changed"
		var err error
		if c.ID == 0 {
			action, c.Active = "created", true
			err = s.colorants.Insert(tx, &c)
		} else {
			old, gerr := s.colorants.Get(tx, c.ID)
			if gerr != nil {
				return gerr
			}
			c.Meta = old.Meta
			err = s.colorants.Update(tx, &c)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "colorant", c.ID, fmt.Sprintf("%s, %s g/ml, VOC %s g/L, %s per litre", c.Label(), Num(c.Density), Num(c.VOC), Num(c.Price)))
	})
}

// Colorants lists colorants by code.
func (s *Service) Colorants(activeOnly bool) (out []Colorant, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.colorants.List(tx, func(c Colorant) bool { return !activeOnly || c.Active })
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, err
}

// Colorant returns one colorant.
func (s *Service) Colorant(id int64) (c Colorant, err error) {
	err = s.db.View(func(tx *store.Tx) error { c, err = s.colorants.Get(tx, id); return err })
	return c, err
}

// SaveBase adds a base when b.ID is zero and changes it otherwise.
func (s *Service) SaveBase(actor string, b Base) (int64, error) {
	if len(b.Sizes) == 0 {
		return 0, fault.Invalid("size_label_1", "Enter at least one can size.")
	}
	for i, x := range b.Sizes {
		for _, y := range b.Sizes[:i] {
			if same(x.Label, y.Label) {
				return 0, fault.Invalid(fmt.Sprintf("size_label_%d", i+1), "Can size %s is entered twice.", x.Label)
			}
		}
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.bases.First(tx, func(x Base) bool {
			return x.ID != b.ID && same(x.Product, b.Product) && same(x.Depth, b.Depth)
		}); dup {
			return fault.Invalid("depth", "%s already exists.", b.Label())
		}
		action := "changed"
		var err error
		if b.ID == 0 {
			action, b.Active = "created", true
			err = s.bases.Insert(tx, &b)
		} else {
			old, gerr := s.bases.Get(tx, b.ID)
			if gerr != nil {
				return gerr
			}
			b.Meta = old.Meta
			err = s.bases.Update(tx, &b)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "base", b.ID, fmt.Sprintf("%s, up to %s ml/L, VOC %s g/L, %d can sizes", b.Label(), Num(b.MaxTint), Num(b.VOC), len(b.Sizes)))
	})
	return b.ID, err
}

// Bases lists bases by product and depth.
func (s *Service) Bases(activeOnly bool) (out []Base, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.bases.List(tx, func(b Base) bool { return !activeOnly || b.Active })
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label() < out[j].Label() })
	return out, err
}

// InkRow is a colorant with its drawdown in a base.
type InkRow struct {
	Colorant Colorant
	Drawdown Drawdown
	Known    bool
}

// BaseView is a base page.
type BaseView struct {
	Base     Base
	Colour   Lab
	Inks     []InkRow
	Known    int
	Formulas int
	History  []audit.Entry
}

// BaseDetail loads a base page.
func (s *Service) BaseDetail(id int64) (v BaseView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Base, err = s.bases.Get(tx, id); err != nil {
			return err
		}
		if !v.Base.Curve.Zero() {
			v.Colour = v.Base.Curve.Lab()
		}
		for _, c := range s.colorants.List(tx, nil) {
			d, ok := s.drawdowns.First(tx, func(d Drawdown) bool { return d.BaseID == id && d.ColorantID == c.ID })
			if ok || c.Active {
				v.Inks = append(v.Inks, InkRow{c, d, ok})
			}
			if ok {
				v.Known++
			}
		}
		v.Formulas = s.formulas.Count(tx, func(f Formula) bool { return f.BaseID == id && f.State == Approved })
		v.History = s.log.For(tx, "base", id)
		return nil
	})
	sort.SliceStable(v.Inks, func(i, j int) bool { return v.Inks[i].Colorant.Code < v.Inks[j].Colorant.Code })
	return v, err
}

// SaveDrawdown stores or replaces the drawdown of a colorant in a base.
func (s *Service) SaveDrawdown(actor string, d Drawdown) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.bases.Get(tx, d.BaseID)
		if err != nil {
			return err
		}
		if b.Curve.Zero() {
			return fault.Invalid("", "Enter the reflectance of the untinted base first.")
		}
		c, err := s.colorants.Get(tx, d.ColorantID)
		if err != nil {
			return fault.Invalid("colorant_id", "Choose a colorant.")
		}
		if DeltaE(b.Curve.Lab(), d.Curve.Lab()) < 1 {
			return fault.Invalid("curve", "This film looks like the untinted base. Use more colorant, so that the effect can be measured.")
		}
		d.By = actor
		old, exists := s.drawdowns.First(tx, func(x Drawdown) bool { return x.BaseID == d.BaseID && x.ColorantID == d.ColorantID })
		if exists {
			d.Meta = old.Meta
			err = s.drawdowns.Update(tx, &d)
		} else {
			err = s.drawdowns.Insert(tx, &d)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, "set drawdown", "base", b.ID, fmt.Sprintf("%s with %s ml/L: %s", c.Code, Num(d.Amount), d.Curve.Lab()))
	})
}

// mixer builds the colour model of a base from its drawdowns.
func (s *Service) mixer(tx *store.Tx, b Base, activeOnly bool) (*Mixer, error) {
	if b.Curve.Zero() {
		return nil, fault.Invalid("", "%s has no reflectance curve. Recipes cannot be calculated for it.", b.Label())
	}
	m := newMixer(s.rules(tx).surface(), b.Curve, b.MaxTint)
	for _, d := range s.drawdowns.List(tx, func(d Drawdown) bool { return d.BaseID == b.ID }) {
		c, err := s.colorants.Get(tx, d.ColorantID)
		if err != nil {
			return nil, err
		}
		if c.Active || !activeOnly {
			m.learn(c.ID, d.Amount, d.Curve, c.Price/1000)
		}
	}
	if len(m.Inks) == 0 {
		return nil, fault.Invalid("", "%s has no colorant drawdowns. Recipes cannot be calculated for it.", b.Label())
	}
	return m, nil
}

// SaveDispenser adds a dispenser when d.ID is zero and changes it otherwise.
func (s *Service) SaveDispenser(actor string, d Dispenser) (int64, error) {
	if d.Least < d.Step {
		return 0, fault.Invalid("least", "The smallest dose cannot be below the step.")
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.dispensers.First(tx, func(x Dispenser) bool { return x.ID != d.ID && same(x.Code, d.Code) }); dup {
			return fault.Invalid("code", "Dispenser %s already exists.", d.Code)
		}
		action := "changed"
		var err error
		if d.ID == 0 {
			action, d.Active = "created", true
			err = s.dispensers.Insert(tx, &d)
		} else {
			old, gerr := s.dispensers.Get(tx, d.ID)
			if gerr != nil {
				return gerr
			}
			if _, used := s.jobs.First(tx, func(j Job) bool { return j.DispenserID == d.ID && j.State == Waiting }); used && (!d.Active || d.Step != old.Step) {
				return fault.Invalid("", "Jobs wait for %s. Finish or cancel them first.", old.Code)
			}
			d.Meta, d.PurgedAt, d.PurgedBy = old.Meta, old.PurgedAt, old.PurgedBy
			err = s.dispensers.Update(tx, &d)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "dispenser", d.ID, fmt.Sprintf("%s, step %s ml, smallest dose %s ml", d.Label(), Num(d.Step), Num(d.Least)))
	})
	return d.ID, err
}

// Purge records that all nozzles were purged.
func (s *Service) Purge(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, err := s.dispensers.Get(tx, id)
		if err != nil {
			return err
		}
		d.PurgedAt, d.PurgedBy = time.Now().UTC(), actor
		if err := s.dispensers.Update(tx, &d); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "purged", "dispenser", id, d.Code)
	})
}

// SaveCanister adds a canister or changes its capacity and reserve.
func (s *Service) SaveCanister(actor string, c Canister) error {
	if c.Reserve >= c.Capacity {
		return fault.Invalid("reserve", "The reserve must be below the capacity.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		if _, err := s.dispensers.Get(tx, c.DispenserID); err != nil {
			return err
		}
		col, err := s.colorants.Get(tx, c.ColorantID)
		if err != nil || !col.Active {
			return fault.Invalid("colorant_id", "Choose a colorant from the list.")
		}
		old, exists := s.canisters.First(tx, func(x Canister) bool { return x.DispenserID == c.DispenserID && x.ColorantID == c.ColorantID })
		if exists {
			if old.Level > c.Capacity {
				return fault.Invalid("capacity", "The canister holds %s ml now.", Num(old.Level))
			}
			old.Capacity, old.Reserve = c.Capacity, c.Reserve
			c = old
			err = s.canisters.Update(tx, &c)
		} else {
			err = s.canisters.Insert(tx, &c)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, "set canister", "dispenser", c.DispenserID, fmt.Sprintf("%s: %s ml, reserve %s ml", col.Code, Num(c.Capacity), Num(c.Reserve)))
	})
}

func (s *Service) canister(tx *store.Tx, id int64) (Canister, Colorant, error) {
	c, err := s.canisters.Get(tx, id)
	if err != nil {
		return c, Colorant{}, err
	}
	col, err := s.colorants.Get(tx, c.ColorantID)
	return c, col, err
}

// Refill adds colorant to a canister.
func (s *Service) Refill(actor string, id int64, volume float64, lot string) (int64, error) {
	var owner int64
	err := s.db.Update(func(tx *store.Tx) error {
		c, col, err := s.canister(tx, id)
		if err != nil {
			return err
		}
		owner = c.DispenserID
		if c.Level+volume > c.Capacity+0.5 {
			return fault.Invalid("", "Only %s ml fit into the canister of %s.", Num(c.Capacity-c.Level), col.Code)
		}
		c.Level, c.Lot = round4(c.Level+volume), lot
		if err := s.canisters.Update(tx, &c); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "refilled", "dispenser", owner, fmt.Sprintf("%s: %s ml of lot %s, now %s ml", col.Code, Num(volume), lot, Num(c.Level)))
	})
	return owner, err
}

// CheckPump compares a weighed dose with the ordered volume. The dose leaves
// the canister. Volume = weight / density.
func (s *Service) CheckPump(actor string, id int64, ordered, grams float64) (int64, float64, error) {
	var owner int64
	var off float64
	err := s.db.Update(func(tx *store.Tx) error {
		c, col, err := s.canister(tx, id)
		if err != nil {
			return err
		}
		owner = c.DispenserID
		volume := grams / col.Density
		off = (volume - ordered) / ordered * 100
		if off > 100 || off < -100 {
			return fault.Invalid("", "%s g are %s ml of %s. Check volume and weight.", Num(grams), Num(volume), col.Code)
		}
		if volume > c.Level {
			return fault.Invalid("", "The canister of %s holds only %s ml.", col.Code, Num(c.Level))
		}
		c.Level, c.CheckedAt, c.Error = round4(c.Level-volume), time.Now().UTC(), round2(off)
		if err := s.canisters.Update(tx, &c); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "checked pump", "dispenser", owner, fmt.Sprintf("%s: ordered %s ml, weighed %s g, error %+.2f %%", col.Code, Num(ordered), Num(grams), off))
	})
	return owner, off, err
}

// SetLevel corrects the level after looking into the canister.
func (s *Service) SetLevel(actor string, id int64, level float64) (int64, error) {
	var owner int64
	err := s.db.Update(func(tx *store.Tx) error {
		c, col, err := s.canister(tx, id)
		if err != nil {
			return err
		}
		owner = c.DispenserID
		if level > c.Capacity {
			return fault.Invalid("", "The canister of %s takes %s ml.", col.Code, Num(c.Capacity))
		}
		was := c.Level
		c.Level = level
		if err := s.canisters.Update(tx, &c); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "corrected level", "dispenser", owner, fmt.Sprintf("%s: %s ml, was %s ml", col.Code, Num(level), Num(was)))
	})
	return owner, err
}

// CanisterRow is a canister with its colorant and problems.
type CanisterRow struct {
	Canister Canister
	Colorant Colorant
	Problem  string // the pump may not be used
}

// DispenserView is a dispenser with its canisters.
type DispenserView struct {
	Dispenser Dispenser
	Canisters []CanisterRow
	PurgeDue  bool
	History   []audit.Entry
}

// Problems counts canisters that are low or blocked.
func (v DispenserView) Problems() int {
	n := 0
	for _, c := range v.Canisters {
		if c.Problem != "" || c.Canister.Low() {
			n++
		}
	}
	return n
}

func pumpProblem(c Canister, r Settings) string {
	switch {
	case c.CheckedAt.IsZero():
		return "Pump never checked"
	case time.Since(c.CheckedAt) > time.Duration(r.CalDays)*24*time.Hour:
		return "Pump check is too old"
	case c.Error > r.CalTol || c.Error < -r.CalTol:
		return fmt.Sprintf("Pump error %+.1f %%", c.Error)
	}
	return ""
}

func purgeDue(d Dispenser, r Settings) bool {
	return time.Since(d.PurgedAt).Hours() > r.PurgeHours
}

func (s *Service) dispenserView(tx *store.Tx, d Dispenser) (DispenserView, error) {
	r := s.rules(tx)
	v := DispenserView{Dispenser: d, PurgeDue: purgeDue(d, r)}
	for _, c := range s.canisters.List(tx, func(c Canister) bool { return c.DispenserID == d.ID }) {
		col, err := s.colorants.Get(tx, c.ColorantID)
		if err != nil {
			return v, err
		}
		v.Canisters = append(v.Canisters, CanisterRow{c, col, pumpProblem(c, r)})
	}
	sort.SliceStable(v.Canisters, func(i, j int) bool { return v.Canisters[i].Colorant.Code < v.Canisters[j].Colorant.Code })
	return v, nil
}

// Dispensers lists dispensers with their canisters.
func (s *Service) Dispensers(activeOnly bool) (out []DispenserView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, d := range s.dispensers.List(tx, func(d Dispenser) bool { return !activeOnly || d.Active }) {
			v, err := s.dispenserView(tx, d)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Dispenser.Code < out[j].Dispenser.Code })
	return out, err
}

// DispenserDetail loads a dispenser page.
func (s *Service) DispenserDetail(id int64) (v DispenserView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		d, err := s.dispensers.Get(tx, id)
		if err != nil {
			return err
		}
		if v, err = s.dispenserView(tx, d); err != nil {
			return err
		}
		v.History = s.log.For(tx, "dispenser", id)
		return nil
	})
	return v, err
}

func contains(search string, fields ...string) bool {
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), strings.ToLower(strings.TrimSpace(search)))
}
