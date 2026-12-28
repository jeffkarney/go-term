package config

const CurrentSchemaVersion = 2

// AppSettings holds all persisted application-wide and per-port settings.
type AppSettings struct {
	Version       int                      `json:"version"`
	Window        WindowSettings           `json:"window"`
	UI            UISettings               `json:"ui"`
	Defaults      PortProfile              `json:"defaults"`
	Ports         map[string]PortProfile   `json:"ports"`
	GlobalPackets []PacketPreset           `json:"globalPackets"`
	VirtualPorts  []VirtualPortConfig      `json:"virtualPorts"`
	Firmware      FirmwareConfig           `json:"firmware"`
	I2C           map[string]I2CBusProfile `json:"i2c"`
}

// FirmwareSegment stores an additional flash address + file entry.
type FirmwareSegment struct {
	Address  string `json:"address"`
	FilePath string `json:"filePath"`
}

// FirmwareConfig persists firmware uploader preferences across launches.
type FirmwareConfig struct {
	BoardID        string            `json:"boardId"`
	Backend        string            `json:"backend"`
	FilePath       string            `json:"filePath"`
	ExtraSegments  []FirmwareSegment `json:"extraSegments"`
	BaudRate       int               `json:"baudRate"`
	Address        string            `json:"address"`
	EraseFlash     bool              `json:"eraseFlash"`
	Verify         bool              `json:"verify"`
	Touch1200      bool              `json:"touch1200"`
	ReconnectAfter bool              `json:"reconnectAfter"`
	CustomCommand  string            `json:"customCommand"`
	ToolPaths      map[string]string `json:"toolPaths"`
}

// I2CBusProfile persists scan and talk preferences for an I2C bus.
type I2CBusProfile struct {
	ScanMode       string `json:"scanMode"`
	StartAddr      int    `json:"startAddr"`
	EndAddr        int    `json:"endAddr"`
	TargetAddr     int    `json:"targetAddr"`
	ForceSlave     bool   `json:"forceSlave"`
	TxFormat       string `json:"txFormat"`
	TxPayload      string `json:"txPayload"`
	ReadLen        int    `json:"readLen"`
	DumpStart      int    `json:"dumpStart"`
	DumpLen        int    `json:"dumpLen"`
	PollIntervalMs int    `json:"pollIntervalMs"`
}

// VirtualPortConfig stores a user-defined virtual serial port and its live target mapping.
type VirtualPortConfig struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	SymlinkPath    string `json:"symlinkPath"`
	TargetKey      string `json:"targetKey"`
	TargetName     string `json:"targetName"`
	AutoOpenTarget bool   `json:"autoOpenTarget"`
}

// WindowSettings stores main window geometry and state.
type WindowSettings struct {
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	X           int  `json:"x"`
	Y           int  `json:"y"`
	HasPosition bool `json:"hasPosition"`
	Maximized   bool `json:"maximized"`
}

// UISettings stores workspace layout, active view, and theme preferences.
type UISettings struct {
	Theme                string  `json:"theme"` // "system" | "dark" | "light"
	SidebarWidth         int     `json:"sidebarWidth"`
	SelectedPortKey      string  `json:"selectedPortKey"`
	SelectedResourceType string  `json:"selectedResourceType"` // "serial" | "i2c"
	SelectedI2CKey       string  `json:"selectedI2cKey"`
	ActiveView           string  `json:"activeView"` // "terminal" | "binary" | "charts" | "firmware"
	SplitView            bool    `json:"splitView"`
	SplitRatio           float64 `json:"splitRatio"`
	ShowSystemPorts      bool    `json:"showSystemPorts"`
	ShowDisplayI2C       bool    `json:"showDisplayI2c"`
	DemoPortEnabled      bool    `json:"demoPortEnabled"`
	PortFilter           string  `json:"portFilter"`
}

// PortProfile stores all remembered preferences for a specific serial device.
type PortProfile struct {
	Serial   SerialConfig   `json:"serial"`
	Terminal TerminalConfig `json:"terminal"`
	Binary   BinaryConfig   `json:"binary"`
	Chart    ChartConfig    `json:"chart"`
}

// SerialConfig stores serial port framing and line-control parameters.
type SerialConfig struct {
	BaudRate       int    `json:"baudRate"`
	CustomBaudRate int    `json:"customBaudRate"`
	DataBits       int    `json:"dataBits"`
	Parity         string `json:"parity"`      // "none" | "odd" | "even" | "mark" | "space"
	StopBits       string `json:"stopBits"`    // "1" | "1.5" | "2"
	FlowControl    string `json:"flowControl"` // "none" | "rtscts" | "xonxoff"
	DTR            bool   `json:"dtr"`
	RTS            bool   `json:"rts"`
	AutoReconnect  bool   `json:"autoReconnect"`
}

