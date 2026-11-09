package main

import (
	"errors"
	"os"
	"strings"

	"github.com/aleemkin/reka/internal/app"
	"github.com/aleemkin/reka/internal/platform/process"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{app.RoleWorker}, args...)
	}
	process.ExitOnError(run(args))
}

func run(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case app.RoleIngest:
			return ingest(args[1:])
		case app.RoleWorker:
			return work(args[1:])
		}
	}
	return errors.New(process.CommandUsage)
}
