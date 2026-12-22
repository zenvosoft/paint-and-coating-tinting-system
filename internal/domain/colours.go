package domain

import (
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/audit"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/fault"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/store"
)

func checkLab(field string, x Lab) error {
	if x.L < 0 || x.L > 100 || x.A < -128 || x.A > 128 || x.B < -128 || x.B > 128 {
		return fault.Invalid(field, "L* must be 0 to 100, a* and b* must be -128 to 128.")
	}
	return nil
}

// SaveColour adds a colour when c.ID is zero and changes it otherwise. With a
// spectrum, the target is calculated from it.
func (s *Service) SaveColour(actor string, c Colour) (int64, error) {
	if !c.Curve.Zero() {
		c.Target = c.Curve.Lab()
	}
	if err := checkLab("l", c.Target); err != nil {
		return 0, err
	}
	if c.Kind == Match && c.Customer == "" {
		return 0, fault.Invalid("customer", "Enter the customer of the match.")
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if c.ID == 0 {
			return s.addColour(tx, actor, &c)
		}
		old, err := s.colours.Get(tx, c.ID)
		if err != nil {
			return err
		}
		if err := s.uniqueColour(tx, c); err != nil {
			return err
		}
		if c.Curve.Zero() == old.Curve.Zero() && DeltaE(old.Target, c.Target) < 0.05 {
			c.Target, c.Curve = old.Target, old.Curve // the form rounds the values
		}
		if old.Target != c.Target {
			if _, used := s.formulas.First(tx, func(f Formula) bool { return f.ColourID == c.ID && f.State == Approved }); used {
				return fault.Invalid("l", "Formulas are approved for this target. Add a new colour, or stop the formulas first.")
			}
		}
		c.Meta = old.Meta
		if err := s.colours.Update(tx, &c); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "colour", c.ID, fmt.Sprintf("%s, %s", c.Label(), c.Target))
	})
	return c.ID, err
}

func (s *Service) uniqueColour(tx *store.Tx, c Colour) error {
	if _, dup := s.colours.First(tx, func(x Colour) bool { return x.ID != c.ID && same(x.Code, c.Code) }); dup {
		return fault.Invalid("code", "Colour %s already exists.", c.Code)
	}
	return nil
}

func (s *Service) addColour(tx *store.Tx, actor string, c *Colour) error {
	if err := s.uniqueColour(tx, *c); err != nil {
		return err
	}
	c.Active = true
	if err := s.colours.Insert(tx, c); err != nil {
		return err
	}
	return s.log.Add(tx, actor, "created", "colour", c.ID, fmt.Sprintf("%s, %s", c.Label(), c.Target))
}

// ColourRow is a colour in a list.
type ColourRow struct {
	Colour Colour
	Bases  []string // with an approved formula
	Drafts int
}

// Colours lists colours by code. Kind can be empty.
func (s *Service) Colours(search, kind string) (out []ColourRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, c := range s.colours.List(tx, func(c Colour) bool {
			return (kind == "" || c.Kind == kind) && contains(search, c.Code, c.Name, c.Card, c.Customer, c.Project)
		}) {
			row := ColourRow{Colour: c}
			for _, f := range s.formulas.List(tx, func(f Formula) bool { return f.ColourID == c.ID }) {
				if f.State == Draft {
					row.Drafts++
				}
				if f.State == Approved {
					b, err := s.bases.Get(tx, f.BaseID)
					if err != nil {
						return err
					}
					row.Bases = append(row.Bases, b.Label())
				}
			}
			out = append(out, row)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Colour.Code < out[j].Colour.Code })
	return out, err
}

// PartRow is an amount with its colorant.
type PartRow struct {
	Colorant Colorant
	Amount   float64
}

// AmountText prints the amount.
func (p PartRow) AmountText() string { return Num(p.Amount) }

// FormulaRow is a formula with its base.
type FormulaRow struct {
	Formula Formula
	Base    Base
	Parts   []PartRow
}

func (s *Service) partRows(tx *store.Tx, parts []Part) ([]PartRow, error) {
	var out []PartRow
	for _, p := range parts {
		c, err := s.colorants.Get(tx, p.ColorantID)
		if err != nil {
			return nil, err
		}
		out = append(out, PartRow{c, p.Amount})
	}
	return out, nil
}

