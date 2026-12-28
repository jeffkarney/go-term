package parser

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func TestCSVWithHeadersAndTimestampCol(t *testing.T) {
	sp := NewStreamParser(Config{Format: FormatCSV, HasHeader: true})
	pts := sp.Feed([]byte("time,temp_c,voltage_v\r\n2026-12-27T18:00:00Z,24.5,3.301\r\n2026-12-27T18:00:01Z,24.7,3.299\n"), 1000)
	if len(pts) != 2 {
		t.Fatalf("got %d points, want 2", len(pts))
	}
	if pts[0].Values["temp_c"] != 24.5 || pts[0].Values["voltage_v"] != 3.301 {
		t.Fatalf("unexpected row 0: %+v", pts[0])
	}
	if _, hasTime := pts[0].Values["time"]; hasTime {
		t.Fatalf("expected non-numeric ISO timestamp column to be skipped")
	}
	if pts[1].Index != 1 {
		t.Fatalf("expected index 1, got %d", pts[1].Index)
	}
}

func TestCSVWithoutHeadersAndChunkSplit(t *testing.T) {
	sp := NewStreamParser(Config{Format: FormatAuto, HasHeader: true})
	pts := sp.Feed([]byte("1.25,2.50,3"), 1000)
	if len(pts) != 0 {
		t.Fatalf("expected no completed point for partial chunk")
	}
	pts = sp.Feed([]byte(".75\r"), 1001)
	if len(pts) != 1 {
		t.Fatalf("expected 1 point after CR, got %d", len(pts))
	}
	// Leading LF of CRLF split across chunks must not produce errors or duplicates.
	pts2 := sp.Feed([]byte("\n4.0,5.0,6.0\n"), 1002)
	if len(pts2) != 1 {
		t.Fatalf("expected 1 point after split CRLF, got %d", len(pts2))
	}
	if pts[0].Values["ch1"] != 1.25 || pts[0].Values["ch3"] != 3.75 {
		t.Fatalf("unexpected values: %+v", pts[0].Values)
	}
}

func TestDelimitedFormats(t *testing.T) {
	cases := []struct {
		name   string
		cfg    Config
		input  string
		wantCh string
		wantV  float64
	}{
		{"TSV", Config{Format: FormatTSV, HasHeader: true}, "a\tb\n10.5\t20.5\n", "b", 20.5},
		{"Semicolon", Config{Format: FormatSemicolon, HasHeader: true}, "p;q\n3.14;2.71\n", "p", 3.14},
		{"Pipe", Config{Format: FormatPipe, HasHeader: true}, "x | y | z\n1 | 2 | 3\n", "z", 3},
		{"Whitespace", Config{Format: FormatWhitespace, HasHeader: false}, "100  200.5  -3\n", "ch2", 200.5},
		{"CustomMultiChar", Config{Format: FormatCustom, CustomDelimiter: "::", HasHeader: true}, "v1::v2\n7.5::8.5\n", "v2", 8.5},
		{"ANSIColoredCSV", Config{Format: FormatAuto, HasHeader: true}, "\x1b[32mtemp,hum\x1b[0m\n\x1b[33m22.1,55.2\x1b[0m\n", "hum", 55.2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sp := NewStreamParser(tc.cfg)
			pts := sp.Feed([]byte(tc.input), 1000)
			if len(pts) != 1 {
				t.Fatalf("got %d points, want 1", len(pts))
			}
			if got := pts[0].Values[tc.wantCh]; got != tc.wantV {
				t.Fatalf("%s = %v, want %v (all=%+v)", tc.wantCh, got, tc.wantV, pts[0].Values)
			}
		})
	}
}

func TestJSONNestedArraysAndPrefix(t *testing.T) {
	sp := NewStreamParser(Config{Format: FormatAuto})
	input := `{"sensor":{"temp":24.1,"name":"lab"},"adc":[3.301,1.65],"ok":true}` + "\n" +
		`{"x":1}{"x":2}` + "\n"
	pts := sp.Feed([]byte(input), 2000)
	if len(pts) != 2 {
		t.Fatalf("got %d points, want 2", len(pts))
	}
	p0 := pts[0]
	if p0.DetectedFormat != FormatJSON {
		t.Fatalf("format = %s, want json", p0.DetectedFormat)
	}
	if p0.Values["sensor.temp"] != 24.1 || p0.Values["adc[0]"] != 3.301 || p0.Values["ok"] != 1 {
		t.Fatalf("unexpected flattened JSON values: %+v", p0.Values)
	}
	if _, hasStr := p0.Values["sensor.name"]; hasStr {
		t.Fatalf("expected non-numeric string field to be ignored")
	}
	if pts[1].Values["x"] != 1 || pts[1].Values["msg2.x"] != 2 {
		t.Fatalf("expected concatenated JSON objects parsed, got %+v", pts[1].Values)
	}

	// Prefix filter
	sp2 := NewStreamParser(Config{Format: FormatAuto, LinePrefixFilter: "DATA:"})
	pts2 := sp2.Feed([]byte("LOG: 1,2,3\nDATA: 10,20\n"), 2000)
	if len(pts2) != 1 || pts2[0].Values["ch1"] != 10 {
		t.Fatalf("prefix filter failed: %+v", pts2)
	}
}

