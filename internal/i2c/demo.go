package i2c

import (
	"fmt"
	"sync"
	"time"
)

type demoBus struct {
	mu      sync.Mutex
	eeprom  [256]byte
	eepPtr  byte
	oledReg byte
	oledBuf [256]byte
	bmePtr  byte
	bmeRegs [256]byte
	rtcPtr  byte
}

func newDemoBus() *demoBus {
	d := &demoBus{}
	// Seed AT24C32 EEPROM with recognizable header text.
	copy(d.eeprom[:], []byte("go-term Demo EEPROM @ 0x50"))
	// Seed BME280 chip ID (0xD0 = 0x60) & realistic measurement registers.
	d.bmeRegs[0xD0] = 0x60
	d.bmeRegs[0xF2] = 0x01
	d.bmeRegs[0xF4] = 0x27
	d.bmeRegs[0xF7] = 0x65
	d.bmeRegs[0xF8] = 0x4A
	d.bmeRegs[0xF9] = 0xC0
	d.bmeRegs[0xFA] = 0x7E
	d.bmeRegs[0xFB] = 0x8F
	d.bmeRegs[0xFC] = 0x00
	d.bmeRegs[0xFD] = 0x80
	d.bmeRegs[0xFE] = 0x00
	return d
}

func (d *demoBus) info() BusInfo {
	return BusInfo{
		ID:           DemoBusID,
		Key:          "i2c:" + DemoBusID,
		Name:         "Virtual Demo I2C Bus (4 simulated devices)",
		DevPath:      DemoBusPath,
		Category:     "virtual",
		IsVirtual:    true,
		Accessible:   true,
		Manufacturer: "go-term",
		Product:      "I2C Simulator (SSD1306, AT24C32, DS3231, BME280)",
		Capabilities: []string{"I2C_RDWR", "SMBUS_QUICK", "SMBUS_READ_BYTE"},
		KernelDevices: []KernelDevice{
			{Addr: 0x3C, Hex: "0x3C", Name: "SSD1306 OLED (demo)", Driver: "virtual"},
			{Addr: 0x50, Hex: "0x50", Name: "AT24C32 EEPROM (demo)", Driver: "virtual"},
			{Addr: 0x68, Hex: "0x68", Name: "DS3231 RTC (demo)", Driver: "virtual"},
			{Addr: 0x76, Hex: "0x76", Name: "BME280 Sensor (demo)", Driver: "virtual"},
		},
	}
}

func (d *demoBus) hasDevice(addr int) bool {
	return addr == 0x3C || addr == 0x50 || addr == 0x68 || addr == 0x76
}

func (d *demoBus) scan(mode string, startAddr, endAddr int) ScanResult {
	start := time.Now()
	devices := make([]ScannedDevice, 0, endAddr-startAddr+1)
	found := 0
	for addr := startAddr; addr <= endAddr; addr++ {
		dev := ScannedDevice{
			Addr:       addr,
			Hex:        fmt.Sprintf("0x%02X", addr),
			Status:     "empty",
			Candidates: LookupCandidates(addr),
		}
		if d.hasDevice(addr) {
			dev.Status = "found"
			found++
		}
		devices = append(devices, dev)
	}
	return ScanResult{
		BusID:      DemoBusID,
		Mode:       mode,
		StartAddr:  startAddr,
		EndAddr:    endAddr,
		Devices:    devices,
		FoundCount: found,
		BusyCount:  0,
		DurationMs: time.Since(start).Milliseconds(),
	}
}

func toBCD(v int) byte {
	return byte(((v / 10) << 4) | (v % 10))
}

func (d *demoBus) rtcRegisters() [256]byte {
	var regs [256]byte
	now := time.Now()
	regs[0x00] = toBCD(now.Second())
	regs[0x01] = toBCD(now.Minute())
	regs[0x02] = toBCD(now.Hour())
	regs[0x03] = byte(now.Weekday() + 1)
	regs[0x04] = toBCD(now.Day())
	regs[0x05] = toBCD(int(now.Month()))
	regs[0x06] = toBCD(now.Year() % 100)
	regs[0x11] = 24 // 24.50 C
	regs[0x12] = 0x80
	return regs
}

func (d *demoBus) transfer(req TransferRequest) (TransferResult, error) {
	start := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.hasDevice(req.Addr) {
		return TransferResult{
			BusID:      DemoBusID,
			Addr:       req.Addr,
			Op:         req.Op,
			DurationUs: time.Since(start).Microseconds(),
			Error:      fmt.Sprintf("NACK from 0x%02X (no device responding)", req.Addr),
		}, fmt.Errorf("NACK from 0x%02X (no device responding)", req.Addr)
	}

	written := 0
	if req.Op == "write" || req.Op == "write_read" {
		written = len(req.WriteData)
		if len(req.WriteData) > 0 {
			switch req.Addr {
			case 0x50:
				d.eepPtr = req.WriteData[0]
				for i, b := range req.WriteData[1:] {
					d.eeprom[byte(d.eepPtr+byte(i))] = b
				}
			case 0x3C:
				d.oledReg = req.WriteData[0]
				for i, b := range req.WriteData[1:] {
					d.oledBuf[byte(d.oledReg+byte(i))] = b
				}
			case 0x68:
				d.rtcPtr = req.WriteData[0]
			case 0x76:
				d.bmePtr = req.WriteData[0]
				for i, b := range req.WriteData[1:] {
					reg := byte(d.bmePtr + byte(i))
					if reg != 0xD0 { // chip ID is read-only
						d.bmeRegs[reg] = b
					}
				}
			}
		}
	}

	var readData []byte
	if (req.Op == "read" || req.Op == "write_read") && req.ReadLen > 0 {
		readData = make([]byte, req.ReadLen)
		switch req.Addr {
		case 0x50:
			for i := 0; i < req.ReadLen; i++ {
				readData[i] = d.eeprom[byte(d.eepPtr+byte(i))]
			}
		case 0x3C:
			for i := 0; i < req.ReadLen; i++ {
				readData[i] = d.oledBuf[byte(d.oledReg+byte(i))]
			}
		case 0x68:
			rtc := d.rtcRegisters()
			for i := 0; i < req.ReadLen; i++ {
				readData[i] = rtc[byte(d.rtcPtr+byte(i))]
			}
		case 0x76:
			for i := 0; i < req.ReadLen; i++ {
				readData[i] = d.bmeRegs[byte(d.bmePtr+byte(i))]
			}
		}
	}

	return TransferResult{
		BusID:      DemoBusID,
		Addr:       req.Addr,
		Op:         req.Op,
		Written:    written,
		ReadData:   readData,
		ReadHex:    formatHexBytes(readData),
		ReadAscii:  formatASCIIBytes(readData),
		DurationUs: time.Since(start).Microseconds(),
	}, nil
}

func (d *demoBus) dumpRegisters(addr, startReg, count int) (RegisterDumpResult, error) {
	res, err := d.transfer(TransferRequest{
		BusID:     DemoBusID,
		Addr:      addr,
		Op:        "write_read",
		WriteData: []byte{byte(startReg)},
		ReadLen:   count,
	})
	if err != nil {
		return RegisterDumpResult{BusID: DemoBusID, Addr: addr, StartReg: startReg, Count: count, Error: err.Error()}, err
	}
	return RegisterDumpResult{
		BusID:    DemoBusID,
		Addr:     addr,
		StartReg: startReg,
		Count:    len(res.ReadData),
		Data:     res.ReadData,
		Hex:      res.ReadHex,
	}, nil
}