// Near is a stored colour or mistint close to a target.
type Near struct {
	Colour  Colour
	DE      float64
	Words   string
	Bases   []FormulaRow
	Mistint Mistint
	Base    Base // of the mistint
}

// ColourView is a colour page.
type ColourView struct {
	Colour   Colour
	Formulas []FormulaRow // newest first
	Near     []Near       // other colours with an approved formula
	Shelf    []Near       // mistints
	History  []audit.Entry
}

// ColourDetail loads a colour page.
func (s *Service) ColourDetail(id int64) (v ColourView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Colour, err = s.colours.Get(tx, id); err != nil {
			return err
		}
		list := s.formulas.List(tx, func(f Formula) bool { return f.ColourID == id })
		for i := len(list) - 1; i >= 0; i-- {
			r, err := s.formulaRow(tx, list[i])
			if err != nil {
				return err
			}
			v.Formulas = append(v.Formulas, r)
		}
		if v.Near, v.Shelf, err = s.near(tx, v.Colour.Target, id); err != nil {
			return err
		}
		v.History = s.log.For(tx, "colour", id)
		return nil
	})
	return v, err
}

func (s *Service) formulaRow(tx *store.Tx, f Formula) (r FormulaRow, err error) {
	r.Formula = f
	if r.Base, err = s.bases.Get(tx, f.BaseID); err != nil {
		return r, err
	}
	r.Parts, err = s.partRows(tx, f.Parts)
	return r, err
}

// near finds stored colours within 5 units that can be tinted now, and
// mistints on the shelf. It saves a new match when the shop has one already.
func (s *Service) near(tx *store.Tx, target Lab, except int64) (colours, shelf []Near, err error) {
	for _, c := range s.colours.List(tx, func(c Colour) bool { return c.ID != except && c.Active }) {
		n := Near{Colour: c, DE: DeltaE(target, c.Target), Words: Direction(target, c.Target)}
		if n.DE > 5 {
			continue
		}
		for _, f := range s.formulas.List(tx, func(f Formula) bool { return f.ColourID == c.ID && f.State == Approved }) {
			r, err := s.formulaRow(tx, f)
			if err != nil {
				return nil, nil, err
			}
			n.Bases = append(n.Bases, r)
		}
		if len(n.Bases) > 0 {
			colours = append(colours, n)
		}
	}
	for _, m := range s.mistints.List(tx, func(m Mistint) bool { return m.State == OnShelf }) {
		if de := DeltaE(target, m.Colour); de <= 5 {
			b, err := s.bases.Get(tx, m.BaseID)
			if err != nil {
				return nil, nil, err
			}
			shelf = append(shelf, Near{DE: de, Words: Direction(target, m.Colour), Mistint: m, Base: b})
		}
	}
	for _, list := range []*[]Near{&colours, &shelf} {
		l := *list
		sort.SliceStable(l, func(i, j int) bool { return l[i].DE < l[j].DE })
		*list = l[:min(len(l), 6)]
	}
	return colours, shelf, nil
}

// Field is a hidden value of a form that saves a calculated recipe.
type Field struct{ Name, Value string }

func fields(parts []PartRow) (out []Field) {
	for i, p := range parts {
		out = append(out, Field{fmt.Sprintf("part_%d", i+1), strconv.FormatInt(p.Colorant.ID, 10)},
			Field{fmt.Sprintf("amount_%d", i+1), strconv.FormatFloat(p.Amount, 'f', -1, 64)})
	}
	return out
}

// Option is a calculated recipe with its colorants.
type Option struct {
	No     int
	Recipe Recipe
	Parts  []PartRow
}

// Fields are the form values that save the recipe.
func (o Option) Fields() []Field { return fields(o.Parts) }

// Fields are the form values that save the corrected recipe.
func (x Fix) Fields() []Field { return fields(x.Parts) }

// MatchView is the result of a calculation.
type MatchView struct {
	Colour  Colour
	Base    Base
	Options []Option
	Inks    int
	Failed  string // why nothing could be calculated
}

// Calculate finds recipes for a colour in a base.
func (s *Service) Calculate(colourID, baseID int64) (v MatchView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Colour, err = s.colours.Get(tx, colourID); err != nil {
			return err
		}
		return s.calculate(tx, baseID, &v)
	})
	return v, err
}

