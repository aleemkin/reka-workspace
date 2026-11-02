package main

import (
	"context"
	"flag"
	"github.com/aleemkin/reka-platform/transport"
	"net/http"
	"os"
	"time"
)

func main() {
	target := flag.String("target", "", "gRPC host:port")
	url := flag.String("http", "", "HTTPS readiness URL")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if *url != "" {
		t, err := transport.TLSFromEnv(false)
		if err != nil {
			os.Exit(1)
		}
		c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: t}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, *url, nil)
		if err != nil {
			os.Exit(1)
		}
		r, err := c.Do(req)
		if err != nil {
			os.Exit(1)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	c, err := transport.Dial(*target)
	if err != nil {
		os.Exit(1)
	}
	defer c.Close()
	if transport.Check(ctx, c) != nil {
		os.Exit(1)
	}
}