// TerminalConfig stores text terminal presentation and composer settings.
type TerminalConfig struct {
	LineEnding       string   `json:"lineEnding"` // "lf" | "crlf" | "cr" | "none"
	LocalEcho        bool     `json:"localEcho"`
	ShowTimestamps   bool     `json:"showTimestamps"`
	TimestampMode    string   `json:"timestampMode"` // "wall" | "delta"
	WordWrap         bool     `json:"wordWrap"`
	AutoScroll       bool     `json:"autoScroll"`
	ANSIColors       bool     `json:"ansiColors"`
	ShowControlChars bool     `json:"showControlChars"`
	RawKeyMode       bool     `json:"rawKeyMode"`
	DirectTyping     bool     `json:"directTyping"`
	FontSize         int      `json:"fontSize"`
	MaxLines         int      `json:"maxLines"`
	CommandHistory   []string `json:"commandHistory"`
	RepeatEnabled    bool     `json:"repeatEnabled"`
	RepeatIntervalMs int      `json:"repeatIntervalMs"`
}

// BinaryConfig stores hex viewer, packet framing, and transmit builder preferences.
type BinaryConfig struct {
	BytesPerRow       int            `json:"bytesPerRow"` // 8 | 16 | 32
	FrameMode         string         `json:"frameMode"`   // "stream" | "timeout" | "delimiter"
	FrameTimeoutMs    int            `json:"frameTimeoutMs"`
	FrameDelimiterHex string         `json:"frameDelimiterHex"`
	TxFormat          string         `json:"txFormat"`     // "hex" | "dec" | "bin" | "escape"
	ChecksumMode      string         `json:"checksumMode"` // "none" | "sum8" | "xor8" | "crc8" | "crc16_modbus" | "crc16_ccitt" | "crc32"
	Packets           []PacketPreset `json:"packets"`
}

// ChartConfig stores real-time parser and graphing preferences.
type ChartConfig struct {
	Enabled          bool              `json:"enabled"`
	ParserFormat     string            `json:"parserFormat"` // "auto" | "csv" | "tsv" | "semicolon" | "pipe" | "whitespace" | "custom" | "json" | "kv"
	CustomDelimiter  string            `json:"customDelimiter"`
	LinePrefixFilter string            `json:"linePrefixFilter"`
	HasHeader        bool              `json:"hasHeader"`
	CustomHeaders    []string          `json:"customHeaders"`
	ChartType        string            `json:"chartType"`  // "line" | "area" | "scatter" | "bar"
	LayoutMode       string            `json:"layoutMode"` // "overlay" | "stacked"
	XAxisField       string            `json:"xAxisField"` // "" = sample index, "__time__" = timestamp, or field name
	WindowSize       int               `json:"windowSize"` // 0 = all
	HiddenSeries     []string          `json:"hiddenSeries"`
	SeriesColors     map[string]string `json:"seriesColors"`
	ShowGrid         bool              `json:"showGrid"`
	ShowPoints       bool              `json:"showPoints"`
	AutoScaleY       bool              `json:"autoScaleY"`
}

// PacketPreset stores a reusable binary transmit packet definition.
type PacketPreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Format       string `json:"format"`
	Payload      string `json:"payload"`
	ChecksumMode string `json:"checksumMode"`
	Description  string `json:"description"`
}

// DefaultAppSettings returns clean initial settings for go-term.
func DefaultAppSettings() AppSettings {
	return AppSettings{
		Version: CurrentSchemaVersion,
		Window: WindowSettings{
			Width:       1360,
			Height:      840,
			HasPosition: false,
			Maximized:   false,
		},
		UI: UISettings{
			Theme:                "system",
			SidebarWidth:         320,
			SelectedPortKey:      "",
			SelectedResourceType: "serial",
			SelectedI2CKey:       "",
			ActiveView:           "terminal",
			SplitView:            false,
			SplitRatio:           0.52,
			ShowSystemPorts:      true,
			ShowDisplayI2C:       false,
			DemoPortEnabled:      false,
			PortFilter:           "",
		},
		Defaults:      DefaultPortProfile(),
		Ports:         make(map[string]PortProfile),
		GlobalPackets: []PacketPreset{},
		VirtualPorts:  []VirtualPortConfig{},
		Firmware: FirmwareConfig{
			BoardID:        "esp-auto",
			Backend:        "esptool",
			ExtraSegments:  []FirmwareSegment{},
			BaudRate:       460800,
			Address:        "0x0",
			Verify:         true,
			ReconnectAfter: true,
			ToolPaths:      make(map[string]string),
		},
		I2C: make(map[string]I2CBusProfile),
	}
}

