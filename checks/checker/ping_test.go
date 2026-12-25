package checker

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestValidatePing(t *testing.T) {
	for host, ok := range map[string]bool{
		"192.0.2.7": true, "2001:db8::7": true, "router": true, "gateway.example.com": true,
		"": false, "https://example.com": false, "example.com:443": false, "a b": false, "-c": false,
	} {
		if err := ValidatePing(host); (err == nil) != ok {
			t.Errorf("%q: %v", host, err)
		}
	}
}

func TestEcho(t *testing.T) {
	mark := []byte("0123456789abcdef")
	for _, v6 := range []bool{false, true} {
		request := echoRequest(v6, 7, mark)
		if _, ok := echoReply(v6, request, mark); ok {
			t.Error("a ping is taken for its answer") // both arrive on the loopback
		}
		if !v6 && checksum(request) != 0 {
			t.Errorf("wrong checksum in % x", request)
		}
		reply := append([]byte{}, request...)
		if reply[0] = echoReply4; v6 {
			reply[0] = echoReply6
		}
		if n, ok := echoReply(v6, reply, mark); !ok || n != 7 {
			t.Errorf("answer: %d, %v", n, ok)
		}
		if _, ok := echoReply(v6, reply, []byte("somebody else's.")); ok {
			t.Error("somebody else's answer counts")
		}
		if _, ok := echoReply(v6, reply[:12], mark); ok {
			t.Error("half an answer counts")
		}
		if !v6 { // with the IP header on
			header := make([]byte, 20)
			header[0] = 0x45
			if n, ok := echoReply(v6, append(header, reply...), mark); !ok || n != 7 {
				t.Errorf("answer with its header: %d, %v", n, ok)
			}
			if _, ok := echoReply(v6, []byte{0x4f, 19: 0}, mark); ok {
				t.Error("a header that is cut off counts")
			}
		}
	}
	if got := checksum([]byte{0x00, 0x01, 0xf2, 0x03, 0xf4, 0xf5, 0xf6, 0xf7}); got != 0x220d {
		t.Errorf("checksum %#x", got) // the example in RFC 1071
	}
}

func TestPing(t *testing.T) {
	if !CanPing() {
		r := NewChecker(time.Second).check(context.Background(), Target{Type: Ping, URL: "127.0.0.1"})
		if !r.Unclear || r.IsUp || !strings.HasPrefix(r.ErrorMessage, PingNotAllowed) {
			t.Errorf("without the right to: %+v", r)
		}
		t.Skip("this computer may not send pings")
	}
	c := NewChecker(time.Second)
	c.dns = zone{}
	for _, host := range []string{"127.0.0.1", "both.example.com"} {
		r := c.Check(context.Background(), Target{ServiceID: "a", Type: Ping, URL: host, Timeout: 2 * time.Second})
		if !r.IsUp || r.ServiceID != "a" || r.ErrorMessage != "" || r.ResponseTime > 1000 {
			t.Errorf("%s: %+v", host, r)
		}
	}
	if conn, _, err := listenICMP(true); err == nil {
		_ = conn.Close()
		if r := c.check(context.Background(), Target{Type: Ping, URL: "::1", Timeout: 2 * time.Second}); !r.IsUp && !strings.Contains(r.ErrorMessage, "unreachable") && !strings.Contains(r.ErrorMessage, "cannot assign") {
			t.Errorf("IPv6: %+v", r)
		}
	}

	// Nobody has this address: it is only for documentation
	began := time.Now()
	r := c.Check(context.Background(), Target{Type: Ping, URL: "203.0.113.1", Timeout: 1500 * time.Millisecond, Retries: 3})
	if r.IsUp || r.Unclear || time.Since(began) > 6*time.Second {
		t.Errorf("a host that isn't there: %+v after %s", r, time.Since(began))
	}
	if r := c.check(context.Background(), Target{Type: Ping, URL: "missing.example.com"}); r.IsUp || !strings.Contains(r.ErrorMessage, "DNS lookup failed") {
		t.Errorf("a name that isn't there: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := c.check(ctx, Target{Type: Ping, URL: "127.0.0.1"}); r.IsUp {
		t.Errorf("called off: %+v", r)
	}
}
