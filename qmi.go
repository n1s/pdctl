package main

import (
	"encoding/binary"
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

const (
	qmiRequest      = 0x00
	qmiResponse     = 0x02
	qmiIndication   = 0x04
	msgCtlReqClient = 0x0022
	msgCtlRelClient = 0x0023
	tlvResult       = 0x02
	tlvAllocation   = 0x01
)

type qmiClient struct {
	fd     int
	node   uint32
	port   uint32
	service uint8
	cid    uint8
	txn    uint16
	lastRaw []byte
}

func newQmiClient(node, port uint32, service uint8) (*qmiClient, error) {
	fd, err := qrtrSocket()
	if err != nil {
		return nil, err
	}
	if err := setRecvTimeout(fd, 5); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return &qmiClient{fd: fd, node: node, port: port, service: service}, nil
}

func (c *qmiClient) close() { unix.Close(c.fd) }

func buildQmi(typ uint8, txn uint16, msgID uint16, tlvs []byte) []byte {
	hdr := make([]byte, 7)
	hdr[0] = typ
	binary.LittleEndian.PutUint16(hdr[1:], txn)
	binary.LittleEndian.PutUint16(hdr[3:], msgID)
	binary.LittleEndian.PutUint16(hdr[5:], uint16(len(tlvs)))
	return append(hdr, tlvs...)
}

func tlv(t byte, value []byte) []byte {
	out := make([]byte, 3+len(value))
	out[0] = t
	binary.LittleEndian.PutUint16(out[1:], uint16(len(value)))
	copy(out[3:], value)
	return out
}

type parsedMsg struct {
	Type  uint8
	Txn   uint16
	MsgID uint16
	TLVs  map[byte][]byte
}

func parseQmi(buf []byte, n int) (*parsedMsg, error) {
	if n < 7 {
		return nil, fmt.Errorf("short qmi message (%d bytes)", n)
	}
	m := &parsedMsg{
		Type:  buf[0],
		Txn:   binary.LittleEndian.Uint16(buf[1:]),
		MsgID: binary.LittleEndian.Uint16(buf[3:]),
		TLVs:  map[byte][]byte{},
	}
	length := int(binary.LittleEndian.Uint16(buf[5:]))
	end := 7 + length
	if end > n {
		end = n
	}
	for off := 7; off+3 <= end; {
		t := buf[off]
		l := int(binary.LittleEndian.Uint16(buf[off+1:]))
		if off+3+l > end {
			break
		}
		m.TLVs[t] = buf[off+3 : off+3+l]
		off += 3 + l
	}
	return m, nil
}

func (c *qmiClient) roundTrip(msgID uint16, tlvs []byte, want uint16, timeout time.Duration) (*parsedMsg, error) {
	c.txn++
	pkt := buildQmi(qmiRequest, c.txn, msgID, tlvs)
	if err := sendToQrtr(c.fd, pkt, c.node, c.port); err != nil {
		return nil, fmt.Errorf("send: %w", err)
	}
	buf := make([]byte, 16384)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		n, rerr := c.recvUntil(deadline, buf)
		if rerr != nil {
			return nil, fmt.Errorf("recv: %w", rerr)
		}
		m, perr := parseQmi(buf, n)
		if perr != nil {
			continue
		}
		if m.Type == qmiResponse && m.MsgID == want && m.Txn == c.txn {
			c.lastRaw = append([]byte(nil), buf[:n]...)
			return m, nil
		}
	}
	return nil, fmt.Errorf("timeout waiting for message 0x%04x", want)
}

// recvUntil reads one datagram, retrying while the socket timeout fires
// (SO_RCVTIMEO yields EAGAIN long before an operation deadline elapses).
func (c *qmiClient) recvUntil(deadline time.Time, buf []byte) (int, error) {
	for {
		n, _, err := recvQrtr(c.fd, buf)
		if err == nil {
			return n, nil
		}
		if err == unix.EAGAIN || err == unix.EINTR {
			if time.Now().After(deadline) {
				return 0, fmt.Errorf("timeout")
			}
			continue
		}
		return 0, err
	}
}

func qmiResult(m *parsedMsg) (uint16, uint16) {
	v, ok := m.TLVs[tlvResult]
	if !ok || len(v) < 4 {
		return 0xffff, 0xffff
	}
	return binary.LittleEndian.Uint16(v[0:]), binary.LittleEndian.Uint16(v[2:])
}

func (c *qmiClient) allocateCID() error {
	payload := []byte{c.service, 0x00}
	m, err := c.roundTrip(msgCtlReqClient, tlv(tlvAllocation, payload), msgCtlReqClient, 5*time.Second)
	if err != nil {
		return err
	}
	res, qerr := qmiResult(m)
	if res != 0 {
		return fmt.Errorf("allocate cid failed: result=%d error=%d", res, qerr)
	}
	alloc, ok := m.TLVs[tlvAllocation]
	if !ok || len(alloc) < 2 {
		return fmt.Errorf("allocate cid: no allocation TLV")
	}
	c.cid = alloc[1]
	return nil
}

func (c *qmiClient) releaseCID() {
	if c.cid == 0 {
		return
	}
	payload := []byte{c.service, c.cid}
	_, _ = c.roundTrip(msgCtlRelClient, tlv(tlvAllocation, payload), msgCtlRelClient, 3*time.Second)
}

// readIndication blocks until an indication with the given message id arrives.
// PDC returns bulk payloads (config lists, load progress) as indications that
// follow the request acknowledgement, not inside the response.
func (c *qmiClient) readIndication(msgID uint16, timeout time.Duration) (*parsedMsg, error) {
	buf := make([]byte, 16384)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		n, rerr := c.recvUntil(deadline, buf)
		if rerr != nil {
			return nil, fmt.Errorf("recv indication: %w", rerr)
		}
		m, perr := parseQmi(buf, n)
		if perr != nil {
			continue
		}
		if m.Type == qmiIndication && m.MsgID == msgID {
			c.lastRaw = append([]byte(nil), buf[:n]...)
			return m, nil
		}
	}
	return nil, fmt.Errorf("timeout waiting for indication 0x%04x", msgID)
}
