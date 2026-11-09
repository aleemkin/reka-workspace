package main

import "github.com/aleemkin/reka/internal/app"

func work(args []string) error {
	return app.RunCommand(app.RoleWorker, args)
}
