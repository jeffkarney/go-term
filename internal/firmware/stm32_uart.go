package firmware

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.bug.st/serial"
)

const (
	stm32ACK         byte = 0x79
	stm32NACK        byte = 0x1F
	stm32CmdSync     byte = 0x7F
	stm32CmdGet      byte = 0x00
	stm32CmdGetID    byte = 0x02
	stm32CmdReadMem  byte = 0x11
	stm32CmdGo       byte = 0x21
	stm32CmdWriteMem byte = 0x31
	stm32CmdErase    byte = 0x43
	stm32CmdExtErase byte = 0x44
)

var stm32PIDs = map[uint16]string{
	0x0410: "STM32F10x Medium-density",
	0x0412: "STM32F10x Low-density",
	0x0413: "STM32F405/407/415/417",
	0x0414: "STM32F10x High-density",
	0x0415: "STM32L47x/L48x",
	0x0417: "STM32L05x/L06x/L07x/L08x",
	0x0419: "STM32F42x/43x",
	0x0421: "STM32F446",
	0x0423: "STM32F401xB/C",
	0x0431: "STM32F411xC/E",
	0x0433: "STM32F401xD/E",
	0x0435: "STM32L43x/L44x",
	0x0440: "STM32F05x/F03x",
	0x0442: "STM32F09x",
	0x0444: "STM32F03x",
	0x0445: "STM32F04x",
	0x0446: "STM32F302/F303xD/E",
	0x0448: "STM32F07x",
	0x0449: "STM32F74x/F75x",
	0x0450: "STM32H74x/H75x",
	0x0451: "STM32F76x/F77x",
	0x0460: "STM32G07x/G08x",
	0x0466: "STM32G03x/G04x",
	0x0468: "STM32G43x/G44x",
	0x0469: "STM32G47x/G48x",
	0x0482: "STM32U575/U585",
}

// STM32Port is the minimal serial interface needed by the AN3155 UART bootloader client.
type STM32Port interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	SetReadTimeout(t time.Duration) error
	Close() error
}

// STM32ChipInfo holds version, PID, and erase command capabilities reported by AN3155.
type STM32ChipInfo struct {
	BootloaderVersion byte
	PID               uint16
	ChipName          string
	HasExtErase       bool
}

// STM32Client speaks the STM32 AN3155 UART system bootloader protocol.
type STM32Client struct {
	port STM32Port
}

// OpenSTM32Serial opens portName at baud 8E1 (required by STM32 system bootloader).
func OpenSTM32Serial(portName string, baud int) (*STM32Client, error) {
	if baud <= 0 {
		baud = 115200
	}
	mode := &serial.Mode{
		BaudRate: baud,
		DataBits: 8,
		Parity:   serial.EvenParity,
		StopBits: serial.OneStopBit,
	}
	p, err := serial.Open(portName, mode)
	if err != nil {
		return nil, err
	}
	_ = p.SetReadTimeout(500 * time.Millisecond)
	return &STM32Client{port: p}, nil
}

// NewSTM32Client wraps an already-open STM32Port (useful for testing).
func NewSTM32Client(p STM32Port) *STM32Client {
	return &STM32Client{port: p}
}

func (c *STM32Client) Close() error { return c.port.Close() }

func (c *STM32Client) readByte(timeout time.Duration) (byte, error) {
	deadline := time.Now().Add(timeout)
	var b [1]byte
	for time.Now().Before(deadline) {
		n, err := c.port.Read(b[:])
		if n > 0 {
			return b[0], nil
		}
		if err != nil {
			return 0, err
		}
	}
	return 0, errors.New("timeout waiting for STM32 bootloader response")
}

func (c *STM32Client) readExact(n int, timeout time.Duration) ([]byte, error) {
	out := make([]byte, 0, n)
	deadline := time.Now().Add(timeout)
	buf := make([]byte, n)
	for len(out) < n && time.Now().Before(deadline) {
		k, err := c.port.Read(buf[:n-len(out)])
		if k > 0 {
			out = append(out, buf[:k]...)
			continue
		}
		if err != nil {
			return out, err
		}
	}
	if len(out) < n {
		return out, fmt.Errorf("short read from STM32 bootloader: got %d/%d bytes", len(out), n)
	}
	return out, nil
}

func (c *STM32Client) waitACK(timeout time.Duration) error {
	b, err := c.readByte(timeout)
	if err != nil {
		return err
	}
	if b == stm32ACK {
		return nil
	}
	if b == stm32NACK {
		return errors.New("STM32 bootloader returned NACK")
	}
	return fmt.Errorf("unexpected STM32 response byte: 0x%02X", b)
}

