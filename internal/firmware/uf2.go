package firmware

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go.bug.st/serial"
)

const (
	uf2MagicStart0 uint32 = 0x0A324655
	uf2MagicStart1 uint32 = 0x9E5D5157
	uf2MagicEnd    uint32 = 0x0AB16F30
	uf2BlockSize          = 512
)

// UF2Drive describes a mounted UF2 bootloader mass-storage volume.
type UF2Drive struct {
	Path    string `json:"path"`
	Model   string `json:"model"`
	BoardID string `json:"boardId"`
	Info    string `json:"info"`
}

// ValidateUF2 checks that data is a valid UF2 image consisting of 512-byte blocks.
func ValidateUF2(data []byte) (int, error) {
	if len(data) == 0 || len(data)%uf2BlockSize != 0 {
		return 0, fmt.Errorf("invalid UF2 file size %d (must be non-empty multiple of %d bytes)", len(data), uf2BlockSize)
	}
	blocks := len(data) / uf2BlockSize
	for i := 0; i < blocks; i++ {
		blk := data[i*uf2BlockSize : (i+1)*uf2BlockSize]
		m0 := binary.LittleEndian.Uint32(blk[0:4])
		m1 := binary.LittleEndian.Uint32(blk[4:8])
		mEnd := binary.LittleEndian.Uint32(blk[508:512])
		if m0 != uf2MagicStart0 || m1 != uf2MagicStart1 || mEnd != uf2MagicEnd {
			return 0, fmt.Errorf("invalid UF2 magic bytes in block %d", i)
		}
	}
	return blocks, nil
}

// Trigger1200BaudTouch opens portName at 1200 8N1, drops DTR, waits 100ms, and closes it.
// This invokes the bootloader on RP2040/RP2350, Arduino SAMD, and Leonardo/Pro Micro boards.
func Trigger1200BaudTouch(portName string) error {
	if portName == "" {
		return errors.New("serial port name is empty")
	}
	mode := &serial.Mode{
		BaudRate: 1200,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}
	p, err := serial.Open(portName, mode)
	if err != nil {
		return fmt.Errorf("1200-baud touch open %s: %w", portName, err)
	}
	_ = p.SetDTR(false)
	time.Sleep(100 * time.Millisecond)
	return p.Close()
}

// DetectUF2Drives scans common removable mount locations for INFO_UF2.TXT.
func DetectUF2Drives() []UF2Drive {
	var candidates []string
	switch runtime.GOOS {
	case "linux":
		globs := []string{
			"/run/media/*/*",
			"/media/*/*",
			"/media/*",
			"/mnt/*",
		}
		for _, g := range globs {
			if matches, err := filepath.Glob(g); err == nil {
				candidates = append(candidates, matches...)
			}
		}
	case "darwin":
		if matches, err := filepath.Glob("/Volumes/*"); err == nil {
			candidates = append(candidates, matches...)
		}
	case "windows":
		for c := 'D'; c <= 'Z'; c++ {
			candidates = append(candidates, fmt.Sprintf("%c:\\", c))
		}
	}

	seen := make(map[string]bool)
	var drives []UF2Drive
	for _, dir := range candidates {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		infoPath := filepath.Join(dir, "INFO_UF2.TXT")
		raw, err := os.ReadFile(infoPath)
		if err != nil {
			continue
		}
		drive := UF2Drive{
			Path: dir,
			Info: strings.TrimSpace(string(raw)),
		}
		scanner := bufio.NewScanner(strings.NewReader(drive.Info))
		for scanner.Scan() {
			line := scanner.Text()
			if after, ok := strings.CutPrefix(line, "Model:"); ok {
				drive.Model = strings.TrimSpace(after)
			} else if after, ok := strings.CutPrefix(line, "Board-ID:"); ok {
				drive.BoardID = strings.TrimSpace(after)
			}
		}
		drives = append(drives, drive)
	}
	return drives
}

// FlashUF2 validates and copies a UF2 file onto drivePath in 32KB chunks with live progress.
func FlashUF2(
	ctx context.Context,
	filePath string,
	drivePath string,
	onProgress func(percent float64, stage string),
	onLog func(line string),
) error {
	if drivePath == "" {
		return errors.New("no UF2 drive selected")
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read UF2 file: %w", err)
	}
	blocks, err := ValidateUF2(raw)
	if err != nil {
		return err
	}
	if onLog != nil {
		onLog(fmt.Sprintf("Validated UF2 image: %d blocks (%d bytes)", blocks, len(raw)))
	}

	dstPath := filepath.Join(drivePath, filepath.Base(filePath))
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("open destination %s: %w", dstPath, err)
	}
	defer dst.Close()

	const chunkSize = 32 * 1024
	total := len(raw)
	written := 0
	for written < total {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		end := written + chunkSize
		if end > total {
			end = total
		}
		n, err := dst.Write(raw[written:end])
		if err != nil {
			// Bootloader drives often disconnect immediately after the final block lands.
			if written+n >= total {
				break
			}
			return fmt.Errorf("write UF2 to %s: %w", dstPath, err)
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		written += n
		if onProgress != nil {
			pct := float64(written) * 100.0 / float64(total)
			onProgress(pct, fmt.Sprintf("Copying UF2 (%d / %d bytes)", written, total))
		}
	}

	_ = dst.Sync()
	if onLog != nil {
		onLog(fmt.Sprintf("Copied %s to %s. Board should reboot automatically.", filepath.Base(filePath), drivePath))
	}
	if onProgress != nil {
		onProgress(100, "Complete")
	}
	return nil
}