// CalculateFor finds recipes for a target that is not stored.
func (s *Service) CalculateFor(target Lab, curve Spectrum, baseID int64) (v MatchView, err error) {
	if !curve.Zero() {
		target = curve.Lab()
	}
	if err := checkLab("lab", target); err != nil {
		return v, err
	}
	v.Colour = Colour{Target: target, Curve: curve}
	err = s.db.View(func(tx *store.Tx) error { return s.calculate(tx, baseID, &v) })
	return v, err
}

func (s *Service) calculate(tx *store.Tx, baseID int64, v *MatchView) error {
	var err error
	if v.Base, err = s.bases.Get(tx, baseID); err != nil {
		return err
	}
	m, err := s.mixer(tx, v.Base, true)
	if f, ok := fault.As(err); ok {
		v.Failed = f.Message
		return nil
	} else if err != nil {
		return err
	}
	v.Inks = len(m.Inks)
	for _, r := range m.match(v.Colour.Target, v.Colour.Curve, 5) {
		p, err := s.partRows(tx, r.Parts)
		if err != nil {
			return err
		}
		v.Options = append(v.Options, Option{len(v.Options) + 1, r, p})
	}
	return nil
}

func (s *Service) checkParts(tx *store.Tx, b Base, parts []Part) error {
	if len(parts) == 0 {
		return fault.Invalid("part_1", "Enter at least one colorant.")
	}
	total := 0.0
	seen := map[int64]bool{}
	for _, p := range parts {
		c, err := s.colorants.Get(tx, p.ColorantID)
		if err != nil || !c.Active {
			return fault.Invalid("part_1", "Choose colorants from the list.")
		}
		if seen[p.ColorantID] {
			return fault.Invalid("part_1", "%s is entered twice.", c.Code)
		}
		seen[p.ColorantID] = true
		if p.Amount <= 0 {
			return fault.Invalid("part_1", "The amount of %s must be above zero.", c.Code)
		}
		total += p.Amount
	}
	if total > b.MaxTint+1e-6 {
		return fault.Invalid("part_1", "%s ml/L is more than %s takes (%s ml/L).", Num(total), b.Label(), Num(b.MaxTint))
	}
	return nil
}

// AddFormula stores a draft formula.
func (s *Service) AddFormula(actor string, f Formula) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error { return s.addFormula(tx, actor, &f) })
	return f.ID, err
}

func (s *Service) addFormula(tx *store.Tx, actor string, f *Formula) error {
	c, err := s.colours.Get(tx, f.ColourID)
	if err != nil {
		return err
	}
	b, err := s.bases.Get(tx, f.BaseID)
	if err != nil || !b.Active || !c.Active {
		return fault.Invalid("base_id", "Choose an active base and colour.")
	}
	if err := s.checkParts(tx, b, f.Parts); err != nil {
		return err
	}
	f.No, f.State, f.CreatedBy = 1, Draft, actor
	for _, x := range s.formulas.List(tx, func(x Formula) bool { return x.ColourID == c.ID && x.BaseID == b.ID }) {
		f.No = max(f.No, x.No+1)
	}
	if err := s.formulas.Insert(tx, f); err != nil {
		return err
	}
	return s.log.Add(tx, actor, "created", "formula", f.ID, fmt.Sprintf("%s in %s, version %d: %s ml/L, %s", c.Code, b.Label(), f.No, Num(f.Total()), f.Source))
}

// AddTrial records the measured dry film of a draft formula.
func (s *Service) AddTrial(actor string, id int64, colour Lab, curve Spectrum, note string) (Trial, error) {
	if !curve.Zero() {
		colour = curve.Lab()
	}
	t := Trial{FormulaID: id, Colour: colour, Note: note, By: actor}
	if err := checkLab("l", colour); err != nil {
		return t, err
	}
	err := s.db.Update(func(tx *store.Tx) error {
		f, err := s.formulas.Get(tx, id)
		if err != nil {
			return err
		}
		if f.State != Draft {
			return fault.Invalid("", "Only a draft formula takes a trial.")
		}
		c, err := s.colours.Get(tx, f.ColourID)
		if err != nil {
			return err
		}
		t.DE, t.Words = DeltaE(c.Target, colour), Direction(c.Target, colour)
		t.Pass = round2(t.DE) <= s.rules(tx).MatchTol
		if err := s.trials.Insert(tx, &t); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "trial", "formula", id, fmt.Sprintf("%s, ΔE %.2f, %s", colour, t.DE, t.Words))
	})
	return t, err
}

