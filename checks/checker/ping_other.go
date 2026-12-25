//go:build !linux && !darwin

package checker

import (
	"errors"
	"net"
)

// listenPing is only there on Linux and macOS; others need a raw socket
func listenPing(bool) (net.PacketConn, error) {
	return nil, errors.New("this system has no ping sockets")
}
