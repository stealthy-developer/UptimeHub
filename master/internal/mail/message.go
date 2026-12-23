// Package mail writes emails and hands them to a mail server
package mail

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	netmail "net/mail"
	"slices"
	"strings"
	"time"
)

// Message is an email with plain text
type Message struct {
	From    string // an address, or Name <address>
	To      []string
	Subject string
	Text    string
	// Headers are more header fields, such as List-Unsubscribe
	Headers map[string]string
}

// Address checks an address that somebody typed and returns it in lower case.
// It must be a plain one, without a name.
func Address(text string) (string, error) {
	text = strings.TrimSpace(text)
	parsed, err := netmail.ParseAddress(text)
	if err != nil || parsed.Address != text || len(text) > 254 || strings.ContainsAny(text, "\"<>()[], \t\r\n") {
		return "", errors.New("this doesn't look like an email address")
	}
	for _, r := range text {
		if r <= ' ' || r > '~' {
			return "", errors.New("the address may only have plain letters, digits and signs")
		}
	}
	if _, host, _ := strings.Cut(text, "@"); !strings.Contains(host, ".") {
		return "", errors.New("this doesn't look like an email address")
	}
	return strings.ToLower(text), nil
}

// sender returns the address in From, which is what the mail server asks for
func sender(from string) (string, error) {
	parsed, err := netmail.ParseAddress(from)
	if err != nil {
		return "", fmt.Errorf("the sender %q is not an email address", oneLine(from))
	}
	return parsed.Address, nil
}

// bytes writes the message the way it is sent
func (m Message) bytes(now time.Time) ([]byte, error) {
	from, err := netmail.ParseAddress(m.From)
	if err != nil {
		return nil, fmt.Errorf("the sender %q is not an email address", oneLine(m.From))
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	_, host, _ := strings.Cut(from.Address, "@")

	var out bytes.Buffer
	field := func(name, value string) { fmt.Fprintf(&out, "%s: %s\r\n", name, oneLine(value)) }
	if from.Name == "" {
		field("From", from.Address)
	} else {
		field("From", from.String())
	}
	field("To", strings.Join(m.To, ", "))
	field("Subject", mime.QEncoding.Encode("utf-8", oneLine(m.Subject)))
	field("Date", now.Format(time.RFC1123Z))
	field("Message-ID", "<"+hex.EncodeToString(random)+"@"+host+">")
	// Nobody's out-of-office note should come back
	field("Auto-Submitted", "auto-generated")
	names := make([]string, 0, len(m.Headers))
	for name := range m.Headers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		field(name, m.Headers[name])
	}
	field("MIME-Version", "1.0")
	field("Content-Type", "text/plain; charset=utf-8")
	field("Content-Transfer-Encoding", "quoted-printable")
	out.WriteString("\r\n")
	body := quotedprintable.NewWriter(&out)
	text := strings.ReplaceAll(strings.ReplaceAll(m.Text, "\r\n", "\n"), "\n", "\r\n")
	if _, err := body.Write([]byte(text)); err != nil {
		return nil, err
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	out.WriteString("\r\n")
	return out.Bytes(), nil
}

// oneLine keeps a value from starting header fields of its own
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' }), " ")
}
