//go:build linux

package serialport

import (
	"os"
	"path/filepath"
	"strings"
)

func enrichPlatform(p *PortInfo) {
	enrichFromSysfs("/sys/class/tty", "/dev/serial/by-id", p)
}

func enrichFromSysfs(sysfsTTYDir, byIDDir string, p *PortInfo) {
	base := filepath.Base(p.Name)
	if base == "" || base == "." || base == "/" {
		return
	}

	devLink := filepath.Join(sysfsTTYDir, base, "device")
	devPath, err := filepath.EvalSymlinks(devLink)
	if err != nil {
		// Fallback to raw path for synthetic temp-dir fixtures without full symlink resolution.
		if info, statErr := os.Stat(devLink); statErr == nil && info.IsDir() {
			devPath = devLink
		} else {
			return
		}
	}

	// Read driver symlink basename on the tty device itself (e.g., cdc_acm, cp210x, ftdi_sio).
	if p.Driver == "" {
		if target, err := os.Readlink(filepath.Join(devPath, "driver")); err == nil {
			p.Driver = filepath.Base(target)
		}
	}

	// Walk up to 3 parent directories to find USB interface & device descriptors.
	cur := devPath
	for depth := 0; depth <= 3; depth++ {
		if cur == "" || cur == "/" || cur == "." {
			break
		}
		dirName := filepath.Base(cur)

		if p.USBPath == "" && looksLikeUSBInterface(dirName) {
			p.USBPath = dirName
		}
		if p.Interface == "" {
			p.Interface = readTrimmed(filepath.Join(cur, "interface"))
		}
		if p.VID == "" {
			if v := readTrimmed(filepath.Join(cur, "idVendor")); v != "" {
				p.VID = NormalizeHexID(v)
				p.IsUSB = true
			}
		}
		if p.PID == "" {
			if v := readTrimmed(filepath.Join(cur, "idProduct")); v != "" {
				p.PID = NormalizeHexID(v)
				p.IsUSB = true
			}
		}
		if p.Manufacturer == "" {
			p.Manufacturer = readTrimmed(filepath.Join(cur, "manufacturer"))
		}
		if p.Product == "" {
			p.Product = readTrimmed(filepath.Join(cur, "product"))
		}
		if p.SerialNumber == "" {
			p.SerialNumber = readTrimmed(filepath.Join(cur, "serial"))
		}

		// Stop walking once we reach a directory containing idVendor/idProduct.
		if fileExists(filepath.Join(cur, "idVendor")) && fileExists(filepath.Join(cur, "idProduct")) {
			break
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	if byIDDir != "" {
		if match := findByIDPath(byIDDir, p.Name); match != "" {
			p.ByIDPath = match
		}
	}
}

func looksLikeUSBInterface(name string) bool {
	// USB interface directories on Linux look like "3-2.4:1.0" or "1-1:1.2".
	colon := strings.IndexByte(name, ':')
	dash := strings.IndexByte(name, '-')
	return dash > 0 && colon > dash && colon+1 < len(name)
}

func findByIDPath(byIDDir, portName string) string {
	entries, err := os.ReadDir(byIDDir)
	if err != nil {
		return ""
	}
	targetAbs, _ := filepath.EvalSymlinks(portName)
	for _, entry := range entries {
		full := filepath.Join(byIDDir, entry.Name())
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil {
			continue
		}
		if resolved == portName || (targetAbs != "" && resolved == targetAbs) {
			return full
		}
	}
	return ""
}

func readTrimmed(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
