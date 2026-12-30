//go:build linux

package i2c

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	i2cSlave      = 0x0703
	i2cSlaveForce = 0x0706
	i2cFuncs      = 0x0705
	i2cRDWR       = 0x0707
	i2cSMBus      = 0x0720

	i2cMRd uint16 = 0x0001

	i2cSMBusRead  uint8 = 1
	i2cSMBusWrite uint8 = 0

	i2cSMBusQuick uint32 = 0
	i2cSMBusByte  uint32 = 1

	i2cFuncI2C            uint64 = 0x00000001
	i2cFuncSMBusQuick     uint64 = 0x00010000
	i2cFuncSMBusReadByte  uint64 = 0x00020000
	i2cFuncSMBusWriteByte uint64 = 0x00040000
)

type i2cSMBusData [34]byte

type i2cSMBusIoctlData struct {
	readWrite uint8
	command   uint8
	_         [2]byte
	size      uint32
	data      *i2cSMBusData
}

type i2cMsg struct {
	addr  uint16
	flags uint16
	len   uint16
	_     uint16
	buf   uintptr
}

type i2cRDWRIoctlData struct {
	msgs  uintptr
	nmsgs uint32
	_     uint32
}

func listPlatformBuses() []BusInfo {
	return listBusesFromSysfs("/sys/bus/i2c/devices", "/dev")
}

func listBusesFromSysfs(sysfsDir, devDir string) []BusInfo {
	entries, err := os.ReadDir(sysfsDir)
	if err != nil {
		return nil
	}

	var buses []BusInfo
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "i2c-") {
			continue
		}
		numStr := strings.TrimPrefix(name, "i2c-")
		if _, err := strconv.Atoi(numStr); err != nil {
			continue
		}

		adapterPath := filepath.Join(sysfsDir, name)
		adapterName := readTrimmed(filepath.Join(adapterPath, "name"))
		if adapterName == "" {
			adapterName = "I2C Adapter " + numStr
		}
		devPath := filepath.Join(devDir, name)

		bus := BusInfo{
			ID:           name,
			Key:          "i2c:" + name,
			Name:         adapterName,
			DevPath:      devPath,
			Category:     classifyAdapter(adapterPath, adapterName),
			Capabilities: []string{},
		}

		// Enrich USB metadata if USB-backed.
		if resolved, err := filepath.EvalSymlinks(adapterPath); err == nil {
			cur := resolved
			for depth := 0; depth <= 4; depth++ {
				if bus.VID == "" {
					if v := readTrimmed(filepath.Join(cur, "idVendor")); v != "" {
						bus.VID = strings.ToUpper(v)
						bus.Category = "usb"
					}
				}
				if bus.PID == "" {
					if v := readTrimmed(filepath.Join(cur, "idProduct")); v != "" {
						bus.PID = strings.ToUpper(v)
						bus.Category = "usb"
					}
				}
				if bus.Manufacturer == "" {
					bus.Manufacturer = readTrimmed(filepath.Join(cur, "manufacturer"))
				}
				if bus.Product == "" {
					bus.Product = readTrimmed(filepath.Join(cur, "product"))
				}
				parent := filepath.Dir(cur)
				if parent == cur {
					break
				}
				cur = parent
			}
		}

		// Discover kernel-claimed child devices (<bus>-00<addr>).
		if children, err := os.ReadDir(adapterPath); err == nil {
			prefix := numStr + "-"
			for _, ch := range children {
				cn := ch.Name()
				if !strings.HasPrefix(cn, prefix) {
					continue
				}
				addrHex := strings.TrimPrefix(cn, prefix)
				addr, err := strconv.ParseInt(addrHex, 16, 32)
				if err != nil || addr < 0 || addr > 0x7F {
					continue
				}
				devName := readTrimmed(filepath.Join(adapterPath, cn, "name"))
				drv := ""
				if target, err := os.Readlink(filepath.Join(adapterPath, cn, "driver")); err == nil {
					drv = filepath.Base(target)
				}
				bus.KernelDevices = append(bus.KernelDevices, KernelDevice{
					Addr:   int(addr),
					Hex:    fmt.Sprintf("0x%02X", addr),
					Name:   devName,
					Driver: drv,
				})
			}
		}
		if bus.KernelDevices == nil {
			bus.KernelDevices = []KernelDevice{}
		}

		// Check /dev/i2c-N existence & R/W access without sending any bus traffic.
		if _, statErr := os.Stat(devPath); statErr != nil {
			bus.Accessible = false
			bus.AccessHint = fmt.Sprintf("%s not found — load kernel module (modprobe i2c-dev) or click Setup I2C Access", devPath)
		} else if f, openErr := os.OpenFile(devPath, os.O_RDWR, 0); openErr != nil {
			bus.Accessible = false
			if errors.Is(openErr, os.ErrPermission) {
				bus.AccessHint = fmt.Sprintf("Permission denied on %s — install a udev rule or click Setup I2C Access", devPath)
			} else {
				bus.AccessHint = openErr.Error()
			}
		} else {
			bus.Accessible = true
			if funcs, err := queryFuncs(int(f.Fd())); err == nil {
				bus.Capabilities = decodeFuncs(funcs)
			}
			_ = f.Close()
		}

		buses = append(buses, bus)
	}

	sort.SliceStable(buses, func(i, j int) bool {
		ci, cj := categoryRank(buses[i].Category), categoryRank(buses[j].Category)
		if ci != cj {
			return ci < cj
		}
		ni, _ := strconv.Atoi(strings.TrimPrefix(buses[i].ID, "i2c-"))
		nj, _ := strconv.Atoi(strings.TrimPrefix(buses[j].ID, "i2c-"))
		return ni < nj
	})
	return buses
}

