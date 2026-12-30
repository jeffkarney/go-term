package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/jeffkarney/go-term/internal/firmware"
	"github.com/jeffkarney/go-term/internal/i2c"
	"github.com/jeffkarney/go-term/internal/parser"
	"github.com/jeffkarney/go-term/internal/serialport"
	"github.com/jeffkarney/go-term/internal/session"
	"github.com/jeffkarney/go-term/internal/vport"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.bug.st/serial"
)

const portPollInterval = 1500 * time.Millisecond

// App provides Wails-bound backend methods for go-term.
type App struct {
	ctx           context.Context
	store         *config.Store
	sessionMgr    *session.Manager
	vportMgr      *vport.Manager
	firmwareMgr   *firmware.Manager
	i2cMgr        *i2c.Manager
	watchStopCh   chan struct{}
	watchDoneCh   chan struct{}
	lastPortsMu   sync.Mutex
	lastPortsHash string
	lastI2CHash   string
}

// NewApp constructs an App using an initialized config.Store.
func NewApp(store *config.Store) *App {
	app := &App{
		store:  store,
		i2cMgr: i2c.NewManager(),
	}

	app.sessionMgr = session.NewManager(func(portName string, mode *serial.Mode) (session.SerialPort, error) {
		if app.vportMgr != nil {
			for _, vp := range app.vportMgr.List() {
				if portName == vp.OSPath && vp.OSPath != "" ||
					portName == "VPORT://"+vp.Name ||
					portName == vp.Key {
					return app.vportMgr.OpenTap(vp.ID)
				}
			}
		}
		return session.DefaultOpener(portName, mode)
	}, session.Hooks{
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

	app.vportMgr = vport.NewManager(app, vport.Hooks{
		OnChanged: func(infos []vport.VirtualPortInfo) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "vports:updated", infos)
				if ports, err := app.ListPorts(); err == nil {
					app.setPortsHash(hashAny(ports))
					runtime.EventsEmit(app.ctx, "ports:updated", ports)
				}
			}
		},
	})

	app.firmwareMgr = firmware.NewManager(firmware.Hooks{
		OnLog: func(ev firmware.LogEvent) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "firmware:log", ev)
			}
		},
		OnProgress: func(ev firmware.ProgressEvent) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "firmware:progress", ev)
			}
		},
	})

	return app
}

// --- vport.RouterBackend implementation ---

func (a *App) WriteToTarget(portKey string, data []byte) error {
	return a.sessionMgr.WriteBytes(portKey, data)
}

func (a *App) EnsureTargetOpen(portKey, portName string) error {
	if a.sessionMgr.IsConnected(portKey) {
		return nil
	}
	profile := a.store.GetPortProfile(portKey)
	_, err := a.sessionMgr.Connect(portKey, portName, profile.Serial, profile.Chart)
	return err
}

func (a *App) SubscribeRX(portKey, subID string, fn func([]byte)) {
	a.sessionMgr.SubscribeRX(portKey, subID, fn)
}

func (a *App) UnsubscribeRX(portKey, subID string) {
	a.sessionMgr.UnsubscribeRX(portKey, subID)
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// Restore persisted virtual serial ports (and their live target mappings).
	for _, cfg := range a.store.Get().VirtualPorts {
		_, _ = a.vportMgr.Create(cfg)
	}

	a.watchStopCh = make(chan struct{})
	a.watchDoneCh = make(chan struct{})
	go a.watchPorts()
}

func (a *App) domReady(ctx context.Context) {
	s := a.store.Get()
	if s.Window.HasPosition && !s.Window.Maximized {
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
		s.VirtualPorts = a.vportMgr.Configs()
	})
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.firmwareMgr.Cancel()
	if a.watchStopCh != nil {
		close(a.watchStopCh)
		<-a.watchDoneCh
	}
	a.vportMgr.CloseAll()
	a.sessionMgr.CloseAll()
}

