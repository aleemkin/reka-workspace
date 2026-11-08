package main

import (
	"os"

	"github.com/aleemkin/reka/internal/platform/process"
)

func main() {
	process.ExitOnError(work(os.Args[1:]))
}
