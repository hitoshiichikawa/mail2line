package mailparse

import (
	"strings"
	"testing"
)

func TestParse_PlainText(t *testing.T) {
	raw := "Subject: Hello\r\n" +
		"From: a@example.com\r\n" +
		"Message-ID: <abc@example.com>\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n" +
		"Hello world\r\n"
	p, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "Hello" {
		t.Fatalf("subject %q", p.Subject)
	}
	if p.MessageID != "<abc@example.com>" {
		t.Fatalf("msgid %q", p.MessageID)
	}
	if !strings.Contains(p.PlainBody, "Hello world") {
		t.Fatalf("body %q", p.PlainBody)
	}
	if p.HadHTMLOnly {
		t.Fatal("should not be HTML")
	}
}

func TestParse_MultipartPlainPreferred(t *testing.T) {
	raw := "Subject: Multi\r\n" +
		"Content-Type: multipart/alternative; boundary=BOUND\r\n" +
		"\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n" +
		"plain part\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/html; charset=UTF-8\r\n" +
		"\r\n" +
		"<p>html part</p>\r\n" +
		"--BOUND--\r\n"
	p, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.PlainBody, "plain part") {
		t.Fatalf("body %q", p.PlainBody)
	}
	if p.HadHTMLOnly {
		t.Fatal("should prefer text/plain")
	}
}

func TestParse_HTMLOnly(t *testing.T) {
	raw := "Subject: HTML\r\n" +
		"Content-Type: text/html; charset=UTF-8\r\n" +
		"\r\n" +
		"<p>hello <b>world</b></p>\r\n"
	p, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !p.HadHTMLOnly {
		t.Fatal("expected HTML-only flag")
	}
	if !strings.Contains(p.PlainBody, "hello") || !strings.Contains(p.PlainBody, "world") {
		t.Fatalf("body %q", p.PlainBody)
	}
}

func TestParse_EncodedSubject(t *testing.T) {
	raw := "Subject: =?UTF-8?B?44GT44KT44Gr44Gh44Gv?=\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n" +
		"body\r\n"
	p, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "こんにちは" {
		t.Fatalf("subject %q", p.Subject)
	}
}