func categoryRank(cat string) int {
	switch cat {
	case "usb":
		return 0
	case "platform":
		return 1
	case "smbus":
		return 2
	case "display":
		return 3
	default:
		return 4
	}
}

func classifyAdapter(adapterPath, name string) string {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "amdgpu") || strings.Contains(lower, "i915") ||
		strings.Contains(lower, "nouveau") || strings.Contains(lower, "drm") ||
		strings.Contains(lower, "aux") || strings.Contains(lower, "ddc") ||
		strings.Contains(lower, "display") || strings.Contains(lower, "nvidia") {
		return "display"
	}
	if strings.Contains(lower, "smbus") || strings.Contains(lower, "piix4") || strings.Contains(lower, "i801") {
		return "smbus"
	}
	if resolved, err := filepath.EvalSymlinks(adapterPath); err == nil {
		if strings.Contains(resolved, "/usb") {
			return "usb"
		}
		if strings.Contains(resolved, "/drm/") {
			return "display"
		}
	}
	return "platform"
}

func queryFuncs(fd int) (uint64, error) {
	var funcs uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), i2cFuncs, uintptr(unsafe.Pointer(&funcs)))
	if errno != 0 {
		return 0, errno
	}
	return funcs, nil
}

func decodeFuncs(funcs uint64) []string {
	var out []string
	if funcs&i2cFuncI2C != 0 {
		out = append(out, "I2C_RDWR")
	}
	if funcs&i2cFuncSMBusQuick != 0 {
		out = append(out, "SMBUS_QUICK")
	}
	if funcs&i2cFuncSMBusReadByte != 0 {
		out = append(out, "SMBUS_READ_BYTE")
	}
	if funcs&i2cFuncSMBusWriteByte != 0 {
		out = append(out, "SMBUS_WRITE_BYTE")
	}
	return out
}

func smbusAccess(fd int, rw, command uint8, size uint32, data *i2cSMBusData) error {
	args := i2cSMBusIoctlData{
		readWrite: rw,
		command:   command,
		size:      size,
		data:      data,
	}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), i2cSMBus, uintptr(unsafe.Pointer(&args)))
	if errno != 0 {
		return errno
	}
	return nil
}

