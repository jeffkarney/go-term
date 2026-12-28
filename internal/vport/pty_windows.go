//go:build windows

package vport

type ptyDevice struct{}

func openPTY(_ string, _ func([]byte)) (*ptyDevice, error) {
	// Windows lacks POSIX PTYs; in-app virtual routing, chaining, and multi-mapping
	// still operate cleanly via OpenTap.
	return &ptyDevice{}, nil
}

func (d *ptyDevice) OSPath() string       { return "" }
func (d *ptyDevice) WriteRX([]byte) error { return nil }
func (d *ptyDevice) Close() error         { return nil }
