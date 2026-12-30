# go-term

Cross-platform Go serial port & hardware workbench built with [Wails v2](https://wails.io/) (Go backend + native OS WebView: WebKitGTK 4.1 on Linux, WKWebView on macOS, WebView2 on Windows).

## Features

- **Device Sidebar (Left Column)**
  - Lists **USB Serial Ports** (natural sort with hot-plug updates, device/manufacturer/interface names, `VID:PID`, serial number, USB path, and driver chips), **Virtual Serial Ports**, toggleable **System Serial Ports**, and **I2C Interfaces** (with toggleable **Display/DDC I2C** buses).
  - Resizable width persisted across launches, live search filter, connection LEDs, RX/TX activity pulse dots, and an opt-in **Demo Port** button (enables both `DEMO://telemetry` serial simulator and `DEMO://i2c-0` I2C simulator).

- **Virtual Serial Ports (`internal/vport`)**
  - Create dynamic virtual serial ports directly from the sidebar (`+ Virtual`). On Linux & macOS, allocates a real raw OS PTY (`/dev/pts/N` or `/dev/ttysNNN`) with optional symlink path so external tools can connect seamlessly; Windows supports full in-app virtual routing & chaining.
  - **Live Dynamic Remapping**: Re-map any virtual port to any physical, demo, or other virtual serial port at any time — without closing the PTY or disconnecting attached clients.
  - **Multi-Mapping (Fan-Out / Fan-In)**: Map multiple virtual ports to the same target port (`1 → N` RX broadcast and `N → 1` TX fan-in).
  - **Chaining & Peer Mode**: Chain virtual ports (`V2 → V1 → /dev/ttyUSB0`) with cycle detection (`A → B → A` rejected), or map `V2 → V1` where `V1` is unmapped for a live null-modem peer pair.

- **Serial Settings Toolbar (Top)**
  - Connect/Disconnect (`Ctrl+Shift+C`), Baud Rate (`300`–`2000000` + custom inline baud), Data Bits (`5`–`8`), Parity, Stop Bits (`1`/`1.5`/`2`), Flow Control (`None`/`RTS/CTS`/`XON/XOFF`), DTR/RTS toggles, Break pulse, CTS/DSR/DCD/RI LEDs, Auto-reconnect, and live RX/TX counters & rates.
  - Displays a compact **Virtual Route** bar when a virtual port is selected.
  - Accessible view tabs (**Terminal**, **Binary / Hex**, **Charts**, **Firmware**) plus **Split View** (Terminal stacked above live Charts).

- **Text Terminal Emulator (Default)**
  - **Direct Terminal Typing (on by default)**: Click inside the terminal output to type directly like a terminal emulator — blinking block cursor, `Typing live` indicator pill, inline local echo, paste support, smart `Ctrl+C` (copies when text is selected, otherwise sends `0x03`), `Enter` / `Backspace` / `Tab` / `Escape` / Arrows / `Home` / `End` / `Delete` / `PageUp` / `PageDown`, `Ctrl+A..Z`, `\b`, bare `\r` line overwrite, and ANSI clear-screen / clear-to-EOL sequences.
  - Also keeps the bottom TX composer bar (persisted Up/Down command history, line endings, and periodic repeat transmit).
  - ANSI SGR colors (standard, bright, 256-color, truecolor), Wall/Delta timestamps, word wrap, auto-scroll with Jump to Latest, control-char glyphs, font size `A-`/`A+`, search (`Ctrl+F`), copy, save log, and clear (`Ctrl+L`).

- **Binary / Hex Inspector**
  - `8`/`16`/`32` B/row hex + ASCII view with framing modes (`Stream`, `Gap Timeout`, `Delimiter Hex`), click/drag multi-type byte inspector (`u8`/`i8`/`u16`/`u32`/`f32`/`f64` LE & BE, binary bits, CRCs), TX builder (`Hex`/`Dec`/`Bin`/`Escaped ASCII`) with live preview and checksum appending (`Sum8`, `XOR8`, `CRC-8`, `CRC-16/Modbus`, `CRC-16/CCITT`, `CRC-32 IEEE`), `.bin` send/export, and persistent inline-named packet presets.

- **Real-Time Charts & Graphs**
  - Streaming backend parser with retroactive re-parse for **Auto**, **CSV**, **TSV**, **Semicolon**, **Pipe**, **Whitespace**, **Custom Delimiter**, **JSON / NDJSON**, and **Key=Value** streams.
  - HiDPI Canvas plots (`Line`, `Area`, `Scatter`, `Bar`), `Overlay` vs `Stacked` layouts, selectable X-axis, min/max decimation, wheel zoom, drag pan, double-click reset, crosshair HUD, per-series visibility/color pickers/stats, data table peek, and `CSV` / `JSONL` / `PNG` export.

- **Firmware Uploader (`internal/firmware`)**
  - Built-in board presets for **ESP32 / ESP32-S2 / S3 / C3 / C6 / H2 / ESP8266** (`esptool` — auto-detects v5 kebab-case vs v4 snake_case, multi-segment images, erase-all, chip-id), **Raspberry Pi Pico (RP2040) & Pico 2 (RP2350)** (built-in UF2 flasher + 1200-baud touch + `picotool`), **STM32** (built-in pure-Go **AN3155 UART bootloader** with `.bin`/`.hex`, verify, mass erase, Go; plus `dfu-util`, `stm32flash`, `st-flash`), **Arduino AVR** (`avrdude`), **SAMD / Adafruit / nRF52 / UF2** (`bossac` & built-in UF2), **Teensy** (`teensy_loader_cli`), and **Custom CLI** templates.
  - Auto-disconnects the active serial terminal before flashing and optionally reconnects afterward. Live progress bar, cancellation, chip detection, erase, and scrollable console output.

- **I2C Interface Discovery, Scanning & Device I/O (`internal/i2c`)**
  - Discovers Linux `/sys/bus/i2c/devices/i2c-*` adapters (classified as `usb`, `platform`, `smbus`, or `display`), kernel-bound child devices, USB VID/PID metadata, and `/dev/i2c-N` access readiness.
  - Built-in **I2C Access & Kernel Module Setup** dialog (prompts before elevating via PolicyKit `pkexec`): loads `i2c-dev` (`modprobe i2c-dev`) and installs the `70-go-term-i2c.rules` udev rule (numbered `70-*` so `TAG+="uaccess"` runs before `73-seat-late.rules`). On NixOS or read-only `/etc/udev/rules.d`, applies a runtime rule under `/run/udev/rules.d` immediately and shows a copyable `configuration.nix` snippet.
  - Safe bus scanner (`Auto`, `Quick Write`, `Read Byte`) displaying an interactive **16×8 7-bit address matrix** (`0x00`–`0x7F`) with kernel-claimed `UU` badges and common chip candidates.
  - Full device communication: **Write**, **Read**, repeated-start **Write → Read** (`I2C_RDWR`), periodic polling, **Dump Registers** (16-column Hex+ASCII table), and timestamped transaction log with export.
  - Includes a virtual **Demo I2C Bus** (`DEMO://i2c-0`, enabled with **Demo Port**) simulating SSD1306 (`0x3C`), writable AT24C32 EEPROM (`0x50`), live DS3231 RTC (`0x68`), and BME280 (`0x76`, chip ID `0x60` at `0xD0`).

- **Persistent Settings**
  - Atomically stored via `os.UserConfigDir()` (`~/.config/go-term/settings.json` on Linux, `~/Library/Application Support/go-term/settings.json` on macOS, `%AppData%\go-term\settings.json` on Windows).
  - Remembers window geometry/state, theme (`System`/`Dark`/`Light`), layout, selected device, virtual serial ports & mappings, firmware uploader config, I2C per-bus settings, and per-port serial/terminal/binary/chart profiles.

## Building & Development

### NixOS / Nix (Recommended)

```sh
nix develop              # Default dev shell (go, wails, nodejs, gtk3, webkitgtk_4_1)
nix develop .#flashers   # Optional shell adding esptool, picotool, stm32flash, dfu-util, avrdude, bossa, stlink, teensy-loader-cli
make dev                 # Run live development app
make build               # Build production binary -> build/bin/go-term
make test                # Run Go and frontend tests
```

### Linux

Requires Go, Node.js, Wails CLI v2, `pkg-config`, GTK 3, and WebKitGTK 4.1 development headers:

```sh
wails build -tags webkit2_41
```

#### I2C Permissions (Linux)

When an I2C bus reports missing `/dev/i2c-*` or permission denied, click **Setup I2C Access…** (or **Permissions…**) in the I2C view to review the exact actions and authorize them via PolicyKit (`pkexec`).

To configure manually on standard Linux distributions using the bundled rule ([`packaging/udev/70-go-term-i2c.rules`](packaging/udev/70-go-term-i2c.rules)):

```sh
sudo install -Dm644 packaging/udev/70-go-term-i2c.rules /etc/udev/rules.d/70-go-term-i2c.rules
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=i2c-dev
echo i2c-dev | sudo tee /etc/modules-load.d/go-term-i2c.conf   # optional: load at boot
sudo modprobe i2c-dev
```

On **NixOS**, `/etc/udev/rules.d` is managed declaratively (so the in-app setup installs a temporary rule under `/run/udev/rules.d` until reboot). For permanent access, add to `configuration.nix`:

```nix
hardware.i2c.enable = true;
users.users.<your-user>.extraGroups = [ "i2c" ];
```

### macOS & Windows

```sh
wails build
```

## Keyboard Shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl+Shift+C` | Connect / Disconnect selected port |
| `Ctrl+F` | Search terminal output |
| `Ctrl+L` | Clear active terminal or chart view |
| `Ctrl+1` / `2` / `3` / `4` | Switch to Terminal / Binary / Charts / Firmware |
| `Up` / `Down` | Navigate command history (TX composer) or send arrows (direct terminal) |
| `Ctrl+C` (in terminal) | Copy selected text, or send `0x03` (`^C`) when nothing is selected |

## Virtual Demo Port Commands (`DEMO://telemetry`)

- `help` — List simulator commands
- `mode csv|json|tsv|kv|binary|ansi` — Switch telemetry output format
- `rate <ms>` — Set emission interval (`50`–`5000` ms)
- `pause` / `resume` — Pause or resume telemetry