func TestKeyValueAndNoiseRejection(t *testing.T) {
	sp := NewStreamParser(Config{Format: FormatAuto})
	input := "Boot complete at 12:34:56\n" +
		"temp=23.5C, hum=45.1% freq=10.0001Hz\n" +
		"status: nominal ok\n"
	pts := sp.Feed([]byte(input), 3000)
	if len(pts) != 1 {
		t.Fatalf("got %d points, want 1 (%+v)", len(pts), pts)
	}
	v := pts[0].Values
	if v["temp"] != 23.5 || v["hum"] != 45.1 || v["freq"] != 10.0001 {
		t.Fatalf("unexpected KV values: %+v", v)
	}
}

func TestParseBytes(t *testing.T) {
	hexGot, err := ParseBytes("hex", "0xAA, 55:0102 0f")
	if err != nil || !bytes.Equal(hexGot, []byte{0xAA, 0x55, 0x01, 0x02, 0x0F}) {
		t.Fatalf("hex parse failed: got=%x err=%v", hexGot, err)
	}

	decGot, err := ParseBytes("dec", "0, 127 255")
	if err != nil || !bytes.Equal(decGot, []byte{0, 127, 255}) {
		t.Fatalf("dec parse failed: got=%v err=%v", decGot, err)
	}

	binGot, err := ParseBytes("bin", "0b10101010 00001111")
	if err != nil || !bytes.Equal(binGot, []byte{0xAA, 0x0F}) {
		t.Fatalf("bin parse failed: got=%x err=%v", binGot, err)
	}

	escGot, err := ParseBytes("escape", `AT\r\n\x00\xFF\\`)
	if err != nil || !bytes.Equal(escGot, []byte{'A', 'T', '\r', '\n', 0x00, 0xFF, '\\'}) {
		t.Fatalf("escape parse failed: got=%x err=%v", escGot, err)
	}

	if _, err := ParseBytes("hex", "ABC"); err == nil {
		t.Fatalf("expected error on odd hex token")
	}
	if _, err := ParseBytes("dec", "256"); err == nil {
		t.Fatalf("expected error on decimal overflow")
	}
	if _, err := ParseBytes("bin", "102"); err == nil {
		t.Fatalf("expected error on invalid binary digit")
	}
}

func TestChecksumsKnownVectors(t *testing.T) {
	vec := []byte("123456789")

	if got := CRC16Modbus(vec); got != 0x4B37 {
		t.Fatalf("CRC16Modbus = 0x%04X, want 0x4B37", got)
	}
	if got := CRC16CCITT(vec); got != 0x29B1 {
		t.Fatalf("CRC16CCITT = 0x%04X, want 0x29B1", got)
	}
	if got := CRC8(vec); got != 0xF4 {
		t.Fatalf("CRC8 = 0x%02X, want 0xF4", got)
	}

	outModbus, err := AppendChecksum(vec, "crc16_modbus")
	if err != nil || len(outModbus) != len(vec)+2 {
		t.Fatalf("AppendChecksum modbus failed: %v", err)
	}
	if binary.LittleEndian.Uint16(outModbus[len(vec):]) != 0x4B37 {
		t.Fatalf("modbus LE bytes mismatch: %x", outModbus[len(vec):])
	}

	outCRC32, err := AppendChecksum(vec, "crc32")
	if err != nil || binary.LittleEndian.Uint32(outCRC32[len(vec):]) != crc32.ChecksumIEEE(vec) {
		t.Fatalf("crc32 mismatch: %x", outCRC32)
	}

	outSum, err := AppendChecksum([]byte{0x01, 0x02, 0xFF}, "sum8")
	if err != nil || outSum[3] != 0x02 {
		t.Fatalf("sum8 mismatch: %x", outSum)
	}

	outXor, err := AppendChecksum([]byte{0xAA, 0x55, 0x0F}, "xor8")
	if err != nil || outXor[3] != 0xF0 {
		t.Fatalf("xor8 mismatch: %x", outXor)
	}
}
