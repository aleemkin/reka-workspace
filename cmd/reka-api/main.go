package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/aleemkin/reka/internal/app"
	"github.com/aleemkin/reka/internal/platform/process"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"api"}, args...)
	}
	process.ExitOnError(run(args))
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(process.CommandUsage)
	}
	switch args[0] {
	case "api":
		return serve(args[1:])
	case "migrate":
		return runMigrate(args[1:])
	case "token":
		return runTokenCommand(args[1:])
	case "health":
		return runHealth(args[1:])
	case app.RoleWorker, app.RoleIngest:
		return errors.New(process.CommandUsage)
	default:
		return fmt.Errorf("unknown command %q; %s", args[0], process.CommandUsage)
	}
}
