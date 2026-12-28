package i2c

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDemoI2CBusScanTransferAndDump(t *testing.T) {
	mgr := NewManager()

	buses := mgr.ListBuses(true)
	foundDemo := false
	for _, b := range buses {
		if b.ID == DemoBusID {
			foundDemo = true
			if !b.Accessible || !b.IsVirtual {
				t.Fatalf("unexpected demo bus state: %+v", b)
			}
		}
	}
	if !foundDemo {
		t.Fatal("expected demo I2C bus when includeDemo=true")
	}

	scan, err := mgr.Scan(DemoBusID, "auto", 0x03, 0x77)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if scan.FoundCount != 4 {
		t.Fatalf("FoundCount = %d, want 4", scan.FoundCount)
	}

	// Read BME280 chip ID register 0xD0 -> 0x60
	bme, err := mgr.Transfer(TransferRequest{
		BusID:     DemoBusID,
		Addr:      0x76,
		Op:        "write_read",
		WriteData: []byte{0xD0},
		ReadLen:   1,
	})
	if err != nil || len(bme.ReadData) != 1 || bme.ReadData[0] != 0x60 {
		t.Fatalf("BME280 chip ID mismatch: %+v err=%v", bme, err)
	}

	// Write & read back AT24C32 EEPROM at 0x50
	if _, err := mgr.Transfer(TransferRequest{
		BusID:     DemoBusID,
		Addr:      0x50,
		Op:        "write",
		WriteData: []byte{0x20, 0xDE, 0xAD, 0xBE, 0xEF},
	}); err != nil {
		t.Fatal(err)
	}
	rd, err := mgr.Transfer(TransferRequest{
		BusID:     DemoBusID,
		Addr:      0x50,
		Op:        "write_read",
		WriteData: []byte{0x20},
		ReadLen:   4,
	})
	if err != nil || !bytes.Equal(rd.ReadData, []byte{0xDE, 0xAD, 0xBE, 0xEF}) {
		t.Fatalf("EEPROM read-back mismatch: got %x err=%v", rd.ReadData, err)
	}

	// Dump full 256-byte register map from DS3231 RTC
	dump, err := mgr.DumpRegisters(DemoBusID, 0x68, 0, 256, false)
	if err != nil || len(dump.Data) != 256 {
		t.Fatalf("DumpRegisters failed: len=%d err=%v", len(dump.Data), err)
	}

	// Verify NACK on empty address
	if _, err := mgr.Transfer(TransferRequest{BusID: DemoBusID, Addr: 0x12, Op: "read", ReadLen: 1}); err == nil {
		t.Fatal("expected NACK on empty address 0x12")
	}
}

func TestListBusesFromSysfsSynthetic(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux sysfs test")
	}
	tmp := t.TempDir()
	sysfs := filepath.Join(tmp, "sys")
	dev := filepath.Join(tmp, "dev")
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}

	mkAdapter := func(id, name string, childAddr, childName string) {
		p := filepath.Join(sysfs, id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(p, "name"), []byte(name+"\n"), 0o644)
		if childAddr != "" {
			cp := filepath.Join(p, id[4:]+"-"+childAddr)
			_ = os.MkdirAll(cp, 0o755)
			_ = os.WriteFile(filepath.Join(cp, "name"), []byte(childName+"\n"), 0o644)
		}
	}

	mkAdapter("i2c-0", "Synopsys DesignWare I2C adapter", "0050", "24c32")
	mkAdapter("i2c-2", "SMBus PIIX4 adapter port 0 at 0b00", "", "")
	mkAdapter("i2c-5", "AMDGPU DM i2c hw bus 0", "", "")

	buses := listBusesFromSysfs(sysfs, dev)
	if len(buses) != 3 {
		t.Fatalf("got %d buses, want 3", len(buses))
	}
	if buses[0].Category != "platform" || len(buses[0].KernelDevices) != 1 || buses[0].KernelDevices[0].Addr != 0x50 {
		t.Fatalf("unexpected platform bus: %+v", buses[0])
	}
	if buses[0].Accessible || buses[0].AccessHint == "" {
		t.Fatalf("expected missing /dev/i2c-0 hint, got %+v", buses[0])
	}
	if buses[1].Category != "smbus" {
		t.Fatalf("expected smbus category, got %s", buses[1].Category)
	}
	if buses[2].Category != "display" {
		t.Fatalf("expected display category, got %s", buses[2].Category)
	}
}

func TestListI2CBusesSmoke(t *testing.T) {
	mgr := NewManager()
	buses := mgr.ListBuses(true)
	if len(buses) == 0 {
		t.Fatal("expected at least virtual demo I2C bus")
	}
	for _, b := range buses {
		t.Logf("%s | cat=%s | access=%v | name=%q | kernelDevs=%d | hint=%q",
			b.ID, b.Category, b.Accessible, b.Name, len(b.KernelDevices), b.AccessHint)
	}
}
