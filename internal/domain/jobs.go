package domain

import (
	"fmt"
	"sort"
	"time"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/audit"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/fault"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/store"
)

// Order is a new job.
type Order struct {
	FormulaID   int64
	DispenserID int64
	Size        string
	Count       int
	Customer    string
	Note        string
}

// CreateJob calculates the doses for one can and checks that they fit.
func (s *Service) CreateJob(actor string, o Order) (int64, error) {
	var j Job
	err := s.db.Update(func(tx *store.Tx) error {
		f, err := s.formulas.Get(tx, o.FormulaID)
		if err != nil {
			return err
		}
		b, err := s.bases.Get(tx, f.BaseID)
		if err != nil {
			return err
		}
		size, ok := b.Size(o.Size)
		if !ok {
			return fault.Invalid("size", "Choose a can size.")
		}
		switch {
		case f.State != Approved && f.State != Draft:
			return fault.Invalid("", "This formula is %s.", f.State)
		case f.State == Draft && !size.Sample:
			return fault.Invalid("size", "A draft formula can only be tinted in a sample can.")
		case !b.Active:
			return fault.Invalid("", "%s is not in use.", b.Label())
		}
		d, err := s.dispensers.Get(tx, o.DispenserID)
		if err != nil || !d.Active {
			return fault.Invalid("dispenser_id", "Choose a dispenser.")
		}
		j = Job{FormulaID: f.ID, DispenserID: d.ID, Customer: o.Customer, Note: o.Note, Size: size, Count: o.Count, State: Waiting, By: actor, Price: size.Price}
		j.Doses = doses(f.Parts, size.Litres, d.Step)
		vocs := map[int64]float64{}
		for i, x := range j.Doses {
			c, err := s.colorants.Get(tx, x.ColorantID)
			if err != nil {
				return err
			}
			if _, ok := s.canisters.First(tx, func(k Canister) bool { return k.DispenserID == d.ID && k.ColorantID == c.ID }); !ok {
				return fault.Invalid("dispenser_id", "%s has no canister with %s.", d.Code, c.Code)
			}
			if x.Volume < d.Least {
				return fault.Invalid("size", "%s needs %s ml of %s. %s cannot dispense less than %s ml. Choose a larger can.", size.Label, Num(f.Parts[i].Amount*size.Litres), c.Code, d.Code, Num(d.Least))
			}
			vocs[c.ID] = c.VOC
			j.Cost += x.Volume / 1000 * c.Price
		}
		if j.Tint() > size.Room+1e-6 {
			return fault.Invalid("size", "%s ml of colorant do not fit: %s has room for %s ml.", Num(j.Tint()), size.Label, Num(size.Room))
		}
		j.VOC = round2(voc(b.VOC, size.Litres, j.Doses, func(id int64) float64 { return vocs[id] }))
		if b.VOCLimit > 0 && j.VOC > b.VOCLimit {
			return fault.Invalid("", "The tinted paint has %s g/L VOC. The limit entered for %s is %s g/L.", Num(j.VOC), b.Label(), Num(b.VOCLimit))
		}
		j.ShiftDE, j.HasShift = s.shift(tx, b, f, j)
		if err := s.jobs.Insert(tx, &j); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "ordered", "job", j.ID, fmt.Sprintf("%d x %s of %s, %s ml colorant per can", j.Count, size.Label, b.Label(), Num(j.Tint())))
	})
	return j.ID, err
}

// shift predicts how much the rounding of the doses changes the colour. It is
// largest for small cans.
func (s *Service) shift(tx *store.Tx, b Base, f Formula, j Job) (float64, bool) {
	m, err := s.mixer(tx, b, false)
	if err != nil {
		return 0, false
	}
	rounded := make([]Part, len(j.Doses))
	for i, d := range j.Doses {
		rounded[i] = Part{d.ColorantID, d.Volume / j.Size.Litres}
	}
	x, ok1 := m.predict(f.Parts)
	y, ok2 := m.predict(rounded)
	if !ok1 || !ok2 {
		return 0, false
	}
	return round2(DeltaE(x.Lab(), y.Lab())), true
}

