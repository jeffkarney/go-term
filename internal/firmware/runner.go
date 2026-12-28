package firmware

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Segment describes an extra flash address + file pair (e.g. ESP32 bootloader/partitions/app).
type Segment struct {
	Address  string `json:"address"`
	FilePath string `json:"filePath"`
}

// FlashRequest holds all parameters for a flash, detect, or erase operation.
type FlashRequest struct {
	BoardID       string            `json:"boardId"`
	Backend       string            `json:"backend"`
	PortName      string            `json:"portName"`
	UF2Drive      string            `json:"uf2Drive"`
	FilePath      string            `json:"filePath"`
	ExtraSegments []Segment         `json:"extraSegments"`
	BaudRate      int               `json:"baudRate"`
	Address       string            `json:"address"`
	EraseFlash    bool              `json:"eraseFlash"`
	Verify        bool              `json:"verify"`
	Touch1200     bool              `json:"touch1200"`
	CustomCommand string            `json:"customCommand"`
	ToolPaths     map[string]string `json:"toolPaths"`
}

// ToolStatus reports whether a flashing backend/CLI tool is installed.
type ToolStatus struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Available    bool   `json:"available"`
	Path         string `json:"path"`
	Version      string `json:"version"`
	MajorVersion int    `json:"majorVersion"`
	Builtin      bool   `json:"builtin"`
}

// LogEvent streams stdout/stderr/status lines from a flash job.
type LogEvent struct {
	Stream string `json:"stream"` // "stdout" | "stderr" | "info" | "error"
	Line   string `json:"line"`
}

// ProgressEvent reports job lifecycle and completion percentage.
type ProgressEvent struct {
	Running bool    `json:"running"`
	Percent float64 `json:"percent"`
	Stage   string  `json:"stage"`
	Error   string  `json:"error"`
	Done    bool    `json:"done"`
}

// Hooks receives async log and progress updates.
type Hooks struct {
	OnLog      func(LogEvent)
	OnProgress func(ProgressEvent)
}

var (
	pctParenRe   = regexp.MustCompile(`\((\d+(?:\.\d+)?)\s*%\)`)
	pctPlainRe   = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	majorVerRe   = regexp.MustCompile(`v?(\d+)\.(\d+)`)
	toolSpecs    = []struct {
		id         string
		name       string
		candidates []string
		verArgs    []string
	}{
		{"esptool", "esptool (ESP32/ESP8266)", []string{"esptool", "esptool.py"}, []string{"version"}},
		{"picotool", "picotool (RP2040/RP2350)", []string{"picotool"}, []string{"version"}},
		{"dfu-util", "dfu-util (USB DFU)", []string{"dfu-util"}, []string{"--version"}},
		{"stm32flash", "stm32flash (STM32 UART)", []string{"stm32flash"}, []string{"-h"}},
		{"st-flash", "st-flash (ST-Link SWD)", []string{"st-flash"}, []string{"--version"}},
		{"avrdude", "avrdude (Arduino AVR)", []string{"avrdude"}, []string{"-?"}},
		{"bossac", "bossac (Arduino SAMD)", []string{"bossac"}, []string{"--info"}},
		{"teensy_loader_cli", "teensy_loader_cli (Teensy)", []string{"teensy_loader_cli"}, []string{"--help"}},
	}
)

// DetectTools checks availability and version strings for built-in and external flashers.
func DetectTools(customPaths map[string]string) []ToolStatus {
	out := []ToolStatus{
		{ID: "builtin-uf2", Name: "Built-in UF2 Flasher", Available: true, Version: "built-in", Builtin: true},
		{ID: "builtin-stm32-uart", Name: "Built-in STM32 UART (AN3155)", Available: true, Version: "built-in", Builtin: true},
	}
	for _, spec := range toolSpecs {
		st := ToolStatus{ID: spec.id, Name: spec.name}
		var path string
		if customPaths != nil {
			if p := strings.TrimSpace(customPaths[spec.id]); p != "" {
				if resolved, err := exec.LookPath(p); err == nil {
					path = resolved
				}
			}
		}
		if path == "" {
			for _, cand := range spec.candidates {
				if resolved, err := exec.LookPath(cand); err == nil {
					path = resolved
					break
				}
			}
		}
		if path != "" {
			st.Available = true
			st.Path = path
			st.Version, st.MajorVersion = probeToolVersion(path, spec.verArgs)
		}
		out = append(out, st)
	}
	return out
}

