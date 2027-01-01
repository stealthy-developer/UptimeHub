package checker

import (
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// What an answer has to look like, besides coming at all

const (
	// TextMissing begins the error of a page without its Target.Text
	TextMissing = "the expected text is missing"
	// NotAccepted begins the error of a status code that isn't one of
	// Target.StatusCodes
	NotAccepted = "status code not accepted"
	// BrokenOff begins the error of a page that began to arrive and never
	// ended
	BrokenOff = "reading the page failed"

	// maxPage is how much of a page is searched for the text
	maxPage = 1 << 20

	maxTextLength  = 500
	maxHeaders     = 20
	maxHeaderValue = 4096
)

// codeRange is one or more status codes that count as up
type codeRange struct{ from, to int }

var usualCodes = []codeRange{{200, 399}}

// parseCodes reads status codes such as "200-299, 401". Empty is the usual
// 200 to 399.
func parseCodes(text string) ([]codeRange, error) {
	if strings.TrimSpace(text) == "" {
		return usualCodes, nil
	}
	var out []codeRange
	for _, part := range strings.Split(text, ",") {
		first, last, isRange := strings.Cut(strings.TrimSpace(part), "-")
		if !isRange {
			last = first
		}
		from, err := strconv.Atoi(strings.TrimSpace(first))
		to, err2 := strconv.Atoi(strings.TrimSpace(last))
		if err != nil || err2 != nil || from < 100 || to > 599 || from > to {
			return nil, fmt.Errorf("%q is not a status code from 100 to 599, or a range such as 200-299", strings.TrimSpace(part))
		}
		out = append(out, codeRange{from, to})
	}
	return out, nil
}

func accepts(codes []codeRange, code int) bool {
	for _, r := range codes {
		if code >= r.from && code <= r.to {
			return true
		}
	}
	return false
}

// ValidateExpectations tells whether a check can ask for these things
func ValidateExpectations(text, codes string, headers map[string]string) error {
	if len(text) > maxTextLength {
		return fmt.Errorf("the text can be %d characters long", maxTextLength)
	}
	if len(codes) > 200 {
		return errors.New("that is too many status codes")
	}
	if _, err := parseCodes(codes); err != nil {
		return err
	}
	if len(headers) > maxHeaders {
		return fmt.Errorf("a check can send %d headers", maxHeaders)
	}
	seen := map[string]bool{}
	for name, value := range headers {
		if !headerName(name) {
			return fmt.Errorf("%q can't be the name of a header", name)
		}
		key := http.CanonicalHeaderKey(name)
		if seen[key] {
			return fmt.Errorf("the header %s is there twice", key)
		}
		seen[key] = true
		if len(value) > maxHeaderValue || strings.ContainsFunc(value, func(r rune) bool { return (r < ' ' && r != '\t') || r == 0x7f }) {
			// Without the value, which may be a secret
			return fmt.Errorf("the value of the header %s has line breaks, or is too long", name)
		}
	}
	return nil
}

// headerName reports whether name is a token, as HTTP calls it
func headerName(name string) bool {
	if name == "" || len(name) > 100 {
		return false
	}
	for _, r := range name {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !letter && !strings.ContainsRune("!#$%&'*+-.^_`|~", r) {
			return false
		}
	}
	return true
}

// setHeaders puts the target's own headers on a request
func setHeaders(req *http.Request, headers map[string]string) {
	for name, value := range headers {
		if http.CanonicalHeaderKey(name) == "Host" {
			req.Host = value // Go ignores it among the headers
			continue
		}
		req.Header.Set(name, value)
	}
}

// followRedirects follows up to two redirects, unless the target asks for the
// status code of one. The target's own headers may hold a key, so they only
// go to the server they are meant for.
func followRedirects(target Target, codes []codeRange) func(*http.Request, []*http.Request) error {
	wantsRedirect := strings.TrimSpace(target.StatusCodes) != "" && (accepts(codes, 301) || accepts(codes, 302))
	return func(req *http.Request, via []*http.Request) error {
		if wantsRedirect {
			return http.ErrUseLastResponse
		}
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		first := via[0].URL
		if req.URL.Host != first.Host || (first.Scheme == "https" && req.URL.Scheme != "https") {
			for name := range target.Headers {
				req.Header.Del(name)
			}
			req.Host = ""
		}
		return nil
	}
}

// findText returns what is wrong when a page doesn't have the text. A page
// writes some letters as entities, such as &amp;, so both forms are looked for.
func findText(page io.Reader, text string) (problem string, err error) {
	body, err := io.ReadAll(io.LimitReader(page, maxPage+1))
	if err != nil {
		return "", err
	}
	content := string(body)
	if strings.Contains(content, text) || strings.Contains(html.UnescapeString(content), text) {
		return "", nil
	}
	where := ""
	if len(body) > maxPage {
		where = " in the first MB"
	}
	return fmt.Sprintf("%s%s: %q", TextMissing, where, text), nil
}
