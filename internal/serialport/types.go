package serialport

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const DemoPortName = "DEMO://telemetry"
const DemoPortKey = "virtual:demo:telemetry"

// PortInfo describes an available serial port along with device and USB metadata.
type PortInfo struct {
	Name         string `json:"name"`
	Key          string `json:"key"`
	IsUSB        bool   `json:"isUsb"`
	IsVirtual    bool   `json:"isVirtual"`
	VID          string `json:"vid"`
	PID          string `json:"pid"`
	SerialNumber string `json:"serialNumber"`
	Manufacturer string `json:"manufacturer"`
	Product      string `json:"product"`
	Interface    string `json:"interface"`
	DisplayName  string `json:"displayName"`
	Driver       string `json:"driver"`
	USBPath      string `json:"usbPath"`
	ByIDPath     string `json:"byIdPath"`
	VendorName   string `json:"vendorName"`
	ProductName  string `json:"productName"`
}

// NormalizeHexID formats a USB VID or PID as uppercase 4-character hex.
func NormalizeHexID(id string) string {
	s := strings.TrimSpace(id)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	if s == "" {
		return ""
	}
	s = strings.ToUpper(s)
	if len(s) < 4 {
		s = strings.Repeat("0", 4-len(s)) + s
	}
	return s
}

// BuildPortKey computes a stable persistence key for a serial port.
func BuildPortKey(p PortInfo) string {
	if p.IsVirtual {
		if p.Name == DemoPortName {
			return DemoPortKey
		}
		return "virtual:" + strings.ToLower(p.Name)
	}
	if p.IsUSB && p.VID != "" && p.PID != "" {
		vid := strings.ToLower(p.VID)
		pid := strings.ToLower(p.PID)
		if p.SerialNumber != "" {
			iface := ifaceToken(p)
			if iface != "" {
				return fmt.Sprintf("usb:%s:%s:%s:%s", vid, pid, p.SerialNumber, iface)
			}
			return fmt.Sprintf("usb:%s:%s:%s", vid, pid, p.SerialNumber)
		}
		if p.USBPath != "" {
			return fmt.Sprintf("usb:%s:%s:%s", vid, pid, p.USBPath)
		}
	}
	return "port:" + p.Name
}

func ifaceToken(p PortInfo) string {
	if p.USBPath != "" {
		if idx := strings.LastIndex(p.USBPath, ":"); idx >= 0 && idx+1 < len(p.USBPath) {
			return strings.TrimSpace(p.USBPath[idx+1:])
		}
	}
	if p.Interface != "" {
		return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p.Interface), " ", "_"))
	}
	return ""
}

// BuildDisplayName produces a concise, non-duplicative human-readable label.
func BuildDisplayName(p PortInfo) string {
	if p.IsVirtual {
		if p.Product != "" {
			return p.Product
		}
		return "Virtual Demo Telemetry Port"
	}

	product := strings.TrimSpace(p.Product)
	if product == "" {
		product = strings.TrimSpace(p.ProductName)
	}
	iface := strings.TrimSpace(p.Interface)
	manufacturer := strings.TrimSpace(p.Manufacturer)
	if manufacturer == "" {
		manufacturer = strings.TrimSpace(p.VendorName)
	}

	switch {
	case product != "" && iface != "":
		lp := strings.ToLower(product)
		li := strings.ToLower(iface)
		if strings.HasPrefix(li, lp) {
			return iface
		}
		if strings.Contains(lp, li) {
			return product
		}
		return product + " — " + iface
	case iface != "":
		return iface
	case product != "":
		return product
	case manufacturer != "":
		return manufacturer + " USB Serial Device"
	case p.IsUSB:
		return "USB Serial Device"
	default:
		return "System Serial Port"
	}
}

// DemoPort returns metadata for the opt-in virtual telemetry port.
func DemoPort() PortInfo {
	p := PortInfo{
		Name:         DemoPortName,
		Key:          DemoPortKey,
		IsUSB:        false,
		IsVirtual:    true,
		Manufacturer: "go-term",
		Product:      "Virtual Demo Telemetry Port",
		Interface:    "Interactive Simulator (CSV / JSON / TSV / KV / Binary / ANSI)",
		Driver:       "virtual",
	}
	p.DisplayName = BuildDisplayName(p)
	return p
}

// SortPorts orders USB ports first (natural numeric order), then system ports,
// then virtual demo ports last.
func SortPorts(ports []PortInfo) {
	sort.SliceStable(ports, func(i, j int) bool {
		gi, gj := portGroup(ports[i]), portGroup(ports[j])
		if gi != gj {
			return gi < gj
		}
		return naturalLess(ports[i].Name, ports[j].Name)
	})
}

func portGroup(p PortInfo) int {
	if p.IsVirtual {
		return 2
	}
	if p.IsUSB {
		return 0
	}
	return 1
}

// naturalLess compares strings with embedded integers numerically (e.g. ttyUSB2 < ttyUSB10, COM3 < COM12).
func naturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ra, rb := rune(a[ia]), rune(b[ib])
		if unicode.IsDigit(ra) && unicode.IsDigit(rb) {
			ja, jb := ia, ib
			for ja < len(a) && unicode.IsDigit(rune(a[ja])) {
				ja++
			}
			for jb < len(b) && unicode.IsDigit(rune(b[jb])) {
				jb++
			}
			na, errA := strconv.ParseUint(a[ia:ja], 10, 64)
			nb, errB := strconv.ParseUint(b[ib:jb], 10, 64)
			if errA == nil && errB == nil && na != nb {
				return na < nb
			}
			if a[ia:ja] != b[ib:jb] {
				return a[ia:ja] < b[ib:jb]
			}
			ia, ib = ja, jb
			continue
		}
		if ra != rb {
			return ra < rb
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}
