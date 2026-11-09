package process

import (
	"fmt"
	"os"
)

func ExitOnError(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

const CommandUsage = "usage: reka-api <api|migrate|token|health> [flags], reka-learning <worker|ingest> [flags], or reka-transcribe [flags]"