func (c *STM32Client) sendCmd(cmd byte) error {
	if _, err := c.port.Write([]byte{cmd, cmd ^ 0xFF}); err != nil {
		return err
	}
	return c.waitACK(2 * time.Second)
}

// Sync sends 0x7F and waits for ACK (0x79).
func (c *STM32Client) Sync() error {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if _, err := c.port.Write([]byte{stm32CmdSync}); err != nil {
			return err
		}
		b, err := c.readByte(800 * time.Millisecond)
		if err == nil && (b == stm32ACK || b == stm32NACK) {
			return nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("failed to sync with STM32 bootloader")
	}
	return lastErr
}

// Probe queries bootloader version, supported erase mode, and chip PID.
func (c *STM32Client) Probe() (STM32ChipInfo, error) {
	var info STM32ChipInfo
	if err := c.sendCmd(stm32CmdGet); err != nil {
		return info, fmt.Errorf("GET command failed: %w", err)
	}
	nByte, err := c.readByte(1 * time.Second)
	if err != nil {
		return info, err
	}
	data, err := c.readExact(int(nByte)+1, 1*time.Second)
	if err != nil {
		return info, err
	}
	if err := c.waitACK(1 * time.Second); err != nil {
		return info, err
	}
	info.BootloaderVersion = data[0]
	for _, cmd := range data[1:] {
		if cmd == stm32CmdExtErase {
			info.HasExtErase = true
		}
	}

	if err := c.sendCmd(stm32CmdGetID); err != nil {
		return info, fmt.Errorf("GET_ID command failed: %w", err)
	}
	idLen, err := c.readByte(1 * time.Second)
	if err != nil {
		return info, err
	}
	idBytes, err := c.readExact(int(idLen)+1, 1*time.Second)
	if err != nil {
		return info, err
	}
	if err := c.waitACK(1 * time.Second); err != nil {
		return info, err
	}
	if len(idBytes) >= 2 {
		info.PID = binary.BigEndian.Uint16(idBytes[:2])
	}
	if name, ok := stm32PIDs[info.PID]; ok {
		info.ChipName = name
	} else {
		info.ChipName = fmt.Sprintf("STM32 (PID 0x%04X)", info.PID)
	}
	return info, nil
}

// MassErase erases flash using Extended Erase (0x44) or Standard Erase (0x43).
func (c *STM32Client) MassErase(hasExtErase bool) error {
	if hasExtErase {
		if err := c.sendCmd(stm32CmdExtErase); err != nil {
			return fmt.Errorf("extended erase cmd: %w", err)
		}
		// Global mass erase: 0xFFFF followed by checksum 0x00.
		if _, err := c.port.Write([]byte{0xFF, 0xFF, 0x00}); err != nil {
			return err
		}
		return c.waitACK(30 * time.Second)
	}
	if err := c.sendCmd(stm32CmdErase); err != nil {
		return fmt.Errorf("erase cmd: %w", err)
	}
	// Global erase: 0xFF followed by checksum 0x00.
	if _, err := c.port.Write([]byte{0xFF, 0x00}); err != nil {
		return err
	}
	return c.waitACK(30 * time.Second)
}

func sendAddrWithXOR(p STM32Port, addr uint32) error {
	var buf [5]byte
	binary.BigEndian.PutUint32(buf[:4], addr)
	buf[4] = buf[0] ^ buf[1] ^ buf[2] ^ buf[3]
	_, err := p.Write(buf[:])
	return err
}

// WriteMemory writes up to 256 bytes at addr.
func (c *STM32Client) WriteMemory(addr uint32, data []byte) error {
	if len(data) == 0 || len(data) > 256 {
		return fmt.Errorf("invalid STM32 write chunk length %d (must be 1..256)", len(data))
	}
	if err := c.sendCmd(stm32CmdWriteMem); err != nil {
		return err
	}
	if err := sendAddrWithXOR(c.port, addr); err != nil {
		return err
	}
	if err := c.waitACK(2 * time.Second); err != nil {
		return err
	}
	nMinus1 := byte(len(data) - 1)
	cs := nMinus1
	for _, b := range data {
		cs ^= b
	}
	frame := make([]byte, 0, len(data)+2)
	frame = append(frame, nMinus1)
	frame = append(frame, data...)
	frame = append(frame, cs)
	if _, err := c.port.Write(frame); err != nil {
		return err
	}
	return c.waitACK(5 * time.Second)
}

