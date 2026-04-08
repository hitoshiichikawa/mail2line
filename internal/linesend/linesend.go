package linesend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/hitoshiichikawa/mail2line/internal/config"
)

// Result describes the outcome of attempting to send a single message to a
// single LINE destination.
type Result struct {
	DestinationID string
	Required      bool
	Success       bool
	Status        int
	ResponseBody  string
	Attempts      int
	LastError     string
}

// Client is a LINE Messaging API push client.
type Client struct {
	HTTP        *http.Client
	Endpoint    string
	AccessToken string
	Retry       config.Retry
}

func New(cfg *config.Config) *Client {
	return &Client{
		HTTP:        &http.Client{Timeout: 30 * time.Second},
		Endpoint:    cfg.Line.APIEndpoint,
		AccessToken: cfg.Line.ChannelAccessToken,
		Retry:       cfg.Retry,
	}
}

// Send pushes the text to one destination, performing the configured retry
// policy. retryKey is used as X-Line-Retry-Key when enabled.
func (c *Client) Send(ctx context.Context, dest config.Destination, text, retryKey string) Result {
	res := Result{DestinationID: dest.ID, Required: dest.Required}
	body, _ := json.Marshal(map[string]any{
		"to": dest.ID,
		"messages": []map[string]any{
			{"type": "text", "text": text},
		},
	})

	for attempt := 1; attempt <= c.Retry.MaxAttempts; attempt++ {
		res.Attempts = attempt
		status, respBody, err := c.do(ctx, body, retryKey)
		res.Status = status
		res.ResponseBody = truncate(respBody, 2048)
		if err != nil {
			res.LastError = err.Error()
		} else {
			res.LastError = ""
		}

		if isSuccess(status, err, c.Retry) {
			res.Success = true
			return res
		}
		if !shouldRetry(status, err, c.Retry) {
			return res
		}
		if attempt >= c.Retry.MaxAttempts {
			return res
		}
		// Wait the configured interval before next attempt.
		idx := attempt - 1
		if idx >= len(c.Retry.IntervalsSeconds) {
			idx = len(c.Retry.IntervalsSeconds) - 1
		}
		wait := time.Duration(c.Retry.IntervalsSeconds[idx]) * time.Second
		select {
		case <-ctx.Done():
			res.LastError = ctx.Err().Error()
			return res
		case <-time.After(wait):
		}
	}
	return res
}

func (c *Client) do(ctx context.Context, body []byte, retryKey string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	if c.Retry.UseLineRetryKey && retryKey != "" {
		req.Header.Set("X-Line-Retry-Key", retryKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, string(b), nil
}

func isSuccess(status int, err error, r config.Retry) bool {
	if err != nil {
		return false
	}
	if status >= 200 && status < 300 {
		return true
	}
	if r.Treat409AsSuccess && status == 409 {
		return true
	}
	return false
}

func shouldRetry(status int, err error, r config.Retry) bool {
	if err != nil {
		// timeout / network errors
		if r.RetryOnTimeout && isTimeout(err) {
			return true
		}
		// generic network error: also retry
		var netErr net.Error
		if errors.As(err, &netErr) {
			return true
		}
		return false
	}
	for _, s := range r.RetryOnStatuses {
		if s == status {
			return true
		}
	}
	return false
}

func isTimeout(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// FormatResults renders results as a single human-readable string for logs/mail.
func FormatResults(results []Result) string {
	var buf bytes.Buffer
	for _, r := range results {
		req := "optional"
		if r.Required {
			req = "required"
		}
		ok := "FAIL"
		if r.Success {
			ok = "OK"
		}
		fmt.Fprintf(&buf, "  - %s [%s] %s status=%d attempts=%d err=%q body=%q\n",
			r.DestinationID, req, ok, r.Status, r.Attempts, r.LastError, r.ResponseBody)
	}
	return buf.String()
}
