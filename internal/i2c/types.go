package i2c

import (
	"fmt"
	"strings"
)

const (
	DemoBusID   = "demo:i2c-0"
	DemoBusPath = "DEMO://i2c-0"
)

// KernelDevice represents a driver-bound I2C child device reported in sysfs.
type KernelDevice struct {
	Addr   int    `json:"addr"`
	Hex    string `json:"hex"`
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

// BusInfo describes an available I2C adapter (hardware or virtual demo bus).
type BusInfo struct {
	ID            string         `json:"id"`
	Key           string         `json:"key"`
	Name          string         `json:"name"`
	DevPath       string         `json:"devPath"`
	Category      string         `json:"category"` // "usb" | "smbus" | "platform" | "display" | "virtual"
	IsVirtual     bool           `json:"isVirtual"`
	Accessible    bool           `json:"accessible"`
	AccessHint    string         `json:"accessHint"`
	VID           string         `json:"vid"`
	PID           string         `json:"pid"`
	Manufacturer  string         `json:"manufacturer"`
	Product       string         `json:"product"`
	Capabilities  []string       `json:"capabilities"`
	KernelDevices []KernelDevice `json:"kernelDevices"`
}

// ScannedDevice represents one address probe result from scanning an I2C bus.
type ScannedDevice struct {
	Addr       int      `json:"addr"`
	Hex        string   `json:"hex"`
	Status     string   `json:"status"` // "found" | "kernel_busy" | "empty" | "error"
	Driver     string   `json:"driver"`
	Candidates []string `json:"candidates"`
	Error      string   `json:"error"`
}

// ScanResult holds all probe results from scanning an I2C bus.
type ScanResult struct {
	BusID      string          `json:"busId"`
	Mode       string          `json:"mode"`
	StartAddr  int             `json:"startAddr"`
	EndAddr    int             `json:"endAddr"`
	Devices    []ScannedDevice `json:"devices"`
	FoundCount int             `json:"foundCount"`
	BusyCount  int             `json:"busyCount"`
	DurationMs int64           `json:"durationMs"`
}

// TransferRequest specifies a write, read, or combined repeated-start write_read transaction.
type TransferRequest struct {
	BusID     string `json:"busId"`
	Addr      int    `json:"addr"`
	Op        string `json:"op"` // "write" | "read" | "write_read"
	WriteHex  string `json:"writeHex"`
	ReadLen   int    `json:"readLen"`
	Force     bool   `json:"force"`
	WriteData []byte `json:"-"`
}

// TransferResult returns outcome bytes and timing from an I2C transaction.
type TransferResult struct {
	BusID      string `json:"busId"`
	Addr       int    `json:"addr"`
	Op         string `json:"op"`
	Written    int    `json:"written"`
	ReadData   []byte `json:"readData"`
	ReadHex    string `json:"readHex"`
	ReadAscii  string `json:"readAscii"`
	DurationUs int64  `json:"durationUs"`
	Error      string `json:"error"`
}

// RegisterDumpResult holds a contiguous block of register bytes read from an I2C device.
type RegisterDumpResult struct {
	BusID    string `json:"busId"`
	Addr     int    `json:"addr"`
	StartReg int    `json:"startReg"`
	Count    int    `json:"count"`
	Data     []byte `json:"data"`
	Hex      string `json:"hex"`
	Error    string `json:"error"`
}

func formatHexBytes(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	parts := make([]string, len(data))
	for i, b := range data {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, " ")
}

func formatASCIIBytes(data []byte) string {
	var sb strings.Builder
	for _, b := range data {
		if b >= 0x20 && b <= 0x7E {
			sb.WriteByte(b)
		} else {
			sb.WriteByte('.')
		}
	}
	return sb.String()
}

// Manager coordinates platform I2C buses plus the virtual demo I2C bus.
type Manager struct {
	demo *demoBus
}

func NewManager() *Manager {
	return &Manager{demo: newDemoBus()}
}

// ListBuses enumerates platform I2C buses and optionally includes the virtual Demo I2C bus.
func (m *Manager) ListBuses(includeDemo bool) []BusInfo {
	buses := listPlatformBuses()
	if includeDemo {
		buses = append(buses, m.demo.info())
	}
	if buses == nil {
		buses = []BusInfo{}
	}
	return buses
}

// Scan probes addresses startAddr..endAddr on busID using mode ("auto" | "quick" | "read").
func (m *Manager) Scan(busID, mode string, startAddr, endAddr int) (ScanResult, error) {
	if mode == "" {
		mode = "auto"
	}
	if startAddr < 0x03 {
		startAddr = 0x03
	}
	if endAddr <= 0 || endAddr > 0x77 {
		endAddr = 0x77
	}
	if endAddr < startAddr {
		startAddr, endAddr = endAddr, startAddr
	}
	if busID == DemoBusID {
		return m.demo.scan(mode, startAddr, endAddr), nil
	}
	return scanPlatformBus(busID, mode, startAddr, endAddr)
}

// Transfer executes a write, read, or combined repeated-start write_read transaction.
func (m *Manager) Transfer(req TransferRequest) (TransferResult, error) {
	if req.Addr < 0 || req.Addr > 0x7F {
		return TransferResult{}, fmt.Errorf("invalid 7-bit I2C address 0x%02X", req.Addr)
	}
	if req.ReadLen < 0 {
		req.ReadLen = 0
	}
	if req.ReadLen > 4096 {
		req.ReadLen = 4096
	}
	if req.BusID == DemoBusID {
		return m.demo.transfer(req)
	}
	return transferPlatformBus(req)
}

// DumpRegisters reads count consecutive bytes starting at startReg from addr.
func (m *Manager) DumpRegisters(busID string, addr, startReg, count int, force bool) (RegisterDumpResult, error) {
	if addr < 0 || addr > 0x7F {
		return RegisterDumpResult{}, fmt.Errorf("invalid 7-bit I2C address 0x%02X", addr)
	}
	if startReg < 0 {
		startReg = 0
	}
	if count <= 0 {
		count = 256
	}
	if startReg+count > 256 {
		count = 256 - startReg
	}
	if busID == DemoBusID {
		return m.demo.dumpRegisters(addr, startReg, count)
	}
	req := TransferRequest{
		BusID:     busID,
		Addr:      addr,
		Op:        "write_read",
		WriteData: []byte{byte(startReg)},
		ReadLen:   count,
		Force:     force,
	}
	res, err := transferPlatformBus(req)
	if err != nil {
		return RegisterDumpResult{BusID: busID, Addr: addr, StartReg: startReg, Count: count, Error: err.Error()}, err
	}
	return RegisterDumpResult{
		BusID:    busID,
		Addr:     addr,
		StartReg: startReg,
		Count:    len(res.ReadData),
		Data:     res.ReadData,
		Hex:      res.ReadHex,
	}, nil
}
