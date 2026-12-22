package handlers

import (
	"fmt"
	"strings"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/domain"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/web"
)

var kinds = []web.Option{{Value: domain.Match, Label: "Customer match"}, {Value: domain.Deck, Label: "Colour card"}}

func (s *server) colourList(c *web.Ctx) error {
	d := struct {
		Q, Kind string
		Kinds   []web.Option
		Rows    []domain.ColourRow
		Pager   web.Pager
	}{Q: c.Query("q"), Kind: c.Query("kind"), Kinds: kinds}
	list, err := s.svc.Colours(d.Q, d.Kind)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 30)
	return c.Render("colours", "Colours and matches", d)
}

type colourForm struct {
	F     *web.Form
	Kinds []web.Option
	New   bool
}

func (s *server) colourNew(c *web.Ctx) error {
	return c.Render("colour_form", "Add colour", colourForm{web.NewForm(map[string]string{"kind": domain.Match}), kinds, true})
}

func (s *server) colourEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ColourDetail(id)
	if err != nil {
		return err
	}
	x := v.Colour
	n := web.FormatFloat
	m := map[string]string{"code": x.Code, "name": x.Name, "kind": x.Kind, "card": x.Card, "customer": x.Customer, "project": x.Project, "sample": x.Sample, "notes": x.Notes, "curve": x.Curve.Text(), "active": web.Checked(x.Active)}
	if x.Curve.Zero() {
		m["l"], m["a"], m["b"] = n(x.Target.L), n(x.Target.A), n(x.Target.B)
	}
	return c.Render("colour_form", "Edit colour", colourForm{web.NewForm(m), kinds, false})
}

func (s *server) colourSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Colour{
		Code: f.Text("code", "Code", 40, true), Name: f.Text("name", "Name", 80, true), Kind: f.Choice("kind", "Kind", kinds, true),
		Card: f.Text("card", "Colour card", 80, false), Customer: f.Text("customer", "Customer", 80, false), Project: f.Text("project", "Project", 120, false),
		Sample: f.Text("sample", "Sample", 200, false), Notes: f.Text("notes", "Notes", 1000, false), Active: f.Bool("active"),
	}
	x.Target, x.Curve = readColour(f)
	x.ID = id
	if f.OK() {
		saved, err := s.svc.SaveColour(c.Actor(), x)
		if err == nil {
			return c.Redirect(path("colours", saved), "ok", "Colour saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("colour_form", "Colour", colourForm{f, kinds, id == 0})
}

func (s *server) importForm(c *web.Ctx) error {
	return c.Render("colour_import", "Import formulas", web.NewForm(nil))
}

func (s *server) importSave(c *web.Ctx) error {
	f := c.Form()
	source := f.Text("source", "Source", 80, true)
	text := f.Get("text")
	if text == "" {
		if raw, err := c.Upload("file"); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			text = string(raw)
		} else {
			f.Fail("text", "Choose a file or paste the rows.")
		}
	}
	if f.OK() {
		n, err := s.svc.ImportFormulas(c.Actor(), text, source)
		if err == nil {
			return c.Redirect("/colours", "ok", fmt.Sprintf("%d formula(s) imported.", n))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("colour_import", "Import formulas", f)
}

func (s *server) baseOptions() ([]web.Option, error) {
	list, err := s.svc.Bases(true)
	if err != nil {
		return nil, err
	}
	out := make([]web.Option, len(list))
	for i, b := range list {
		out[i] = web.Option{Value: web.IDString(b.ID), Label: b.Label()}
	}
	return out, nil
}

type colourPage struct {
	domain.ColourView
	Bases []web.Option
	Graph graph
}

func (s *server) colourShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d := colourPage{}
	if d.ColourView, err = s.svc.ColourDetail(id); err != nil {
		return err
	}
	if d.Bases, err = s.baseOptions(); err != nil {
		return err
	}
	if !d.Colour.Curve.Zero() {
		d.Graph = newGraph(d.Colour.Curve)
	}
	return c.Render("colour", d.Colour.Label(), d)
}

func (s *server) calculate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"base": c.Query("base")})
	base := f.ID("base", "Base", true)
	if !f.OK() {
		return firstError(f)
	}
	v, err := s.svc.Calculate(id, base)
	if err != nil {
		return err
	}
	return c.Render("calculate", "Recipes for "+v.Colour.Code, v)
}

const maxParts = 6

type partRow struct {
	N               int
	Colorant, Value string
}