// ReadMemory reads 1..256 bytes starting at addr.
func (c *STM32Client) ReadMemory(addr uint32, length int) ([]byte, error) {
	if length <= 0 || length > 256 {
		return nil, fmt.Errorf("invalid STM32 read length %d (must be 1..256)", length)
	}
	if err := c.sendCmd(stm32CmdReadMem); err != nil {
		return nil, err
	}
	if err := sendAddrWithXOR(c.port, addr); err != nil {
		return nil, err
	}
	if err := c.waitACK(2 * time.Second); err != nil {
		return nil, err
	}
	nMinus1 := byte(length - 1)
	if _, err := c.port.Write([]byte{nMinus1, nMinus1 ^ 0xFF}); err != nil {
		return nil, err
	}
	if err := c.waitACK(2 * time.Second); err != nil {
		return nil, err
	}
	return c.readExact(length, 5*time.Second)
}

// Go jumps execution to addr.
func (c *STM32Client) Go(addr uint32) error {
	if err := c.sendCmd(stm32CmdGo); err != nil {
		return err
	}
	if err := sendAddrWithXOR(c.port, addr); err != nil {
		return err
	}
	return c.waitACK(2 * time.Second)
}

// LoadFirmwareImage reads a .bin or .hex firmware file, returning its base address and bytes.
func LoadFirmwareImage(filePath string, defaultAddr uint32) (uint32, []byte, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return 0, nil, err
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext == ".hex" || ext == ".ihex" {
		return ParseIntelHEX(raw)
	}
	if defaultAddr == 0 {
		defaultAddr = 0x08000000
	}
	return defaultAddr, raw, nil
}

// FlashImage writes image bytes to baseAddr using AN3155 with optional mass erase, verify, and Go.
func (c *STM32Client) FlashImage(
	ctx context.Context,
	baseAddr uint32,
	image []byte,
	erase bool,
	verify bool,
	runAfter bool,
	onProgress func(percent float64, stage string),
	onLog func(line string),
) error {
	if onLog != nil {
		onLog("Syncing with STM32 UART bootloader (AN3155, 8E1)...")
	}
	if err := c.Sync(); err != nil {
		return err
	}
	info, err := c.Probe()
	if err != nil {
		return err
	}
	if onLog != nil {
		onLog(fmt.Sprintf("Detected %s (Bootloader v%d.%d, extErase=%v)",
			info.ChipName, info.BootloaderVersion>>4, info.BootloaderVersion&0x0F, info.HasExtErase))
	}

	if erase {
		if onProgress != nil {
			onProgress(5, "Mass erasing flash…")
		}
		if onLog != nil {
			onLog("Erasing flash memory...")
		}
		if err := c.MassErase(info.HasExtErase); err != nil {
			return err
		}
	}

	const block = 256
	total := len(image)
	for offset := 0; offset < total; offset += block {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		end := offset + block
		if end > total {
			end = total
		}
		if err := c.WriteMemory(baseAddr+uint32(offset), image[offset:end]); err != nil {
			return fmt.Errorf("write failed at 0x%08X: %w", baseAddr+uint32(offset), err)
		}
		if onProgress != nil {
			scale := 90.0
			if !verify {
				scale = 95.0
			}
			pct := 5.0 + float64(end)*scale/float64(total)
			onProgress(pct, fmt.Sprintf("Writing 0x%08X (%d/%d bytes)", baseAddr+uint32(offset), end, total))
		}
	}

	if verify {
		if onLog != nil {
			onLog("Verifying written memory...")
		}
		for offset := 0; offset < total; offset += block {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			end := offset + block
			if end > total {
				end = total
			}
			got, err := c.ReadMemory(baseAddr+uint32(offset), end-offset)
			if err != nil {
				return fmt.Errorf("verify read failed at 0x%08X: %w", baseAddr+uint32(offset), err)
			}
			if !bytes.Equal(got, image[offset:end]) {
				return fmt.Errorf("verify mismatch at 0x%08X", baseAddr+uint32(offset))
			}
		}
	}

	if runAfter {
		if onLog != nil {
			onLog(fmt.Sprintf("Jumping to 0x%08X...", baseAddr))
		}
		if err := c.Go(baseAddr); err != nil {
			return fmt.Errorf("GO command failed: %w", err)
		}
	}
	if onProgress != nil {
		onProgress(100, "Complete")
	}
	return nil
}