// Dispensed records tinted cans and takes the colorant from the canisters.
func (s *Service) Dispensed(actor string, id int64, cans int) (Job, error) {
	var j Job
	err := s.db.Update(func(tx *store.Tx) error {
		var err error
		if j, err = s.jobs.Get(tx, id); err != nil {
			return err
		}
		if j.State != Waiting {
			return fault.Invalid("", "%s is %s.", j.Number(), j.StateText())
		}
		if cans < 1 || cans > j.Left() {
			return fault.Invalid("cans", "%d can(s) are left to tint.", j.Left())
		}
		d, err := s.dispensers.Get(tx, j.DispenserID)
		if err != nil {
			return err
		}
		r := s.rules(tx)
		if purgeDue(d, r) {
			return fault.Invalid("", "Purge the nozzles of %s first. Dried colorant changes the dose.", d.Code)
		}
		for _, x := range j.Doses {
			c, ok := s.canisters.First(tx, func(c Canister) bool { return c.DispenserID == d.ID && c.ColorantID == x.ColorantID })
			if !ok {
				return fault.Invalid("", "A canister was removed from %s.", d.Code)
			}
			col, err := s.colorants.Get(tx, x.ColorantID)
			if err != nil {
				return err
			}
			if p := pumpProblem(c, r); p != "" {
				return fault.Invalid("", "%s: %s. Check the pump first.", col.Code, p)
			}
			need := x.Volume * float64(cans)
			if c.Level-need < c.Reserve-1e-6 {
				return fault.Invalid("", "%s: %s ml are needed and %s ml can be used. Refill the canister.", col.Code, Num(need), Num(max(c.Level-c.Reserve, 0)))
			}
			c.Level = round4(c.Level - need)
			if err := s.canisters.Update(tx, &c); err != nil {
				return err
			}
		}
		j.Done += cans
		if j.Left() == 0 {
			j.State = Tinted
		}
		if err := s.jobs.Update(tx, &j); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "tinted", "job", id, fmt.Sprintf("%d can(s), %d of %d done", cans, j.Done, j.Count))
	})
	return j, err
}

// CheckJob records that the cans were shaken and the colour was compared.
func (s *Service) CheckJob(actor string, id int64) error {
	return s.move(actor, id, Tinted, Ready, "checked", "", func(j *Job) { j.CheckedBy = actor })
}

// CollectJob records the handover to the customer.
func (s *Service) CollectJob(actor string, id int64) error {
	return s.move(actor, id, Ready, Collected, "collected", "", func(j *Job) { j.FinishedAt = time.Now().UTC() })
}

func (s *Service) move(actor string, id int64, from, to, action, detail string, change func(*Job)) error {
	return s.db.Update(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if j.State != from {
			return fault.Invalid("", "%s is in the state %q.", j.Number(), j.StateText())
		}
		j.State = to
		change(&j)
		if err := s.jobs.Update(tx, &j); err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "job", id, detail)
	})
}

// CancelJob stops a job. Cans that are already tinted become mistints.
func (s *Service) CancelJob(actor string, id int64, reason string) error {
	if reason == "" {
		return fault.Invalid("reason", "Give the reason.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if j.State == Collected || j.State == Cancelled {
			return fault.Invalid("", "%s is already finished.", j.Number())
		}
		if j.Done > 0 {
			if err := s.shelve(tx, actor, j, j.Done, reason, nil); err != nil {
				return err
			}
		}
		j.State, j.FinishedAt = Cancelled, time.Now().UTC()
		if err := s.jobs.Update(tx, &j); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "cancelled", "job", id, reason)
	})
}

// Mistinted takes wrong cans out of a job. They must be tinted again.
func (s *Service) Mistinted(actor string, id int64, cans int, reason string, measured *Lab) error {
	if reason == "" {
		return fault.Invalid("reason", "Give the reason.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if j.State == Collected || j.State == Cancelled || cans < 1 || cans > j.Done {
			return fault.Invalid("cans", "%d can(s) of this job are tinted.", j.Done)
		}
		if err := s.shelve(tx, actor, j, cans, reason, measured); err != nil {
			return err
		}
		j.Done -= cans
		j.State, j.CheckedBy = Waiting, ""
		if err := s.jobs.Update(tx, &j); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "mistint", "job", id, fmt.Sprintf("%d can(s): %s", cans, reason))
	})
}

