package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/viethung213/gym-companion/internal/gateway/testsupport/mobilefixture"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (runErr error) {
	parent := flag.String("output", os.TempDir(), "Parent directory for the temporary public CA")
	address := flag.String("listen", "127.0.0.1:8443", "Loopback TLS listener")
	ready := flag.String("ready", "", "Optional readiness JSON output file")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	server, err := mobilefixture.Start(*parent, *address)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, server.Close()) }()
	data, err := json.Marshal(struct {
		URL    string `json:"url"`
		CAFile string `json:"caFile"`
	}{URL: server.URL, CAFile: server.CAFile})
	if err != nil {
		return err
	}
	if *ready != "" {
		if err := os.WriteFile(*ready, data, 0o600); err != nil {
			return err
		}
	}
	fmt.Println(string(data))
	<-ctx.Done()
	return nil
}
