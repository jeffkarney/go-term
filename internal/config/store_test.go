package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStoreMissingFileLoadsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	st, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != CurrentSchemaVersion || s.Window.Width != 1360 || s.Defaults.Serial.BaudRate != 115200 {
		t.Fatalf("unexpected defaults: %+v", s)
	}
	if !s.Defaults.Serial.DTR || !s.Defaults.Terminal.AutoScroll || !s.Defaults.Chart.ShowGrid {
		t.Fatalf("expected boolean defaults to be true: %+v", s.Defaults)
	}
}

func TestStoreSaveAndReloadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}

	s := DefaultAppSettings()
	s.Window = WindowSettings{Width: 1600, Height: 950, X: 120, Y: 80, HasPosition: true, Maximized: true}
	s.UI.Theme = "dark"
	s.UI.SidebarWidth = 380
	s.UI.SelectedPortKey = "usb:0483:5741:07D09415:1.0"
	s.UI.ActiveView = "charts"
	s.UI.SplitView = true
	s.UI.SplitRatio = 0.6
	s.UI.DemoPortEnabled = true

	p := DefaultPortProfile()
	p.Serial.BaudRate = 921600
	p.Serial.Parity = "even"
	p.Serial.StopBits = "2"
	p.Serial.FlowControl = "rtscts"
	p.Serial.DTR = false
	p.Terminal.LineEnding = "crlf"
	p.Terminal.CommandHistory = []string{"help", "mode json"}
	p.Binary.BytesPerRow = 32
	p.Binary.Packets = []PacketPreset{{ID: "p1", Name: "Ping", Format: "hex", Payload: "AA 55 01", ChecksumMode: "crc16_modbus"}}
	p.Chart.ParserFormat = "custom"
	p.Chart.CustomDelimiter = "::"
	p.Chart.SeriesColors["temp_c"] = "#ff6b6b"
	s.Ports[s.UI.SelectedPortKey] = p

	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}

	st2, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := st2.Load()
	if err != nil {
		t.Fatal(err)
	}

	if loaded.Window != s.Window {
		t.Fatalf("window mismatch: got %+v want %+v", loaded.Window, s.Window)
	}
	if loaded.UI != s.UI {
		t.Fatalf("ui mismatch: got %+v want %+v", loaded.UI, s.UI)
	}
	lp := st2.GetPortProfile(s.UI.SelectedPortKey)
	if lp.Serial.BaudRate != 921600 || lp.Serial.Parity != "even" || lp.Serial.DTR != false {
		t.Fatalf("serial profile mismatch: %+v", lp.Serial)
	}
	if lp.Terminal.LineEnding != "crlf" || len(lp.Terminal.CommandHistory) != 2 {
		t.Fatalf("terminal profile mismatch: %+v", lp.Terminal)
	}
	if lp.Binary.BytesPerRow != 32 || len(lp.Binary.Packets) != 1 {
		t.Fatalf("binary profile mismatch: %+v", lp.Binary)
	}
	if lp.Chart.CustomDelimiter != "::" || lp.Chart.SeriesColors["temp_c"] != "#ff6b6b" {
		t.Fatalf("chart profile mismatch: %+v", lp.Chart)
	}

	// Unknown port key falls back to defaults.
	fallback := st2.GetPortProfile("port:/dev/nonexistent")
	if fallback.Serial.BaudRate != 115200 {
		t.Fatalf("expected fallback default baud 115200, got %d", fallback.Serial.BaudRate)
	}
}

func TestStorePartialJSONBackwardsCompat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	partial := `{
  "ui": { "theme": "light" },
  "ports": {
    "usb:10c4:ea71:abc:1.0": {
      "serial": { "baudRate": 57600 }
    }
  }
}`
	if err := os.WriteFile(path, []byte(partial), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.UI.Theme != "light" || s.UI.SidebarWidth != 310 {
		t.Fatalf("unexpected UI merge: %+v", s.UI)
	}
	p := st.GetPortProfile("usb:10c4:ea71:abc:1.0")
	if p.Serial.BaudRate != 57600 || p.Serial.DataBits != 8 || !p.Serial.DTR || !p.Terminal.AutoScroll || !p.Chart.ShowGrid {
		t.Fatalf("unexpected partial port merge: %+v", p)
	}
}

func TestStoreConcurrentUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := fmt.Sprintf("port:COM%d", idx+1)
			p := DefaultPortProfile()
			p.Serial.BaudRate = 9600 + idx*100
			if err := st.SavePortProfile(key, p); err != nil {
				t.Errorf("SavePortProfile(%s) failed: %v", key, err)
			}
		}(i)
	}
	wg.Wait()

	st2, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := st2.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Ports) != 16 {
		t.Fatalf("expected 16 ports saved, got %d", len(loaded.Ports))
	}
}

func TestStoreMigrateV1ToV2EnablesDirectTyping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	v1 := `{
  "version": 1,
  "defaults": { "terminal": { "rawKeyMode": false } },
  "ports": {
    "usb:10c4:ea71:abc:1.0": {
      "terminal": { "lineEnding": "crlf", "rawKeyMode": false }
    }
  }
}`
	if err := os.WriteFile(path, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != CurrentSchemaVersion {
		t.Fatalf("expected schema version %d, got %d", CurrentSchemaVersion, s.Version)
	}
	if !s.Defaults.Terminal.DirectTyping {
		t.Fatalf("expected defaults.terminal.directTyping=true after v1 migration")
	}
	p := st.GetPortProfile("usb:10c4:ea71:abc:1.0")
	if !p.Terminal.DirectTyping || p.Terminal.LineEnding != "crlf" {
		t.Fatalf("unexpected migrated port profile: %+v", p.Terminal)
	}
}
