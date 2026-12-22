// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/domain"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/auth"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/fault"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/web"
)

type server struct{ svc *domain.Service }

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.counter)

	app.Page("GET /colours", auth.Viewer, s.colourList)
	app.Page("GET /colours/new", auth.Operator, s.colourNew)
	app.Page("POST /colours/new", auth.Operator, s.colourSave)
	app.Page("GET /colours/import", auth.Supervisor, s.importForm)
	app.Page("POST /colours/import", auth.Supervisor, s.importSave)
	app.Page("GET /colours/{id}", auth.Viewer, s.colourShow)
	app.Page("GET /colours/{id}/edit", auth.Operator, s.colourEdit)
	app.Page("POST /colours/{id}/edit", auth.Operator, s.colourSave)
	app.Page("GET /colours/{id}/calculate", auth.Operator, s.calculate)
	app.Page("GET /colours/{id}/formula", auth.Operator, s.formulaNew)
	app.Page("POST /colours/{id}/formula", auth.Operator, s.formulaSave)

	app.Page("GET /formulas/{id}", auth.Viewer, s.formulaShow)
	app.Page("POST /formulas/{id}/trial", auth.Operator, s.trialAdd)
	app.Page("POST /formulas/{id}/approve", auth.Supervisor, s.formulaApprove)
	app.Page("POST /formulas/{id}/stop", auth.Supervisor, s.formulaStop)

	app.Page("GET /jobs", auth.Viewer, s.jobList)
	app.Page("GET /formulas/{id}/job", auth.Operator, s.jobNew)
	app.Page("POST /formulas/{id}/job", auth.Operator, s.jobSave)
	app.Page("GET /jobs/{id}", auth.Viewer, s.jobShow)
	app.Page("GET /jobs/{id}/label", auth.Viewer, s.jobLabel)
	app.Page("POST /jobs/{id}/tinted", auth.Operator, s.jobTinted)
	app.Page("POST /jobs/{id}/check", auth.Operator, s.jobCheck)
	app.Page("POST /jobs/{id}/collect", auth.Operator, s.jobCollect)
	app.Page("POST /jobs/{id}/mistint", auth.Operator, s.jobMistint)
	app.Page("POST /jobs/{id}/cancel", auth.Operator, s.jobCancel)
	app.Page("GET /mistints", auth.Viewer, s.mistintList)
	app.Page("POST /mistints/{id}/end", auth.Operator, s.mistintEnd)

	app.Page("GET /dispensers", auth.Viewer, s.dispenserList)
	app.Page("GET /dispensers/new", auth.Supervisor, s.dispenserNew)
	app.Page("POST /dispensers/new", auth.Supervisor, s.dispenserSave)
	app.Page("GET /dispensers/{id}", auth.Viewer, s.dispenserShow)
	app.Page("GET /dispensers/{id}/edit", auth.Supervisor, s.dispenserEdit)
	app.Page("POST /dispensers/{id}/edit", auth.Supervisor, s.dispenserSave)
	app.Page("POST /dispensers/{id}/purge", auth.Operator, s.dispenserPurge)
	app.Page("POST /dispensers/{id}/canister", auth.Supervisor, s.canisterSave)
	app.Page("POST /canisters/{id}/refill", auth.Operator, s.canisterRefill)
	app.Page("POST /canisters/{id}/check", auth.Operator, s.canisterCheck)
	app.Page("POST /canisters/{id}/level", auth.Supervisor, s.canisterLevel)

	app.Page("GET /bases", auth.Viewer, s.baseList)
	app.Page("GET /bases/new", auth.Supervisor, s.baseNew)
	app.Page("POST /bases/new", auth.Supervisor, s.baseSave)
	app.Page("GET /bases/{id}", auth.Viewer, s.baseShow)
	app.Page("GET /bases/{id}/edit", auth.Supervisor, s.baseEdit)
	app.Page("POST /bases/{id}/edit", auth.Supervisor, s.baseSave)
	app.Page("GET /bases/{id}/drawdown", auth.Supervisor, s.drawdownForm)
	app.Page("POST /bases/{id}/drawdown", auth.Supervisor, s.drawdownSave)
	app.Page("GET /colorants", auth.Viewer, s.colorantList)
	app.Page("GET /colorants/new", auth.Supervisor, s.colorantNew)
	app.Page("POST /colorants/new", auth.Supervisor, s.colorantSave)
	app.Page("GET /colorants/{id}/edit", auth.Supervisor, s.colorantEdit)
	app.Page("POST /colorants/{id}/edit", auth.Supervisor, s.colorantSave)

	app.Page("GET /reports", auth.Viewer, s.reports)
	app.Page("GET /reports/jobs.csv", auth.Viewer, s.reportJobs)
	app.Page("GET /reports/colorants.csv", auth.Viewer, s.reportUsage)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/colours", auth.Viewer, s.apiColours)
	app.API("GET /api/v1/jobs", auth.Viewer, s.apiJobs)
	app.API("GET /api/v1/jobs/{id}", auth.Viewer, s.apiJob)
	app.API("POST /api/v1/jobs/{id}/tinted", auth.Operator, s.apiTinted)
	app.API("POST /api/v1/match", auth.Operator, s.apiMatch)
}

