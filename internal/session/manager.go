package session

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/jeffkarney/go-term/internal/parser"
)

const (
	maxRawHistoryBytes = 512 * 1024
	maxChartPoints     = 10000
	readTimeout        = 50 * time.Millisecond
	batchInterval      = 30 * time.Millisecond
	modemPollInterval  = 500 * time.Millisecond
	reconnectInterval  = 1500 * time.Millisecond
	xoffByte           = 0x13
	xonByte            = 0x11
)

// ModemStatus represents RS-232 input and output control line states.
type ModemStatus struct {
	CTS bool `json:"cts"`
	DSR bool `json:"dsr"`
	DCD bool `json:"dcd"`
	RI  bool `json:"ri"`
	DTR bool `json:"dtr"`
	RTS bool `json:"rts"`
}

// RawChunk represents one timestamped RX or TX byte chunk stored in session history.
type RawChunk struct {
	Direction   string `json:"direction"` // "rx" | "tx"
	DataBase64  string `json:"dataBase64"`
	TimestampMs int64  `json:"timestampMs"`
}

// DataBatchEvent is emitted when one or more RX/TX chunks arrive.
type DataBatchEvent struct {
	PortKey string     `json:"portKey"`
	Chunks  []RawChunk `json:"chunks"`
	RxBytes uint64     `json:"rxBytes"`
	TxBytes uint64     `json:"txBytes"`
}

// StatusSnapshot describes the current connection and line status of a session.
type StatusSnapshot struct {
	PortKey      string              `json:"portKey"`
	PortName     string              `json:"portName"`
	Connected    bool                `json:"connected"`
	Reconnecting bool                `json:"reconnecting"`
	Error        string              `json:"error"`
	SerialConfig config.SerialConfig `json:"serialConfig"`
	RxBytes      uint64              `json:"rxBytes"`
	TxBytes      uint64              `json:"txBytes"`
	RxRateBps    float64             `json:"rxRateBps"`
	TxRateBps    float64             `json:"txRateBps"`
	Modem        ModemStatus         `json:"modem"`
}

// ChartBatchEvent is emitted when new structured DataPoints are parsed from RX.
type ChartBatchEvent struct {
	PortKey string             `json:"portKey"`
	Points  []parser.DataPoint `json:"points"`
}

// SessionSnapshot returns full rehydration state when switching active ports in the UI.
type SessionSnapshot struct {
	Status StatusSnapshot     `json:"status"`
	Chunks []RawChunk         `json:"chunks"`
	Points []parser.DataPoint `json:"points"`
}

// Hooks receives asynchronous events from Manager.
type Hooks struct {
	OnDataBatch   func(DataBatchEvent)
	OnStatus      func(StatusSnapshot)
	OnChartPoints func(ChartBatchEvent)
}

// Manager coordinates multiple concurrent serial port sessions.
type Manager struct {
	mu       sync.RWMutex
	opener   Opener
	hooks    Hooks
	sessions map[string]*activeSession
	rxSubs   map[string]map[string]func([]byte)
}

// NewManager creates a Manager with optional custom Opener and event Hooks.
func NewManager(opener Opener, hooks Hooks) *Manager {
	if opener == nil {
		opener = DefaultOpener
	}
	return &Manager{
		opener:   opener,
		hooks:    hooks,
		sessions: make(map[string]*activeSession),
		rxSubs:   make(map[string]map[string]func([]byte)),
	}
}

// SubscribeRX registers a callback invoked with raw RX bytes for portKey.
func (m *Manager) SubscribeRX(portKey, subID string, fn func([]byte)) {
	if portKey == "" || subID == "" || fn == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rxSubs[portKey] == nil {
		m.rxSubs[portKey] = make(map[string]func([]byte))
	}
	m.rxSubs[portKey][subID] = fn
}

// UnsubscribeRX removes a previously registered RX callback for portKey.
func (m *Manager) UnsubscribeRX(portKey, subID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if subs, ok := m.rxSubs[portKey]; ok {
		delete(subs, subID)
		if len(subs) == 0 {
			delete(m.rxSubs, portKey)
		}
	}
}