func (a *App) watchPorts() {
	defer close(a.watchDoneCh)
	ticker := time.NewTicker(portPollInterval)
	defer ticker.Stop()

	if ports, err := a.ListPorts(); err == nil {
		a.setPortsHash(hashAny(ports))
	}
	a.setI2CHash(hashAny(a.ListI2CBuses()))

	for {
		select {
		case <-a.watchStopCh:
			return
		case <-ticker.C:
			if ports, err := a.ListPorts(); err == nil {
				h := hashAny(ports)
				if a.updatePortsHash(h) && a.ctx != nil {
					runtime.EventsEmit(a.ctx, "ports:updated", ports)
				}
			}
			buses := a.ListI2CBuses()
			if ih := hashAny(buses); a.updateI2CHash(ih) && a.ctx != nil {
				runtime.EventsEmit(a.ctx, "i2c:updated", buses)
			}
		}
	}
}

func hashAny(v any) string {
	b, _ := json.Marshal(v)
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

func (a *App) setI2CHash(h string) {
	a.lastPortsMu.Lock()
	a.lastI2CHash = h
	a.lastPortsMu.Unlock()
}

func (a *App) updateI2CHash(h string) bool {
	a.lastPortsMu.Lock()
	defer a.lastPortsMu.Unlock()
	if h == a.lastI2CHash {
		return false
	}
	a.lastI2CHash = h
	return true
}

// --- Ports ---

func (a *App) ListPorts() ([]serialport.PortInfo, error) {
	includeDemo := a.store.Get().UI.DemoPortEnabled
	ports, err := serialport.ListPorts(includeDemo)
	if err != nil {
		return nil, err
	}
	if a.vportMgr != nil {
		ports = append(ports, a.vportMgr.ToPortInfos()...)
	}
	return ports, nil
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
	buses := a.ListI2CBuses()
	a.setPortsHash(hashAny(ports))
	a.setI2CHash(hashAny(buses))
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "ports:updated", ports)
		runtime.EventsEmit(a.ctx, "i2c:updated", buses)
	}
	return ports, nil
}

// --- Virtual Serial Ports ---

func (a *App) ListVirtualPorts() []vport.VirtualPortInfo {
	return a.vportMgr.List()
}

func (a *App) CreateVirtualPort(cfg config.VirtualPortConfig) (vport.VirtualPortInfo, error) {
	info, err := a.vportMgr.Create(cfg)
	if err != nil {
		return vport.VirtualPortInfo{}, err
	}
	_ = a.store.Update(func(s *config.AppSettings) {
		s.VirtualPorts = a.vportMgr.Configs()
	})
	return info, nil
}

func (a *App) DeleteVirtualPort(id string) error {
	_ = a.sessionMgr.Disconnect(vport.KeyFor(id))
	if err := a.vportMgr.Delete(id); err != nil {
		return err
	}
	_ = a.store.Update(func(s *config.AppSettings) {
		s.VirtualPorts = a.vportMgr.Configs()
	})
	return nil
}

func (a *App) RemapVirtualPort(id, targetKey, targetName string, autoOpenTarget bool) (vport.VirtualPortInfo, error) {
	info, err := a.vportMgr.Remap(id, targetKey, targetName, autoOpenTarget)
	if err != nil {
		return vport.VirtualPortInfo{}, err
	}
	_ = a.store.Update(func(s *config.AppSettings) {
		s.VirtualPorts = a.vportMgr.Configs()
	})
	return info, nil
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

// --- Firmware Uploader ---

func (a *App) ListBoardPresets() []firmware.BoardPreset {
	return firmware.BoardPresets()
}

func (a *App) DetectFlashTools() []firmware.ToolStatus {
	return firmware.DetectTools(a.store.Get().Firmware.ToolPaths)
}

func (a *App) DetectUF2Drives() []firmware.UF2Drive {
	drives := firmware.DetectUF2Drives()
	if drives == nil {
		return []firmware.UF2Drive{}
	}
	return drives
}

func (a *App) PickFirmwareFile() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Firmware Image",
		Filters: []runtime.FileFilter{
			{DisplayName: "Firmware Images (*.bin, *.hex, *.uf2, *.elf, *.dfu)", Pattern: "*.bin;*.hex;*.uf2;*.elf;*.dfu"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
}

func (a *App) detachPortForFlash(portName string) (reopenKey, reopenName string) {
	if portName == "" {
		return "", ""
	}
	for _, st := range a.sessionMgr.GetAllStatuses() {
		if st.Connected && st.PortName == portName {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "firmware:log", firmware.LogEvent{
					Stream: "info",
					Line:   fmt.Sprintf("Temporarily disconnected %s for firmware access.", portName),
				})
			}
			_ = a.sessionMgr.Disconnect(st.PortKey)
			return st.PortKey, st.PortName
		}
	}
	return "", ""
}