type formulaForm struct {
	F         *web.Form
	Colour    domain.Colour
	Bases     []web.Option
	Colorants []web.Option
	Parts     []partRow
}

func (s *server) formulaForm(c *web.Ctx, f *web.Form) (formulaForm, error) {
	d := formulaForm{F: f}
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	v, err := s.svc.ColourDetail(id)
	if err != nil {
		return d, err
	}
	d.Colour = v.Colour
	if d.Bases, err = s.baseOptions(); err != nil {
		return d, err
	}
	list, err := s.svc.Colorants(true)
	if err != nil {
		return d, err
	}
	for _, x := range list {
		d.Colorants = append(d.Colorants, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
	}
	for n := 1; n <= maxParts; n++ {
		d.Parts = append(d.Parts, partRow{n, f.Get(fmt.Sprintf("part_%d", n)), f.Get(fmt.Sprintf("amount_%d", n))})
	}
	return d, nil
}

func (s *server) formulaNew(c *web.Ctx) error {
	d, err := s.formulaForm(c, web.NewForm(map[string]string{"source": "Entered by hand"}))
	if err != nil {
		return err
	}
	return c.Render("formula_form", "Add formula", d)
}

func (s *server) formulaSave(c *web.Ctx) error {
	d, err := s.formulaForm(c, c.Form())
	if err != nil {
		return err
	}
	f := d.F
	x := domain.Formula{ColourID: d.Colour.ID, BaseID: f.ID("base_id", "Base", true), Source: f.Text("source", "Source", 80, true)}
	for n := 1; n <= maxParts; n++ {
		id := f.ID(fmt.Sprintf("part_%d", n), "Colorant", false)
		amount := f.Float(fmt.Sprintf("amount_%d", n), "Amount", 0.001, 500, false)
		if id != 0 && amount > 0 {
			x.Parts = append(x.Parts, domain.Part{ColorantID: id, Amount: amount})
		} else if id != 0 || amount > 0 {
			f.Fail(fmt.Sprintf("part_%d", n), fmt.Sprintf("Row %d needs a colorant and an amount.", n))
		}
	}
	if f.OK() {
		id, err := s.svc.AddFormula(c.Actor(), x)
		if err == nil {
			return c.Redirect(path("formulas", id), "ok", "Draft formula saved. Tint a sample can and measure the dry film.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("formula_form", "Add formula", d)
}

func (s *server) formulaShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.FormulaDetail(id)
	if err != nil {
		return err
	}
	return c.Render("formula", fmt.Sprintf("%s in %s", v.Colour.Code, v.Base.Label()), v)
}

func (s *server) trialAdd(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	lab, curve := readColour(f)
	note := f.Text("note", "Note", 200, false)
	if !f.OK() {
		return firstError(f)
	}
	t, err := s.svc.AddTrial(c.Actor(), id, lab, curve, note)
	if err != nil {
		return err
	}
	result := "It is outside the tolerance. A correction is calculated below."
	if t.Pass {
		result = "It is within the tolerance."
	}
	return c.Redirect(path("formulas", id), "ok", fmt.Sprintf("Trial saved: ΔE %.2f, %s. %s", t.DE, t.Words, result))
}

func (s *server) formulaApprove(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	why := f.Text("reason", "Reason", 200, false)
	if !f.OK() {
		return firstError(f)
	}
	if err := s.svc.ApproveFormula(c.Actor(), id, why); err != nil {
		return err
	}
	return c.Redirect(path("formulas", id), "ok", "Formula approved. All can sizes can be tinted.")
}

func (s *server) formulaStop(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	why := f.Text("reason", "Reason", 200, true)
	if !f.OK() {
		return firstError(f)
	}
	if err := s.svc.StopFormula(c.Actor(), id, why); err != nil {
		return err
	}
	return c.Redirect(path("formulas", id), "ok", "Formula stopped.")
}

// graph is the drawing of a reflectance curve.
type graph struct{ Lines []string }

// newGraph draws curves from 400 to 700 nm and 0 to 100 %.
func newGraph(curves ...domain.Spectrum) graph {
	var g graph
	for _, r := range curves {
		var b strings.Builder
		for i, v := range r {
			fmt.Fprintf(&b, "%.1f,%.1f ", 40+float64(i)/(domain.Bands-1)*340, 10+(1-min(v, 1))*150)
		}
		g.Lines = append(g.Lines, b.String())
	}
	return g
}