// IsConnected reports whether portKey currently has an open session.
func (m *Manager) IsConnected(portKey string) bool {
	s := m.getSession(portKey)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected
}

func (m *Manager) notifyRXSubs(portKey string, data []byte) {
	m.mu.RLock()
	subsMap := m.rxSubs[portKey]
	if len(subsMap) == 0 {
		m.mu.RUnlock()
		return
	}
	fns := make([]func([]byte), 0, len(subsMap))
	for _, fn := range subsMap {
		fns = append(fns, fn)
	}
	m.mu.RUnlock()

	for _, fn := range fns {
		cp := make([]byte, len(data))
		copy(cp, data)
		fn(cp)
	}
}

type rawEntry struct {
	dir  string
	data []byte
	tsMs int64
}

type activeSession struct {
	mgr      *Manager
	portKey  string
	portName string

	mu            sync.Mutex
	port          SerialPort
	connected     bool
	reconnecting  bool
	closing       bool
	lastError     string
	serialCfg     config.SerialConfig
	chartCfg      config.ChartConfig
	parser        *parser.StreamParser
	modem         ModemStatus
	xoffPaused    bool
	rxBytes       uint64
	txBytes       uint64
	rxWindowBytes uint64
	txWindowBytes uint64
	rxRateBps     float64
	txRateBps     float64
	lastRateAt    time.Time

	history      []rawEntry
	historyBytes int
	chartPoints  []parser.DataPoint

	pendingChunks []RawChunk
	pendingPoints []parser.DataPoint

	stopCh chan struct{}
	doneCh chan struct{}
}

func toParserConfig(cfg config.ChartConfig) parser.Config {
	return parser.Config{
		Format:           parser.Format(cfg.ParserFormat),
		CustomDelimiter:  cfg.CustomDelimiter,
		LinePrefixFilter: cfg.LinePrefixFilter,
		HasHeader:        cfg.HasHeader,
		CustomHeaders:    append([]string{}, cfg.CustomHeaders...),
	}
}

// Connect opens (or replaces) a session for portKey.
func (m *Manager) Connect(portKey, portName string, serialCfg config.SerialConfig, chartCfg config.ChartConfig) (StatusSnapshot, error) {
	mode, err := ToSerialMode(serialCfg)
	if err != nil {
		return StatusSnapshot{PortKey: portKey, PortName: portName, Error: err.Error()}, err
	}

	// Disconnect existing session on this key if present.
	_ = m.Disconnect(portKey)

	p, err := m.opener(portName, mode)
	if err != nil {
		return StatusSnapshot{PortKey: portKey, PortName: portName, SerialConfig: serialCfg, Error: err.Error()}, err
	}
	_ = p.SetReadTimeout(readTimeout)

	// Apply explicit DTR/RTS if supported (some drivers ignore InitialStatusBits).
	_ = p.SetDTR(serialCfg.DTR)
	if serialCfg.FlowControl == "rtscts" {
		serialCfg.RTS = true
		_ = p.SetRTS(true)
	} else {
		_ = p.SetRTS(serialCfg.RTS)
	}

	modem := ModemStatus{DTR: serialCfg.DTR, RTS: serialCfg.RTS}
	if bits, err := p.GetModemStatusBits(); err == nil && bits != nil {
		modem.CTS = bits.CTS
		modem.DSR = bits.DSR
		modem.DCD = bits.DCD
		modem.RI = bits.RI
	}

	s := &activeSession{
		mgr:        m,
		portKey:    portKey,
		portName:   portName,
		port:       p,
		connected:  true,
		serialCfg:  serialCfg,
		chartCfg:   chartCfg,
		parser:     parser.NewStreamParser(toParserConfig(chartCfg)),
		modem:      modem,
		lastRateAt: time.Now(),
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
	}

	m.mu.Lock()
	m.sessions[portKey] = s
	m.mu.Unlock()

	snap := s.statusSnapshot()
	m.emitStatus(snap)

	go s.run()
	return snap, nil
}