// DefaultPortProfile returns default per-port serial, terminal, binary, and chart settings.
func DefaultPortProfile() PortProfile {
	return PortProfile{
		Serial: SerialConfig{
			BaudRate:       115200,
			CustomBaudRate: 0,
			DataBits:       8,
			Parity:         "none",
			StopBits:       "1",
			FlowControl:    "none",
			DTR:            true,
			RTS:            true,
			AutoReconnect:  false,
		},
		Terminal: TerminalConfig{
			LineEnding:       "lf",
			LocalEcho:        false,
			ShowTimestamps:   false,
			TimestampMode:    "wall",
			WordWrap:         false,
			AutoScroll:       true,
			ANSIColors:       true,
			ShowControlChars: false,
			RawKeyMode:       false,
			DirectTyping:     true,
			FontSize:         13,
			MaxLines:         10000,
			CommandHistory:   []string{},
			RepeatEnabled:    false,
			RepeatIntervalMs: 1000,
		},
		Binary: BinaryConfig{
			BytesPerRow:       16,
			FrameMode:         "stream",
			FrameTimeoutMs:    25,
			FrameDelimiterHex: "0A",
			TxFormat:          "hex",
			ChecksumMode:      "none",
			Packets:           []PacketPreset{},
		},
		Chart: ChartConfig{
			Enabled:          true,
			ParserFormat:     "auto",
			CustomDelimiter:  "",
			LinePrefixFilter: "",
			HasHeader:        true,
			CustomHeaders:    []string{},
			ChartType:        "line",
			LayoutMode:       "overlay",
			XAxisField:       "",
			WindowSize:       500,
			HiddenSeries:     []string{},
			SeriesColors:     make(map[string]string),
			ShowGrid:         true,
			ShowPoints:       false,
			AutoScaleY:       true,
		},
	}
}

// Normalize repairs zero/invalid fields without overwriting valid persisted settings.
func (s *AppSettings) Normalize() {
	if s.Version <= 0 {
		s.Version = CurrentSchemaVersion
	}
	if s.Window.Width < 960 {
		s.Window.Width = 1360
	}
	if s.Window.Height < 620 {
		s.Window.Height = 840
	}
	switch s.UI.Theme {
	case "system", "dark", "light":
	default:
		s.UI.Theme = "system"
	}
	if s.UI.SidebarWidth < 220 {
		s.UI.SidebarWidth = 310
	} else if s.UI.SidebarWidth > 640 {
		s.UI.SidebarWidth = 640
	}
	switch s.UI.ActiveView {
	case "terminal", "binary", "charts", "firmware":
	default:
		s.UI.ActiveView = "terminal"
	}
	switch s.UI.SelectedResourceType {
	case "serial", "i2c":
	default:
		s.UI.SelectedResourceType = "serial"
	}
	if s.UI.SplitRatio < 0.2 || s.UI.SplitRatio > 0.8 {
		s.UI.SplitRatio = 0.52
	}
	s.Defaults.Normalize()
	if s.Ports == nil {
		s.Ports = make(map[string]PortProfile)
	}
	for k, p := range s.Ports {
		p.Normalize()
		s.Ports[k] = p
	}
	if s.GlobalPackets == nil {
		s.GlobalPackets = []PacketPreset{}
	}
	if s.VirtualPorts == nil {
		s.VirtualPorts = []VirtualPortConfig{}
	}
	if s.Firmware.BoardID == "" {
		s.Firmware.BoardID = "esp-auto"
	}
	if s.Firmware.ExtraSegments == nil {
		s.Firmware.ExtraSegments = []FirmwareSegment{}
	}
	if s.Firmware.ToolPaths == nil {
		s.Firmware.ToolPaths = make(map[string]string)
	}
	if s.I2C == nil {
		s.I2C = make(map[string]I2CBusProfile)
	}
}