func probeToolVersion(path string, args []string) (string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	raw, _ := cmd.CombinedOutput()
	firstLine := ""
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			firstLine = line
			break
		}
	}
	major := 0
	if m := majorVerRe.FindStringSubmatch(firstLine); len(m) >= 2 {
		major, _ = strconv.Atoi(m[1])
	}
	if len(firstLine) > 64 {
		firstLine = firstLine[:64]
	}
	return firstLine, major
}

// BuildEsptoolArgs constructs esptool arguments respecting v5 kebab-case vs v4 snake_case.
func BuildEsptoolArgs(req FlashRequest, chip string, majorVersion int, action string) []string {
	v5 := majorVersion >= 5
	before := "default_reset"
	after := "hard_reset"
	writeCmd := "write_flash"
	chipCmd := "chip_id"
	eraseCmd := "erase_flash"
	if v5 {
		before = "default-reset"
		after = "hard-reset"
		writeCmd = "write-flash"
		chipCmd = "chip-id"
		eraseCmd = "erase-flash"
	}

	args := []string{}
	if chip != "" {
		args = append(args, "--chip", chip)
	}
	if req.PortName != "" {
		args = append(args, "--port", req.PortName)
	}
	if req.BaudRate > 0 && action != "chip-id" {
		args = append(args, "--baud", strconv.Itoa(req.BaudRate))
	}
	args = append(args, "--before", before, "--after", after)

	switch action {
	case "detect":
		return append(args, chipCmd)
	case "erase":
		return append(args, eraseCmd)
	default:
		args = append(args, writeCmd)
		if req.EraseFlash {
			args = append(args, "--erase-all")
		}
		addr := strings.TrimSpace(req.Address)
		if addr == "" {
			addr = "0x0"
		}
		if req.FilePath != "" {
			args = append(args, addr, req.FilePath)
		}
		for _, seg := range req.ExtraSegments {
			if strings.TrimSpace(seg.Address) != "" && strings.TrimSpace(seg.FilePath) != "" {
				args = append(args, strings.TrimSpace(seg.Address), strings.TrimSpace(seg.FilePath))
			}
		}
		return args
	}
}

func parseProgressLine(line string) (float64, bool) {
	if m := pctParenRe.FindStringSubmatch(line); len(m) >= 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 0 && v <= 100 {
			return v, true
		}
	}
	if strings.Contains(line, "%") {
		if m := pctPlainRe.FindStringSubmatch(line); len(m) >= 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 0 && v <= 100 {
				return v, true
			}
		}
	}
	return 0, false
}

func parseAddressUint32(s string, fallback uint32) uint32 {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X"), 16, 32)
	if err != nil {
		return fallback
	}
	return uint32(v)
}

