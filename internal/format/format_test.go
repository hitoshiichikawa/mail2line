package format

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/hitoshiichikawa/mail2line/internal/config"
)

func TestTruncateUTF16_NoTruncate(t *testing.T) {
	got, trunc := TruncateUTF16("hello", 100, "...(truncated)")
	if trunc {
		t.Fatal("should not be truncated")
	}
	if got != "hello" {
		t.Fatalf("got %q", got)
	}
}

func TestTruncateUTF16_Basic(t *testing.T) {
	in := strings.Repeat("a", 50)
	got, trunc := TruncateUTF16(in, 20, "...(truncated)")
	if !trunc {
		t.Fatal("should be truncated")
	}
	if n := len(utf16.Encode([]rune(got))); n > 20 {
		t.Fatalf("len=%d > 20", n)
	}
	if !strings.HasSuffix(got, "...(truncated)") {
		t.Fatalf("missing suffix: %q", got)
	}
}

func TestTruncateUTF16_SurrogatePair(t *testing.T) {
	// "𝄞" U+1D11E encodes to surrogate pair (2 UTF-16 units).
	in := strings.Repeat("𝄞", 10) // 20 UTF-16 units
	got, trunc := TruncateUTF16(in, 5, "")
	if !trunc {
		t.Fatal("should be truncated")
	}
	units := utf16.Encode([]rune(got))
	if len(units) > 5 {
		t.Fatalf("len=%d", len(units))
	}
	// Must not end on a high surrogate.
	if len(units) > 0 {
		last := units[len(units)-1]
		if last >= 0xD800 && last <= 0xDBFF {
			t.Fatal("ends on high surrogate")
		}
	}
}

func TestRemoveQuotes_Gt(t *testing.T) {
	in := "hello\n> quoted\n>more\nworld"
	got := RemoveQuotes(in, config.QuoteRemoval{RemoveGtLines: true})
	if got != "hello\nworld" {
		t.Fatalf("got %q", got)
	}
}

func TestRemoveQuotes_OnWrote(t *testing.T) {
	in := "the body\n\nOn Mon, Jan 1, 2026 at 12:34, Alice <a@example.com> wrote:\n> hi"
	got := RemoveQuotes(in, config.QuoteRemoval{RemoveOnWrote: true, RemoveGtLines: true})
	if got != "the body" {
		t.Fatalf("got %q", got)
	}
}

func TestRemoveQuotes_OriginalMessage(t *testing.T) {
	in := "the body\n\n----- Original Message -----\nfrom: x"
	got := RemoveQuotes(in, config.QuoteRemoval{RemoveOriginalMessage: true})
	if got != "the body" {
		t.Fatalf("got %q", got)
	}
}

func TestBuildMessage_EmptyBody(t *testing.T) {
	m := config.Mail{
		MaxBodyUTF16Units:     3000,
		AppendTruncatedSuffix: true,
		TruncatedSuffix:       "...(truncated)",
		SubjectFallback:       "(no subject)",
		BodyEmptyBehavior:     "subject_only",
	}
	text, _, _ := BuildMessage("hi", "", m)
	if text != "Subject: hi" {
		t.Fatalf("got %q", text)
	}
}

func TestBuildMessage_SubjectFallback(t *testing.T) {
	m := config.Mail{
		MaxBodyUTF16Units: 3000,
		SubjectFallback:   "(no subject)",
	}
	text, _, sub := BuildMessage("", "body", m)
	if sub != "(no subject)" {
		t.Fatalf("subject %q", sub)
	}
	if text != "Subject: (no subject)\n\nbody" {
		t.Fatalf("got %q", text)
	}
}
