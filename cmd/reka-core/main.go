// Command reka-core runs the Reka HTTPS API and durable job worker.
//
//	reka-core api       serve the HTTPS API
//	reka-core worker    run durable learning jobs
//	reka-core serve     run both in one process (local development)
//	reka-core migrate   apply the Core database schema
//	reka-core token     manage personal access tokens
//	reka-core health    check for operational failures and alert
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/aleemkin/reka/internal/core/app"
)

var version = "v0.0.1"

const usage = "usage: reka-core <api|worker|serve|migrate|billing|token|health|reset-personal> [flags]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "api":
		return runServer(app.RoleAPI, args[1:])
	case "worker":
		return runServer(app.RoleWorker, args[1:])
	case "serve":
		return runServer(app.RoleAll, args[1:])
	case "migrate":
		return runMigrate(args[1:])
	case "billing":
		return runBillingCommand(args[1:])
	case "token":
		return runTokenCommand(args[1:])
	case "reset-personal":
		return runResetPersonal(args[1:])
	case "health":
		return runHealth(args[1:])
	}
	return fmt.Errorf("unknown command %q; %s", args[0], usage)
}

func runServer(role string, args []string) error {
	cfg, err := parseServerFlags(role, args)
	if err != nil {
		return fmt.Errorf("parsing flags: %w", err)
	}
	application, err := app.New(cfg, nil)
	if err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	return application.Run(context.Background())
}
