package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/jeffkarney/go-term/internal/parser"
	"github.com/jeffkarney/go-term/internal/serialport"
	"github.com/jeffkarney/go-term/internal/session"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const portPollInterval = 1500 * time.Millisecond

// App provides Wails-bound backend methods for go-term.
type App struct {
	ctx           context.Context
	store         *config.Store
	sessionMgr    *session.Manager
	watchStopCh   chan struct{}
	watchDoneCh   chan struct{}
	lastPortsMu   sync.Mutex
	lastPortsHash string
}

// NewApp constructs an App using an initialized config.Store.
func NewApp(store *config.Store) *App {
	app := &App{
		store: store,
	}
	app.sessionMgr = session.NewManager(session.DefaultOpener, session.Hooks{
		OnDataBatch: func(ev session.DataBatchEvent) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "serial:data", ev)
			}
		},
		OnStatus: func(st session.StatusSnapshot) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "serial:status", st)
			}
		},
		OnChartPoints: func(ev session.ChartBatchEvent) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "serial:chart", ev)
			}
		},
	})
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.watchStopCh = make(chan struct{})
	a.watchDoneCh = make(chan struct{})
	go a.watchPorts()
}

func (a *App) domReady(ctx context.Context) {
	s := a.store.Get()
	if s.Window.HasPosition && !s.Window.Maximized {
		// Guard against off-screen negative coordinates from unplugged monitors.
		if s.Window.X > -200 && s.Window.Y > -200 {
			runtime.WindowSetPosition(ctx, s.Window.X, s.Window.Y)
		}
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	maximized := runtime.WindowIsMaximised(ctx)
	w, h := runtime.WindowGetSize(ctx)
	x, y := runtime.WindowGetPosition(ctx)

	_ = a.store.Update(func(s *config.AppSettings) {
		s.Window.Maximized = maximized
		if !maximized && w >= 960 && h >= 620 {
			s.Window.Width = w
			s.Window.Height = h
		}
		if !maximized {
			s.Window.X = x
			s.Window.Y = y
			s.Window.HasPosition = true
		}
	})
	return false
}

func (a *App) shutdown(ctx context.Context) {
	if a.watchStopCh != nil {
		close(a.watchStopCh)
		<-a.watchDoneCh
	}
	a.sessionMgr.CloseAll()
}

func (a *App) watchPorts() {
	defer close(a.watchDoneCh)
	ticker := time.NewTicker(portPollInterval)
	defer ticker.Stop()

	// Seed baseline hash without spamming an initial redundant event.
	if ports, err := a.ListPorts(); err == nil {
		a.setPortsHash(hashPorts(ports))
	}

	for {
		select {
		case <-a.watchStopCh:
			return
		case <-ticker.C:
			ports, err := a.ListPorts()
			if err != nil {
				continue
			}
			h := hashPorts(ports)
			if a.updatePortsHash(h) && a.ctx != nil {
				runtime.EventsEmit(a.ctx, "ports:updated", ports)
			}
		}
	}
}

func hashPorts(ports []serialport.PortInfo) string {
	b, _ := json.Marshal(ports)
	return string(b)
}

func (a *App) setPortsHash(h string) {
	a.lastPortsMu.Lock()
	a.lastPortsHash = h
	a.lastPortsMu.Unlock()
}

func (a *App) updatePortsHash(h string) bool {
	a.lastPortsMu.Lock()
	defer a.lastPortsMu.Unlock()
	if h == a.lastPortsHash {
		return false
	}
	a.lastPortsHash = h
	return true
}

// --- Ports ---

func (a *App) ListPorts() ([]serialport.PortInfo, error) {
	includeDemo := a.store.Get().UI.DemoPortEnabled
	return serialport.ListPorts(includeDemo)
}

func (a *App) SetDemoPortEnabled(enabled bool) ([]serialport.PortInfo, error) {
	if err := a.store.Update(func(s *config.AppSettings) {
		s.UI.DemoPortEnabled = enabled
	}); err != nil {
		return nil, err
	}
	if !enabled {
		_ = a.sessionMgr.Disconnect(serialport.DemoPortKey)
	}
	ports, err := a.ListPorts()
	if err != nil {
		return nil, err
	}
	a.setPortsHash(hashPorts(ports))
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "ports:updated", ports)
	}
	return ports, nil
}

// --- Connections ---

func (a *App) Connect(portKey, portName string, cfg config.SerialConfig) (session.StatusSnapshot, error) {
	profile := a.store.GetPortProfile(portKey)
	profile.Serial = cfg
	_ = a.store.SavePortProfile(portKey, profile)
	return a.sessionMgr.Connect(portKey, portName, cfg, profile.Chart)
}