func (s *Service) shelve(tx *store.Tx, actor string, j Job, cans int, reason string, measured *Lab) error {
	f, err := s.formulas.Get(tx, j.FormulaID)
	if err != nil {
		return err
	}
	c, err := s.colours.Get(tx, f.ColourID)
	if err != nil {
		return err
	}
	m := Mistint{JobID: j.ID, BaseID: f.BaseID, Size: j.Size, Count: cans, Colour: c.Target, Reason: reason, Loss: j.Price * float64(cans), State: OnShelf, By: actor}
	if measured != nil {
		if err := checkLab("l", *measured); err != nil {
			return err
		}
		m.Colour = *measured
	}
	return s.mistints.Insert(tx, &m)
}

// EndMistint records that a mistint was sold or disposed of.
func (s *Service) EndMistint(actor string, id int64, state string) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, err := s.mistints.Get(tx, id)
		if err != nil {
			return err
		}
		if m.State != OnShelf {
			return fault.Invalid("", "This mistint is no longer on the shelf.")
		}
		m.State, m.EndedAt = state, time.Now().UTC()
		if err := s.mistints.Update(tx, &m); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "mistint "+state, "job", m.JobID, fmt.Sprintf("%d x %s", m.Count, m.Size.Label))
	})
}

// MistintRow is a mistint with its base and job.
type MistintRow struct {
	Mistint Mistint
	Base    Base
	Job     Job
}

// Mistints lists mistints, newest first.
func (s *Service) Mistints(state string) (out []MistintRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		list := s.mistints.List(tx, func(m Mistint) bool { return state == "" || m.State == state })
		for i := len(list) - 1; i >= 0; i-- {
			b, err := s.bases.Get(tx, list[i].BaseID)
			if err != nil {
				return err
			}
			j, err := s.jobs.Get(tx, list[i].JobID)
			if err != nil {
				return err
			}
			out = append(out, MistintRow{list[i], b, j})
		}
		return nil
	})
	return out, err
}

// DoseRow is a dose with its colorant and canister.
type DoseRow struct {
	Dose     Dose
	Colorant Colorant
	Canister Canister
	Problem  string
}

// JobView is a job with everything around it.
type JobView struct {
	Job       Job
	Formula   Formula
	Colour    Colour
	Base      Base
	Dispenser Dispenser
	Doses     []DoseRow
	PerLitre  []PartRow
	Problem   string // the job cannot be tinted now
	Mistints  []Mistint
	History   []audit.Entry
}

func (s *Service) jobView(tx *store.Tx, j Job) (v JobView, err error) {
	v.Job = j
	if v.Formula, err = s.formulas.Get(tx, j.FormulaID); err != nil {
		return v, err
	}
	if v.Colour, err = s.colours.Get(tx, v.Formula.ColourID); err != nil {
		return v, err
	}
	if v.Base, err = s.bases.Get(tx, v.Formula.BaseID); err != nil {
		return v, err
	}
	if v.Dispenser, err = s.dispensers.Get(tx, j.DispenserID); err != nil {
		return v, err
	}
	r := s.rules(tx)
	if purgeDue(v.Dispenser, r) {
		v.Problem = "Purge the nozzles first"
	}
	for _, d := range j.Doses {
		row := DoseRow{Dose: d}
		if row.Colorant, err = s.colorants.Get(tx, d.ColorantID); err != nil {
			return v, err
		}
		row.Canister, _ = s.canisters.First(tx, func(c Canister) bool { return c.DispenserID == j.DispenserID && c.ColorantID == d.ColorantID })
		if row.Problem = pumpProblem(row.Canister, r); row.Problem == "" && row.Canister.Level-d.Volume < row.Canister.Reserve {
			row.Problem = "Refill the canister"
		}
		if row.Problem != "" && v.Problem == "" {
			v.Problem = row.Colorant.Code + ": " + row.Problem
		}
		v.Doses = append(v.Doses, row)
	}
	return v, nil
}

// JobDetail loads a job page.
func (s *Service) JobDetail(id int64) (v JobView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if v, err = s.jobView(tx, j); err != nil {
			return err
		}
		if v.PerLitre, err = s.partRows(tx, v.Formula.Parts); err != nil {
			return err
		}
		v.Mistints = s.mistints.List(tx, func(m Mistint) bool { return m.JobID == id })
		v.History = s.log.For(tx, "job", id)
		return nil
	})
	return v, err
}

