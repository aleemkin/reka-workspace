package main

import (
	"io"
	"log"
	"os"

	"github.com/aleemkin/reka/internal/speech/tts"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "dialogue" {
		_, _ = io.WriteString(os.Stdout, tts.Dialogue)
		return
	}
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}
