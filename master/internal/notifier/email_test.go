package notifier

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeSMTP is a minimal SMTP server that accepts one message per connection
// and sends the message body on got
func fakeSMTP(t *testing.T, got chan<- string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		write := func(s string) { conn.Write([]byte(s + "\r\n")) }
		write("220 fake ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					got <- data.String()
					write("250 queued")
					continue
				}
				data.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				write("250 fake")
			case strings.HasPrefix(cmd, "DATA"):
				inData = true
				write("354 go ahead")
			case strings.HasPrefix(cmd, "QUIT"):
				write("221 bye")
				return
			default:
				write("250 ok")
			}
		}
	}()

	return ln.Addr().String()
}

func TestSendMailDeliversMessage(t *testing.T) {
	got := make(chan string, 1)
	addr := fakeSMTP(t, got)

	err := sendMail(addr, "127.0.0.1", nil, "from@example.com", []string{"to@example.com"}, []byte("Subject: hi\r\n\r\nbody\r\n"), 5*time.Second)
	if err != nil {
		t.Fatalf("sendMail error: %v", err)
	}
	select {
	case msg := <-got:
		if !strings.Contains(msg, "body") {
			t.Errorf("server received %q, want the message body", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive a message")
	}
}

func TestSendMailTimesOutOnSilentServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			defer conn.Close()
			time.Sleep(2 * time.Second) // never send the greeting
		}
	}()

	start := time.Now()
	err = sendMail(ln.Addr().String(), "127.0.0.1", nil, "a@example.com", []string{"b@example.com"}, []byte("x"), 200*time.Millisecond)
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if time.Since(start) > time.Second {
		t.Errorf("sendMail took %s, want it to give up after the timeout", time.Since(start))
	}
}
