# go-term

Cross-platform Go serial port GUI built with [Wails v2](https://wails.io/) (Go backend + native OS WebView: WebKitGTK 4.1 on Linux, WKWebView on macOS, WebView2 on Windows).

## Features

- **Serial Port Sidebar (Left Column)**
  - Lists available USB serial ports (sorted naturally) and toggleable system serial ports, with live hot-plug refresh and search filtering.
  - Displays known device names, manufacturers, and USB interface labels (enriched via Linux sysfs, `/dev/serial/by-id`, and an embedded USB VID/PID database merged with system `usb.ids` when available).
  - Shows USB identifier chips (`VID:PID`, serial number, USB path, kernel driver), connection status LEDs, and RX/TX activity pulse dots.
  - Drag-resizable width persisted across launches, plus an opt-in **Demo Port** (`DEMO://telemetry`) for testing without hardware.

- **Serial Settings Toolbar (Top)**
  - Live port selection controls: Connect/Disconnect, Baud Rate (`300`–`2000000` plus custom inline baud rate), Data Bits (`5`/`6`/`7`/`8`), Parity (`None`/`Odd`/`Even`/`Mark`/`Space`), Stop Bits (`1`/`1.5`/`2`), and Flow Control (`None`/`RTS/CTS`/`XON/XOFF`).
  - Modem control toggles (**DTR**, **RTS**), **Break** pulse button, live input status LEDs (**CTS**, **DSR**, **DCD**, **RI**), **Auto-reconnect**, RX/TX byte counters & live throughput (`B/s` / `KB/s`).
  - Supports multiple simultaneously open sessions; switching ports in the sidebar does not close active connections.
  - Accessible view tabs (**Terminal**, **Binary / Hex**, **Charts**) plus **Split View** (Terminal stacked above live Charts).

- **Standard Text Terminal (Default)**
  - ANSI SGR color rendering (standard, bright, 256-color, and truecolor) with safe DOM text rendering.
  - Configurable timestamps (Off / Wall clock / Delta), Local Echo, Word Wrap, Auto-scroll with "Jump to Latest", Control Character glyphs, Raw Key Mode, font size `A-`/`A+`, search (`Ctrl+F`), copy, save log, and clear (`Ctrl+L`).
  - Bottom transmit composer with persisted Up/Down command history, line endings (`LF`, `CRLF`, `CR`, `None`), and periodic repeat transmit.

- **Binary / Hex Inspector**
  - Side-by-side offset/timestamp, hex bytes, and ASCII view with selectable columns (`8`/`16`/`32` B/row) and framing modes (`Continuous Stream`, `Gap Timeout`, `Delimiter Hex`).
  - Click/drag byte selection populates a live **Byte Inspector** (`u8`, `i8`, `u16`/`i16` LE & BE, `u32`/`i32` LE & BE, `f32`/`f64` LE & BE, binary bits, `Sum8`, `XOR8`, `CRC-16/Modbus`, `CRC-32`).
  - Binary transmit builder supporting `Hex`, `Decimal`, `Binary`, and `Escaped ASCII` with live wire preview, optional appended checksum (`Sum8`, `XOR8`, `CRC-8`, `CRC-16/Modbus`, `CRC-16/CCITT`, `CRC-32 IEEE`), raw `.bin` file send/export, and persistent inline-named **Packet Presets**.

- **Real-Time Charts & Graphs**
  - Stateful backend streaming parser accumulates data even while viewing the Terminal or Binary tab and retroactively re-parses buffered RX data when parser settings change.
  - Supported formats: **Auto Detect**, **CSV (`,`)**, **TSV**, **Semicolon (`;`)**, **Pipe (`|`)**, **Whitespace**, **Custom Delimiter**, **JSON / NDJSON** (recursive flattening & arrays), and **Key=Value** (with optional unit stripping). Includes optional line prefix filter and smart header detection (skipping non-numeric timestamp/label columns).
  - HiDPI HTML5 Canvas plots: **Line**, **Area**, **Scatter (XY)**, and **Bar** charts in **Overlay** or **Stacked Subplots** layout, selectable X-axis (Sample #, Time, or any numeric field), rolling window sizes, min/max decimation for high-FPS rendering, mouse-wheel zoom, click-drag pan, double-click reset, hover crosshair HUD, pause/resume, per-series visibility and color pickers, live stats (`last`, `min`, `max`, `avg`, `σ`), collapsible data table preview, and `CSV` / `JSONL` / `PNG` export.

- **Persistent Settings**
  - Atomically stored via `os.UserConfigDir()` at:
    - Linux: `~/.config/go-term/settings.json`
    - macOS: `~/Library/Application Support/go-term/settings.json`
    - Windows: `%AppData%\go-term\settings.json`
  - Remembers window size/position/maximized state, theme (`System`/`Dark`/`Light`), sidebar width, selected port, active view, split view & ratio, filter, and per-port serial, terminal, binary, and chart profiles (keyed stably by USB `VID:PID:serial:interface` when available).

## Architecture

- `main.go`, `app.go`: Wails v2 entrypoint, lifecycle persistence, native file dialogs, hot-plug port watcher, and frontend bindings.
- `internal/serialport/`: Cross-platform enumeration (`go.bug.st/serial/enumerator`), Linux sysfs & `/dev/serial/by-id` enrichment, and embedded/system USB ID lookup.
- `internal/config/`: Thread-safe atomic JSON settings store with backwards-compatible default merging and per-port profiles.
- `internal/parser/`: Streaming delimited/JSON/KV parser with ANSI stripping and binary payload/checksum codecs.
- `internal/session/`: Concurrent multi-port session manager with event batching, flow control, auto-reconnect, modem polling, and history snapshots.
- `internal/simulator/`: Interactive virtual `DEMO://telemetry` port.
- `frontend/`: Minimal Vite + TypeScript + modern CSS + HTML5 Canvas UI (zero heavy runtime frameworks).

## Building & Development

### NixOS / Nix (Recommended)

```sh
nix develop
make dev     # Run live development app
make build   # Build production binary -> build/bin/go-term
make test    # Run Go and frontend tests
```

### Linux

Requires Go, Node.js, Wails CLI v2, `pkg-config`, GTK 3, and WebKitGTK 4.1 development headers:

```sh
wails build -tags webkit2_41
```

### macOS & Windows

Requires Go, Node.js, and Wails CLI v2 (plus WebView2 runtime on Windows):

```sh
wails build
```

## Keyboard Shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl+Shift+C` | Connect / Disconnect selected port |
| `Ctrl+F` | Search terminal output |
| `Ctrl+L` | Clear active terminal or chart view |
| `Ctrl+1` / `Ctrl+2` / `Ctrl+3` | Switch to Terminal / Binary / Charts |
| `Up` / `Down` | Navigate terminal command history |

## Virtual Demo Port (`DEMO://telemetry`)

Click **Demo Port** in the bottom-left footer to enable an interactive simulated port without attaching hardware. Supported commands:

- `help` — List simulator commands
- `mode csv|json|tsv|kv|binary|ansi` — Switch output format
- `rate <ms>` — Set emission interval (`50`–`5000` ms)
- `pause` / `resume` — Pause or resume telemetry
