package main

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

func qrtrBind(fd int, node, port uint32) (sockaddrQRTR, error) {
	sa := sockaddrQRTR{Family: afQipcrtr, Node: node, Port: port}
	_, _, errno := unix.Syscall(unix.SYS_BIND, uintptr(fd),
		uintptr(unsafe.Pointer(&sa)), unsafe.Sizeof(sa))
	if errno != 0 {
		return sa, errno
	}
	return qrtrGetsockname(fd)
}

func qrtrGetsockname(fd int) (sockaddrQRTR, error) {
	var sa sockaddrQRTR
	alen := uint32(unsafe.Sizeof(sa))
	_, _, errno := unix.Syscall(unix.SYS_GETSOCKNAME, uintptr(fd),
		uintptr(unsafe.Pointer(&sa)), uintptr(unsafe.Pointer(&alen)))
	if errno != 0 {
		return sa, errno
	}
	return sa, nil
}

func cmdProbe() int {
	fd, err := qrtrSocket()
	if err != nil {
		fmt.Printf("socket: %v\n", err)
		return 2
	}
	defer unix.Close(fd)

	sa, err := qrtrGetsockname(fd)
	fmt.Printf("after socket:   node=%d port=%d (err=%v)\n", sa.Node, sa.Port, err)

	bound, err := qrtrBind(fd, 0, 0)
	fmt.Printf("after bind:     node=%d port=%d (err=%v)\n", bound.Node, bound.Port, err)

	_ = setRecvTimeout(fd, 2)

	ctrl := make([]byte, 20)
	binary.LittleEndian.PutUint32(ctrl[0:], qrtrTypeLookup)

	targets := []struct {
		name string
		node uint32
		port uint32
	}{
		{"node0/CTRL", 0, qrtrPortCtrl},
		{"BCAST/CTRL", 0xffffffff, qrtrPortCtrl},
	}

	buf := make([]byte, 4096)
	for _, t := range targets {
		err := sendToQrtr(fd, ctrl, t.node, t.port)
		fmt.Printf("send NEW_LOOKUP to %-12s -> %v\n", t.name, err)
		got := 0
		for {
			n, from, rerr := recvQrtr(fd, buf)
			if rerr != nil {
				fmt.Printf("  recv stop: %v (after %d packets)\n", rerr, got)
				break
			}
			got++
			if n >= 20 {
				cmd := binary.LittleEndian.Uint32(buf[0:])
				fmt.Printf("  pkt %d from node=%d port=%d len=%d cmd=%d svc=%d node=%d port=%d\n",
					got, from.Node, from.Port, n, cmd,
					binary.LittleEndian.Uint32(buf[4:]),
					binary.LittleEndian.Uint32(buf[12:]),
					binary.LittleEndian.Uint32(buf[16:]))
			} else {
				fmt.Printf("  pkt %d from node=%d port=%d len=%d\n", got, from.Node, from.Port, n)
			}
		}
	}
	return 0
}
