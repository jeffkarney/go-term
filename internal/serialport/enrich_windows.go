//go:build windows

package serialport

func enrichPlatform(p *PortInfo) {
	// Windows metadata comes primarily from enumerator.GetDetailedPortsList() via SetupAPI.
	// Fallbacks and display names are applied in enumerate.go.
}