func (s *Service) lastTrial(tx *store.Tx, id int64) (Trial, bool) {
	list := s.trials.List(tx, func(t Trial) bool { return t.FormulaID == id })
	if len(list) == 0 {
		return Trial{}, false
	}
	return list[len(list)-1], true
}

// ApproveFormula opens a formula for sale. Without a trial in tolerance the
// reason is needed, for example that the customer accepted the sample.
func (s *Service) ApproveFormula(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		f, err := s.formulas.Get(tx, id)
		if err != nil {
			return err
		}
		if f.State != Draft {
			return fault.Invalid("", "This formula is %s.", f.State)
		}
		if t, ok := s.lastTrial(tx, id); reason == "" && !(ok && t.Pass) {
			return fault.Invalid("reason", "There is no trial within tolerance. Give the reason for the approval.")
		}
		f.Reason = reason
		return s.approve(tx, actor, f)
	})
}

func (s *Service) approve(tx *store.Tx, actor string, f Formula) error {
	if old, ok := s.formulas.First(tx, func(x Formula) bool {
		return x.ColourID == f.ColourID && x.BaseID == f.BaseID && x.State == Approved
	}); ok {
		old.State = Replaced
		if err := s.formulas.Update(tx, &old); err != nil {
			return err
		}
		if err := s.log.Add(tx, actor, "replaced", "formula", old.ID, fmt.Sprintf("By version %d", f.No)); err != nil {
			return err
		}
	}
	f.State, f.ApprovedBy, f.ApprovedAt = Approved, actor, time.Now().UTC()
	if err := s.formulas.Update(tx, &f); err != nil {
		return err
	}
	return s.log.Add(tx, actor, "approved", "formula", f.ID, f.Reason)
}

// StopFormula takes a formula out of use.
func (s *Service) StopFormula(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		f, err := s.formulas.Get(tx, id)
		if err != nil {
			return err
		}
		if f.State != Draft && f.State != Approved {
			return fault.Invalid("", "This formula is already %s.", f.State)
		}
		f.State, f.Reason = Stopped, reason
		if err := s.formulas.Update(tx, &f); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "stopped", "formula", id, reason)
	})
}

// Fix is a calculated correction of a formula after a trial.
type Fix struct {
	Recipe   Recipe
	Parts    []PartRow // new amounts in ml per litre
	Add      []PartRow // to add per litre of base in the trial can
	Possible bool
	AddFix   Recipe
	CanAdd   bool
}

// FormulaView is a formula page.
type FormulaView struct {
	Formula   Formula
	Colour    Colour
	Base      Base
	Parts     []PartRow
	Trials    []Trial // newest first
	Predicted Lab
	Expect    float64 // predicted difference to the target
	HasModel  bool
	Fix       Fix
	Jobs      int
	History   []audit.Entry
}

// Failed reports whether the last trial is out of tolerance.
func (v FormulaView) Failed() bool { return len(v.Trials) > 0 && !v.Trials[0].Pass }

// FormulaDetail loads a formula page.
func (s *Service) FormulaDetail(id int64) (v FormulaView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Formula, err = s.formulas.Get(tx, id); err != nil {
			return err
		}
		if v.Colour, err = s.colours.Get(tx, v.Formula.ColourID); err != nil {
			return err
		}
		row, err := s.formulaRow(tx, v.Formula)
		if err != nil {
			return err
		}
		v.Base, v.Parts = row.Base, row.Parts
		list := s.trials.List(tx, func(t Trial) bool { return t.FormulaID == id })
		for i := len(list) - 1; i >= 0; i-- {
			v.Trials = append(v.Trials, list[i])
		}
		v.Jobs = s.jobs.Count(tx, func(j Job) bool { return j.FormulaID == id })
		v.History = s.log.For(tx, "formula", id)
		m, err := s.mixer(tx, v.Base, false)
		if err != nil {
			if _, ok := fault.As(err); ok {
				return nil // no colour model for this base
			}
			return err
		}
		curve, ok := m.predict(v.Formula.Parts)
		if !ok {
			return nil
		}
		v.HasModel, v.Predicted = true, curve.Lab()
		v.Expect = DeltaE(v.Colour.Target, v.Predicted)
		if v.Formula.State != Draft || !v.Failed() {
			return nil
		}
		measured := v.Trials[0].Colour
		if v.Fix.Recipe, v.Fix.Possible = m.correct(v.Formula.Parts, v.Colour.Target, measured, false); v.Fix.Possible {
			if v.Fix.Parts, err = s.partRows(tx, v.Fix.Recipe.Parts); err != nil {
				return err
			}
		}
		if v.Fix.AddFix, v.Fix.CanAdd = m.correct(v.Formula.Parts, v.Colour.Target, measured, true); v.Fix.CanAdd {
			for i, p := range v.Fix.AddFix.Parts {
				if more := p.Amount - v.Formula.Parts[i].Amount; more > 0.0005 {
					v.Fix.Add = append(v.Fix.Add, PartRow{v.Parts[i].Colorant, more})
				}
			}
			// Adding is only worth it when it closes at least half of the gap.
			v.Fix.CanAdd = len(v.Fix.Add) > 0 && v.Fix.AddFix.DE < v.Trials[0].DE/2
		}
		return nil
	})
	return v, err
}