// firstError turns the errors of a small form into one message.
func firstError(f *web.Form) error {
	msgs := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	return fault.Invalid("", "%s", strings.Join(msgs, " "))
}

func path(kind string, id int64) string { return fmt.Sprintf("/%s/%d", kind, id) }

func blank(v float64) string {
	if v == 0 {
		return ""
	}
	return web.FormatFloat(v)
}

// editID returns the ID of an edit page, or zero on an add page.
func editID(c *web.Ctx) (int64, error) {
	if c.R.PathValue("id") == "" {
		return 0, nil
	}
	return c.PathID()
}

// readColour reads a colour as a curve or as L*, a*, b*. The curve wins.
func readColour(f *web.Form) (domain.Lab, domain.Spectrum) {
	var curve domain.Spectrum
	if text := f.Get("curve"); text != "" {
		var err error
		if curve, err = domain.ParseSpectrum("curve", text); err != nil {
			f.Absorb(err)
		}
		return domain.Lab{}, curve
	}
	if f.Get("l")+f.Get("a")+f.Get("b") == "" {
		f.Fail("curve", "Enter a reflectance curve, or L*, a* and b*.")
		return domain.Lab{}, curve
	}
	return domain.Lab{L: f.Float("l", "L*", 0, 100, true), A: f.Float("a", "a*", -128, 128, true), B: f.Float("b", "b*", -128, 128, true)}, curve
}

func (s *server) counter(c *web.Ctx) error {
	var d struct {
		Tint, Check, Ready []domain.JobView
		Dispensers         []domain.DispenserView
		Shelf              int
	}
	list, err := s.svc.Jobs("", "open")
	if err != nil {
		return err
	}
	for i := len(list) - 1; i >= 0; i-- { // oldest first
		switch list[i].Job.State {
		case domain.Waiting:
			d.Tint = append(d.Tint, list[i])
		case domain.Tinted:
			d.Check = append(d.Check, list[i])
		case domain.Ready:
			d.Ready = append(d.Ready, list[i])
		}
	}
	if d.Dispensers, err = s.svc.Dispensers(true); err != nil {
		return err
	}
	shelf, err := s.svc.Mistints(domain.OnShelf)
	if err != nil {
		return err
	}
	for _, m := range shelf {
		d.Shelf += m.Mistint.Count
	}
	return c.Render("counter", "Tinting counter", d)
}

// period reads the report dates. The default is the last 30 days and the end
// date is included.
func period(c *web.Ctx) (*web.Form, time.Time, time.Time) {
	f := web.NewForm(map[string]string{"from": c.Query("from"), "to": c.Query("to")})
	if f.Get("from") == "" {
		f.Values.Set("from", web.FormatDate(time.Now().AddDate(0, 0, -29)))
	}
	if f.Get("to") == "" {
		f.Values.Set("to", web.FormatDate(time.Now()))
	}
	from, to := f.Date("from", "From", true), f.Date("to", "To", true)
	if f.OK() && to.Before(from) {
		f.Fail("to", "The end date is before the start date.")
	}
	return f, from, to.AddDate(0, 0, 1)
}

type reason struct {
	Text string
	N    int
}

