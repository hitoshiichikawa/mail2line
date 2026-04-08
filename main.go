package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/hitoshiichikawa/mail2line/internal/app"
)

func main() {
	var (
		cfgPath = flag.String("config", "/etc/mail2line/config.yaml", "path to YAML config")
		retry   = flag.Bool("retry", false, "manual retry mode: re-process failed spool files")
		force   = flag.Bool("force", false, "with --retry: ignore dedupe and re-send")
		file    = flag.String("file", "", "with --retry: only retry this single failed file (filename or absolute path)")
	)
	flag.Parse()

	a, err := app.New(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(app.ExitPermFail)
	}

	if *retry {
		os.Exit(a.Retry(*file, *force))
	}

	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read stdin:", err)
		os.Exit(app.ExitTempFail)
	}
	os.Exit(a.Receive(raw))
}
