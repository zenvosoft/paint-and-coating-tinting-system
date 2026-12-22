// Command paint-and-coating-tinting-system calculates tint recipes from
// reflectance curves, stores customer matches and runs the tinting queue.
package main

import (
	"log"

	"zenvosoft.com/paint-and-coating-tinting-system/internal/domain"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/handlers"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/auth"
	"zenvosoft.com/paint-and-coating-tinting-system/internal/platform/web"
	"zenvosoft.com/paint-and-coating-tinting-system/ui"
)

func main() {
	app, err := web.New(web.Config{
		Name:    "Paint and Coating Tinting System",
		Tagline: "Tint recipes and stored matches",
		Accent:  "#0f766e",
		Port:    8072,
		RoleNames: map[string]string{
			auth.Viewer:     "Viewer",
			auth.Operator:   "Counter staff",
			auth.Supervisor: "Colour manager",
		},
		Nav: []web.NavItem{
			{Label: "Tinting counter", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Colours and matches", Path: "/colours", Role: auth.Viewer},
			{Label: "Jobs", Path: "/jobs", Role: auth.Viewer},
			{Label: "Mistints", Path: "/mistints", Role: auth.Viewer},
			{Label: "Dispensers", Path: "/dispensers", Role: auth.Viewer},
			{Label: "Bases", Path: "/bases", Role: auth.Viewer},
			{Label: "Colorants", Path: "/colorants", Role: auth.Viewer},
			{Label: "Reports", Path: "/reports", Role: auth.Viewer},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		log.Fatal(err)
	}
	svc := domain.New(app.DB, app.Audit)
	handlers.Register(app, svc)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