func scanPlatformBus(busID, mode string, startAddr, endAddr int) (ScanResult, error) {
	start := time.Now()
	devPath := filepath.Join("/dev", busID)
	fd, err := unix.Open(devPath, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return ScanResult{}, fmt.Errorf("open %s: %w", devPath, err)
	}
	defer unix.Close(fd)

	devices := make([]ScannedDevice, 0, endAddr-startAddr+1)
	found, busy := 0, 0
	var dummy i2cSMBusData

	for addr := startAddr; addr <= endAddr; addr++ {
		dev := ScannedDevice{
			Addr:       addr,
			Hex:        fmt.Sprintf("0x%02X", addr),
			Status:     "empty",
			Candidates: LookupCandidates(addr),
		}

		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), i2cSlave, uintptr(addr))
		if errno == unix.EBUSY {
			dev.Status = "kernel_busy"
			busy++
			devices = append(devices, dev)
			continue
		}
		if errno != 0 {
			dev.Status = "error"
			dev.Error = errno.Error()
			devices = append(devices, dev)
			continue
		}

		useRead := mode == "read" ||
			(mode == "auto" && ((addr >= 0x30 && addr <= 0x37) || (addr >= 0x50 && addr <= 0x5F)))
		if useRead {
			err = smbusAccess(fd, i2cSMBusRead, 0, i2cSMBusByte, &dummy)
		} else {
			err = smbusAccess(fd, i2cSMBusWrite, 0, i2cSMBusQuick, nil)
		}
		if err == nil {
			dev.Status = "found"
			found++
		}
		devices = append(devices, dev)
	}

	return ScanResult{
		BusID:      busID,
		Mode:       mode,
		StartAddr:  startAddr,
		EndAddr:    endAddr,
		Devices:    devices,
		FoundCount: found,
		BusyCount:  busy,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

func transferPlatformBus(req TransferRequest) (TransferResult, error) {
	start := time.Now()
	devPath := filepath.Join("/dev", req.BusID)
	fd, err := unix.Open(devPath, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return TransferResult{BusID: req.BusID, Addr: req.Addr, Op: req.Op, Error: err.Error()}, fmt.Errorf("open %s: %w", devPath, err)
	}
	defer unix.Close(fd)

	ioctlCmd := uintptr(i2cSlave)
	if req.Force {
		ioctlCmd = uintptr(i2cSlaveForce)
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), ioctlCmd, uintptr(req.Addr)); errno != 0 {
		return TransferResult{BusID: req.BusID, Addr: req.Addr, Op: req.Op, Error: errno.Error()}, fmt.Errorf("select address 0x%02X: %w", req.Addr, errno)
	}

	var readBuf []byte
	written := 0

	switch req.Op {
	case "write":
		if len(req.WriteData) == 0 {
			return TransferResult{}, errors.New("write payload is empty")
		}
		n, err := unix.Write(fd, req.WriteData)
		if err != nil {
			return TransferResult{BusID: req.BusID, Addr: req.Addr, Op: req.Op, DurationUs: time.Since(start).Microseconds(), Error: err.Error()}, err
		}
		written = n

	case "read":
		if req.ReadLen <= 0 {
			return TransferResult{}, errors.New("read length must be > 0")
		}
		readBuf = make([]byte, req.ReadLen)
		n, err := unix.Read(fd, readBuf)
		if err != nil {
			return TransferResult{BusID: req.BusID, Addr: req.Addr, Op: req.Op, DurationUs: time.Since(start).Microseconds(), Error: err.Error()}, err
		}
		readBuf = readBuf[:n]

	case "write_read":
		if len(req.WriteData) == 0 || req.ReadLen <= 0 {
			return TransferResult{}, errors.New("write_read requires non-empty write data and readLen > 0")
		}
		readBuf = make([]byte, req.ReadLen)
		msgs := [2]i2cMsg{
			{addr: uint16(req.Addr), flags: 0, len: uint16(len(req.WriteData)), buf: uintptr(unsafe.Pointer(&req.WriteData[0]))},
			{addr: uint16(req.Addr), flags: i2cMRd, len: uint16(len(readBuf)), buf: uintptr(unsafe.Pointer(&readBuf[0]))},
		}
		rdwr := i2cRDWRIoctlData{msgs: uintptr(unsafe.Pointer(&msgs[0])), nmsgs: 2}
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), i2cRDWR, uintptr(unsafe.Pointer(&rdwr))); errno != 0 {
			return TransferResult{BusID: req.BusID, Addr: req.Addr, Op: req.Op, DurationUs: time.Since(start).Microseconds(), Error: errno.Error()}, errno
		}
		written = len(req.WriteData)

	default:
		return TransferResult{}, fmt.Errorf("unsupported I2C operation %q", req.Op)
	}

	return TransferResult{
		BusID:      req.BusID,
		Addr:       req.Addr,
		Op:         req.Op,
		Written:    written,
		ReadData:   readBuf,
		ReadHex:    formatHexBytes(readBuf),
		ReadAscii:  formatASCIIBytes(readBuf),
		DurationUs: time.Since(start).Microseconds(),
	}, nil
}

func readTrimmed(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
