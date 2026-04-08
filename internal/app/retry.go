package app

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// RetryStats reports the totals of a manual retry run.
type RetryStats struct {
	Retried   int
	Succeeded int
	Failed    int
	Skipped   int
}

// Retry implements the manual retry command. If file is non-empty only that
// failed file is retried; otherwise all files in failed/ are retried in
// oldest-first order. force=true ignores dedupe.
//
// Returns a process exit code: 0 if no failures occurred, non-zero otherwise.
func (a *App) Retry(file string, force bool) int {
	stats := RetryStats{}
	var paths []string
	if file != "" {
		// Single-file mode: accept either a bare filename inside failed/ or
		// an absolute path that lives under failed/.
		p := file
		if !filepath.IsAbs(p) {
			p = filepath.Join(a.Cfg.Paths.FailedDir, p)
		}
		if _, err := os.Stat(p); err != nil {
			fmt.Fprintln(os.Stderr, "no such failed file:", p)
			return ExitPermFail
		}
		paths = []string{p}
	} else {
		ps, err := a.Spool.ListFailed()
		if err != nil {
			fmt.Fprintln(os.Stderr, "list failed dir:", err)
			return ExitPermFail
		}
		paths = ps
	}

	for _, p := range paths {
		stats.Retried++
		// Move the failed file back to processing/ so process() picks it up.
		// process() will subsequently move it to failed/ on failure or delete
		// it on success. We move via incoming/ to keep the same code path.
		incoming, err := a.Spool.MoveTo(p, a.Cfg.Paths.IncomingDir)
		if err != nil {
			a.Log.Error("retry: move %s -> incoming: %v", p, err)
			stats.Failed++
			continue
		}
		res := a.process(incoming, time.Now(), true /*manual*/, force)
		switch {
		case res.Skipped:
			stats.Skipped++
		case res.Success:
			stats.Succeeded++
		default:
			stats.Failed++
		}
	}

	fmt.Printf("retried=%d succeeded=%d failed=%d skipped=%d\n",
		stats.Retried, stats.Succeeded, stats.Failed, stats.Skipped)
	a.Log.Info("manual retry retried=%d succeeded=%d failed=%d skipped=%d",
		stats.Retried, stats.Succeeded, stats.Failed, stats.Skipped)

	if stats.Failed > 0 {
		return ExitPermFail
	}
	return ExitOK
}
