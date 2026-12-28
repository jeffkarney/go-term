package parser

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
)

// ParseBytes parses a user-supplied binary payload string according to format:
// "hex", "dec", "bin", or "escape".
func ParseBytes(format, input string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "hex":
		return parseHexBytes(input)
	case "dec":
		return parseDecBytes(input)
	case "bin":
		return parseBinBytes(input)
	case "escape":
		return parseEscapeBytes(input)
	default:
		return nil, fmt.Errorf("unsupported binary format %q", format)
	}
}

func parseHexBytes(input string) ([]byte, error) {
	cleaned := strings.NewReplacer(
		"0x", " ",
		"0X", " ",
		",", " ",
		":", " ",
		";", " ",
		"_", "",
		"\t", " ",
		"\r", " ",
		"\n", " ",
	).Replace(input)

	tokens := strings.Fields(cleaned)
	if len(tokens) == 0 {
		return []byte{}, nil
	}

	var out []byte
	for _, tok := range tokens {
		if len(tok) == 1 {
			v, err := strconv.ParseUint(tok, 16, 8)
			if err != nil {
				return nil, fmt.Errorf("invalid hex byte %q: %w", tok, err)
			}
			out = append(out, byte(v))
			continue
		}
		if len(tok)%2 != 0 {
			return nil, fmt.Errorf("hex token %q has odd length", tok)
		}
		b, err := hex.DecodeString(tok)
		if err != nil {
			return nil, fmt.Errorf("invalid hex %q: %w", tok, err)
		}
		out = append(out, b...)
	}
	return out, nil
}

func parseDecBytes(input string) ([]byte, error) {
	cleaned := strings.NewReplacer(",", " ", ";", " ", "\t", " ", "\r", " ", "\n", " ").Replace(input)
	tokens := strings.Fields(cleaned)
	out := make([]byte, 0, len(tokens))
	for _, tok := range tokens {
		v, err := strconv.ParseUint(tok, 10, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid decimal byte %q (expected 0..255)", tok)
		}
		out = append(out, byte(v))
	}
	return out, nil
}

func parseBinBytes(input string) ([]byte, error) {
	cleaned := strings.NewReplacer(",", " ", ";", " ", "_", "", "\t", " ", "\r", " ", "\n", " ").Replace(input)
	tokens := strings.Fields(cleaned)
	out := make([]byte, 0, len(tokens))
	for _, tok := range tokens {
		t := strings.TrimPrefix(strings.TrimPrefix(tok, "0b"), "0B")
		if t == "" || len(t) > 8 {
			return nil, fmt.Errorf("invalid binary byte %q (expected 1..8 bits)", tok)
		}
		v, err := strconv.ParseUint(t, 2, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid binary byte %q: %w", tok, err)
		}
		out = append(out, byte(v))
	}
	return out, nil
}

func parseEscapeBytes(input string) ([]byte, error) {
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); i++ {
		if input[i] != '\\' {
			out = append(out, input[i])
			continue
		}
		i++
		if i >= len(input) {
			return nil, fmt.Errorf("trailing backslash in escaped string")
		}
		switch input[i] {
		case 'r':
			out = append(out, '\r')
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case '0':
			out = append(out, 0x00)
		case '\\':
			out = append(out, '\\')
		case 'x', 'X':
			if i+2 >= len(input) {
				return nil, fmt.Errorf("incomplete \\xHH escape")
			}
			v, err := strconv.ParseUint(input[i+1:i+3], 16, 8)
			if err != nil {
				return nil, fmt.Errorf("invalid \\x%s escape", input[i+1:i+3])
			}
			out = append(out, byte(v))
			i += 2
		default:
			return nil, fmt.Errorf("unsupported escape sequence \\%c", input[i])
		}
	}
	return out, nil
}

// AppendChecksum returns a new slice with the selected checksum/CRC appended.
func AppendChecksum(data []byte, mode string) ([]byte, error) {
	out := make([]byte, len(data))
	copy(out, data)

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "none":
		return out, nil
	case "sum8":
		var sum byte
		for _, b := range data {
			sum += b
		}
		return append(out, sum), nil
	case "xor8":
		var x byte
		for _, b := range data {
			x ^= b
		}
		return append(out, x), nil
	case "crc8":
		return append(out, CRC8(data)), nil
	case "crc16_modbus":
		crc := CRC16Modbus(data)
		var buf [2]byte
		binary.LittleEndian.PutUint16(buf[:], crc)
		return append(out, buf[:]...), nil
	case "crc16_ccitt":
		crc := CRC16CCITT(data)
		var buf [2]byte
		binary.BigEndian.PutUint16(buf[:], crc)
		return append(out, buf[:]...), nil
	case "crc32":
		crc := crc32.ChecksumIEEE(data)
		var buf [4]byte
		binary.LittleEndian.PutUint32(buf[:], crc)
		return append(out, buf[:]...), nil
	default:
		return nil, fmt.Errorf("unsupported checksum mode %q", mode)
	}
}

// CRC8 computes CRC-8/SMBUS (polynomial 0x07, init 0x00).
func CRC8(data []byte) byte {
	var crc byte
	for _, b := range data {
		crc ^= b
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = (crc << 1) ^ 0x07
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// CRC16Modbus computes CRC-16/Modbus (polynomial 0xA001 reflected, init 0xFFFF).
func CRC16Modbus(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&0x0001 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// CRC16CCITT computes CRC-16/CCITT-FALSE (polynomial 0x1021, init 0xFFFF).
func CRC16CCITT(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// FormatHexDump formats data as an offset + hex + ASCII dump string.
func FormatHexDump(data []byte, bytesPerRow int) string {
	if bytesPerRow != 8 && bytesPerRow != 16 && bytesPerRow != 32 {
		bytesPerRow = 16
	}
	var sb strings.Builder
	for offset := 0; offset < len(data); offset += bytesPerRow {
		end := offset + bytesPerRow
		if end > len(data) {
			end = len(data)
		}
		fmt.Fprintf(&sb, "%08X  ", offset)
		for i := 0; i < bytesPerRow; i++ {
			if offset+i < end {
				fmt.Fprintf(&sb, "%02X ", data[offset+i])
			} else {
				sb.WriteString("   ")
			}
			if i == bytesPerRow/2-1 {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(" |")
		for i := offset; i < end; i++ {
			b := data[i]
			if b >= 0x20 && b <= 0x7E {
				sb.WriteByte(b)
			} else {
				sb.WriteByte('.')
			}
		}
		sb.WriteString("|\n")
	}
	return sb.String()
}
