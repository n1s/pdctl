package main

import (
	"encoding/binary"
	"fmt"
	"time"
)

const (
	servicePDC       = 36
	msgPdcListConfig = 0x24
	msgPdcGetSel     = 0x22
	pdcPlatform      = 0
	pdcSoftware      = 1
	tlvIndicationRes = 0x10
	tlvPdcConfigs    = 0x11
	tlvPdcConfigsInd = 0x24
)

type pdcConfig struct {
	Type uint32
	ID   []byte
}

func (c *pdcConfig) String() string {
	return fmt.Sprintf("type=%d id=%X", c.Type, c.ID)
}

func pdcListConfigs(cl *qmiClient) ([]pdcConfig, error) {
	// Config Type is mandatory: 0 = platform, 1 = software.
	input := tlv(tlvPdcConfigs, le32(pdcSoftware))
	ack, err := cl.roundTrip(msgPdcListConfig, input, msgPdcListConfig, 10*time.Second)
	if err != nil {
		return nil, err
	}
	if res, qerr := qmiResult(ack); res != 0 {
		return nil, fmt.Errorf("list configs ack: result=%d error=%d", res, qerr)
	}
	m, err := cl.readIndication(tlvPdcConfigsInd, 10*time.Second)
	if err != nil {
		return nil, err
	}
	if res, qerr := indicationResult(m); res != 0 {
		return nil, fmt.Errorf("list configs indication: result=%d error=%d", res, qerr)
	}
	raw, ok := m.TLVs[tlvPdcConfigs]
	if !ok {
		return nil, fmt.Errorf("list configs: no configs TLV (got %d TLVs)", len(m.TLVs))
	}
	if len(raw) < 1 {
		return nil, fmt.Errorf("list configs: empty array")
	}
	count := int(raw[0])
	off := 1
	var out []pdcConfig
	for i := 0; i < count; i++ {
		if off+5 > len(raw) {
			break
		}
		cfg := pdcConfig{Type: binary.LittleEndian.Uint32(raw[off:])}
		idLen := int(raw[off+4])
		off += 5
		if off+idLen > len(raw) {
			break
		}
		cfg.ID = append([]byte(nil), raw[off:off+idLen]...)
		off += idLen
		out = append(out, cfg)
	}
	return out, nil
}

func le32(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}

// indicationResult reads the Indication Result TLV (0x10), falling back to the
// message-level result TLV (0x02) used by plain responses.
func indicationResult(m *parsedMsg) (uint16, uint16) {
	if v, ok := m.TLVs[tlvIndicationRes]; ok && len(v) >= 4 {
		return binary.LittleEndian.Uint16(v[0:]), binary.LittleEndian.Uint16(v[2:])
	}
	// Some PDC indications carry no result TLV at all; absence means success.
	if _, ok := m.TLVs[tlvResult]; !ok {
		return 0, 0
	}
	return qmiResult(m)
}

const (
	msgPdcGetSelInd  = 0x22
	tlvPdcActiveID   = 0x11
	tlvPdcPendingID  = 0x12
)

// pdcSelectedConfig reads the active (and pending) config id. Read-only.
func pdcSelectedConfig(cl *qmiClient) (active, pending []byte, err error) {
	// Get Selected Config uses the *common* Config Type TLV (0x01), not the
	// locally-defined 0x11 that List Configs uses.
	input := tlv(0x01, le32(pdcSoftware))
	ack, err := cl.roundTrip(msgPdcGetSel, input, msgPdcGetSel, 10*time.Second)
	if err != nil {
		return nil, nil, err
	}
	if res, qerr := qmiResult(ack); res != 0 {
		return nil, nil, fmt.Errorf("get selected ack: result=%d error=%d", res, qerr)
	}
	m, err := cl.readIndication(msgPdcGetSelInd, 10*time.Second)
	if err != nil {
		return nil, nil, err
	}
	if res, qerr := indicationResult(m); res != 0 {
		return nil, nil, fmt.Errorf("get selected indication: result=%d error=%d", res, qerr)
	}
	return stripArrayPrefix(m.TLVs[tlvPdcActiveID]), stripArrayPrefix(m.TLVs[tlvPdcPendingID]), nil
}

// stripArrayPrefix drops the guint8 element count that prefixes PDC array TLVs.
func stripArrayPrefix(v []byte) []byte {
	if len(v) < 1 {
		return nil
	}
	n := int(v[0])
	if len(v) < 1+n {
		return v
	}
	return v[1 : 1+n]
}

const (
	msgPdcSetSelected  = 0x23
	msgPdcDelete       = 0x25
	msgPdcLoad         = 0x26
	msgPdcActivate     = 0x27
	tlvPdcTypeOnly     = 0x01
	tlvPdcDeleteID     = 0x11
	tlvPdcLoadReceived = 0x11
	tlvPdcLoadRemain   = 0x12
	tlvPdcLoadReset    = 0x13
	loadChunkSize      = 0x400
)

