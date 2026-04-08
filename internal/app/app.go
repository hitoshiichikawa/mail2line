package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hitoshiichikawa/mail2line/internal/applog"
	"github.com/hitoshiichikawa/mail2line/internal/config"
	"github.com/hitoshiichikawa/mail2line/internal/dedupe"
	"github.com/hitoshiichikawa/mail2line/internal/failmail"
	"github.com/hitoshiichikawa/mail2line/internal/format"
	"github.com/hitoshiichikawa/mail2line/internal/linesend"
	"github.com/hitoshiichikawa/mail2line/internal/mailparse"
	"github.com/hitoshiichikawa/mail2line/internal/spool"
)

// Exit codes used by main.
const (
	ExitOK       = 0
	ExitTempFail = 75 // EX_TEMPFAIL
	ExitPermFail = 1
)

// App ties together all subsystems.
type App struct {
	Cfg    *config.Config
	Log    *applog.Logger
	Spool  *spool.Spool
	Dedupe *dedupe.Store
	Sender *linesend.Client
}

// New constructs an App from a config file path. A failure here returns an
// error that callers should treat as a permanent failure.
func New(cfgPath string) (*App, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	logger, err := applog.New(cfg.Paths.LogFile, cfg.Logging.Level)
	if err != nil {
		logger = applog.NewStderr(cfg.Logging.Level)
		logger.Warn("falling back to stderr logging: %v", err)
	}
	a := &App{
		Cfg:    cfg,
		Log:    logger,
		Spool:  spool.New(cfg.Paths.IncomingDir, cfg.Paths.ProcessingDir, cfg.Paths.FailedDir),
		Dedupe: dedupe.New(cfg.Paths.DedupeFile, time.Duration(cfg.Retention.DedupeDays)*24*time.Hour),
		Sender: linesend.New(cfg),
	}
	if err := a.Spool.EnsureDirs(); err != nil {
		return nil, err
	}
	return a, nil
}

// Receive is invoked from the alias path. It saves the raw mail to the
// incoming spool, then runs the delivery pipeline. Returns the process exit
// code: 0 on spool save success (Postfix should consider it accepted),
// non-zero only if the spool save itself failed.
func (a *App) Receive(raw []byte) int {
	receivedAt := time.Now()
	path, err := a.Spool.SaveIncoming(raw)
	if err != nil {
		a.Log.Error("spool save failed: %v", err)
		fmt.Fprintln(os.Stderr, "spool save failed:", err)
		return ExitTempFail
	}
	a.Log.Info("received mail spool=%s bytes=%d", path, len(raw))

	// Background-style: do the rest synchronously but its result does not
	// influence Postfix exit code; we always return 0 if spool save succeeded.
	a.process(path, receivedAt, false /*manual*/, false /*force*/)

	// Opportunistic housekeeping.
	if removed, err := a.Spool.CleanFailedOlderThan(time.Duration(a.Cfg.Retention.FailedSpoolDays) * 24 * time.Hour); err == nil && removed > 0 {
		a.Log.Info("cleaned %d expired failed spool files", removed)
	}
	if removed, err := a.Dedupe.Prune(); err == nil && removed > 0 {
		a.Log.Info("pruned %d expired dedupe entries", removed)
	}

	return ExitOK
}

// processResult summarizes one pipeline run.
type processResult struct {
	Skipped       bool // dedupe hit
	Success       bool // all required succeeded AND all optional succeeded
	RequiredOK    bool // all required succeeded
	Results       []linesend.Result
	DedupeKey     string
	FallbackKey   bool
	Subject       string
	BodyExcerpt   string
}

