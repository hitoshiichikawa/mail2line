package failmail

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/hitoshiichikawa/mail2line/internal/config"
	"github.com/hitoshiichikawa/mail2line/internal/linesend"
)

// Report is the data needed to compose a failure notification email.
type Report struct {
	ReceivedAt   time.Time
	SpoolPath    string
	DedupeKey    string
	FallbackKey  bool
	Subject      string
	BodyExcerpt  string
	Results      []linesend.Result
	ManualRetry  bool
}

// Send composes and dispatches the failure mail via /usr/sbin/sendmail -t.
func Send(cfg *config.Config, r Report) error {
	if !cfg.FailureMail.Enabled {
		return nil
	}
	body := compose(cfg, r)
	cmd := exec.Command(cfg.FailureMail.SendmailPath, "-t", "-i")
	cmd.Stdin = strings.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sendmail failed: %v: %s", err, stderr.String())
	}
	return nil
}

func compose(cfg *config.Config, r Report) string {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", cfg.FailureMail.From)
	fmt.Fprintf(&buf, "To: %s\r\n", cfg.FailureMail.To)
	fmt.Fprintf(&buf, "Subject: [mail2line] delivery failure: %s\r\n", oneLine(r.Subject))
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: text/plain; charset=UTF-8\r\n")
	fmt.Fprintf(&buf, "Content-Transfer-Encoding: 8bit\r\n")
	fmt.Fprintf(&buf, "\r\n")

	fmt.Fprintf(&buf, "mail2line failed to deliver an incoming mail to LINE.\r\n\r\n")
	fmt.Fprintf(&buf, "received_at:  %s\r\n", r.ReceivedAt.Format(time.RFC3339))
	fmt.Fprintf(&buf, "spool_path:   %s\r\n", r.SpoolPath)
	fallback := ""
	if r.FallbackKey {
		fallback = " (fallback)"
	}
	fmt.Fprintf(&buf, "dedupe_key:   %s%s\r\n", r.DedupeKey, fallback)
	fmt.Fprintf(&buf, "subject:      %s\r\n", oneLine(r.Subject))
	fmt.Fprintf(&buf, "manual_retry: %v\r\n", r.ManualRetry)

	fmt.Fprintf(&buf, "\r\nfailed destinations:\r\n")
	for _, res := range r.Results {
		if res.Success {
			continue
		}
		req := "optional"
		if res.Required {
			req = "required"
		}
		fmt.Fprintf(&buf, "  - %s [%s] status=%d attempts=%d\r\n",
			res.DestinationID, req, res.Status, res.Attempts)
		if res.LastError != "" {
			fmt.Fprintf(&buf, "      error: %s\r\n", res.LastError)
		}
		if res.ResponseBody != "" {
			fmt.Fprintf(&buf, "      body:  %s\r\n", oneLine(res.ResponseBody))
		}
	}

	fmt.Fprintf(&buf, "\r\nbody excerpt:\r\n")
	fmt.Fprintf(&buf, "%s\r\n", r.BodyExcerpt)
	return buf.String()
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}

// Excerpt returns up to n characters of body for inclusion in the failure mail.
func Excerpt(body string, n int) string {
	if len(body) <= n {
		return body
	}
	return body[:n] + " ...(truncated)"
}