// ImportFormulas reads rows: colour code, name, card, L*, a*, b*, product,
// depth, formula. The formula is written as "YOX=1.2 + BLK=0.35" in ml per
// litre. The formulas are approved, because they come from the supplier.
func (s *Service) ImportFormulas(actor, raw, source string) (int, error) {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	rd := csv.NewReader(strings.NewReader(raw))
	if first, _, _ := strings.Cut(raw, "\n"); strings.Contains(first, ";") {
		rd.Comma = ';'
	}
	number := func(cell string) (float64, error) {
		if rd.Comma == ';' {
			cell = strings.ReplaceAll(cell, ",", ".")
		}
		return strconv.ParseFloat(strings.TrimSpace(cell), 64)
	}
	rd.FieldsPerRecord, rd.TrimLeadingSpace = 9, true
	rows, err := rd.ReadAll()
	if err != nil {
		return 0, fault.Invalid("text", "Every row needs 9 columns: %v.", err)
	}
	if len(rows) > 0 && same(rows[0][0], "code") {
		rows = rows[1:]
	}
	if len(rows) == 0 || len(rows) > 5000 {
		return 0, fault.Invalid("text", "The file must have 1 to 5000 formulas.")
	}
	err = s.db.Update(func(tx *store.Tx) error {
		for n, r := range rows {
			bad := func(format string, args ...any) error {
				return fault.Invalid("text", "Row %d: %s", n+1, fmt.Sprintf(format, args...))
			}
			for i := range r {
				r[i] = strings.TrimSpace(r[i])
				if len(r[i]) > 200 {
					return bad("a cell is too long.")
				}
			}
			var lab [3]float64
			for k := range lab {
				if lab[k], err = number(r[3+k]); err != nil {
					return bad("%q is not a number.", r[3+k])
				}
			}
			target := Lab{lab[0], lab[1], lab[2]}
			if r[0] == "" || r[1] == "" || checkLab("text", target) != nil {
				return bad("code, name and a valid L*, a*, b* are needed.")
			}
			b, ok := s.bases.First(tx, func(b Base) bool { return same(b.Product, r[6]) && same(b.Depth, r[7]) })
			if !ok {
				return bad("there is no base %q, %q.", r[6], r[7])
			}
			var parts []Part
			for _, p := range strings.Split(r[8], "+") {
				code, amount, _ := strings.Cut(p, "=")
				c, ok := s.colorants.First(tx, func(c Colorant) bool { return same(c.Code, code) })
				v, err := number(amount)
				if !ok || err != nil {
					return bad("%q is not a known colorant with an amount.", strings.TrimSpace(p))
				}
				parts = append(parts, Part{c.ID, v})
			}
			c, exists := s.colours.First(tx, func(c Colour) bool { return same(c.Code, r[0]) })
			if exists && DeltaE(c.Target, target) > 0.05 {
				return bad("colour %s exists with another target.", c.Code)
			}
			if !exists {
				c = Colour{Code: r[0], Name: r[1], Kind: Deck, Card: r[2], Target: target}
				if err := s.addColour(tx, actor, &c); err != nil {
					return err
				}
			}
			f := Formula{ColourID: c.ID, BaseID: b.ID, Parts: parts, Source: source}
			err := s.addFormula(tx, actor, &f)
			if e, ok := fault.As(err); ok {
				return bad("%s", e.Message)
			} else if err != nil {
				return err
			}
			f.Reason = "Supplier formula"
			if err := s.approve(tx, actor, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}
