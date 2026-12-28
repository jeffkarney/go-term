package firmware

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestParseIntelHEX(t *testing.T) {
	// Extended linear address 0x0800 (0x08000000) + 4 bytes at offset 0x0000 + gap + 2 bytes at offset 0x0006
	ihex := ":020000040800F2\n" +
		":040000001122334452\n" +
		":02000600AABB93\n" +
		":00000001FF\n"

	base, bin, err := ParseIntelHEX([]byte(ihex))
	if err != nil {
		t.Fatalf("ParseIntelHEX failed: %v", err)
	}
	if base != 0x08000000 {
		t.Fatalf("base = 0x%08X, want 0x08000000", base)
	}
	want := []byte{0x11, 0x22, 0x33, 0x44, 0xFF, 0xFF, 0xAA, 0xBB}
	if !bytes.Equal(bin, want) {
		t.Fatalf("bin = %x, want %x", bin, want)
	}

	if _, _, err := ParseIntelHEX([]byte(":040000001122334400\n")); err == nil {
		t.Fatal("expected bad checksum error")
	}
}

func makeTestUF2(blocks int) []byte {
	out := make([]byte, blocks*uf2BlockSize)
	for i := 0; i < blocks; i++ {
		blk := out[i*uf2BlockSize : (i+1)*uf2BlockSize]
		binary.LittleEndian.PutUint32(blk[0:4], uf2MagicStart0)
		binary.LittleEndian.PutUint32(blk[4:8], uf2MagicStart1)
		binary.LittleEndian.PutUint32(blk[20:24], uint32(i))
		binary.LittleEndian.PutUint32(blk[24:28], uint32(blocks))
		binary.LittleEndian.PutUint32(blk[508:512], uf2MagicEnd)
	}
	return out
}

func TestUF2ValidateAndFlash(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "firmware.uf2")
	drive := filepath.Join(tmp, "RPI-RP2")
	if err := os.MkdirAll(drive, 0o755); err != nil {
		t.Fatal(err)
	}
	data := makeTestUF2(10)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if n, err := ValidateUF2(data); err != nil || n != 10 {
		t.Fatalf("ValidateUF2 = (%d, %v)", n, err)
	}
	if _, err := ValidateUF2([]byte("not uf2")); err == nil {
		t.Fatal("expected error for invalid UF2")
	}

	lastPct := 0.0
	err := FlashUF2(context.Background(), src, drive, func(pct float64, _ string) {
		lastPct = pct
	}, nil)
	if err != nil {
		t.Fatalf("FlashUF2 failed: %v", err)
	}
	if lastPct != 100 {
		t.Fatalf("expected final progress 100, got %v", lastPct)
	}
	got, err := os.ReadFile(filepath.Join(drive, "firmware.uf2"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("flashed UF2 mismatch")
	}
}

// mockSTM32 implements a minimal AN3155 state machine in memory.
type mockSTM32 struct {
	mu      sync.Mutex
	inBuf   []byte
	outBuf  bytes.Buffer
	flash   map[uint32]byte
	state   string
	pending uint32
	writeN  int
	jumped  uint32
}

func newMockSTM32() *mockSTM32 {
	return &mockSTM32{flash: make(map[uint32]byte)}
}

func (m *mockSTM32) SetReadTimeout(time.Duration) error { return nil }
func (m *mockSTM32) Close() error                       { return nil }

func (m *mockSTM32) Read(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.outBuf.Len() == 0 {
		return 0, io.EOF
	}
	return m.outBuf.Read(p)
}

func (m *mockSTM32) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inBuf = append(m.inBuf, p...)
	m.processLocked()
	return len(p), nil
}