// Disconnect closes the session for portKey while leaving its cached snapshot history cleared on reopen.
func (m *Manager) Disconnect(portKey string) error {
	m.mu.Lock()
	s, ok := m.sessions[portKey]
	if !ok {
		m.mu.Unlock()
		return nil
	}
	s.mu.Lock()
	wasClosing := s.closing
	s.closing = true
	port := s.port
	s.port = nil
	s.connected = false
	s.reconnecting = false
	stopCh := s.stopCh
	doneCh := s.doneCh
	s.mu.Unlock()
	m.mu.Unlock()

	if !wasClosing {
		close(stopCh)
	}
	if port != nil {
		_ = port.Close()
	}
	<-doneCh

	snap := s.statusSnapshot()
	m.emitStatus(snap)
	return nil
}

// CloseAll disconnects all active sessions cleanly.
func (m *Manager) CloseAll() {
	m.mu.RLock()
	keys := make([]string, 0, len(m.sessions))
	for k := range m.sessions {
		keys = append(keys, k)
	}
	m.mu.RUnlock()

	for _, k := range keys {
		_ = m.Disconnect(k)
	}
}

func (m *Manager) getSession(portKey string) *activeSession {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessions[portKey]
}

// UpdateSerialConfig updates serial parameters live on an open port.
func (m *Manager) UpdateSerialConfig(portKey string, cfg config.SerialConfig) error {
	s := m.getSession(portKey)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	p := s.port
	connected := s.connected
	s.serialCfg = cfg
	if cfg.FlowControl == "rtscts" {
		s.serialCfg.RTS = true
		s.modem.RTS = true
	} else {
		s.xoffPaused = false
	}
	effectiveRTS := s.serialCfg.RTS
	s.mu.Unlock()

	if connected && p != nil {
		mode, err := ToSerialMode(cfg)
		if err != nil {
			return err
		}
		if err := p.SetMode(mode); err != nil {
			return err
		}
		_ = p.SetDTR(cfg.DTR)
		_ = p.SetRTS(effectiveRTS)
		s.mu.Lock()
		s.modem.DTR = cfg.DTR
		s.modem.RTS = effectiveRTS
		s.mu.Unlock()
		m.emitStatus(s.statusSnapshot())
	}
	return nil
}