func (a *App) Disconnect(portKey string) error {
	return a.sessionMgr.Disconnect(portKey)
}

func (a *App) UpdateSerialConfig(portKey string, cfg config.SerialConfig) error {
	profile := a.store.GetPortProfile(portKey)
	profile.Serial = cfg
	_ = a.store.SavePortProfile(portKey, profile)
	return a.sessionMgr.UpdateSerialConfig(portKey, cfg)
}

func (a *App) GetSessionSnapshot(portKey string) session.SessionSnapshot {
	return a.sessionMgr.GetSessionSnapshot(portKey)
}

func (a *App) GetAllSessionStatuses() []session.StatusSnapshot {
	return a.sessionMgr.GetAllStatuses()
}

// --- Data I/O ---

func (a *App) SendText(portKey, text, lineEnding string) error {
	payload := append([]byte(text), session.LineEndingBytes(lineEnding)...)
	return a.sessionMgr.WriteBytes(portKey, payload)
}

func (a *App) SendBinary(portKey, format, payload, checksumMode string) ([]byte, error) {
	data, err := parser.ParseBytes(format, payload)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("payload is empty")
	}
	framed, err := parser.AppendChecksum(data, checksumMode)
	if err != nil {
		return nil, err
	}
	if err := a.sessionMgr.WriteBytes(portKey, framed); err != nil {
		return nil, err
	}
	return framed, nil
}

func (a *App) SendRawBytes(portKey, base64Data string) error {
	data, err := base64.StdEncoding.DecodeString(base64Data)
	if err != nil {
		return fmt.Errorf("decode base64 payload: %w", err)
	}
	return a.sessionMgr.WriteBytes(portKey, data)
}

func (a *App) SendBinaryFile(portKey string) (int, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Send Binary File over Serial",
	})
	if err != nil || path == "" {
		return 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read binary file: %w", err)
	}
	if err := a.sessionMgr.WriteBytes(portKey, data); err != nil {
		return 0, err
	}
	return len(data), nil
}

func (a *App) ClearBuffer(portKey string) error {
	a.sessionMgr.ClearBuffer(portKey)
	return nil
}

// --- Modem Controls ---

func (a *App) SetDTR(portKey string, state bool) error {
	profile := a.store.GetPortProfile(portKey)
	profile.Serial.DTR = state
	_ = a.store.SavePortProfile(portKey, profile)
	return a.sessionMgr.SetDTR(portKey, state)
}

func (a *App) SetRTS(portKey string, state bool) error {
	profile := a.store.GetPortProfile(portKey)
	profile.Serial.RTS = state
	_ = a.store.SavePortProfile(portKey, profile)
	return a.sessionMgr.SetRTS(portKey, state)
}

func (a *App) SendBreak(portKey string, durationMs int) error {
	return a.sessionMgr.SendBreak(portKey, durationMs)
}

// --- Parser / Charts ---

func (a *App) UpdateChartConfig(portKey string, cfg config.ChartConfig) ([]parser.DataPoint, error) {
	profile := a.store.GetPortProfile(portKey)
	profile.Chart = cfg
	_ = a.store.SavePortProfile(portKey, profile)
	pts := a.sessionMgr.UpdateChartConfig(portKey, cfg)
	if pts == nil {
		pts = []parser.DataPoint{}
	}
	return pts, nil
}

func (a *App) ClearChartData(portKey string) error {
	a.sessionMgr.ClearChartData(portKey)
	return nil
}

// --- Settings ---

func (a *App) GetSettings() config.AppSettings {
	return a.store.Get()
}

func (a *App) SaveSettings(s config.AppSettings) error {
	return a.store.Save(s)
}

func (a *App) SavePortProfile(portKey string, p config.PortProfile) error {
	return a.store.SavePortProfile(portKey, p)
}

func (a *App) ResetSettings() (config.AppSettings, error) {
	return a.store.Reset()
}

func (a *App) GetConfigPath() string {
	return a.store.Path()
}

// --- File Exports ---

func (a *App) SaveTextFile(defaultName, content string) (string, error) {
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save File",
		DefaultFilename: defaultName,
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write file %s: %w", path, err)
	}
	return path, nil
}

func (a *App) SaveBinaryFile(defaultName, base64Content string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(base64Content)
	if err != nil {
		return "", fmt.Errorf("decode base64 data: %w", err)
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save Binary File",
		DefaultFilename: defaultName,
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write file %s: %w", path, err)
	}
	return path, nil
}