// typeWithID encodes the PDC "Type With Id v2" sequence: u32 type, u8 length, id.
func typeWithID(typ uint32, id []byte) []byte {
	out := le32(typ)
	out = append(out, byte(len(id)))
	return append(out, id...)
}

// expectIndication waits for one indication and returns its error code.
// PDC reports results via indications; a missing one is only fatal if required.
func (cl *qmiClient) expectIndication(msgID uint16, d time.Duration, required bool) error {
	m, err := cl.readIndication(msgID, d)
	if err != nil {
		if required {
			return err
		}
		return nil
	}
	if res, qerr := indicationResult(m); res != 0 {
		return fmt.Errorf("indication 0x%04x: result=%d error=%d", msgID, res, qerr)
	}
	return nil
}

// pdcActivate sets the selected config then activates it. Two messages:
// Set Selected Config carries the id, Activate Config carries only the type.
func pdcActivate(cl *qmiClient, id []byte) error {
	ack, err := cl.roundTrip(msgPdcSetSelected, tlv(tlvPdcTypeOnly, typeWithID(pdcSoftware, id)), msgPdcSetSelected, 10*time.Second)
	if err != nil {
		return fmt.Errorf("set selected: %w", err)
	}
	if res, qerr := qmiResult(ack); res != 0 {
		return fmt.Errorf("set selected: result=%d error=%d", res, qerr)
	}
	_ = cl.expectIndication(msgPdcSetSelected, 3*time.Second, false)

	ack, err = cl.roundTrip(msgPdcActivate, tlv(tlvPdcTypeOnly, le32(pdcSoftware)), msgPdcActivate, 30*time.Second)
	if err != nil {
		return fmt.Errorf("activate: %w", err)
	}
	if res, qerr := qmiResult(ack); res != 0 {
		return fmt.Errorf("activate: result=%d error=%d", res, qerr)
	}
	// The modem often sends no terminal indication for activation (it may
	// reset the IMS service instead), so treat its absence as success and let
	// the caller confirm by re-reading the selected config.
	return cl.expectIndication(msgPdcActivate, 10*time.Second, false)
}

func pdcDelete(cl *qmiClient, id []byte) error {
	tlvs := append(tlv(tlvPdcTypeOnly, le32(pdcSoftware)), tlv(tlvPdcDeleteID, append([]byte{byte(len(id))}, id...))...)
	ack, err := cl.roundTrip(msgPdcDelete, tlvs, msgPdcDelete, 15*time.Second)
	if err != nil {
		return err
	}
	if res, qerr := qmiResult(ack); res != 0 {
		return fmt.Errorf("delete: result=%d error=%d", res, qerr)
	}
	return cl.expectIndication(msgPdcDelete, 15*time.Second, false)
}

func (cl *qmiClient) loadChunk(offset int, id, data []byte) error {
	body := le32(pdcSoftware)
	body = append(body, byte(len(id)))
	body = append(body, id...)
	body = append(body, le32(uint32(len(data)))...)
	chunk := data[offset:]
	if len(chunk) > loadChunkSize {
		chunk = chunk[:loadChunkSize]
	}
	// The Chunk array uses a guint16 size prefix (a 1024-byte chunk cannot fit
	// in a single length byte); the Id array above uses guint8.
	body = append(body, byte(len(chunk)), byte(len(chunk)>>8))
	body = append(body, chunk...)

	ack, err := cl.roundTrip(msgPdcLoad, tlv(tlvPdcTypeOnly, body), msgPdcLoad, 15*time.Second)
	if err != nil {
		return err
	}
	if res, qerr := qmiResult(ack); res != 0 {
		return fmt.Errorf("load chunk at %d: result=%d error=%d", offset, res, qerr)
	}
	return nil
}

// pdcLoad uploads an MBN to the PDC store, chunk by chunk, driven by the
// remaining-size indications the modem sends back.
func pdcLoad(cl *qmiClient, id, data []byte) error {
	total := len(data)
	for offset := 0; offset < total; offset += loadChunkSize {
		if err := cl.loadChunk(offset, id, data); err != nil {
			return err
		}
		m, err := cl.readIndication(msgPdcLoad, 30*time.Second)
		if err != nil {
			return fmt.Errorf("chunk at %d: %w", offset, err)
		}
		if res, qerr := indicationResult(m); res != 0 {
			return fmt.Errorf("chunk at %d: result=%d error=%d", offset, res, qerr)
		}
		if v, ok := m.TLVs[tlvPdcLoadReset]; ok && len(v) >= 1 && v[0] != 0 {
			return fmt.Errorf("modem requested frame reset at %d", offset)
		}
		rem := -1
		if v, ok := m.TLVs[tlvPdcLoadRemain]; ok && len(v) >= 4 {
			rem = int(binary.LittleEndian.Uint32(v))
		}
		sent := offset + loadChunkSize
		if sent > total {
			sent = total
		}
		fmt.Printf("  uploaded %d/%d (remaining=%d)\n", sent, total, rem)
		if rem == 0 {
			return nil
		}
	}
	return nil
}
