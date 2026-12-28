//go:build darwin

package serialport

func enrichPlatform(p *PortInfo) {
	// macOS metadata comes primarily from enumerator.GetDetailedPortsList() via IOKit.
	// Fallbacks and display names are applied in enumerate.go.
}
