# go-term

Cross-platform Go serial port GUI built with Wails v2.

## Planned Capabilities

- Left-hand serial port list with known device names, manufacturers, interfaces, and USB identifiers (`VID:PID`, serial number, USB path, driver)
- Configurable serial toolbar (baud rate including custom values, data bits, parity, stop bits, flow control, DTR/RTS, Break, modem status LEDs, auto-reconnect)
- Standard text terminal (default) with ANSI colors, timestamps, line endings, local echo, command history, repeat transmit, search, and log export
- Binary / hex inspector with framing modes, multi-type byte decoding, checksums (Sum8, XOR8, CRC-8, CRC-16/Modbus, CRC-16/CCITT, CRC-32), and saved packet presets
- Real-time charts & graphs for CSV, TSV, semicolon/pipe/whitespace/custom-delimited data, JSON/NDJSON, and key=value streams
- Persistent settings (window state, layout, theme, and per-port serial/terminal/binary/chart profiles)

## Development

```sh
nix develop
make dev
```