func (m *mockSTM32) processLocked() {
	for len(m.inBuf) > 0 {
		switch m.state {
		case "":
			b := m.inBuf[0]
			if b == stm32CmdSync {
				m.inBuf = m.inBuf[1:]
				m.outBuf.WriteByte(stm32ACK)
				continue
			}
			if len(m.inBuf) < 2 {
				return
			}
			cmd, comp := m.inBuf[0], m.inBuf[1]
			m.inBuf = m.inBuf[2:]
			if cmd^0xFF != comp {
				m.outBuf.WriteByte(stm32NACK)
				continue
			}
			m.outBuf.WriteByte(stm32ACK)
			switch cmd {
			case stm32CmdGet:
				// N=2 (3 bytes following), version=0x31, cmds=[0x00, 0x44]
				m.outBuf.Write([]byte{2, 0x31, stm32CmdGet, stm32CmdExtErase, stm32ACK})
			case stm32CmdGetID:
				// N=1 (2 bytes): STM32F401xB/C PID 0x0423
				m.outBuf.Write([]byte{1, 0x04, 0x23, stm32ACK})
			case stm32CmdExtErase:
				m.state = "exterase"
			case stm32CmdWriteMem:
				m.state = "write_addr"
			case stm32CmdReadMem:
				m.state = "read_addr"
			case stm32CmdGo:
				m.state = "go_addr"
			}
		case "exterase":
			if len(m.inBuf) < 3 {
				return
			}
			m.inBuf = m.inBuf[3:]
			m.flash = make(map[uint32]byte)
			m.outBuf.WriteByte(stm32ACK)
			m.state = ""
		case "write_addr":
			if len(m.inBuf) < 5 {
				return
			}
			m.pending = binary.BigEndian.Uint32(m.inBuf[:4])
			m.inBuf = m.inBuf[5:]
			m.outBuf.WriteByte(stm32ACK)
			m.state = "write_data"
		case "write_data":
			n := int(m.inBuf[0]) + 1
			if len(m.inBuf) < n+2 {
				return
			}
			for i := 0; i < n; i++ {
				m.flash[m.pending+uint32(i)] = m.inBuf[1+i]
			}
			m.inBuf = m.inBuf[n+2:]
			m.outBuf.WriteByte(stm32ACK)
			m.state = ""
		case "read_addr":
			if len(m.inBuf) < 5 {
				return
			}
			m.pending = binary.BigEndian.Uint32(m.inBuf[:4])
			m.inBuf = m.inBuf[5:]
			m.outBuf.WriteByte(stm32ACK)
			m.state = "read_len"
		case "read_len":
			if len(m.inBuf) < 2 {
				return
			}
			m.writeN = int(m.inBuf[0]) + 1
			m.inBuf = m.inBuf[2:]
			m.outBuf.WriteByte(stm32ACK)
			for i := 0; i < m.writeN; i++ {
				m.outBuf.WriteByte(m.flash[m.pending+uint32(i)])
			}
			m.state = ""
		case "go_addr":
			if len(m.inBuf) < 5 {
				return
			}
			m.jumped = binary.BigEndian.Uint32(m.inBuf[:4])
			m.inBuf = m.inBuf[5:]
			m.outBuf.WriteByte(stm32ACK)
			m.state = ""
		}
	}
}

func TestSTM32AN3155EndToEnd(t *testing.T) {
	mock := newMockSTM32()
	client := NewSTM32Client(mock)

	img := make([]byte, 300)
	for i := range img {
		img[i] = byte((i * 7) & 0xFF)
	}

	err := client.FlashImage(context.Background(), 0x08000000, img, true, true, true, nil, nil)
	if err != nil {
		t.Fatalf("FlashImage failed: %v", err)
	}
	if mock.jumped != 0x08000000 {
		t.Fatalf("jumped = 0x%08X, want 0x08000000", mock.jumped)
	}
	for i, want := range img {
		if got := mock.flash[0x08000000+uint32(i)]; got != want {
			t.Fatalf("flash[%d] = 0x%02X, want 0x%02X", i, got, want)
		}
	}
}

func TestBuildEsptoolArgsV4AndV5(t *testing.T) {
	req := FlashRequest{
		PortName:      "/dev/ttyUSB0",
		BaudRate:      460800,
		Address:       "0x10000",
		FilePath:      "app.bin",
		EraseFlash:    true,
		ExtraSegments: []Segment{{Address: "0x1000", FilePath: "boot.bin"}},
	}
	v5 := BuildEsptoolArgs(req, "esp32", 5, "flash")
	wantV5 := []string{"--chip", "esp32", "--port", "/dev/ttyUSB0", "--baud", "460800", "--before", "default-reset", "--after", "hard-reset", "write-flash", "--erase-all", "0x10000", "app.bin", "0x1000", "boot.bin"}
	if !reflect.DeepEqual(v5, wantV5) {
		t.Fatalf("v5 args mismatch:\n got: %v\nwant: %v", v5, wantV5)
	}

	v4 := BuildEsptoolArgs(req, "esp32", 4, "flash")
	wantV4 := []string{"--chip", "esp32", "--port", "/dev/ttyUSB0", "--baud", "460800", "--before", "default_reset", "--after", "hard_reset", "write_flash", "--erase-all", "0x10000", "app.bin", "0x1000", "boot.bin"}
	if !reflect.DeepEqual(v4, wantV4) {
		t.Fatalf("v4 args mismatch:\n got: %v\nwant: %v", v4, wantV4)
	}
}

func TestDetectTools(t *testing.T) {
	tools := DetectTools(nil)
	foundUF2, foundSTM32 := false, false
	for _, tl := range tools {
		t.Logf("%s | avail=%v | ver=%q | major=%d | path=%s", tl.ID, tl.Available, tl.Version, tl.MajorVersion, tl.Path)
		if tl.ID == "builtin-uf2" && tl.Available {
			foundUF2 = true
		}
		if tl.ID == "builtin-stm32-uart" && tl.Available {
			foundSTM32 = true
		}
	}
	if !foundUF2 || !foundSTM32 {
		t.Fatal("built-in flashers should always report available")
	}
}
