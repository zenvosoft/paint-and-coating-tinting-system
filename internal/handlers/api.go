package handlers

import (
	"math"
	"net/http"
	"strings"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/domain"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/fault"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/web"
)

func (s *server) apiColours(c *web.Ctx) error {
	list, err := s.svc.Colours(c.Query("q"), "")
	if err != nil {
		return err
	}
	type item struct {
		ID       int64      `json:"id"`
		Code     string     `json:"code"`
		Name     string     `json:"name"`
		Kind     string     `json:"kind"`
		Customer string     `json:"customer,omitempty"`
		Target   domain.Lab `json:"target"`
		Bases    []string   `json:"approved_in"`
	}
	out := make([]item, 0, len(list))
	for _, r := range list {
		x := r.Colour
		bases := r.Bases
		if bases == nil {
			bases = []string{}
		}
		out = append(out, item{x.ID, x.Code, x.Name, x.Kind, x.Customer, x.Target, bases})
	}
	return c.JSON(http.StatusOK, map[string]any{"colours": out})
}

type apiDose struct {
	Colorant string  `json:"colorant"`
	ML       float64 `json:"ml"`
}

type apiJob struct {
	ID        int64     `json:"id"`
	Number    string    `json:"number"`
	State     string    `json:"state"`
	Dispenser string    `json:"dispenser"`
	Colour    string    `json:"colour"`
	Base      string    `json:"base"`
	Can       string    `json:"can"`
	Litres    float64   `json:"litres"`
	Cans      int       `json:"cans"`
	Left      int       `json:"cans_left"`
	Problem   string    `json:"problem,omitempty"`
	Doses     []apiDose `json:"doses_per_can"`
}

func jobJSON(v domain.JobView) apiJob {
	j := v.Job
	out := apiJob{ID: j.ID, Number: j.Number(), State: j.State, Dispenser: v.Dispenser.Code, Colour: v.Colour.Label(), Base: v.Base.Label(), Can: j.Size.Label, Litres: j.Size.Litres, Cans: j.Count, Left: j.Left(), Doses: []apiDose{}}
	if j.State == domain.Waiting {
		out.Problem = v.Problem
	}
	for _, d := range v.Doses {
		out.Doses = append(out.Doses, apiDose{d.Colorant.Code, d.Dose.Volume})
	}
	return out
}

// apiJobs is the queue for the program of a dispenser.
func (s *server) apiJobs(c *web.Ctx) error {
	list, err := s.svc.Jobs("", domain.Waiting)
	if err != nil {
		return err
	}
	out := []apiJob{}
	for i := len(list) - 1; i >= 0; i-- { // oldest first
		if q := c.Query("dispenser"); q == "" || strings.EqualFold(q, list[i].Dispenser.Code) {
			out = append(out, jobJSON(list[i]))
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"jobs": out})
}

func (s *server) apiJob(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.JobDetail(id)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, jobJSON(v))
}

func (s *server) apiTinted(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	var in struct {
		Cans int `json:"cans"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if _, err := s.svc.Dispensed(c.Actor(), id, in.Cans); err != nil {
		return err
	}
	return s.apiJob(c)
}

// apiMatch calculates recipes for a measured colour without storing it.
func (s *server) apiMatch(c *web.Ctx) error {
	var in struct {
		Base  int64       `json:"base_id"`
		Curve []float64   `json:"reflectance"`
		Lab   *domain.Lab `json:"lab"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	var target domain.Lab
	var curve domain.Spectrum
	switch {
	case len(in.Curve) > 0:
		text := make([]string, len(in.Curve))
		for i, v := range in.Curve {
			text[i] = web.FormatFloat(v)
		}
		var err error
		if curve, err = domain.ParseSpectrum("reflectance", strings.Join(text, " ")); err != nil {
			return err
		}
	case in.Lab != nil:
		target = *in.Lab
	default:
		return fault.Invalid("reflectance", "Send reflectance or lab.")
	}
	v, err := s.svc.CalculateFor(target, curve, in.Base)
	if err != nil {
		return err
	}
	if v.Failed != "" {
		return fault.Invalid("base_id", "%s", v.Failed)
	}
	type part struct {
		Colorant string  `json:"colorant"`
		ML       float64 `json:"ml_per_litre"`
	}
	type recipe struct {
		Parts  []part   `json:"parts"`
		DE     float64  `json:"difference"`
		LampDE *float64 `json:"difference_lamp_light,omitempty"`
		Cost   float64  `json:"colorant_cost_per_litre"`
	}
	round := func(x float64) float64 { return math.Round(x*100) / 100 }
	out := []recipe{}
	for _, o := range v.Options {
		r := recipe{DE: round(o.Recipe.DE), Cost: round(o.Recipe.Cost)}
		if o.Recipe.HasLamp {
			x := round(o.Recipe.LampDE)
			r.LampDE = &x
		}
		for _, p := range o.Parts {
			r.Parts = append(r.Parts, part{p.Colorant.Code, p.Amount})
		}
		out = append(out, r)
	}
	return c.JSON(http.StatusOK, map[string]any{"base": v.Base.Label(), "recipes": out})
}
