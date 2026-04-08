package mailparse

import (
	"encoding/base64"
	"io"
	"mime/quotedprintable"
)

func newBase64Reader(r io.Reader) io.Reader {
	// Wrap to ignore whitespace.
	return base64.NewDecoder(base64.StdEncoding, &whitespaceFilter{r: r})
}

func newQuotedPrintableReader(r io.Reader) io.Reader {
	return quotedprintable.NewReader(r)
}

type whitespaceFilter struct {
	r io.Reader
}

func (w *whitespaceFilter) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if n == 0 {
		return 0, err
	}
	out := p[:0]
	for _, b := range p[:n] {
		switch b {
		case '\r', '\n', ' ', '\t':
			continue
		}
		out = append(out, b)
	}
	return len(out), err
}