// Jobs lists jobs, newest first. State "open" means not finished.
func (s *Service) Jobs(search, state string) (out []JobView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		list := s.jobs.List(tx, func(j Job) bool {
			return state == "" || j.State == state || (state == "open" && j.State != Collected && j.State != Cancelled)
		})
		for i := len(list) - 1; i >= 0; i-- {
			v, err := s.jobView(tx, list[i])
			if err != nil {
				return err
			}
			if contains(search, v.Job.Number(), v.Job.Customer, v.Colour.Label(), v.Base.Label()) {
				out = append(out, v)
			}
		}
		return nil
	})
	return out, err
}

// Usage is the consumption of a colorant.
type Usage struct {
	Colorant Colorant
	ML       float64
	Cost     float64
}

// Sales are the cans of a base.
type Sales struct {
	Base   Base
	Cans   int
	Litres float64
	Value  float64
	Tint   float64 // cost of colorant
}

// Report covers jobs collected and mistints made in a period.
type Report struct {
	Jobs     []JobView
	Cans     int
	Litres   float64
	Value    float64
	Tint     float64
	Mistints int // cans
	Loss     float64
	Matches  int // customer matches made
	Trials   int
	FirstHit int // formulas whose first trial was in tolerance
	Tried    int // formulas with a first trial in the period
	Sales    []Sales
	Usage    []Usage
	Reasons  map[string]int
}

// MistintRate is the share of mistinted cans in %.
func (r Report) MistintRate() float64 { return percent(r.Mistints, r.Cans+r.Mistints) }

// HitRate is the share of formulas that were right in the first trial, in %.
func (r Report) HitRate() float64 { return percent(r.FirstHit, r.Tried) }

func percent(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return float64(n) / float64(of) * 100
}

// Report calculates the figures from from up to to.
func (s *Service) Report(from, to time.Time) (r Report, err error) {
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	r.Reasons = map[string]int{}
	err = s.db.View(func(tx *store.Tx) error {
		sales, use := map[int64]*Sales{}, map[int64]*Usage{}
		for _, j := range s.jobs.List(tx, func(j Job) bool { return j.State == Collected && in(j.FinishedAt) }) {
			v, err := s.jobView(tx, j)
			if err != nil {
				return err
			}
			n := float64(j.Count)
			r.Jobs = append(r.Jobs, v)
			r.Cans += j.Count
			r.Litres += n * j.Size.Litres
			r.Value += n * j.Price
			r.Tint += n * j.Cost
			x := sales[v.Base.ID]
			if x == nil {
				x = &Sales{Base: v.Base}
				sales[v.Base.ID] = x
			}
			x.Cans += j.Count
			x.Litres += n * j.Size.Litres
			x.Value += n * j.Price
			x.Tint += n * j.Cost
			for _, d := range v.Doses {
				u := use[d.Colorant.ID]
				if u == nil {
					u = &Usage{Colorant: d.Colorant}
					use[d.Colorant.ID] = u
				}
				u.ML += n * d.Dose.Volume
				u.Cost += n * d.Dose.Volume / 1000 * d.Colorant.Price
			}
		}
		for _, m := range s.mistints.List(tx, func(m Mistint) bool { return in(m.CreatedAt) }) {
			r.Mistints += m.Count
			r.Loss += m.Loss
			r.Reasons[m.Reason] += m.Count
		}
		r.Matches = s.colours.Count(tx, func(c Colour) bool { return c.Kind == Match && in(c.CreatedAt) })
		first := map[int64]bool{}
		for _, t := range s.trials.List(tx, nil) {
			seen := first[t.FormulaID]
			first[t.FormulaID] = true
			if !in(t.CreatedAt) {
				continue
			}
			r.Trials++
			if !seen {
				r.Tried++
				if t.Pass {
					r.FirstHit++
				}
			}
		}
		for _, x := range sales {
			r.Sales = append(r.Sales, *x)
		}
		for _, u := range use {
			r.Usage = append(r.Usage, *u)
		}
		return nil
	})
	sort.Slice(r.Sales, func(i, j int) bool { return r.Sales[i].Base.Label() < r.Sales[j].Base.Label() })
	sort.Slice(r.Usage, func(i, j int) bool { return r.Usage[i].Colorant.Code < r.Usage[j].Colorant.Code })
	return r, err
}
