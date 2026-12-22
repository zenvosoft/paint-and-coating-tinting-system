package handlers

import (
	"fmt"
	"regexp"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/domain"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/web"
)

func (s *server) dispenserList(c *web.Ctx) error {
	list, err := s.svc.Dispensers(false)
	if err != nil {
		return err
	}
	return c.Render("dispensers", "Dispensers", list)
}

type dispenserForm struct {
	F   *web.Form
	New bool
}

func (s *server) dispenserNew(c *web.Ctx) error {
	return c.Render("dispenser_form", "Add dispenser", dispenserForm{web.NewForm(nil), true})
}

func (s *server) dispenserEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.DispenserDetail(id)
	if err != nil {
		return err
	}
	d := v.Dispenser
	return c.Render("dispenser_form", "Edit dispenser", dispenserForm{web.NewForm(map[string]string{"code": d.Code, "name": d.Name, "step": web.FormatFloat(d.Step), "least": web.FormatFloat(d.Least), "active": web.Checked(d.Active)}), false})
}

func (s *server) dispenserSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	d := domain.Dispenser{Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 60, false), Step: f.Float("step", "Step", 0.001, 10, true), Least: f.Float("least", "Smallest dose", 0.001, 50, true), Active: f.Bool("active")}
	d.ID = id
	if f.OK() {
		saved, err := s.svc.SaveDispenser(c.Actor(), d)
		if err == nil {
			return c.Redirect(path("dispensers", saved), "ok", "Dispenser saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("dispenser_form", "Dispenser", dispenserForm{f, id == 0})
}

func (s *server) dispenserShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d := struct {
		domain.DispenserView
		F         *web.Form
		Colorants []web.Option
	}{F: web.NewForm(nil)}
	if d.DispenserView, err = s.svc.DispenserDetail(id); err != nil {
		return err
	}
	list, err := s.svc.Colorants(true)
	if err != nil {
		return err
	}
	for _, x := range list {
		d.Colorants = append(d.Colorants, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
	}
	return c.Render("dispenser", d.Dispenser.Label(), d)
}

func (s *server) dispenserPurge(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := s.svc.Purge(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect(path("dispensers", id), "ok", "Purge recorded.")
}

func (s *server) canisterSave(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Canister{DispenserID: id, ColorantID: f.ID("colorant_id", "Colorant", true), Capacity: f.Float("capacity", "Capacity", 10, 100000, true), Reserve: f.Float("reserve", "Reserve", 0, 100000, true)}
	if !f.OK() {
		return firstError(f)
	}
	if err := s.svc.SaveCanister(c.Actor(), x); err != nil {
		return err
	}
	return c.Redirect(path("dispensers", id), "ok", "Canister saved.")
}

func (s *server) canisterRefill(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	volume, lot := f.Float("volume", "Volume", 1, 100000, true), f.Text("lot", "Lot", 40, true)
	if !f.OK() {
		return firstError(f)
	}
	owner, err := s.svc.Refill(c.Actor(), id, volume, lot)
	if err != nil {
		return err
	}
	return c.Redirect(path("dispensers", owner), "ok", "Refill recorded. Stir the canister before you tint.")
}

func (s *server) canisterCheck(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	ordered, grams := f.Float("ordered", "Ordered volume", 0.1, 1000, true), f.Float("grams", "Weight", 0.01, 5000, true)
	if !f.OK() {
		return firstError(f)
	}
	owner, off, err := s.svc.CheckPump(c.Actor(), id, ordered, grams)
	if err != nil {
		return err
	}
	return c.Redirect(path("dispensers", owner), "ok", fmt.Sprintf("Pump check saved: error %+.2f %%.", off))
}

func (s *server) canisterLevel(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	level := f.Float("level", "Level", 0, 100000, true)
	if !f.OK() {
		return firstError(f)
	}
	owner, err := s.svc.SetLevel(c.Actor(), id, level)
	if err != nil {
		return err
	}
	return c.Redirect(path("dispensers", owner), "ok", "Level corrected.")
}

func (s *server) baseList(c *web.Ctx) error {
	list, err := s.svc.Bases(false)
	if err != nil {
		return err
	}
	return c.Render("bases", "Bases", list)
}

const maxSizes = 6

type sizeRow struct {
	N                          int
	Label, Litres, Room, Price string
	Sample                     bool
	Problem                    string
}

type baseForm struct {
	F     *web.Form
	Sizes []sizeRow
	New   bool
}

func basePage(f *web.Form, fresh bool) baseForm {
	d := baseForm{F: f, New: fresh}
	for n := 1; n <= maxSizes; n++ {
		r := sizeRow{N: n, Sample: f.Bool(fmt.Sprintf("size_sample_%d", n))}
		for name, dst := range map[string]*string{"label": &r.Label, "litres": &r.Litres, "room": &r.Room, "price": &r.Price} {
			key := fmt.Sprintf("size_%s_%d", name, n)
			*dst = f.Get(key)
			if m := f.Errors[key]; m != "" {
				r.Problem = m
			}
		}
		d.Sizes = append(d.Sizes, r)
	}
	return d
}

func (s *server) baseNew(c *web.Ctx) error {
	return c.Render("base_form", "Add base", basePage(web.NewForm(nil), true))
}

func (s *server) baseEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.BaseDetail(id)
	if err != nil {
		return err
	}
	b := v.Base
	m := map[string]string{"product": b.Product, "depth": b.Depth, "max_tint": web.FormatFloat(b.MaxTint), "voc": web.FormatFloat(b.VOC), "voc_limit": blank(b.VOCLimit), "curve": b.Curve.Text(), "active": web.Checked(b.Active)}
	for i, x := range b.Sizes {
		key := func(k string) string { return fmt.Sprintf("size_%s_%d", k, i+1) }
		m[key("label")], m[key("litres")], m[key("room")], m[key("price")], m[key("sample")] = x.Label, web.FormatFloat(x.Litres), web.FormatFloat(x.Room), web.FormatFloat(x.Price), web.Checked(x.Sample)
	}
	return c.Render("base_form", "Edit base", basePage(web.NewForm(m), false))
}

func (s *server) baseSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	b := domain.Base{Product: f.Text("product", "Product", 80, true), Depth: f.Text("depth", "Base", 40, true), MaxTint: f.Float("max_tint", "Most colorant", 1, 300, true),
		VOC: f.Float("voc", "VOC", 0, 900, true), VOCLimit: f.Float("voc_limit", "VOC limit", 0, 900, false), Active: f.Bool("active")}
	b.ID = id
	if text := f.Get("curve"); text != "" {
		if b.Curve, err = domain.ParseSpectrum("curve", text); err != nil {
			f.Absorb(err)
		}
	}
	for n := 1; n <= maxSizes; n++ {
		key := func(k string) string { return fmt.Sprintf("size_%s_%d", k, n) }
		if f.Get(key("label")) == "" {
			if f.Get(key("litres")) != "" {
				f.Fail(key("label"), fmt.Sprintf("Can %d has no name.", n))
			}
			continue
		}
		label := fmt.Sprintf("Can %d: ", n)
		b.Sizes = append(b.Sizes, domain.Size{Label: f.Text(key("label"), label+"name", 30, true), Litres: f.Float(key("litres"), label+"base", 0.01, 1000, true),
			Room: f.Float(key("room"), label+"room", 0.1, 100000, true), Price: f.Float(key("price"), label+"price", 0, 1e6, true), Sample: f.Bool(key("sample"))})
	}
	if f.OK() {
		saved, err := s.svc.SaveBase(c.Actor(), b)
		if err == nil {
			return c.Redirect(path("bases", saved), "ok", "Base saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("base_form", "Base", basePage(f, id == 0))
}

type basePageData struct {
	domain.BaseView
	Graph graph
}

func (s *server) baseShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.BaseDetail(id)
	if err != nil {
		return err
	}
	curves := []domain.Spectrum{v.Base.Curve}
	for _, k := range v.Inks {
		if k.Known {
			curves = append(curves, k.Drawdown.Curve)
		}
	}
	d := basePageData{BaseView: v}
	if !v.Base.Curve.Zero() {
		d.Graph = newGraph(curves...)
	}
	return c.Render("base", v.Base.Label(), d)
}

type drawdownForm struct {
	F    *web.Form
	Base domain.Base
	Inks []web.Option
}

func (s *server) drawdownPage(c *web.Ctx, f *web.Form) (drawdownForm, error) {
	d := drawdownForm{F: f}
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	v, err := s.svc.BaseDetail(id)
	if err != nil {
		return d, err
	}
	d.Base = v.Base
	for _, k := range v.Inks {
		value := web.IDString(k.Colorant.ID)
		d.Inks = append(d.Inks, web.Option{Value: value, Label: k.Colorant.Label()})
		if k.Known && value == f.Get("colorant_id") && f.Get("curve") == "" && f.OK() {
			f.Values.Set("amount", web.FormatFloat(k.Drawdown.Amount))
			f.Values.Set("curve", k.Drawdown.Curve.Text())
		}
	}
	return d, nil
}

func (s *server) drawdownForm(c *web.Ctx) error {
	d, err := s.drawdownPage(c, web.NewForm(map[string]string{"colorant_id": c.Query("colorant")}))
	if err != nil {
		return err
	}
	return c.Render("drawdown", "Drawdown in "+d.Base.Label(), d)
}

func (s *server) drawdownSave(c *web.Ctx) error {
	f := c.Form()
	x := domain.Drawdown{ColorantID: f.ID("colorant_id", "Colorant", true), Amount: f.Float("amount", "Amount", 0.1, 300, true)}
	var err error
	if x.Curve, err = domain.ParseSpectrum("curve", f.Get("curve")); err != nil {
		f.Absorb(err)
	}
	d, err := s.drawdownPage(c, f)
	if err != nil {
		return err
	}
	x.BaseID = d.Base.ID
	if f.OK() {
		err := s.svc.SaveDrawdown(c.Actor(), x)
		if err == nil {
			return c.Redirect(path("bases", x.BaseID), "ok", "Drawdown saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("drawdown", "Drawdown in "+d.Base.Label(), d)
}

func (s *server) colorantList(c *web.Ctx) error {
	list, err := s.svc.Colorants(false)
	if err != nil {
		return err
	}
	return c.Render("colorants", "Colorants", list)
}

func (s *server) colorantNew(c *web.Ctx) error {
	return c.Render("colorant_form", "Add colorant", dispenserForm{web.NewForm(map[string]string{"hex": "#808080"}), true})
}

func (s *server) colorantEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.Colorant(id)
	if err != nil {
		return err
	}
	n := web.FormatFloat
	return c.Render("colorant_form", "Edit colorant", dispenserForm{web.NewForm(map[string]string{"code": x.Code, "name": x.Name, "hex": x.Hex, "density": n(x.Density), "voc": n(x.VOC), "price": n(x.Price), "active": web.Checked(x.Active)}), false})
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *server) colorantSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Colorant{Code: f.Text("code", "Code", 12, true), Name: f.Text("name", "Name", 60, true), Hex: f.Text("hex", "Screen colour", 7, true), Density: f.Float("density", "Density", 0.5, 4, true),
		VOC: f.Float("voc", "VOC", 0, 900, true), Price: f.Float("price", "Price", 0, 1e5, true), Active: f.Bool("active")}
	if f.OK() && !hexColour.MatchString(x.Hex) {
		f.Fail("hex", "Enter the screen colour like #1f4e9c.")
	}
	x.ID = id
	if f.OK() {
		err := s.svc.SaveColorant(c.Actor(), x)
		if err == nil {
			return c.Redirect("/colorants", "ok", "Colorant saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("colorant_form", "Colorant", dispenserForm{f, id == 0})
}