func splitCommandTemplate(tmpl string) []string {
	var args []string
	var cur strings.Builder
	quote := rune(0)
	for _, r := range tmpl {
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if r == ' ' || r == '\t' {
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

// Manager runs one cancellable firmware job at a time and emits log/progress hooks.
type Manager struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	hooks  Hooks
}

func NewManager(hooks Hooks) *Manager {
	return &Manager{hooks: hooks}
}

func (m *Manager) log(stream, line string) {
	if m.hooks.OnLog != nil {
		m.hooks.OnLog(LogEvent{Stream: stream, Line: line})
	}
}

func (m *Manager) progress(running bool, pct float64, stage, errMsg string, done bool) {
	if m.hooks.OnProgress != nil {
		m.hooks.OnProgress(ProgressEvent{
			Running: running,
			Percent: pct,
			Stage:   stage,
			Error:   errMsg,
			Done:    done,
		})
	}
}

// Cancel aborts any active flashing job.
func (m *Manager) Cancel() {
	m.mu.Lock()
	cancel := m.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) startJob(fn func(ctx context.Context) error) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return errors.New("a firmware operation is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.mu.Unlock()

	defer func() {
		cancel()
		m.mu.Lock()
		m.cancel = nil
		m.mu.Unlock()
	}()

	err := fn(ctx)
	if err != nil {
		m.log("error", err.Error())
		m.progress(false, 0, "Failed", err.Error(), true)
		return err
	}
	m.progress(false, 100, "Complete", "", true)
	return nil
}

// StartFlash executes a firmware upload synchronously (call in a goroutine for async UI).
func (m *Manager) StartFlash(req FlashRequest) error {
	return m.startJob(func(ctx context.Context) error {
		return m.runOperation(ctx, req, "flash")
	})
}

// DetectChip queries the connected target chip or mounted UF2 drives.
func (m *Manager) DetectChip(req FlashRequest) error {
	return m.startJob(func(ctx context.Context) error {
		return m.runOperation(ctx, req, "detect")
	})
}

// EraseChip erases flash on the connected target chip where supported.
func (m *Manager) EraseChip(req FlashRequest) error {
	return m.startJob(func(ctx context.Context) error {
		return m.runOperation(ctx, req, "erase")
	})
}

func (m *Manager) findTool(id string, customPaths map[string]string) (ToolStatus, error) {
	for _, t := range DetectTools(customPaths) {
		if t.ID == id {
			if !t.Available {
				return t, fmt.Errorf("tool %q is not installed or not on PATH", id)
			}
			return t, nil
		}
	}
	return ToolStatus{}, fmt.Errorf("unknown tool %q", id)
}

func (m *Manager) runOperation(ctx context.Context, req FlashRequest, action string) error {
	board, hasBoard := findBoard(req.BoardID)
	backend := strings.TrimSpace(req.Backend)
	if backend == "" && hasBoard && len(board.Backends) > 0 {
		backend = board.Backends[0]
	}

	if req.Touch1200 && req.PortName != "" && (action == "flash" || backend == "bossac" || req.BoardID == "arduino-leonardo") {
		m.progress(true, 2, "Triggering 1200-baud bootloader reset…", "", false)
		m.log("info", fmt.Sprintf("Performing 1200-baud touch on %s...", req.PortName))
		if err := Trigger1200BaudTouch(req.PortName); err != nil {
			m.log("stderr", "1200-baud touch warning: "+err.Error())
		}
		time.Sleep(1200 * time.Millisecond)
	}

	switch backend {
	case "builtin-uf2":
		if action == "detect" {
			drives := DetectUF2Drives()
			if len(drives) == 0 {
				m.log("info", "No UF2 bootloader drives found. Hold BOOTSEL and reconnect the board.")
				return nil
			}
			for _, d := range drives {
				m.log("info", fmt.Sprintf("UF2 Drive: %s (Model: %s, Board-ID: %s)", d.Path, d.Model, d.BoardID))
			}
			return nil
		}
		if action == "erase" {
			return errors.New("UF2 mass-storage bootloader does not support standalone flash erase")
		}
		drive := req.UF2Drive
		if drive == "" {
			drives := DetectUF2Drives()
			if len(drives) == 0 {
				return errors.New("no UF2 drive found; hold BOOTSEL and plug in the board, or select a drive")
			}
			drive = drives[0].Path
		}
		if req.FilePath == "" {
			return errors.New("select a .uf2 firmware file first")
		}
		return FlashUF2(ctx, req.FilePath, drive,
			func(pct float64, stage string) { m.progress(true, pct, stage, "", false) },
			func(line string) { m.log("info", line) },
		)

	case "builtin-stm32-uart":
		if req.PortName == "" {
			return errors.New("select a serial port first")
		}
		baud := req.BaudRate
		if baud <= 0 {
			baud = 115200
		}
		client, err := OpenSTM32Serial(req.PortName, baud)
		if err != nil {
			return fmt.Errorf("open STM32 port %s: %w", req.PortName, err)
		}
		defer client.Close()

		if action == "detect" {
			if err := client.Sync(); err != nil {
				return err
			}
			info, err := client.Probe()
			if err != nil {
				return err
			}
			m.log("info", fmt.Sprintf("Detected %s (PID 0x%04X, Bootloader v%d.%d, extErase=%v)",
				info.ChipName, info.PID, info.BootloaderVersion>>4, info.BootloaderVersion&0x0F, info.HasExtErase))
			return nil
		}
		if action == "erase" {
			if err := client.Sync(); err != nil {
				return err
			}
			info, err := client.Probe()
			if err != nil {
				return err
			}
			m.log("info", fmt.Sprintf("Mass erasing %s...", info.ChipName))
			return client.MassErase(info.HasExtErase)
		}
		if req.FilePath == "" {
			return errors.New("select a .bin or .hex firmware file first")
		}
		defaultAddr := parseAddressUint32(req.Address, 0x08000000)
		addr, image, err := LoadFirmwareImage(req.FilePath, defaultAddr)
		if err != nil {
			return fmt.Errorf("load firmware image: %w", err)
		}
		m.log("info", fmt.Sprintf("Loaded %s (%d bytes at 0x%08X)", filepath.Base(req.FilePath), len(image), addr))
		return client.FlashImage(ctx, addr, image, req.EraseFlash, req.Verify, true,
			func(pct float64, stage string) { m.progress(true, pct, stage, "", false) },
			func(line string) { m.log("info", line) },
		)

	case "esptool":
		tool, err := m.findTool("esptool", req.ToolPaths)
		if err != nil {
			return err
		}
		chip := "auto"
		if hasBoard && board.ChipArg != "" {
			chip = board.ChipArg
		}
		args := BuildEsptoolArgs(req, chip, tool.MajorVersion, action)
		return m.runExternal(ctx, tool.Path, args)

	case "dfu-util":
		tool, err := m.findTool("dfu-util", req.ToolPaths)
		if err != nil {
			return err
		}
		if action == "detect" {
			return m.runExternal(ctx, tool.Path, []string{"-l"})
		}
		if action == "erase" {
			return errors.New("dfu-util standalone erase is not supported here")
		}
		addr := strings.TrimSpace(req.Address)
		if addr == "" {
			addr = "0x08000000"
		}
		return m.runExternal(ctx, tool.Path, []string{"-a", "0", "-s", addr + ":leave", "-D", req.FilePath})

	case "picotool":
		tool, err := m.findTool("picotool", req.ToolPaths)
		if err != nil {
			return err
		}
		if action == "detect" {
			return m.runExternal(ctx, tool.Path, []string{"info", "-a"})
		}
		if action == "erase" {
			return errors.New("picotool standalone erase is not supported here")
		}
		args := []string{"load", "-f", req.FilePath, "-x"}
		if req.Verify {
			args = []string{"load", "-v", "-f", req.FilePath, "-x"}
		}
		return m.runExternal(ctx, tool.Path, args)

	case "stm32flash":
		tool, err := m.findTool("stm32flash", req.ToolPaths)
		if err != nil {
			return err
		}
		if action == "detect" {
			return m.runExternal(ctx, tool.Path, []string{req.PortName})
		}
		if action == "erase" {
			return m.runExternal(ctx, tool.Path, []string{"-o", req.PortName})
		}
		args := []string{"-w", req.FilePath, "-g", "0x0"}
		if req.Verify {
			args = append(args, "-v")
		}
		args = append(args, req.PortName)
		return m.runExternal(ctx, tool.Path, args)

	case "st-flash":
		tool, err := m.findTool("st-flash", req.ToolPaths)
		if err != nil {
			return err
		}
		if action == "erase" {
			return m.runExternal(ctx, tool.Path, []string{"erase"})
		}
		if action == "detect" {
			return m.runExternal(ctx, tool.Path, []string{"--probe"})
		}
		addr := strings.TrimSpace(req.Address)
		if addr == "" {
			addr = "0x08000000"
		}
		return m.runExternal(ctx, tool.Path, []string{"write", req.FilePath, addr})

	case "avrdude":
		tool, err := m.findTool("avrdude", req.ToolPaths)
		if err != nil {
			return err
		}
		if action != "flash" {
			return fmt.Errorf("avrdude action %q not supported", action)
		}
		mcu := "atmega328p"
		prog := "arduino"
		switch req.BoardID {
		case "arduino-mega":
			mcu = "atmega2560"
			prog = "wiring"
		case "arduino-leonardo":
			mcu = "atmega32u4"
			prog = "avr109"
		}
		baud := req.BaudRate
		if baud <= 0 && hasBoard {
			baud = board.DefaultBaud
		}
		args := []string{"-p", mcu, "-c", prog, "-P", req.PortName, "-b", strconv.Itoa(baud), "-D", "-U", "flash:w:" + req.FilePath + ":i"}
		return m.runExternal(ctx, tool.Path, args)

	case "bossac":
		tool, err := m.findTool("bossac", req.ToolPaths)
		if err != nil {
			return err
		}
		if action == "detect" {
			return m.runExternal(ctx, tool.Path, []string{"-p", filepath.Base(req.PortName), "--info"})
		}
		if action != "flash" {
			return fmt.Errorf("bossac action %q not supported", action)
		}
		args := []string{"-i", "-d", "--port=" + filepath.Base(req.PortName), "-U", "true", "-w", req.FilePath, "-R"}
		if req.Verify {
			args = append(args, "-v")
		}
		return m.runExternal(ctx, tool.Path, args)

	case "teensy_loader_cli":
		tool, err := m.findTool("teensy_loader_cli", req.ToolPaths)
		if err != nil {
			return err
		}
		mcu := "TEENSY41"
		if hasBoard && board.ChipArg != "" {
			mcu = board.ChipArg
		}
		return m.runExternal(ctx, tool.Path, []string{"--mcu=" + mcu, "-w", "-v", req.FilePath})

	case "custom":
		tmpl := strings.TrimSpace(req.CustomCommand)
		if tmpl == "" {
			return errors.New("custom command template is empty")
		}
		repl := strings.NewReplacer(
			"{port}", req.PortName,
			"{file}", req.FilePath,
			"{baud}", strconv.Itoa(req.BaudRate),
			"{address}", req.Address,
		)
		parts := splitCommandTemplate(repl.Replace(tmpl))
		if len(parts) == 0 {
			return errors.New("custom command template parsed to empty argv")
		}
		return m.runExternal(ctx, parts[0], parts[1:])

	default:
		return fmt.Errorf("unsupported firmware backend %q", backend)
	}
}

func (m *Manager) runExternal(ctx context.Context, binary string, args []string) error {
	m.log("info", fmt.Sprintf("$ %s %s", filepath.Base(binary), strings.Join(args, " ")))
	m.progress(true, 0, fmt.Sprintf("Running %s…", filepath.Base(binary)), "", false)

	cmd := exec.CommandContext(ctx, binary, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	var wg sync.WaitGroup
	streamReader := func(r io.Reader, name string) {
		defer wg.Done()
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for scanner.Scan() {
			line := scanner.Text()
			m.log(name, line)
			if pct, ok := parseProgressLine(line); ok {
				m.progress(true, pct, line, "", false)
			}
		}
	}
	wg.Add(2)
	go streamReader(stdout, "stdout")
	go streamReader(stderr, "stderr")
	wg.Wait()
	return cmd.Wait()
}
