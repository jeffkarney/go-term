package serialport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeHexID(t *testing.T) {
	cases := map[string]string{
		"0x483": "0483",
		"10c4":  "10C4",
		"ea71":  "EA71",
		"0X57":  "0057",
		"":      "",
	}
	for in, want := range cases {
		if got := NormalizeHexID(in); got != want {
			t.Errorf("NormalizeHexID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildPortKey(t *testing.T) {
	p1 := PortInfo{Name: "/dev/ttyACM1", IsUSB: true, VID: "0483", PID: "5741", SerialNumber: "07D09415", USBPath: "3-2.4:1.0"}
	if got := BuildPortKey(p1); got != "usb:0483:5741:07D09415:1.0" {
		t.Fatalf("unexpected key: %s", got)
	}

	p2 := PortInfo{Name: "/dev/ttyUSB0", IsUSB: true, VID: "10C4", PID: "EA71", USBPath: "3-2.2:1.0"}
	if got := BuildPortKey(p2); got != "usb:10c4:ea71:3-2.2:1.0" {
		t.Fatalf("unexpected key without serial: %s", got)
	}

	p3 := PortInfo{Name: "/dev/ttyS0"}
	if got := BuildPortKey(p3); got != "port:/dev/ttyS0" {
		t.Fatalf("unexpected non-USB key: %s", got)
	}

	if got := BuildPortKey(DemoPort()); got != DemoPortKey {
		t.Fatalf("unexpected demo key: %s", got)
	}
}

func TestBuildDisplayNameNoDuplicatePrefix(t *testing.T) {
	p := PortInfo{Product: "tinyGTC", Interface: "tinyGTC Command port"}
	if got := BuildDisplayName(p); got != "tinyGTC Command port" {
		t.Fatalf("got %q, want %q", got, "tinyGTC Command port")
	}

	p2 := PortInfo{Product: "CP2108 Quad USB to UART Bridge Controller", Interface: "CP2108 Interface 0"}
	want2 := "CP2108 Quad USB to UART Bridge Controller — CP2108 Interface 0"
	if got := BuildDisplayName(p2); got != want2 {
		t.Fatalf("got %q, want %q", got, want2)
	}
}

func TestSortPorts(t *testing.T) {
	ports := []PortInfo{
		DemoPort(),
		{Name: "/dev/ttyS10", IsUSB: false},
		{Name: "/dev/ttyUSB10", IsUSB: true},
		{Name: "/dev/ttyS2", IsUSB: false},
		{Name: "/dev/ttyUSB2", IsUSB: true},
		{Name: "/dev/ttyACM1", IsUSB: true},
	}
	SortPorts(ports)
	want := []string{
		"/dev/ttyACM1",
		"/dev/ttyUSB2",
		"/dev/ttyUSB10",
		"/dev/ttyS2",
		"/dev/ttyS10",
		DemoPortName,
	}
	for i, w := range want {
		if ports[i].Name != w {
			t.Fatalf("index %d: got %s, want %s", i, ports[i].Name, w)
		}
	}
}

func TestLookupUSB(t *testing.T) {
	vendor, product := LookupUSB("10c4", "ea71")
	if vendor != "Silicon Laboratories" {
		t.Errorf("vendor = %q, want Silicon Laboratories", vendor)
	}
	if product != "CP2108 Quad UART Bridge" {
		t.Errorf("product = %q, want CP2108 Quad UART Bridge", product)
	}
}

func TestEnrichFromSysfs(t *testing.T) {
	tmp := t.TempDir()
	// Mirror Linux layout: <usbDev>/3-2.4:1.0/driver -> cdc_acm
	usbDev := filepath.Join(tmp, "usb", "3-2.4")
	usbIface := filepath.Join(usbDev, "3-2.4:1.0")
	ttyClass := filepath.Join(tmp, "sys", "class", "tty", "ttyACM1")
	byID := filepath.Join(tmp, "by-id")
	fakeDev := filepath.Join(tmp, "dev", "ttyACM1")
	fakeDriver := filepath.Join(tmp, "drivers", "cdc_acm")

	for _, dir := range []string{usbIface, ttyClass, byID, filepath.Dir(fakeDev), fakeDriver} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(usbDev, "idVendor"), "0483")
	write(filepath.Join(usbDev, "idProduct"), "5741")
	write(filepath.Join(usbDev, "manufacturer"), "Zeenko")
	write(filepath.Join(usbDev, "product"), "tinyGTC")
	write(filepath.Join(usbDev, "serial"), "07D09415")
	write(filepath.Join(usbIface, "interface"), "tinyGTC Command port")
	write(fakeDev, "")

	if err := os.Symlink(fakeDriver, filepath.Join(usbIface, "driver")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(usbIface, filepath.Join(ttyClass, "device")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fakeDev, filepath.Join(byID, "usb-Zeenko_tinyGTC_07D09415-if00")); err != nil {
		t.Fatal(err)
	}

	p := PortInfo{Name: fakeDev}
	enrichFromSysfs(filepath.Join(tmp, "sys", "class", "tty"), byID, &p)

	if !p.IsUSB || p.VID != "0483" || p.PID != "5741" {
		t.Fatalf("unexpected USB IDs: %+v", p)
	}
	if p.Manufacturer != "Zeenko" || p.Product != "tinyGTC" || p.SerialNumber != "07D09415" {
		t.Fatalf("unexpected descriptors: %+v", p)
	}
	if p.Interface != "tinyGTC Command port" || p.Driver != "cdc_acm" || p.USBPath != "3-2.4:1.0" {
		t.Fatalf("unexpected interface metadata: %+v", p)
	}
	if p.ByIDPath == "" {
		t.Fatalf("expected ByIDPath to be populated")
	}
}

func TestListPortsSmoke(t *testing.T) {
	ports, err := ListPorts(true)
	if err != nil {
		t.Fatalf("ListPorts failed: %v", err)
	}
	if len(ports) == 0 {
		t.Fatalf("expected at least demo port")
	}
	foundDemo := false
	for _, p := range ports {
		if p.Name == DemoPortName {
			foundDemo = true
		}
		if p.Key == "" || p.DisplayName == "" {
			t.Errorf("incomplete PortInfo: %+v", p)
		}
		t.Logf("%s | key=%s | display=%q | mfg=%q | vid:pid=%s:%s | sn=%s | path=%s | drv=%s",
			p.Name, p.Key, p.DisplayName, p.Manufacturer, p.VID, p.PID, p.SerialNumber, p.USBPath, p.Driver)
	}
	if !foundDemo {
		t.Errorf("demo port missing when includeDemo=true")
	}
}
