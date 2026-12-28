package serialport

import (
	"bufio"
	"os"
	"runtime"
	"strings"
	"sync"
)

type usbDB struct {
	vendors  map[string]string
	products map[string]string // key: "VID:PID"
}

var (
	sysDBOnce sync.Once
	sysDB     usbDB
)

var curatedVendors = map[string]string{
	"03EB": "Atmel Corp.",
	"0403": "Future Technology Devices International (FTDI)",
	"0451": "Texas Instruments",
	"0483": "STMicroelectronics",
	"04B4": "Infineon / Cypress Semiconductor",
	"04D8": "Microchip Technology",
	"067B": "Prolific Technology",
	"0803": "Multi-Tech Systems",
	"0D28": "ARM (DAPLink / mbed)",
	"10C4": "Silicon Laboratories",
	"1366": "SEGGER",
	"1546": "u-blox AG",
	"16C0": "Van Ooijen Technische Informatica (PJRC / Teensy)",
	"1915": "Nordic Semiconductor",
	"1A86": "QinHeng Electronics (WCH)",
	"1B4F": "SparkFun Electronics",
	"1D50": "OpenMoko / Black Magic Probe",
	"2341": "Arduino SA",
	"239A": "Adafruit Industries",
	"2A03": "Arduino.org",
	"2C7C": "Quectel Wireless Solutions",
	"2E8A": "Raspberry Pi",
	"303A": "Espressif Systems",
	"CAFE": "TinyUSB",
}

var curatedProducts = map[string]string{
	"0403:6001": "FT232R USB-UART IC",
	"0403:6010": "FT2232C/D/H Dual UART/FIFO IC",
	"0403:6011": "FT4232H Quad HS USB-UART/FIFO IC",
	"0403:6014": "FT232H Single HS USB-UART/FIFO IC",
	"0403:6015": "Bridge(I2C/SPI/UART/FIFO) (FT-X)",
	"0483:3748": "ST-LINK/V2",
	"0483:374B": "ST-LINK/V2-1",
	"0483:374E": "ST-LINK/V3",
	"0483:5740": "Virtual COM Port",
	"0483:5741": "Virtual COM Port (Composite)",
	"04D8:000A": "CDC RS-232 Emulation Demo",
	"04D8:00DD": "MCP2200 USB Serial Port Emulator",
	"04D8:00DF": "MCP2221 USB-I2C/UART Combo",
	"067B:2303": "PL2303 Serial Port",
	"067B:23A3": "PL2303GC Serial Port",
	"067B:23C3": "PL2303GT Serial Port",
	"067B:23D3": "PL2303GL Serial Port",
	"10C4:EA60": "CP210x UART Bridge",
	"10C4:EA61": "CP210x UART Bridge (Dual)",
	"10C4:EA63": "CP210x UART Bridge",
	"10C4:EA70": "CP2105 Dual UART Bridge",
	"10C4:EA71": "CP2108 Quad UART Bridge",
	"1366:0101": "J-Link PLUS",
	"1366:0105": "J-Link OB",
	"1366:1015": "J-Link OB-SAM3U128",
	"1366:1020": "J-Link V9/V11",
	"1546:01A7": "u-blox 7 GPS/GNSS Receiver",
	"1546:01A8": "u-blox 8 GPS/GNSS Receiver",
	"1546:01A9": "u-blox 9 GNSS Receiver",
	"16C0:0483": "Teensyduino Serial",
	"1915:520F": "nRF52840 USB CDC ACM",
	"1915:C00A": "nRF52840 Dongle",
	"1A86:5523": "CH341 in serial mode",
	"1A86:55D3": "USB Single Serial (CH343)",
	"1A86:55D4": "USB Single Serial (CH9102)",
	"1A86:7522": "CH340 serial converter",
	"1A86:7523": "CH340 serial converter",
	"2341:0042": "Mega 2560 Rev3 (CDC ACM)",
	"2341:0043": "Uno R3 (CDC ACM)",
	"2341:8036": "Leonardo (CDC ACM)",
	"239A:800B": "Feather M0",
	"2E8A:0005": "MicroPython Board in FS Mode (Pico)",
	"2E8A:000A": "Pico CDC Serial",
	"303A:1001": "USB JTAG/serial debug unit (ESP32-S3/C3/C6)",
	"303A:4001": "ESP32-S2 USB CDC",
}

func loadSystemUSBIDs() usbDB {
	sysDBOnce.Do(func() {
		sysDB = usbDB{
			vendors:  make(map[string]string),
			products: make(map[string]string),
		}
		if runtime.GOOS != "linux" {
			return
		}
		candidates := []string{
			"/run/current-system/sw/share/hwdata/usb.ids",
			"/usr/share/hwdata/usb.ids",
			"/usr/share/misc/usb.ids",
			"/usr/share/usb.ids",
		}
		for _, path := range candidates {
			if parseUSBIDsFile(path, &sysDB) {
				return
			}
		}
	})
	return sysDB
}

func parseUSBIDsFile(path string, db *usbDB) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	currentVID := ""
	loaded := false
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "C ") {
			// Device classes section begins after vendors/products.
			break
		}
		if strings.HasPrefix(line, "\t\t") {
			continue
		}
		if strings.HasPrefix(line, "\t") && currentVID != "" {
			fields := strings.SplitN(strings.TrimSpace(line), "  ", 2)
			if len(fields) == 2 && len(fields[0]) == 4 {
				pid := NormalizeHexID(fields[0])
				db.products[currentVID+":"+pid] = strings.TrimSpace(fields[1])
			}
			continue
		}
		fields := strings.SplitN(line, "  ", 2)
		if len(fields) == 2 && len(fields[0]) == 4 {
			currentVID = NormalizeHexID(fields[0])
			db.vendors[currentVID] = strings.TrimSpace(fields[1])
			loaded = true
		} else {
			currentVID = ""
		}
	}
	return loaded
}

// LookupUSB returns the known vendor and product names for a USB VID/PID pair.
// Checks the embedded curated database and merges any local system usb.ids file on Linux.
func LookupUSB(vid, pid string) (vendor, product string) {
	v := NormalizeHexID(vid)
	p := NormalizeHexID(pid)
	if v == "" {
		return "", ""
	}
	if name, ok := curatedVendors[v]; ok {
		vendor = name
	}
	if p != "" {
		if name, ok := curatedProducts[v+":"+p]; ok {
			product = name
		}
	}

	db := loadSystemUSBIDs()
	if vendor == "" {
		vendor = db.vendors[v]
	}
	if product == "" && p != "" {
		product = db.products[v+":"+p]
	}
	return vendor, product
}
