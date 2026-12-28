package serialport

import (
	"go.bug.st/serial/enumerator"
)

// ListPorts enumerates available serial ports with USB and device metadata.
// If includeDemo is true, the virtual DEMO://telemetry simulator port is appended.
func ListPorts(includeDemo bool) ([]PortInfo, error) {
	detailed, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, err
	}

	ports := make([]PortInfo, 0, len(detailed)+1)
	for _, d := range detailed {
		p := PortInfo{
			Name:         d.Name,
			IsUSB:        d.IsUSB,
			VID:          NormalizeHexID(d.VID),
			PID:          NormalizeHexID(d.PID),
			SerialNumber: d.SerialNumber,
			Manufacturer: d.Manufacturer,
			Product:      d.Product,
		}

		enrichPlatform(&p)

		if p.VID != "" || p.PID != "" {
			p.IsUSB = true
			p.VendorName, p.ProductName = LookupUSB(p.VID, p.PID)
			if p.Manufacturer == "" {
				p.Manufacturer = p.VendorName
			}
			if p.Product == "" {
				p.Product = p.ProductName
			}
		}

		p.DisplayName = BuildDisplayName(p)
		p.Key = BuildPortKey(p)
		ports = append(ports, p)
	}

	if includeDemo {
		ports = append(ports, DemoPort())
	}

	SortPorts(ports)
	return ports, nil
}