func (s *server) reports(c *web.Ctx) error {
	f, from, to := period(c)
	d := struct {
		F       *web.Form
		R       domain.Report
		Reasons []reason
		Query   string
	}{F: f, Query: f.Values.Encode()}
	if !f.OK() {
		return c.RenderInvalid("reports", "Reports", d)
	}
	var err error
	if d.R, err = s.svc.Report(from, to); err != nil {
		return err
	}
	for k, n := range d.R.Reasons {
		d.Reasons = append(d.Reasons, reason{k, n})
	}
	sort.Slice(d.Reasons, func(i, j int) bool {
		if d.Reasons[i].N != d.Reasons[j].N {
			return d.Reasons[i].N > d.Reasons[j].N
		}
		return d.Reasons[i].Text < d.Reasons[j].Text
	})
	return c.Render("reports", "Reports", d)
}

func (s *server) reportJobs(c *web.Ctx) error {
	f, from, to := period(c)
	if !f.OK() {
		return firstError(f)
	}
	r, err := s.svc.Report(from, to)
	if err != nil {
		return err
	}
	rows := make([][]string, len(r.Jobs))
	for i, v := range r.Jobs {
		j := v.Job
		n := func(x float64) string { return fmt.Sprintf("%.2f", x) }
		var parts []string
		for _, p := range v.Doses {
			parts = append(parts, p.Colorant.Code+"="+domain.Num(p.Dose.Volume))
		}
		rows[i] = []string{j.Number(), j.Customer, v.Colour.Code, v.Colour.Name, v.Base.Label(), fmt.Sprint(v.Formula.No), j.Size.Label, fmt.Sprint(j.Count),
			domain.Num(float64(j.Count) * j.Size.Litres), strings.Join(parts, " + "), n(float64(j.Count) * j.Price), n(float64(j.Count) * j.Cost), n(j.VOC), web.FormatDateTime(j.FinishedAt)}
	}
	return c.CSV("jobs.csv", []string{"job", "customer", "colour", "name", "base", "version", "can", "cans", "litres", "ml_per_can", "value", "colorant_cost", "voc_g_l", "collected_at"}, rows)
}

func (s *server) reportUsage(c *web.Ctx) error {
	f, from, to := period(c)
	if !f.OK() {
		return firstError(f)
	}
	r, err := s.svc.Report(from, to)
	if err != nil {
		return err
	}
	rows := make([][]string, len(r.Usage))
	for i, u := range r.Usage {
		rows[i] = []string{u.Colorant.Code, u.Colorant.Name, fmt.Sprintf("%.2f", u.ML), fmt.Sprintf("%.2f", u.Cost)}
	}
	return c.CSV("colorants.csv", []string{"colorant", "name", "ml", "cost"}, rows)
}

func (s *server) settingsForm(c *web.Ctx) error {
	v, err := s.svc.Settings()
	if err != nil {
		return err
	}
	n := web.FormatFloat
	return c.Render("settings", "Settings", web.NewForm(map[string]string{"shop": v.Shop, "match_tol": n(v.MatchTol), "purge_hours": n(v.PurgeHours), "cal_days": fmt.Sprint(v.CalDays),
		"cal_tol": n(v.CalTol), "k1": n(v.K1), "k2": n(v.K2), "ounces": web.Checked(v.Ounces)}))
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	v := domain.Settings{
		Shop:       f.Text("shop", "Shop", 80, false),
		MatchTol:   f.Float("match_tol", "Match tolerance", 0.1, 5, true),
		PurgeHours: f.Float("purge_hours", "Hours between purges", 1, 720, true),
		CalDays:    int(f.Int("cal_days", "Days between pump checks", 1, 730, true)),
		CalTol:     f.Float("cal_tol", "Pump error", 0.1, 20, true),
		K1:         f.Float("k1", "K1", 0, 0.1, true),
		K2:         f.Float("k2", "K2", 0, 0.8, true),
		Ounces:     f.Bool("ounces"),
	}
	if f.OK() {
		err := s.svc.SaveSettings(c.Actor(), v)
		if err == nil {
			return c.Redirect("/settings", "ok", "Settings saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("settings", "Settings", f)
}
