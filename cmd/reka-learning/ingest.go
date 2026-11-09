package main

import "github.com/aleemkin/reka/internal/app"

func ingest(args []string) error {
	return app.RunCommand(app.RoleIngest, args)
}
