// Package mailtest has a mail server for tests, which keeps what it gets
package mailtest

import (
	"bufio"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server is a small SMTP server
type Server struct {
	Host string
	Port int
	// Refuse has recipients that it doesn't take mail for, with its answer,
	// such as "550 no such user". Set it before mail is sent.
	Refuse map[string]string

	mu   sync.Mutex
	got  []Mail
	news chan struct{}
}

// Mail is one email that arrived
type Mail struct {
	To      string
	Subject string
	Header  mail.Header
	Text    string
}

// New starts a server that stops with the test
func New(t *testing.T) *Server {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Refuse: map[string]string{}, news: make(chan struct{}, 1000)}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

// Mails returns what arrived since the last call
func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	got := s.got
	s.got = nil
	return got
}

// Wait returns the next mail, for code that sends in the background
func (s *Server) Wait(t *testing.T) Mail {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		s.mu.Lock()
		if len(s.got) > 0 {
			next := s.got[0]
			s.got = s.got[1:]
			s.mu.Unlock()
			return next
		}
		s.mu.Unlock()
		select {
		case <-s.news:
		case <-deadline:
			t.Fatal("no mail arrived")
		}
	}
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	in := bufio.NewReader(conn)
	say := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	say("220 test ESMTP")
	to := ""
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		switch command := strings.ToUpper(line); {
		case strings.HasPrefix(command, "EHLO"):
			say("250 test")
		case strings.HasPrefix(command, "RCPT TO:"):
			to = strings.Trim(line[len("RCPT TO:"):], "<> ")
			if answer, ok := s.Refuse[to]; ok {
				say(answer)
				continue
			}
			say("250 ok")
		case command == "DATA":
			say("354 go ahead")
			var data strings.Builder
			for {
				line, err := in.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(line, "."))
			}
			s.keep(to, data.String())
			say("250 queued")
		case command == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *Server) keep(to, data string) {
	got := Mail{To: to}
	if m, err := mail.ReadMessage(strings.NewReader(data)); err == nil {
		text, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
		got.Header, got.Text = m.Header, strings.ReplaceAll(string(text), "\r\n", "\n")
		got.Subject, _ = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	}
	s.mu.Lock()
	s.got = append(s.got, got)
	s.mu.Unlock()
	select {
	case s.news <- struct{}{}:
	default:
	}
}
