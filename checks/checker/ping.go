package checker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"time"
)

// Ping is the type of target that is up while a host answers a ping (ICMP echo)
const Ping = "ping"

// PingNotAllowed begins the error of a computer that may not send pings. It
// says nothing about the host.
const PingNotAllowed = "this computer may not send pings"

// pingEvery is how often a ping is sent until one is answered. Losing one is
// normal, so one that gets lost doesn't fail the check.
const pingEvery = time.Second

// Types of ICMP message
const (
	echoRequest4 = 8
	echoReply4   = 0
	echoRequest6 = 128
	echoReply6   = 129
)

// ValidatePing tells whether an address can be pinged
func ValidatePing(host string) error {
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	if len(host) > 253 || !dnsName.MatchString(host) {
		return errors.New("enter a host such as router.lan or 192.0.2.7, without a port or https://")
	}
	return nil
}

// CanPing reports whether this computer may send pings. Linux allows it to
// groups in net.ipv4.ping_group_range, and to programs with CAP_NET_RAW.
func CanPing() bool {
	conn, _, err := listenICMP(false)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// checkPing sends pings to a host until one is answered or the time is up
func (c *Checker) checkPing(ctx context.Context, target Target) CheckResult {
	result := CheckResult{ServiceID: target.ServiceID, URL: target.URL, CheckedAt: time.Now().UTC()}
	timeout := target.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	took, err := c.ping(ctx, target.URL)
	result.ResponseTime = int(took.Milliseconds())
	var refused notAllowedError
	switch {
	case err == nil:
		result.IsUp = true
	case errors.As(err, &refused):
		result.Unclear = true
		result.ErrorMessage = fmt.Sprintf("%s: %v", PingNotAllowed, refused.error)
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		result.timedOut = true
		result.ErrorMessage = fmt.Sprintf("ping timed out: no answer from %s in %s", target.URL, timeout)
	default:
		result.ErrorMessage = fmt.Sprintf("ping failed: %v", err)
	}
	return result
}

// notAllowedError is why no ping could be sent at all
type notAllowedError struct{ error }

func (c *Checker) ping(ctx context.Context, host string) (time.Duration, error) {
	began := time.Now()
	ip, err := c.resolve(ctx, host)
	if err != nil {
		return time.Since(began), err
	}
	conn, raw, err := listenICMP(ip.Is6())
	if err != nil {
		if ip.Is6() && !errors.Is(err, fs.ErrPermission) {
			return 0, err // there is no IPv6 here
		}
		return 0, notAllowedError{err}
	}
	defer conn.Close()
	// Ends a read that waits when the check is called off
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	// What comes back with the answer, so that nobody else's is taken for it
	mark := make([]byte, 16)
	if _, err := rand.Read(mark); err != nil {
		return 0, err
	}
	to := pingAddress(ip, raw)
	sent := map[uint16]time.Time{}
	buffer := make([]byte, 1500)
	for number := uint16(1); ; number++ {
		sent[number] = time.Now()
		if _, err := conn.WriteTo(echoRequest(ip.Is6(), number, mark), to); err != nil {
			return time.Since(began), firstOf(ctx.Err(), err)
		}
		if err := conn.SetReadDeadline(sent[number].Add(pingEvery)); err != nil {
			return time.Since(began), err
		}
		if ctx.Err() != nil { // the deadline above may have replaced its one
			return time.Since(began), ctx.Err()
		}
		for {
			n, _, err := conn.ReadFrom(buffer)
			if ctx.Err() != nil {
				return time.Since(began), ctx.Err()
			}
			if isTimeout(err) {
				break // send the next one
			}
			if err != nil {
				return time.Since(began), err
			}
			if answered, ok := echoReply(ip.Is6(), buffer[:n], mark); ok && !sent[answered].IsZero() {
				return time.Since(sent[answered]), nil
			}
		}
	}
}

// resolve returns the address of a host, IPv4 if it has one
func (c *Checker) resolve(ctx context.Context, host string) (netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap(), nil
	}
	ips, err := c.dns.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("DNS lookup failed: %w", err)
	}
	for _, ip := range ips {
		if ip = ip.Unmap(); ip.Is4() {
			return ip, nil
		}
	}
	if len(ips) == 0 {
		return netip.Addr{}, errors.New("DNS lookup failed: no such host")
	}
	return ips[0], nil
}

func firstOf(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// pingAddress is where to send a ping. The two kinds of socket want it in
// different types.
func pingAddress(ip netip.Addr, raw bool) net.Addr {
	if raw {
		return &net.IPAddr{IP: ip.AsSlice(), Zone: ip.Zone()}
	}
	return &net.UDPAddr{IP: ip.AsSlice(), Zone: ip.Zone()}
}

// echoRequest makes a ping. The kernel puts in the ID for a ping socket and
// the checksum for IPv6.
func echoRequest(v6 bool, number uint16, mark []byte) []byte {
	message := make([]byte, 8, 8+len(mark))
	message[0] = echoRequest4
	if v6 {
		message[0] = echoRequest6
	}
	copy(message[4:6], mark) // the ID
	binary.BigEndian.PutUint16(message[6:8], number)
	message = append(message, mark...)
	if !v6 {
		binary.BigEndian.PutUint16(message[2:4], checksum(message))
	}
	return message
}

// echoReply returns the number of the ping that a message answers, if it is
// one with this mark
func echoReply(v6 bool, message, mark []byte) (uint16, bool) {
	want := byte(echoReply4)
	if v6 {
		want = echoReply6
	} else if len(message) >= 20 && message[0]>>4 == 4 {
		// macOS leaves the IP header on
		header := int(message[0]&0x0f) * 4
		if header > len(message) {
			return 0, false
		}
		message = message[header:]
	}
	if len(message) < 8+len(mark) || message[0] != want || !bytes.Equal(message[8:8+len(mark)], mark) {
		return 0, false
	}
	return binary.BigEndian.Uint16(message[6:8]), true
}

// checksum is the one of the internet protocols (RFC 1071)
func checksum(message []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(message); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(message[i:]))
	}
	if len(message)%2 == 1 {
		sum += uint32(message[len(message)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum) //nolint:gosec // G115: the loop above leaves 16 bits
}

// listenICMP opens a socket for pings: the kind that needs no rights where
// the system has it, and otherwise a raw one
func listenICMP(v6 bool) (conn net.PacketConn, raw bool, err error) {
	if conn, err = listenPing(v6); err == nil {
		return conn, false, nil
	}
	network, address := "ip4:icmp", "0.0.0.0"
	if v6 {
		network, address = "ip6:ipv6-icmp", "::"
	}
	if rawConn, rawErr := (&net.ListenConfig{}).ListenPacket(context.Background(), network, address); rawErr == nil {
		return rawConn, true, nil
	}
	return nil, false, err
}
