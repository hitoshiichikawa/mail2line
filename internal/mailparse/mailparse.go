package mailparse

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"

	"github.com/jaytaylor/html2text"
	"golang.org/x/net/html/charset"
)

// Parsed represents the headers and bodies extracted from a raw email.
type Parsed struct {
	MessageID string
	Subject   string
	From      string
	Date      string
	// PlainBody is text/plain if found, otherwise text/html converted to text.
	PlainBody string
	// HadHTMLOnly indicates the body was derived from text/html.
	HadHTMLOnly bool
	// Warnings collected during parsing (e.g. decode failures).
	Warnings []string
}

// Parse parses a raw RFC822 email message.
func Parse(raw []byte) (*Parsed, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("read message: %w", err)
	}
	p := &Parsed{}
	dec := new(mime.WordDecoder)
	dec.CharsetReader = charsetReader

	p.Subject = decodeHeader(dec, msg.Header.Get("Subject"))
	p.From = decodeHeader(dec, msg.Header.Get("From"))
	p.Date = msg.Header.Get("Date")
	p.MessageID = strings.TrimSpace(msg.Header.Get("Message-ID"))

	ctype := msg.Header.Get("Content-Type")
	if ctype == "" {
		ctype = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		p.Warnings = append(p.Warnings, fmt.Sprintf("content-type parse: %v", err))
		mediaType = "text/plain"
		params = map[string]string{}
	}

	body, err := io.ReadAll(msg.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	plain, html, warns := walk(mediaType, params, msg.Header.Get("Content-Transfer-Encoding"), body)
	p.Warnings = append(p.Warnings, warns...)

	if plain != "" {
		p.PlainBody = normalizeNewlines(plain)
	} else if html != "" {
		text, err := html2text.FromString(html, html2text.Options{OmitLinks: false, TextOnly: false})
		if err != nil {
			p.Warnings = append(p.Warnings, fmt.Sprintf("html2text: %v", err))
			text = stripTagsFallback(html)
		}
		p.PlainBody = normalizeNewlines(text)
		p.HadHTMLOnly = true
	}
	p.PlainBody = strings.TrimSpace(p.PlainBody)
	return p, nil
}

// walk recursively descends multipart bodies and returns concatenated
// text/plain and text/html parts.
func walk(mediaType string, params map[string]string, cte string, body []byte) (plain, html string, warns []string) {
	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			warns = append(warns, "multipart without boundary")
			return
		}
		mr := multipart.NewReader(bytes.NewReader(body), boundary)
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				warns = append(warns, fmt.Sprintf("next part: %v", err))
				break
			}
			pCT := part.Header.Get("Content-Type")
			if pCT == "" {
				pCT = "text/plain"
			}
			pMediaType, pParams, err := mime.ParseMediaType(pCT)
			if err != nil {
				warns = append(warns, fmt.Sprintf("part content-type: %v", err))
				_ = part.Close()
				continue
			}
			pBody, err := io.ReadAll(part)
			_ = part.Close()
			if err != nil {
				warns = append(warns, fmt.Sprintf("read part: %v", err))
				continue
			}
			pCTE := part.Header.Get("Content-Transfer-Encoding")
			subPlain, subHTML, subWarns := walk(pMediaType, pParams, pCTE, pBody)
			plain += subPlain
			html += subHTML
			warns = append(warns, subWarns...)
		}
		return
	}

	// Leaf part: decode and convert charset.
	decoded, err := decodeBody(body, cte)
	if err != nil {
		warns = append(warns, fmt.Sprintf("decode body: %v", err))
		decoded = body
	}
	cs := params["charset"]
	text, err := convertCharset(decoded, cs)
	if err != nil {
		warns = append(warns, fmt.Sprintf("charset %s: %v", cs, err))
		text = string(decoded)
	}

	switch {
	case mediaType == "text/plain":
		plain = text
	case mediaType == "text/html":
		html = text
	}
	return
}

func decodeBody(body []byte, cte string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "", "7bit", "8bit", "binary":
		return body, nil
	case "base64":
		// trim whitespace + decode
		var out bytes.Buffer
		dec := newBase64Reader(bytes.NewReader(body))
		if _, err := io.Copy(&out, dec); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	case "quoted-printable":
		var out bytes.Buffer
		dec := newQuotedPrintableReader(bytes.NewReader(body))
		if _, err := io.Copy(&out, dec); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	return body, nil
}

func convertCharset(body []byte, cs string) (string, error) {
	if cs == "" || strings.EqualFold(cs, "utf-8") || strings.EqualFold(cs, "us-ascii") {
		return string(body), nil
	}
	r, err := charset.NewReaderLabel(cs, bytes.NewReader(body))
	if err != nil {
		return string(body), err
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return string(body), err
	}
	return string(out), nil
}

func charsetReader(label string, input io.Reader) (io.Reader, error) {
	return charset.NewReaderLabel(label, input)
}

func decodeHeader(dec *mime.WordDecoder, s string) string {
	if s == "" {
		return ""
	}
	out, err := dec.DecodeHeader(s)
	if err != nil {
		return s
	}
	return out
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func stripTagsFallback(s string) string {
	var out strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			out.WriteRune(r)
		}
	}
	return out.String()
}