// WriteBytes sends raw bytes on portKey, honoring XON/XOFF or RTS/CTS software guards.
func (m *Manager) WriteBytes(portKey string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	s := m.getSession(portKey)
	if s == nil {
		return errors.New("serial port is not connected")
	}

	s.mu.Lock()
	p := s.port
	connected := s.connected
	flow := s.serialCfg.FlowControl
	stopCh := s.stopCh
	s.mu.Unlock()
	if !connected || p == nil {
		return errors.New("serial port is not connected")
	}

	// Flow control wait (short bounded timeout so UI never hangs indefinitely).
	deadline := time.Now().Add(2 * time.Second)
	for flow == "xonxoff" || flow == "rtscts" {
		ready := true
		if flow == "xonxoff" {
			s.mu.Lock()
			ready = !s.xoffPaused
			s.mu.Unlock()
		} else if flow == "rtscts" {
			if bits, err := p.GetModemStatusBits(); err == nil && bits != nil {
				ready = bits.CTS
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("write blocked by %s flow control", flow)
		}
		select {
		case <-stopCh:
			return errors.New("serial port closed")
		case <-time.After(15 * time.Millisecond):
		}
	}

	n, err := p.Write(data)
	if err != nil {
		return err
	}
	if n > 0 {
		ts := time.Now().UnixMilli()
		written := make([]byte, n)
		copy(written, data[:n])
		s.recordChunk("tx", written, ts)
		s.flushPending()
	}
	return nil
}

// SetDTR toggles the DTR line on an active session.
func (m *Manager) SetDTR(portKey string, state bool) error {
	s := m.getSession(portKey)
	if s == nil {
		return errors.New("serial port is not connected")
	}
	s.mu.Lock()
	p := s.port
	connected := s.connected
	s.mu.Unlock()
	if !connected || p == nil {
		return errors.New("serial port is not connected")
	}
	if err := p.SetDTR(state); err != nil {
		return err
	}
	s.mu.Lock()
	s.modem.DTR = state
	s.serialCfg.DTR = state
	s.mu.Unlock()
	m.emitStatus(s.statusSnapshot())
	return nil
}

// SetRTS toggles the RTS line on an active session.
func (m *Manager) SetRTS(portKey string, state bool) error {
	s := m.getSession(portKey)
	if s == nil {
		return errors.New("serial port is not connected")
	}
	s.mu.Lock()
	p := s.port
	connected := s.connected
	s.mu.Unlock()
	if !connected || p == nil {
		return errors.New("serial port is not connected")
	}
	if err := p.SetRTS(state); err != nil {
		return err
	}
	s.mu.Lock()
	s.modem.RTS = state
	s.serialCfg.RTS = state
	s.mu.Unlock()
	m.emitStatus(s.statusSnapshot())
	return nil
}

// SendBreak transmits a break signal for durationMs milliseconds.
func (m *Manager) SendBreak(portKey string, durationMs int) error {
	s := m.getSession(portKey)
	if s == nil {
		return errors.New("serial port is not connected")
	}
	if durationMs <= 0 {
		durationMs = 250
	}
	if durationMs > 5000 {
		durationMs = 5000
	}
	s.mu.Lock()
	p := s.port
	connected := s.connected
	s.mu.Unlock()
	if !connected || p == nil {
		return errors.New("serial port is not connected")
	}
	return p.Break(time.Duration(durationMs) * time.Millisecond)
}

// ClearBuffer clears stored RX/TX history chunks for portKey.
func (m *Manager) ClearBuffer(portKey string) {
	s := m.getSession(portKey)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.history = nil
	s.historyBytes = 0
	s.pendingChunks = nil
	s.mu.Unlock()
}

// ClearChartData resets the parser state and removes stored chart DataPoints.
func (m *Manager) ClearChartData(portKey string) {
	s := m.getSession(portKey)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.chartPoints = nil
	s.pendingPoints = nil
	s.parser.Reset()
	s.mu.Unlock()
}

// UpdateChartConfig updates parser settings and retroactively re-parses buffered RX bytes.
func (m *Manager) UpdateChartConfig(portKey string, cfg config.ChartConfig) []parser.DataPoint {
	s := m.getSession(portKey)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	s.chartCfg = cfg
	s.parser.Configure(toParserConfig(cfg))
	s.chartPoints = nil
	s.pendingPoints = nil

	if !cfg.Enabled {
		return []parser.DataPoint{}
	}

	for _, entry := range s.history {
		if entry.dir != "rx" {
			continue
		}
		pts := s.parser.Feed(entry.data, entry.tsMs)
		if len(pts) > 0 {
			s.appendPointsLocked(pts)
		}
	}
	out := make([]parser.DataPoint, len(s.chartPoints))
	copy(out, s.chartPoints)
	return out
}

// GetSessionSnapshot returns status, buffered chunks, and parsed chart points for portKey.
func (m *Manager) GetSessionSnapshot(portKey string) SessionSnapshot {
	s := m.getSession(portKey)
	if s == nil {
		return SessionSnapshot{
			Status: StatusSnapshot{PortKey: portKey},
			Chunks: []RawChunk{},
			Points: []parser.DataPoint{},
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	chunks := make([]RawChunk, len(s.history))
	for i, e := range s.history {
		chunks[i] = RawChunk{
			Direction:   e.dir,
			DataBase64:  base64.StdEncoding.EncodeToString(e.data),
			TimestampMs: e.tsMs,
		}
	}
	points := make([]parser.DataPoint, len(s.chartPoints))
	copy(points, s.chartPoints)
	return SessionSnapshot{
		Status: s.statusSnapshotLocked(),
		Chunks: chunks,
		Points: points,
	}
}

// GetAllStatuses returns StatusSnapshot for all tracked sessions.
func (m *Manager) GetAllStatuses() []StatusSnapshot {
	m.mu.RLock()
	list := make([]*activeSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.RUnlock()

	out := make([]StatusSnapshot, 0, len(list))
	for _, s := range list {
		out = append(out, s.statusSnapshot())
	}
	return out
}

func (m *Manager) emitData(ev DataBatchEvent) {
	if m.hooks.OnDataBatch != nil {
		m.hooks.OnDataBatch(ev)
	}
}

func (m *Manager) emitStatus(st StatusSnapshot) {
	if m.hooks.OnStatus != nil {
		m.hooks.OnStatus(st)
	}
}

func (m *Manager) emitChart(ev ChartBatchEvent) {
	if m.hooks.OnChartPoints != nil {
		m.hooks.OnChartPoints(ev)
	}
}

func (s *activeSession) statusSnapshot() StatusSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusSnapshotLocked()
}

func (s *activeSession) statusSnapshotLocked() StatusSnapshot {
	return StatusSnapshot{
		PortKey:      s.portKey,
		PortName:     s.portName,
		Connected:    s.connected,
		Reconnecting: s.reconnecting,
		Error:        s.lastError,
		SerialConfig: s.serialCfg,
		RxBytes:      s.rxBytes,
		TxBytes:      s.txBytes,
		RxRateBps:    s.rxRateBps,
		TxRateBps:    s.txRateBps,
		Modem:        s.modem,
	}
}

func (s *activeSession) recordChunk(dir string, data []byte, tsMs int64) {
	s.recordChunkInner(dir, data, tsMs)
	if dir == "rx" {
		s.mgr.notifyRXSubs(s.portKey, data)
	}
}

func (s *activeSession) recordChunkInner(dir string, data []byte, tsMs int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry := rawEntry{dir: dir, data: data, tsMs: tsMs}
	s.history = append(s.history, entry)
	s.historyBytes += len(data)
	for s.historyBytes > maxRawHistoryBytes && len(s.history) > 1 {
		s.historyBytes -= len(s.history[0].data)
		s.history = s.history[1:]
	}

	if dir == "rx" {
		s.rxBytes += uint64(len(data))
		s.rxWindowBytes += uint64(len(data))
		if s.serialCfg.FlowControl == "xonxoff" {
			for _, b := range data {
				if b == xoffByte {
					s.xoffPaused = true
				} else if b == xonByte {
					s.xoffPaused = false
				}
			}
		}
		if s.chartCfg.Enabled {
			pts := s.parser.Feed(data, tsMs)
			if len(pts) > 0 {
				s.appendPointsLocked(pts)
				s.pendingPoints = append(s.pendingPoints, pts...)
			}
		}
	} else {
		s.txBytes += uint64(len(data))
		s.txWindowBytes += uint64(len(data))
	}

	s.pendingChunks = append(s.pendingChunks, RawChunk{
		Direction:   dir,
		DataBase64:  base64.StdEncoding.EncodeToString(data),
		TimestampMs: tsMs,
	})
}

func (s *activeSession) appendPointsLocked(pts []parser.DataPoint) {
	s.chartPoints = append(s.chartPoints, pts...)
	if len(s.chartPoints) > maxChartPoints {
		s.chartPoints = append([]parser.DataPoint{}, s.chartPoints[len(s.chartPoints)-maxChartPoints:]...)
	}
}

func (s *activeSession) flushPending() {
	s.mu.Lock()
	chunks := s.pendingChunks
	s.pendingChunks = nil
	points := s.pendingPoints
	s.pendingPoints = nil
	rxBytes := s.rxBytes
	txBytes := s.txBytes
	s.mu.Unlock()

	if len(chunks) > 0 {
		s.mgr.emitData(DataBatchEvent{
			PortKey: s.portKey,
			Chunks:  chunks,
			RxBytes: rxBytes,
			TxBytes: txBytes,
		})
	}
	if len(points) > 0 {
		s.mgr.emitChart(ChartBatchEvent{
			PortKey: s.portKey,
			Points:  points,
		})
	}
}

func (s *activeSession) run() {
	defer close(s.doneCh)

	buf := make([]byte, 4096)
	flushTicker := time.NewTicker(batchInterval)
	defer flushTicker.Stop()
	modemTicker := time.NewTicker(modemPollInterval)
	defer modemTicker.Stop()

	for {
		select {
		case <-s.stopCh:
			s.flushPending()
			return
		case <-flushTicker.C:
			s.flushPending()
			s.updateRates()
		case <-modemTicker.C:
			s.pollModem()
		default:
		}

		s.mu.Lock()
		p := s.port
		connected := s.connected
		closing := s.closing
		autoReconnect := s.serialCfg.AutoReconnect
		serialCfg := s.serialCfg
		portName := s.portName
		s.mu.Unlock()

		if closing {
			s.flushPending()
			return
		}

		if !connected || p == nil {
			if !autoReconnect {
				s.flushPending()
				return
			}
			s.mu.Lock()
			s.reconnecting = true
			s.mu.Unlock()
			s.mgr.emitStatus(s.statusSnapshot())

			select {
			case <-s.stopCh:
				return
			case <-time.After(reconnectInterval):
			}

			mode, err := ToSerialMode(serialCfg)
			if err != nil {
				continue
			}
			np, err := s.mgr.opener(portName, mode)
			if err != nil {
				s.mu.Lock()
				s.lastError = err.Error()
				s.mu.Unlock()
				continue
			}
			_ = np.SetReadTimeout(readTimeout)
			_ = np.SetDTR(serialCfg.DTR)
			_ = np.SetRTS(serialCfg.RTS)
			s.mu.Lock()
			if s.closing {
				s.mu.Unlock()
				_ = np.Close()
				return
			}
			s.port = np
			s.connected = true
			s.reconnecting = false
			s.lastError = ""
			s.xoffPaused = false
			s.mu.Unlock()
			s.mgr.emitStatus(s.statusSnapshot())
			continue
		}

		n, err := p.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.recordChunk("rx", chunk, time.Now().UnixMilli())
		}
		if err != nil {
			s.mu.Lock()
			if s.closing {
				s.mu.Unlock()
				s.flushPending()
				return
			}
			_ = p.Close()
			s.port = nil
			s.connected = false
			if errors.Is(err, io.EOF) {
				s.lastError = "port disconnected"
			} else {
				s.lastError = err.Error()
			}
			autoRec := s.serialCfg.AutoReconnect
			s.reconnecting = autoRec
			s.mu.Unlock()
			s.flushPending()
			s.mgr.emitStatus(s.statusSnapshot())
			if !autoRec {
				return
			}
		}
	}
}

func (s *activeSession) updateRates() {
	s.mu.Lock()
	elapsed := time.Since(s.lastRateAt).Seconds()
	if elapsed < 0.5 {
		s.mu.Unlock()
		return
	}
	s.rxRateBps = float64(s.rxWindowBytes) / elapsed
	s.txRateBps = float64(s.txWindowBytes) / elapsed
	s.rxWindowBytes = 0
	s.txWindowBytes = 0
	s.lastRateAt = time.Now()
	snap := s.statusSnapshotLocked()
	s.mu.Unlock()

	s.mgr.emitStatus(snap)
}

func (s *activeSession) pollModem() {
	s.mu.Lock()
	p := s.port
	connected := s.connected
	prev := s.modem
	s.mu.Unlock()
	if !connected || p == nil {
		return
	}
	bits, err := p.GetModemStatusBits()
	if err != nil || bits == nil {
		return
	}
	next := ModemStatus{
		CTS: bits.CTS,
		DSR: bits.DSR,
		DCD: bits.DCD,
		RI:  bits.RI,
		DTR: prev.DTR,
		RTS: prev.RTS,
	}
	if next != prev {
		s.mu.Lock()
		s.modem = next
		snap := s.statusSnapshotLocked()
		s.mu.Unlock()
		s.mgr.emitStatus(snap)
	}
}