// Normalize repairs zero/invalid fields in a PortProfile.
func (p *PortProfile) Normalize() {
	if p.Serial.BaudRate <= 0 && p.Serial.CustomBaudRate <= 0 {
		p.Serial.BaudRate = 115200
	}
	if p.Serial.DataBits < 5 || p.Serial.DataBits > 8 {
		p.Serial.DataBits = 8
	}
	switch p.Serial.Parity {
	case "none", "odd", "even", "mark", "space":
	default:
		p.Serial.Parity = "none"
	}
	switch p.Serial.StopBits {
	case "1", "1.5", "2":
	default:
		p.Serial.StopBits = "1"
	}
	switch p.Serial.FlowControl {
	case "none", "rtscts", "xonxoff":
	default:
		p.Serial.FlowControl = "none"
	}

	switch p.Terminal.LineEnding {
	case "lf", "crlf", "cr", "none":
	default:
		p.Terminal.LineEnding = "lf"
	}
	switch p.Terminal.TimestampMode {
	case "wall", "delta":
	default:
		p.Terminal.TimestampMode = "wall"
	}
	if p.Terminal.FontSize < 9 || p.Terminal.FontSize > 28 {
		p.Terminal.FontSize = 13
	}
	if p.Terminal.MaxLines < 100 || p.Terminal.MaxLines > 200000 {
		p.Terminal.MaxLines = 10000
	}
	if p.Terminal.CommandHistory == nil {
		p.Terminal.CommandHistory = []string{}
	}
	if len(p.Terminal.CommandHistory) > 200 {
		p.Terminal.CommandHistory = p.Terminal.CommandHistory[len(p.Terminal.CommandHistory)-200:]
	}
	if p.Terminal.RepeatIntervalMs < 20 {
		p.Terminal.RepeatIntervalMs = 1000
	}

	switch p.Binary.BytesPerRow {
	case 8, 16, 32:
	default:
		p.Binary.BytesPerRow = 16
	}
	switch p.Binary.FrameMode {
	case "stream", "timeout", "delimiter":
	default:
		p.Binary.FrameMode = "stream"
	}
	if p.Binary.FrameTimeoutMs < 5 || p.Binary.FrameTimeoutMs > 5000 {
		p.Binary.FrameTimeoutMs = 25
	}
	if p.Binary.FrameDelimiterHex == "" {
		p.Binary.FrameDelimiterHex = "0A"
	}
	switch p.Binary.TxFormat {
	case "hex", "dec", "bin", "escape":
	default:
		p.Binary.TxFormat = "hex"
	}
	switch p.Binary.ChecksumMode {
	case "none", "sum8", "xor8", "crc8", "crc16_modbus", "crc16_ccitt", "crc32":
	default:
		p.Binary.ChecksumMode = "none"
	}
	if p.Binary.Packets == nil {
		p.Binary.Packets = []PacketPreset{}
	}

	switch p.Chart.ParserFormat {
	case "auto", "csv", "tsv", "semicolon", "pipe", "whitespace", "custom", "json", "kv":
	default:
		p.Chart.ParserFormat = "auto"
	}
	if p.Chart.CustomHeaders == nil {
		p.Chart.CustomHeaders = []string{}
	}
	switch p.Chart.ChartType {
	case "line", "area", "scatter", "bar":
	default:
		p.Chart.ChartType = "line"
	}
	switch p.Chart.LayoutMode {
	case "overlay", "stacked":
	default:
		p.Chart.LayoutMode = "overlay"
	}
	if p.Chart.WindowSize < 0 {
		p.Chart.WindowSize = 500
	}
	if p.Chart.HiddenSeries == nil {
		p.Chart.HiddenSeries = []string{}
	}
	if p.Chart.SeriesColors == nil {
		p.Chart.SeriesColors = make(map[string]string)
	}
}

// Clone returns a deep copy of AppSettings.
func (s AppSettings) Clone() AppSettings {
	out := s
	out.Defaults = s.Defaults.Clone()
	out.Ports = make(map[string]PortProfile, len(s.Ports))
	for k, v := range s.Ports {
		out.Ports[k] = v.Clone()
	}
	out.GlobalPackets = append([]PacketPreset{}, s.GlobalPackets...)
	out.VirtualPorts = append([]VirtualPortConfig{}, s.VirtualPorts...)
	out.Firmware.ExtraSegments = append([]FirmwareSegment{}, s.Firmware.ExtraSegments...)
	out.Firmware.ToolPaths = make(map[string]string, len(s.Firmware.ToolPaths))
	for k, v := range s.Firmware.ToolPaths {
		out.Firmware.ToolPaths[k] = v
	}
	out.I2C = make(map[string]I2CBusProfile, len(s.I2C))
	for k, v := range s.I2C {
		out.I2C[k] = v
	}
	return out
}

// Clone returns a deep copy of PortProfile.
func (p PortProfile) Clone() PortProfile {
	out := p
	out.Terminal.CommandHistory = append([]string{}, p.Terminal.CommandHistory...)
	out.Binary.Packets = append([]PacketPreset{}, p.Binary.Packets...)
	out.Chart.CustomHeaders = append([]string{}, p.Chart.CustomHeaders...)
	out.Chart.HiddenSeries = append([]string{}, p.Chart.HiddenSeries...)
	out.Chart.SeriesColors = make(map[string]string, len(p.Chart.SeriesColors))
	for k, v := range p.Chart.SeriesColors {
		out.Chart.SeriesColors[k] = v
	}
	return out
}