func (a *App) StartFirmwareFlash(req firmware.FlashRequest, reconnectAfter bool) error {
	reopenKey, reopenName := a.detachPortForFlash(req.PortName)
	req.ToolPaths = a.store.Get().Firmware.ToolPaths

	go func() {
		err := a.firmwareMgr.StartFlash(req)
		if err == nil && reconnectAfter && reopenKey != "" {
			time.Sleep(400 * time.Millisecond)
			profile := a.store.GetPortProfile(reopenKey)
			_, _ = a.sessionMgr.Connect(reopenKey, reopenName, profile.Serial, profile.Chart)
		}
	}()
	return nil
}

func (a *App) CancelFirmwareFlash() {
	a.firmwareMgr.Cancel()
}

func (a *App) DetectTargetChip(req firmware.FlashRequest) error {
	reopenKey, reopenName := a.detachPortForFlash(req.PortName)
	req.ToolPaths = a.store.Get().Firmware.ToolPaths
	go func() {
		_ = a.firmwareMgr.DetectChip(req)
		if reopenKey != "" {
			time.Sleep(300 * time.Millisecond)
			profile := a.store.GetPortProfile(reopenKey)
			_, _ = a.sessionMgr.Connect(reopenKey, reopenName, profile.Serial, profile.Chart)
		}
	}()
	return nil
}

func (a *App) EraseTargetChip(req firmware.FlashRequest) error {
	reopenKey, reopenName := a.detachPortForFlash(req.PortName)
	req.ToolPaths = a.store.Get().Firmware.ToolPaths
	go func() {
		_ = a.firmwareMgr.EraseChip(req)
		if reopenKey != "" {
			time.Sleep(300 * time.Millisecond)
			profile := a.store.GetPortProfile(reopenKey)
			_, _ = a.sessionMgr.Connect(reopenKey, reopenName, profile.Serial, profile.Chart)
		}
	}()
	return nil
}

// --- I2C ---

func (a *App) ListI2CBuses() []i2c.BusInfo {
	includeDemo := a.store.Get().UI.DemoPortEnabled
	return a.i2cMgr.ListBuses(includeDemo)
}

func (a *App) GetI2CSetupStatus() i2c.SetupStatus {
	return a.i2cMgr.GetSetupStatus()
}

func (a *App) ApplyI2CSetup(req i2c.SetupRequest) (i2c.SetupResult, error) {
	res, err := a.i2cMgr.ApplySetup(a.ctx, req)
	buses := a.ListI2CBuses()
	a.setI2CHash(hashAny(buses))
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "i2c:updated", buses)
	}
	res.Buses = buses
	return res, err
}

func (a *App) ScanI2CBus(busID, mode string, startAddr, endAddr int) (i2c.ScanResult, error) {
	return a.i2cMgr.Scan(busID, mode, startAddr, endAddr)
}

func (a *App) I2CTransfer(req i2c.TransferRequest) (i2c.TransferResult, error) {
	if strings.TrimSpace(req.WriteHex) != "" {
		data, err := parser.ParseBytes("hex", req.WriteHex)
		if err != nil {
			return i2c.TransferResult{BusID: req.BusID, Addr: req.Addr, Op: req.Op, Error: err.Error()}, err
		}
		req.WriteData = data
	}
	return a.i2cMgr.Transfer(req)
}

func (a *App) I2CDumpRegisters(busID string, addr, startReg, count int, force bool) (i2c.RegisterDumpResult, error) {
	return a.i2cMgr.DumpRegisters(busID, addr, startReg, count, force)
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
