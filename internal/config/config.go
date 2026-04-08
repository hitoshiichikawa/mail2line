package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config is the top-level YAML schema for mail2line.
type Config struct {
	Paths       Paths       `yaml:"paths"`
	Line        Line        `yaml:"line"`
	Mail        Mail        `yaml:"mail"`
	Retry       Retry       `yaml:"retry"`
	FailureMail FailureMail `yaml:"failure_mail"`
	Retention   Retention   `yaml:"retention"`
	Logging     Logging     `yaml:"logging"`
}

type Paths struct {
	IncomingDir   string `yaml:"incoming_dir"`
	ProcessingDir string `yaml:"processing_dir"`
	FailedDir     string `yaml:"failed_dir"`
	DedupeFile    string `yaml:"dedupe_file"`
	LogFile       string `yaml:"log_file"`
}

type Destination struct {
	ID       string `yaml:"id"`
	Required bool   `yaml:"required"`
}

type Line struct {
	ChannelAccessToken string        `yaml:"channel_access_token"`
	Destinations       []Destination `yaml:"destinations"`
	APIEndpoint        string        `yaml:"api_endpoint"` // optional override; default https://api.line.me/v2/bot/message/push
}

type QuoteRemoval struct {
	RemoveGtLines         bool `yaml:"remove_gt_lines"`
	RemoveOnWrote         bool `yaml:"remove_on_wrote"`
	RemoveOriginalMessage bool `yaml:"remove_original_message"`
}

type Mail struct {
	MaxBodyUTF16Units     int          `yaml:"max_body_utf16_units"`
	AppendTruncatedSuffix bool         `yaml:"append_truncated_suffix"`
	TruncatedSuffix       string       `yaml:"truncated_suffix"`
	SubjectFallback       string       `yaml:"subject_fallback"`
	BodyEmptyBehavior     string       `yaml:"body_empty_behavior"` // "subject_only"
	QuoteRemoval          QuoteRemoval `yaml:"quote_removal"`
}

type Retry struct {
	MaxAttempts       int   `yaml:"max_attempts"`
	IntervalsSeconds  []int `yaml:"intervals_seconds"`
	RetryOnStatuses   []int `yaml:"retry_on_statuses"`
	RetryOnTimeout    bool  `yaml:"retry_on_timeout"`
	Treat409AsSuccess bool  `yaml:"treat_409_as_success"`
	UseLineRetryKey   bool  `yaml:"use_line_retry_key"`
}

type FailureMail struct {
	Enabled      bool   `yaml:"enabled"`
	From         string `yaml:"from"`
	To           string `yaml:"to"`
	SendmailPath string `yaml:"sendmail_path"` // default /usr/sbin/sendmail
}

type Retention struct {
	DedupeDays      int `yaml:"dedupe_days"`
	FailedSpoolDays int `yaml:"failed_spool_days"`
}

type Logging struct {
	Level string `yaml:"level"`
}

// Load reads, parses and validates the YAML configuration.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	c := &Config{}
	if err := yaml.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) applyDefaults() {
	if c.Mail.MaxBodyUTF16Units == 0 {
		c.Mail.MaxBodyUTF16Units = 3000
	}
	if c.Mail.TruncatedSuffix == "" {
		c.Mail.TruncatedSuffix = "...(truncated)"
	}
	if c.Mail.SubjectFallback == "" {
		c.Mail.SubjectFallback = "(no subject)"
	}
	if c.Mail.BodyEmptyBehavior == "" {
		c.Mail.BodyEmptyBehavior = "subject_only"
	}
	if c.Retry.MaxAttempts == 0 {
		c.Retry.MaxAttempts = 3
	}
	if len(c.Retry.IntervalsSeconds) == 0 {
		c.Retry.IntervalsSeconds = []int{5, 15}
	}
	if len(c.Retry.RetryOnStatuses) == 0 {
		c.Retry.RetryOnStatuses = []int{429, 500, 502, 503, 504}
	}
	if c.Retention.DedupeDays == 0 {
		c.Retention.DedupeDays = 30
	}
	if c.Retention.FailedSpoolDays == 0 {
		c.Retention.FailedSpoolDays = 7
	}
	if c.Logging.Level == "" {
		c.Logging.Level = "info"
	}
	if c.Line.APIEndpoint == "" {
		c.Line.APIEndpoint = "https://api.line.me/v2/bot/message/push"
	}
	if c.FailureMail.SendmailPath == "" {
		c.FailureMail.SendmailPath = "/usr/sbin/sendmail"
	}
}

func (c *Config) validate() error {
	if c.Paths.IncomingDir == "" || c.Paths.ProcessingDir == "" || c.Paths.FailedDir == "" {
		return fmt.Errorf("paths.{incoming_dir,processing_dir,failed_dir} are required")
	}
	if c.Paths.DedupeFile == "" {
		return fmt.Errorf("paths.dedupe_file is required")
	}
	if c.Paths.LogFile == "" {
		return fmt.Errorf("paths.log_file is required")
	}
	if c.Line.ChannelAccessToken == "" {
		return fmt.Errorf("line.channel_access_token is required")
	}
	if len(c.Line.Destinations) == 0 {
		return fmt.Errorf("line.destinations must not be empty")
	}
	for i, d := range c.Line.Destinations {
		if d.ID == "" {
			return fmt.Errorf("line.destinations[%d].id is required", i)
		}
	}
	if c.FailureMail.Enabled {
		if c.FailureMail.From == "" || c.FailureMail.To == "" {
			return fmt.Errorf("failure_mail.from and failure_mail.to are required when enabled")
		}
	}
	return nil
}
