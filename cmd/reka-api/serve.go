package main

import "github.com/aleemkin/reka/internal/app"

func serve(args []string) error {
	return app.RunCommand(app.RoleAPI, args)
}
