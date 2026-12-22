package handlers

import (
	"fmt"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/domain"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/web"
)

func (s *server) jobList(c *web.Ctx) error {
	d := struct {
		Q, State string
		States   []web.Option
		Rows     []domain.JobView
		Pager    web.Pager
	}{Q: c.Query("q"), State: c.Query("state"), States: []web.Option{{Value: "open", Label: "Not finished"}}}
	for _, x := range []string{domain.Waiting, domain.Tinted, domain.Ready, domain.Collected, domain.Cancelled} {
		d.States = append(d.States, web.Option{Value: x, Label: domain.StateLabel(x)})
	}
	list, err := s.svc.Jobs(d.Q, d.State)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 25)
	return c.Render("jobs", "Jobs", d)
}

type jobForm struct {
	domain.FormulaView
	F          *web.Form
	Sizes      []web.Option
	Dispensers []web.Option
}

func (s *server) jobForm(c *web.Ctx, f *web.Form) (jobForm, error) {
	d := jobForm{F: f}
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	if d.FormulaView, err = s.svc.FormulaDetail(id); err != nil {
		return d, err
	}
	for _, x := range d.Base.Sizes {
		if d.Formula.State == domain.Approved || x.Sample {
			d.Sizes = append(d.Sizes, web.Option{Value: x.Label, Label: fmt.Sprintf("%s, %s L of base, %.2f", x.Label, domain.Num(x.Litres), x.Price)})
		}
	}
	list, err := s.svc.Dispensers(true)
	if err != nil {
		return d, err
	}
	for _, x := range list {
		d.Dispensers = append(d.Dispensers, web.Option{Value: web.IDString(x.Dispenser.ID), Label: x.Dispenser.Label()})
	}
	return d, nil
}

func (s *server) jobNew(c *web.Ctx) error {
	d, err := s.jobForm(c, web.NewForm(map[string]string{"count": "1"}))
	if err != nil {
		return err
	}
	d.F.Values.Set("customer", d.Colour.Customer)
	if len(d.Dispensers) == 1 {
		d.F.Values.Set("dispenser_id", d.Dispensers[0].Value)
	}
	return c.Render("job_form", "New job", d)
}

func (s *server) jobSave(c *web.Ctx) error {
	d, err := s.jobForm(c, c.Form())
	if err != nil {
		return err
	}
	f := d.F
	o := domain.Order{FormulaID: d.Formula.ID, DispenserID: f.ID("dispenser_id", "Dispenser", true), Size: f.Choice("size", "Can", d.Sizes, true),
		Count: int(f.Int("count", "Number of cans", 1, 500, true)), Customer: f.Text("customer", "Customer", 80, false), Note: f.Text("note", "Note", 200, false)}
	if f.OK() {
		id, err := s.svc.CreateJob(c.Actor(), o)
		if err == nil {
			return c.Redirect(path("jobs", id), "ok", "Job added.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("job_form", "New job", d)
}

type jobPage struct {
	domain.JobView
	Ounces bool
	Shop   string
}

func (s *server) jobPage(c *web.Ctx) (jobPage, error) {
	d := jobPage{}
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	if d.JobView, err = s.svc.JobDetail(id); err != nil {
		return d, err
	}
	set, err := s.svc.Settings()
	d.Ounces, d.Shop = set.Ounces, set.Shop
	return d, err
}

func (s *server) jobShow(c *web.Ctx) error {
	d, err := s.jobPage(c)
	if err != nil {
		return err
	}
	return c.Render("job", "Job "+d.Job.Number(), d)
}

func (s *server) jobLabel(c *web.Ctx) error {
	d, err := s.jobPage(c)
	if err != nil {
		return err
	}
	return c.Render("label", "Label "+d.Job.Number(), d)
}

func (s *server) jobTinted(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	n := f.Int("cans", "Cans", 1, 500, true)
	if !f.OK() {
		return firstError(f)
	}
	j, err := s.svc.Dispensed(c.Actor(), id, int(n))
	if err != nil {
		return err
	}
	if j.Left() > 0 {
		return c.Redirect(path("jobs", id), "ok", fmt.Sprintf("Saved. %d can(s) are left.", j.Left()))
	}
	return c.Redirect(path("jobs", id), "ok", "All cans are tinted. Shake them and compare the colour.")
}

// act runs an action on a job that needs no form.
func (s *server) act(c *web.Ctx, done string, run func(actor string, id int64) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := run(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect(path("jobs", id), "ok", done)
}

func (s *server) jobCheck(c *web.Ctx) error {
	return s.act(c, "Colour checked. The job is ready.", s.svc.CheckJob)
}

func (s *server) jobCollect(c *web.Ctx) error {
	return s.act(c, "Job collected.", s.svc.CollectJob)
}

func (s *server) jobCancel(c *web.Ctx) error {
	f := c.Form()
	why := f.Text("reason", "Reason", 200, true)
	if !f.OK() {
		return firstError(f)
	}
	return s.act(c, "Job cancelled.", func(actor string, id int64) error { return s.svc.CancelJob(actor, id, why) })
}

func (s *server) jobMistint(c *web.Ctx) error {
	f := c.Form()
	n := f.Int("cans", "Cans", 1, 500, true)
	why := f.Text("reason", "Reason", 200, true)
	var lab *domain.Lab
	if f.Get("l")+f.Get("a")+f.Get("b") != "" {
		lab = &domain.Lab{L: f.Float("l", "L*", 0, 100, true), A: f.Float("a", "a*", -128, 128, true), B: f.Float("b", "b*", -128, 128, true)}
	}
	if !f.OK() {
		return firstError(f)
	}
	return s.act(c, "Moved to the mistints. The cans must be tinted again.", func(actor string, id int64) error { return s.svc.Mistinted(actor, id, int(n), why, lab) })
}

func (s *server) mistintList(c *web.Ctx) error {
	d := struct {
		State string
		Rows  []domain.MistintRow
		Pager web.Pager
	}{State: c.Query("state")}
	state := d.State
	if state == "" {
		state = domain.OnShelf
	} else if state == "all" {
		state = ""
	}
	list, err := s.svc.Mistints(state)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 25)
	return c.Render("mistints", "Mistints", d)
}

func (s *server) mistintEnd(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	state := f.Choice("state", "Result", []web.Option{{Value: domain.Sold}, {Value: domain.Disposed}}, true)
	if !f.OK() {
		return firstError(f)
	}
	if err := s.svc.EndMistint(c.Actor(), id, state); err != nil {
		return err
	}
	return c.Redirect("/mistints", "ok", "Mistint saved.")
}
