//go:build linux || darwin

package checker

import (
	"net"
	"os"
	"syscall"
)

// listenPing opens a ping socket, which can send and receive nothing but
// pings and therefore needs no special rights
func listenPing(v6 bool) (net.PacketConn, error) {
	family, protocol := syscall.AF_INET, syscall.IPPROTO_ICMP
	var address syscall.Sockaddr = &syscall.SockaddrInet4{}
	if v6 {
		family, protocol = syscall.AF_INET6, ipprotoICMPv6
		address = &syscall.SockaddrInet6{}
	}
	fd, err := syscall.Socket(family, syscall.SOCK_DGRAM, protocol)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	syscall.CloseOnExec(fd)
	if err := syscall.Bind(fd, address); err != nil {
		_ = syscall.Close(fd)
		return nil, os.NewSyscallError("bind", err)
	}
	// FilePacketConn works with a copy of it
	file := os.NewFile(uintptr(fd), "ping")
	defer file.Close()
	return net.FilePacketConn(file)
}

const ipprotoICMPv6 = 58