// process runs the delivery pipeline against a single spool file. The file is
// moved to processing/, and on completion either deleted (full success) or
// moved to failed/.
func (a *App) process(incomingPath string, receivedAt time.Time, manual, force bool) processResult {
	out := processResult{}

	// 1. Move to processing/.
	procPath, err := a.Spool.MoveTo(incomingPath, a.Cfg.Paths.ProcessingDir)
	if err != nil {
		a.Log.Error("move to processing failed for %s: %v", incomingPath, err)
		// Try to leave the file where we found it; the next run will pick it up.
		return out
	}

	// 2. Read & parse.
	raw, err := os.ReadFile(procPath)
	if err != nil {
		a.Log.Error("read processing file %s: %v", procPath, err)
		_, _ = a.Spool.MoveTo(procPath, a.Cfg.Paths.FailedDir)
		return out
	}
	parsed, err := mailparse.Parse(raw)
	if err != nil {
		a.Log.Error("parse mail %s: %v", procPath, err)
		_, _ = a.Spool.MoveTo(procPath, a.Cfg.Paths.FailedDir)
		return out
	}
	for _, w := range parsed.Warnings {
		a.Log.Warn("parse warning spool=%s: %s", procPath, w)
	}

	// 3. Quote removal & message build.
	body := format.RemoveQuotes(parsed.PlainBody, a.Cfg.Mail.QuoteRemoval)
	text, truncated, finalSubject := format.BuildMessage(parsed.Subject, body, a.Cfg.Mail)
	out.Subject = finalSubject

	// 4. Dedupe key.
	normBody := strings.TrimSpace(parsed.PlainBody)
	key, fallback := dedupe.Key(parsed.MessageID, parsed.Subject, normBody, parsed.From, parsed.Date)
	out.DedupeKey = key
	out.FallbackKey = fallback
	if has, err := a.Dedupe.Has(key); err == nil && has && !force {
		a.Log.Info("dedupe hit, skipping spool=%s key=%s", procPath, key)
		out.Skipped = true
		// dedupe hit on alias path → drop it. On manual retry, the user
		// expects the file to remain unless they pass --force.
		if !manual {
			_ = a.Spool.Delete(procPath)
		}
		return out
	} else if err != nil {
		a.Log.Warn("dedupe lookup failed: %v", err)
	}

	// 5. Send to each destination.
	ctx := context.Background()
	results := make([]linesend.Result, 0, len(a.Cfg.Line.Destinations))
	for _, d := range a.Cfg.Line.Destinations {
		retryKey := computeRetryKey(key, d.ID)
		r := a.Sender.Send(ctx, d, text, retryKey)
		a.Log.Info("send dest=%s required=%v ok=%v status=%d attempts=%d truncated=%v body_len=%d subject=%q",
			r.DestinationID, r.Required, r.Success, r.Status, r.Attempts, truncated, len(text), finalSubject)
		results = append(results, r)
	}
	out.Results = results

	// 6. Decide outcome.
	requiredOK := true
	optionalOK := true
	for _, r := range results {
		if !r.Success {
			if r.Required {
				requiredOK = false
			} else {
				optionalOK = false
			}
		}
	}
	out.RequiredOK = requiredOK
	out.Success = requiredOK && optionalOK

	out.BodyExcerpt = failmail.Excerpt(parsed.PlainBody, 500)

	// 7. dedupe registration: as soon as required all succeed.
	if requiredOK {
		if err := a.Dedupe.Add(key); err != nil {
			a.Log.Warn("dedupe add failed: %v", err)
		}
	}

	// 8. Disposition: full success → delete; otherwise → failed.
	if requiredOK && optionalOK {
		_ = a.Spool.Delete(procPath)
		a.Log.Info("delivery success spool=%s key=%s", procPath, key)
		return out
	}

	// At least one (required or optional) failed → failed/ + failure mail.
	failedPath, err := a.Spool.MoveTo(procPath, a.Cfg.Paths.FailedDir)
	if err != nil {
		a.Log.Error("move to failed dir: %v", err)
		failedPath = procPath
	}
	if !requiredOK {
		a.Log.Error("required destination(s) failed spool=%s key=%s", failedPath, key)
	} else {
		a.Log.Warn("optional destination(s) failed spool=%s key=%s", failedPath, key)
	}
	if err := failmail.Send(a.Cfg, failmail.Report{
		ReceivedAt:  receivedAt,
		SpoolPath:   failedPath,
		DedupeKey:   key,
		FallbackKey: fallback,
		Subject:     finalSubject,
		BodyExcerpt: out.BodyExcerpt,
		Results:     results,
		ManualRetry: manual,
	}); err != nil {
		a.Log.Error("failure mail send error: %v", err)
	}
	return out
}

// computeRetryKey produces a stable X-Line-Retry-Key from dedupe key + destination.
func computeRetryKey(dedupeKey, destID string) string {
	h := sha256.Sum256([]byte(dedupeKey + "|" + destID))
	// LINE retry key must be a UUID v4 string. Format the hash bytes as such.
	b := h[:16]
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant
	hexs := hex.EncodeToString(b)
	return fmt.Sprintf("%s-%s-%s-%s-%s", hexs[0:8], hexs[8:12], hexs[12:16], hexs[16:20], hexs[20:32])
}
