package firmware

// BoardPreset describes a supported microcontroller board/family and its flashing backends.
type BoardPreset struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Family         string   `json:"family"`
	ChipArg        string   `json:"chipArg"`
	Backends       []string `json:"backends"`
	DefaultAddress string   `json:"defaultAddress"`
	DefaultBaud    int      `json:"defaultBaud"`
	FileExtensions []string `json:"fileExtensions"`
	USBVIDs        []string `json:"usbVids"`
	Notes          string   `json:"notes"`
}

// BoardPresets returns the built-in catalog of supported boards.
func BoardPresets() []BoardPreset {
	return []BoardPreset{
		// ESP32 family
		{ID: "esp-auto", Name: "ESP32 / ESP8266 (Auto-detect)", Family: "Espressif", ChipArg: "auto", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"303A", "10C4", "1A86", "0403"}, Notes: "Auto-detects ESP32/S2/S3/C3/C6/H2/ESP8266 via esptool."},
		{ID: "esp32", Name: "ESP32", Family: "Espressif", ChipArg: "esp32", Backends: []string{"esptool"}, DefaultAddress: "0x10000", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"10C4", "1A86", "0403"}, Notes: "Use 0x0 for merged factory image, or add 0x1000/0x8000/0x10000 segments."},
		{ID: "esp32s2", Name: "ESP32-S2", Family: "Espressif", ChipArg: "esp32s2", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"303A"}, Notes: "Hold BOOT and tap RESET if native USB CDC is not auto-resetting."},
		{ID: "esp32s3", Name: "ESP32-S3", Family: "Espressif", ChipArg: "esp32s3", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"303A"}, Notes: "Native USB JTAG/serial (303A:1001) or external UART bridge."},
		{ID: "esp32c3", Name: "ESP32-C3", Family: "Espressif", ChipArg: "esp32c3", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"303A"}, Notes: "Native USB or UART bootloader."},
		{ID: "esp32c6", Name: "ESP32-C6", Family: "Espressif", ChipArg: "esp32c6", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"303A"}, Notes: "RISC-V Wi-Fi 6 / Thread / Zigbee SoC."},
		{ID: "esp32h2", Name: "ESP32-H2", Family: "Espressif", ChipArg: "esp32h2", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"303A"}, Notes: "802.15.4 / BLE SoC."},
		{ID: "esp8266", Name: "ESP8266", Family: "Espressif", ChipArg: "esp8266", Backends: []string{"esptool"}, DefaultAddress: "0x0", DefaultBaud: 460800, FileExtensions: []string{".bin"}, USBVIDs: []string{"1A86", "10C4"}, Notes: "Typical NodeMCU/Wemos D1 Mini flash address is 0x0."},

		// Raspberry Pi RP2040 / RP2350
		{ID: "rp2040", Name: "Raspberry Pi Pico (RP2040)", Family: "Raspberry Pi", ChipArg: "rp2040", Backends: []string{"builtin-uf2", "picotool"}, DefaultAddress: "0x10000000", DefaultBaud: 115200, FileExtensions: []string{".uf2", ".bin", ".elf"}, USBVIDs: []string{"2E8A"}, Notes: "Enable 1200-baud touch or hold BOOTSEL to mount RPI-RP2 drive."},
		{ID: "rp2350", Name: "Raspberry Pi Pico 2 (RP2350)", Family: "Raspberry Pi", ChipArg: "rp2350", Backends: []string{"builtin-uf2", "picotool"}, DefaultAddress: "0x10000000", DefaultBaud: 115200, FileExtensions: []string{".uf2", ".bin", ".elf"}, USBVIDs: []string{"2E8A"}, Notes: "Supports UF2 drag-drop to RP2350 drive or picotool."},

		// STM32
		{ID: "stm32-uart", Name: "STM32 (UART Bootloader — Built-in)", Family: "STM32", ChipArg: "stm32", Backends: []string{"builtin-stm32-uart", "stm32flash"}, DefaultAddress: "0x08000000", DefaultBaud: 115200, FileExtensions: []string{".bin", ".hex"}, USBVIDs: []string{"0483"}, Notes: "Built-in AN3155 8E1 UART bootloader. Pull BOOT0 high & reset into ROM bootloader."},
		{ID: "stm32-dfu", Name: "STM32 (USB DFU)", Family: "STM32", ChipArg: "stm32-dfu", Backends: []string{"dfu-util"}, DefaultAddress: "0x08000000", DefaultBaud: 115200, FileExtensions: []string{".bin", ".dfu"}, USBVIDs: []string{"0483"}, Notes: "Flashes via dfu-util (-a 0 -s 0x08000000:leave)."},
		{ID: "stm32-stlink", Name: "STM32 (ST-Link SWD)", Family: "STM32", ChipArg: "stm32-stlink", Backends: []string{"st-flash"}, DefaultAddress: "0x08000000", DefaultBaud: 115200, FileExtensions: []string{".bin", ".hex"}, USBVIDs: []string{"0483"}, Notes: "Requires stlink (st-flash) installed."},

		// Arduino AVR
		{ID: "arduino-uno", Name: "Arduino Uno / Nano (Optiboot)", Family: "Arduino AVR", ChipArg: "atmega328p", Backends: []string{"avrdude"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".hex"}, USBVIDs: []string{"2341", "2A03", "1A86"}, Notes: "Uses avrdude -c arduino -p atmega328p."},
		{ID: "arduino-nano-old", Name: "Arduino Nano (Old Bootloader)", Family: "Arduino AVR", ChipArg: "atmega328p", Backends: []string{"avrdude"}, DefaultAddress: "0x0", DefaultBaud: 57600, FileExtensions: []string{".hex"}, USBVIDs: []string{"1A86", "0403"}, Notes: "Uses avrdude at 57600 baud."},
		{ID: "arduino-mega", Name: "Arduino Mega 2560", Family: "Arduino AVR", ChipArg: "atmega2560", Backends: []string{"avrdude"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".hex"}, USBVIDs: []string{"2341", "2A03"}, Notes: "Uses avrdude -c wiring -p atmega2560."},
		{ID: "arduino-leonardo", Name: "Arduino Leonardo / Pro Micro", Family: "Arduino AVR", ChipArg: "atmega32u4", Backends: []string{"avrdude"}, DefaultAddress: "0x0", DefaultBaud: 57600, FileExtensions: []string{".hex"}, USBVIDs: []string{"2341", "1B4F"}, Notes: "Use 1200-baud touch to enter Caterina bootloader."},

		// SAMD / UF2 / Teensy
		{ID: "uf2-generic", Name: "UF2 Bootloader Board (Adafruit / nRF52 / CircuitPython)", Family: "UF2 / Misc", ChipArg: "uf2", Backends: []string{"builtin-uf2"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".uf2"}, USBVIDs: []string{"239A", "1915", "CAFE"}, Notes: "Works with any mounted UF2 bootloader volume containing INFO_UF2.TXT."},
		{ID: "samd-bossac", Name: "Arduino Zero / MKR / SAMD (bossac)", Family: "SAMD", ChipArg: "samd", Backends: []string{"bossac"}, DefaultAddress: "0x2000", DefaultBaud: 115200, FileExtensions: []string{".bin"}, USBVIDs: []string{"2341", "239A"}, Notes: "Use 1200-baud touch to enter BOSSA bootloader."},
		{ID: "teensy41", Name: "Teensy 4.1", Family: "Teensy", ChipArg: "TEENSY41", Backends: []string{"teensy_loader_cli"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".hex"}, USBVIDs: []string{"16C0"}, Notes: "Requires teensy_loader_cli."},
		{ID: "teensy40", Name: "Teensy 4.0", Family: "Teensy", ChipArg: "TEENSY40", Backends: []string{"teensy_loader_cli"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".hex"}, USBVIDs: []string{"16C0"}, Notes: "Requires teensy_loader_cli."},
		{ID: "teensy3x", Name: "Teensy 3.x / LC", Family: "Teensy", ChipArg: "TEENSY32", Backends: []string{"teensy_loader_cli"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".hex"}, USBVIDs: []string{"16C0"}, Notes: "Requires teensy_loader_cli."},

		// Custom
		{ID: "custom", Name: "Custom CLI Command", Family: "Custom", ChipArg: "", Backends: []string{"custom"}, DefaultAddress: "0x0", DefaultBaud: 115200, FileExtensions: []string{".bin", ".hex", ".uf2", ".elf"}, Notes: "Template supports {port}, {file}, {baud}, {address}."},
	}
}

func findBoard(id string) (BoardPreset, bool) {
	for _, b := range BoardPresets() {
		if b.ID == id {
			return b, true
		}
	}
	return BoardPreset{}, false
}
