package main

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	afQipcrtr      = 42
	qrtrPortCtrl   = 0xfffffffe
	qrtrTypeNewSrv = 4
	qrtrTypeDelSrv = 5
	qrtrTypeLookup = 10
	qrtrNodeBcast  = 0xffffffff
)

type sockaddrQRTR struct {
	Family uint16
	Pad    uint16
	Node   uint32
	Port   uint32
}

type serviceEntry struct {
	Service  uint32
	Instance uint32
	Node     uint32
	Port     uint32
}

func qrtrSocket() (int, error) {
	return unix.Socket(afQipcrtr, unix.SOCK_DGRAM, 0)
}

func sendToQrtr(fd int, payload []byte, node, port uint32) error {
	sa := sockaddrQRTR{Family: afQipcrtr, Node: node, Port: port}
	_, _, errno := unix.Syscall6(unix.SYS_SENDTO, uintptr(fd),
		uintptr(unsafe.Pointer(&payload[0])), uintptr(len(payload)),
		0, uintptr(unsafe.Pointer(&sa)), unsafe.Sizeof(sa))
	if errno != 0 {
		return errno
	}
	return nil
}

func recvQrtr(fd int, buf []byte) (int, sockaddrQRTR, error) {
	var sa sockaddrQRTR
	alen := uint32(unsafe.Sizeof(sa))
	n, _, errno := unix.Syscall6(unix.SYS_RECVFROM, uintptr(fd),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
		0, uintptr(unsafe.Pointer(&sa)), uintptr(unsafe.Pointer(&alen)))
	if errno != 0 {
		return 0, sa, errno
	}
	return int(n), sa, nil
}

func setRecvTimeout(fd, seconds int) error {
	tv := unix.Timeval{Sec: int64(seconds)}
	return unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
}

func lookupServices(wait int) ([]serviceEntry, error) {
	fd, err := qrtrSocket()
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err := setRecvTimeout(fd, wait); err != nil {
		return nil, err
	}

	ctrl := make([]byte, 20)
	binary.LittleEndian.PutUint32(ctrl[0:], qrtrTypeLookup)
	if err := sendToQrtr(fd, ctrl, qrtrNodeBcast, qrtrPortCtrl); err != nil {
		return nil, err
	}

	var out []serviceEntry
	seen := map[serviceEntry]bool{}
	buf := make([]byte, 4096)
	for {
		n, _, err := recvQrtr(fd, buf)
		if err != nil {
			break
		}
		if n < 20 {
			continue
		}
		cmd := binary.LittleEndian.Uint32(buf[0:])
		if cmd != qrtrTypeNewSrv {
			continue
		}
		e := serviceEntry{
			Service:  binary.LittleEndian.Uint32(buf[4:]),
			Instance: binary.LittleEndian.Uint32(buf[8:]),
			Node:     binary.LittleEndian.Uint32(buf[12:]),
			Port:     binary.LittleEndian.Uint32(buf[16:]),
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no services discovered")
	}
	return out, nil
}
