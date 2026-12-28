package firmware

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
)

// ParseIntelHEX parses an Intel HEX image into a contiguous binary slice and base address.
// Supports record types 00 (data), 01 (EOF), 02 (extended segment), and 04 (extended linear).
// Address gaps are padded with 0xFF.
func ParseIntelHEX(data []byte) (uint32, []byte, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	var upper uint32
	var minAddr uint32 = 0xFFFFFFFF
	var maxAddr uint32
	segments := make(map[uint32][]byte)
	hasData := false
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, ":") {
			return 0, nil, fmt.Errorf("intel hex line %d: missing leading ':'", lineNum)
		}
		raw, err := hex.DecodeString(line[1:])
		if err != nil {
			return 0, nil, fmt.Errorf("intel hex line %d: invalid hex: %w", lineNum, err)
		}
		if len(raw) < 5 {
			return 0, nil, fmt.Errorf("intel hex line %d: record too short", lineNum)
		}
		byteCount := int(raw[0])
		if len(raw) != byteCount+5 {
			return 0, nil, fmt.Errorf("intel hex line %d: length mismatch", lineNum)
		}
		var sum byte
		for _, b := range raw {
			sum += b
		}
		if sum != 0 {
			return 0, nil, fmt.Errorf("intel hex line %d: bad checksum", lineNum)
		}

		addr16 := (uint32(raw[1]) << 8) | uint32(raw[2])
		recType := raw[3]
		payload := raw[4 : 4+byteCount]

		switch recType {
		case 0x00: // Data
			absAddr := upper + addr16
			cp := make([]byte, len(payload))
			copy(cp, payload)
			segments[absAddr] = cp
			endAddr := absAddr + uint32(len(payload))
			if !hasData || absAddr < minAddr {
				minAddr = absAddr
			}
			if endAddr > maxAddr {
				maxAddr = endAddr
			}
			hasData = true
		case 0x01: // EOF
			goto done
		case 0x02: // Extended segment address (shifted left 4)
			if len(payload) != 2 {
				return 0, nil, fmt.Errorf("intel hex line %d: invalid type 02 length", lineNum)
			}
			upper = ((uint32(payload[0]) << 8) | uint32(payload[1])) << 4
		case 0x04: // Extended linear address (shifted left 16)
			if len(payload) != 2 {
				return 0, nil, fmt.Errorf("intel hex line %d: invalid type 04 length", lineNum)
			}
			upper = ((uint32(payload[0]) << 8) | uint32(payload[1])) << 16
		case 0x03, 0x05: // Start segment / linear address records (ignored)
		default:
			return 0, nil, fmt.Errorf("intel hex line %d: unsupported record type 0x%02X", lineNum, recType)
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, nil, err
	}

done:
	if !hasData {
		return 0, nil, fmt.Errorf("intel hex contains no data records")
	}
	span := maxAddr - minAddr
	if span > 64*1024*1024 {
		return 0, nil, fmt.Errorf("intel hex address span too large (%d bytes)", span)
	}
	out := make([]byte, span)
	for i := range out {
		out[i] = 0xFF
	}
	for addr, seg := range segments {
		copy(out[addr-minAddr:], seg)
	}
	return minAddr, out, nil
}
