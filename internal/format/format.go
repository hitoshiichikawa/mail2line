package format

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/hitoshiichikawa/mail2line/internal/config"
)

var (
	reOnWrote         = regexp.MustCompile(`(?m)^\s*On .{0,400}wrote:\s*$`)
	reOriginalMessage = regexp.MustCompile(`(?mi)^-{2,}\s*Original Message\s*-{2,}\s*$`)
)

// RemoveQuotes strips quoted reply blocks from a plain-text body according to cfg.
// Order is meaningful: first the section markers (everything from the marker
// onward is dropped), then leading-> lines.
func RemoveQuotes(body string, cfg config.QuoteRemoval) string {
	if cfg.RemoveOriginalMessage {
		if loc := reOriginalMessage.FindStringIndex(body); loc != nil {
			body = body[:loc[0]]
		}
	}
	if cfg.RemoveOnWrote {
		if loc := reOnWrote.FindStringIndex(body); loc != nil {
			body = body[:loc[0]]
		}
	}
	if cfg.RemoveGtLines {
		lines := strings.Split(body, "\n")
		out := make([]string, 0, len(lines))
		for _, l := range lines {
			trimmed := strings.TrimLeft(l, " \t")
			if strings.HasPrefix(trimmed, ">") {
				continue
			}
			out = append(out, l)
		}
		body = strings.Join(out, "\n")
	}
	return collapseBlankLines(strings.TrimSpace(body))
}

// collapseBlankLines collapses 3+ consecutive newlines into 2.
func collapseBlankLines(s string) string {
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return s
}

// TruncateUTF16 truncates s so its UTF-16 code-unit length is <= max.
// When truncated, suffix is appended (counted within max). Surrogate pairs
// are not split.
func TruncateUTF16(s string, max int, suffix string) (string, bool) {
	if max <= 0 {
		return "", true
	}
	units := utf16.Encode([]rune(s))
	if len(units) <= max {
		return s, false
	}
	suffixUnits := utf16.Encode([]rune(suffix))
	keep := max - len(suffixUnits)
	if keep < 0 {
		keep = 0
	}
	if keep > len(units) {
		keep = len(units)
	}
	cut := units[:keep]
	// Avoid splitting a surrogate pair: if the last unit is a high surrogate,
	// drop it.
	if len(cut) > 0 {
		last := cut[len(cut)-1]
		if last >= 0xD800 && last <= 0xDBFF {
			cut = cut[:len(cut)-1]
		}
	}
	return string(utf16.Decode(cut)) + suffix, true
}

// BuildMessage assembles the final LINE message text from subject and body
// honoring fallback and empty-body behavior, then truncates to the configured
// UTF-16 limit. Returns the text, whether truncation occurred, and the chosen
// subject (post-fallback).
func BuildMessage(subject, body string, m config.Mail) (text string, truncated bool, finalSubject string) {
	subj := strings.TrimSpace(subject)
	if subj == "" {
		subj = m.SubjectFallback
	}
	body = strings.TrimSpace(body)
	if body == "" {
		text = "Subject: " + subj
	} else {
		text = "Subject: " + subj + "\n\n" + body
	}
	suffix := ""
	if m.AppendTruncatedSuffix {
		suffix = m.TruncatedSuffix
	}
	text, truncated = TruncateUTF16(text, m.MaxBodyUTF16Units, suffix)
	return text, truncated, subj
}
