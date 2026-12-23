package mail_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail/mailtest"
)

func TestSend(t *testing.T) {
	inbox := mailtest.New(t)
	server := mail.Server{Host: inbox.Host, Port: inbox.Port}
	long := strings.Repeat("a long line ", 100)
	err := server.Send(mail.Message{
		From: "Zażółć status <status@example.com>", To: []string{"to@example.com"},
		Subject: "Shop is down – Größe\r\nBcc: everybody@example.com",
		Text:    "Grüße\n.\n" + long, Headers: map[string]string{"List-Unsubscribe": "<https://example.com/u>\r\nX-Evil: 1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := inbox.Wait(t)
	if got.To != "to@example.com" || got.Subject != "Shop is down – Größe Bcc: everybody@example.com" {
		t.Errorf("got %+v", got)
	}
	if got.Text != "Grüße\n.\n"+long+"\n" {
		t.Errorf("text: %q", got.Text)
	}
	if got.Header.Get("Bcc") != "" || got.Header.Get("X-Evil") != "" {
		t.Errorf("a value started its own header field: %v", got.Header)
	}
	if from, err := got.Header.AddressList("From"); err != nil || from[0].Name != "Zażółć status" {
		t.Errorf("from: %v %v", from, err)
	}
	for _, name := range []string{"Date", "Message-Id", "Mime-Version", "Auto-Submitted", "List-Unsubscribe"} {
		if got.Header.Get(name) == "" {
			t.Errorf("no %s", name)
		}
	}
}

func TestOneConnectionForSeveral(t *testing.T) {
	inbox := mailtest.New(t)
	inbox.Refuse["gone@example.com"] = "550 no such user"
	inbox.Refuse["full@example.com"] = "452 mailbox full"
	conn, err := mail.Server{Host: inbox.Host, Port: inbox.Port}.Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, tt := range []struct {
		to               string
		refused, forGood bool
	}{{"a@example.com", false, false}, {"gone@example.com", true, true}, {"full@example.com", true, false}, {"b@example.com", false, false}} {
		err := conn.Send(mail.Message{From: "status@example.com", To: []string{tt.to}, Subject: "x", Text: "y"})
		if (err != nil) != tt.refused || mail.Refused(err) != tt.refused || mail.RefusedForGood(err) != tt.forGood {
			t.Errorf("%s: %v", tt.to, err)
		}
	}
	if err := conn.Quit(); err != nil {
		t.Error(err)
	}
	if got := inbox.Mails(); len(got) != 2 {
		t.Errorf("%d mails arrived, want 2", len(got))
	}
}

func TestSendGivesUpOnSilentServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() // it never says a word
	start := time.Now()
	server := mail.Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Timeout: 200 * time.Millisecond}
	if err := server.Send(mail.Message{From: "a@example.com", To: []string{"b@example.com"}}); err == nil {
		t.Fatal("expected a timeout")
	} else if mail.Refused(err) {
		t.Errorf("%v is about the server, not the recipient", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("it took %s", time.Since(start))
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		" Ana@Example.COM ":             "ana@example.com",
		"ana+status@mail.example.org":   "ana+status@mail.example.org",
		"Ana <ana@example.com>":         "",
		"ana@example":                   "",
		"ana":                           "",
		"":                              "",
		"a@example.com,b@example.com":   "",
		"a@example.com\r\nBcc: b@b.com": "",
		"<a@example.com>":               "",
		"\"a b\"@example.com":           "",
		"añа@example.com":               "",
		strings.Repeat("a", 250) + "@example.com": "",
	} {
		got, err := mail.Address(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("Address(%q) = %q, %v", in, got, err)
		}
	}
}
