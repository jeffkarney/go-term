package vport

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/jeffkarney/go-term/internal/serialport"
	"github.com/jeffkarney/go-term/internal/session"
	"go.bug.st/serial"
)

type entry struct {
	id             string
	name           string
	symlinkPath    string
	targetKey      string
	targetName     string
	autoOpenTarget bool
	lastErr        string
	rxBytes        uint64
	txBytes        uint64
	pty            *ptyDevice

	tapMu sync.Mutex
	taps  map[int]*tapPort
	next  int
}

type tapPort struct {
	mgr         *Manager
	vportID     string
	tapID       int
	mu          sync.Mutex
	rxBuf       bytes.Buffer
	readTimeout time.Duration
	closed      bool
	dtr, rts    bool
	wakeCh      chan struct{}
	stopCh      chan struct{}
}

func (t *tapPort) deliverRX(data []byte) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	if t.rxBuf.Len() > 128*1024 {
		t.rxBuf.Next(t.rxBuf.Len() - 64*1024)
	}
	t.rxBuf.Write(data)
	t.mu.Unlock()
	select {
	case t.wakeCh <- struct{}{}:
	default:
	}
}

func (t *tapPort) Read(p []byte) (int, error) {
	deadline := time.Time{}
	t.mu.Lock()
	if t.readTimeout > 0 {
		deadline = time.Now().Add(t.readTimeout)
	}
	t.mu.Unlock()

	for {
		t.mu.Lock()
		if t.closed {
			t.mu.Unlock()
			return 0, io.EOF
		}
		if t.rxBuf.Len() > 0 {
			n, err := t.rxBuf.Read(p)
			t.mu.Unlock()
			return n, err
		}
		timeout := t.readTimeout
		t.mu.Unlock()

		if timeout == 0 {
			return 0, nil
		}
		if timeout > 0 {
			wait := time.Until(deadline)
			if wait <= 0 {
				return 0, nil
			}
			timer := time.NewTimer(wait)
			select {
			case <-t.wakeCh:
				timer.Stop()
			case <-t.stopCh:
				timer.Stop()
				return 0, io.EOF
			case <-timer.C:
				return 0, nil
			}
		} else {
			select {
			case <-t.wakeCh:
			case <-t.stopCh:
				return 0, io.EOF
			}
		}
	}
}

func (t *tapPort) Write(p []byte) (int, error) {
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	t.mgr.handleTX(t.vportID, cp, map[string]bool{})
	return len(p), nil
}

func (t *tapPort) SetMode(*serial.Mode) error { return nil }
func (t *tapPort) SetDTR(d bool) error        { t.mu.Lock(); t.dtr = d; t.mu.Unlock(); return nil }
func (t *tapPort) SetRTS(r bool) error        { t.mu.Lock(); t.rts = r; t.mu.Unlock(); return nil }
func (t *tapPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return &serial.ModemStatusBits{CTS: true, DSR: true, DCD: t.dtr}, nil
}
func (t *tapPort) Break(time.Duration) error { return nil }
func (t *tapPort) SetReadTimeout(d time.Duration) error {
	t.mu.Lock()
	t.readTimeout = d
	t.mu.Unlock()
	return nil
}
func (t *tapPort) ResetInputBuffer() error  { t.mu.Lock(); t.rxBuf.Reset(); t.mu.Unlock(); return nil }
func (t *tapPort) ResetOutputBuffer() error { return nil }
func (t *tapPort) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	close(t.stopCh)
	t.mu.Unlock()
	t.mgr.removeTap(t.vportID, t.tapID)
	return nil
}

// Manager owns dynamic virtual serial ports, PTY allocation, fan-out/fan-in,
// virtual-to-virtual chaining, and live remapping.
type Manager struct {
	mu      sync.RWMutex
	backend RouterBackend
	hooks   Hooks
	ports   map[string]*entry
	order   []string
}

// NewManager creates a virtual serial port Manager.
func NewManager(backend RouterBackend, hooks Hooks) *Manager {
	return &Manager{
		backend: backend,
		hooks:   hooks,
		ports:   make(map[string]*entry),
	}
}

func randomID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Create allocates a new virtual serial port and attaches it to cfg.TargetKey if set.
func (m *Manager) Create(cfg config.VirtualPortConfig) (VirtualPortInfo, error) {
	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		id = randomID()
	}
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = "Virtual " + id
	}

	m.mu.Lock()
	if _, exists := m.ports[id]; exists {
		m.mu.Unlock()
		return VirtualPortInfo{}, fmt.Errorf("virtual port %q already exists", id)
	}
	if err := m.validateNoCycleLocked(id, cfg.TargetKey); err != nil {
		m.mu.Unlock()
		return VirtualPortInfo{}, err
	}
	m.mu.Unlock()

	pty, err := openPTY(strings.TrimSpace(cfg.SymlinkPath), func(data []byte) {
		m.handleTX(id, data, map[string]bool{})
	})
	if err != nil {
		return VirtualPortInfo{}, err
	}

	e := &entry{
		id:             id,
		name:           name,
		symlinkPath:    strings.TrimSpace(cfg.SymlinkPath),
		targetKey:      strings.TrimSpace(cfg.TargetKey),
		targetName:     strings.TrimSpace(cfg.TargetName),
		autoOpenTarget: cfg.AutoOpenTarget,
		pty:            pty,
		taps:           make(map[int]*tapPort),
	}

	m.mu.Lock()
	m.ports[id] = e
	m.order = append(m.order, id)
	targetKey := e.targetKey
	targetName := e.targetName
	autoOpen := e.autoOpenTarget
	m.mu.Unlock()

	if m.backend != nil && targetKey != "" && !strings.HasPrefix(targetKey, KeyPrefix) {
		m.backend.SubscribeRX(targetKey, KeyFor(id), func(data []byte) {
			m.deliverRX(id, data, map[string]bool{})
		})
		if autoOpen && targetName != "" {
			if err := m.backend.EnsureTargetOpen(targetKey, targetName); err != nil {
				m.mu.Lock()
				e.lastErr = err.Error()
				m.mu.Unlock()
			}
		}
	}

	info := m.infoOf(id)
	m.emitChanged()
	return info, nil
}

// Remap dynamically changes a virtual port's target mapping without closing its PTY or taps.
func (m *Manager) Remap(id, targetKey, targetName string, autoOpenTarget bool) (VirtualPortInfo, error) {
	targetKey = strings.TrimSpace(targetKey)
	targetName = strings.TrimSpace(targetName)

	m.mu.Lock()
	e, ok := m.ports[id]
	if !ok {
		m.mu.Unlock()
		return VirtualPortInfo{}, fmt.Errorf("virtual port %q not found", id)
	}
	if err := m.validateNoCycleLocked(id, targetKey); err != nil {
		m.mu.Unlock()
		return VirtualPortInfo{}, err
	}
	oldTarget := e.targetKey
	e.targetKey = targetKey
	e.targetName = targetName
	e.autoOpenTarget = autoOpenTarget
	e.lastErr = ""
	m.mu.Unlock()

	if m.backend != nil {
		if oldTarget != "" && !strings.HasPrefix(oldTarget, KeyPrefix) && oldTarget != targetKey {
			m.backend.UnsubscribeRX(oldTarget, KeyFor(id))
		}
		if targetKey != "" && !strings.HasPrefix(targetKey, KeyPrefix) && oldTarget != targetKey {
			m.backend.SubscribeRX(targetKey, KeyFor(id), func(data []byte) {
				m.deliverRX(id, data, map[string]bool{})
			})
		}
		if autoOpenTarget && targetKey != "" && !strings.HasPrefix(targetKey, KeyPrefix) && targetName != "" {
			if err := m.backend.EnsureTargetOpen(targetKey, targetName); err != nil {
				m.mu.Lock()
				e.lastErr = err.Error()
				m.mu.Unlock()
			}
		}
	}

	info := m.infoOf(id)
	m.emitChanged()
	return info, nil
}

// Delete closes and removes a virtual serial port and detaches any children pointing at it.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	e, ok := m.ports[id]
	if !ok {
		m.mu.Unlock()
		return nil
	}
	oldTarget := e.targetKey
	delete(m.ports, id)
	for i, oid := range m.order {
		if oid == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	// Clear target mapping on any child virtual ports that referenced this port.
	selfKey := KeyFor(id)
	for _, child := range m.ports {
		if child.targetKey == selfKey {
			child.targetKey = ""
			child.targetName = ""
		}
	}
	m.mu.Unlock()

	if m.backend != nil && oldTarget != "" && !strings.HasPrefix(oldTarget, KeyPrefix) {
		m.backend.UnsubscribeRX(oldTarget, selfKey)
	}

	e.tapMu.Lock()
	taps := make([]*tapPort, 0, len(e.taps))
	for _, tp := range e.taps {
		taps = append(taps, tp)
	}
	e.taps = make(map[int]*tapPort)
	e.tapMu.Unlock()
	for _, tp := range taps {
		_ = tp.Close()
	}

	err := e.pty.Close()
	m.emitChanged()
	return err
}

// OpenTap returns an in-process session.SerialPort attached to the virtual port.
func (m *Manager) OpenTap(vportID string) (session.SerialPort, error) {
	m.mu.RLock()
	e, ok := m.ports[vportID]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("virtual port %q not found", vportID)
	}
	tp := &tapPort{
		mgr:         m,
		vportID:     vportID,
		readTimeout: 50 * time.Millisecond,
		wakeCh:      make(chan struct{}, 1),
		stopCh:      make(chan struct{}),
	}
	e.tapMu.Lock()
	e.next++
	tp.tapID = e.next
	e.taps[tp.tapID] = tp
	e.tapMu.Unlock()
	return tp, nil
}

func (m *Manager) removeTap(vportID string, tapID int) {
	m.mu.RLock()
	e, ok := m.ports[vportID]
	m.mu.RUnlock()
	if !ok {
		return
	}
	e.tapMu.Lock()
	delete(e.taps, tapID)
	e.tapMu.Unlock()
}

// List returns snapshots of all active virtual serial ports.
func (m *Manager) List() []VirtualPortInfo {
	m.mu.RLock()
	ids := append([]string{}, m.order...)
	m.mu.RUnlock()

	out := make([]VirtualPortInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, m.infoOf(id))
	}
	return out
}

// Configs returns persistable VirtualPortConfig slices for saving to settings.json.
func (m *Manager) Configs() []config.VirtualPortConfig {
	infos := m.List()
	out := make([]config.VirtualPortConfig, len(infos))
	for i, info := range infos {
		out[i] = info.ToConfig()
	}
	return out
}

// ToPortInfos adapts virtual ports into serialport.PortInfo entries for the sidebar list.
func (m *Manager) ToPortInfos() []serialport.PortInfo {
	infos := m.List()
	out := make([]serialport.PortInfo, 0, len(infos))
	for _, v := range infos {
		name := v.OSPath
		if name == "" {
			name = "VPORT://" + v.Name
		}
		iface := "Unmapped virtual port"
		if v.TargetKey != "" {
			label := v.TargetName
			if label == "" {
				label = v.TargetKey
			}
			iface = "Mapped → " + label
		}
		out = append(out, serialport.PortInfo{
			Name:         name,
			Key:          v.Key,
			IsUSB:        false,
			IsVirtual:    true,
			Manufacturer: "Virtual Serial Port",
			Product:      v.Name,
			Interface:    iface,
			DisplayName:  v.Name + " — " + iface,
			Driver:       "vport",
			ByIDPath:     v.SymlinkPath,
		})
	}
	return out
}

// CloseAll shuts down all virtual ports and removes any created symlinks.
func (m *Manager) CloseAll() {
	m.mu.RLock()
	ids := append([]string{}, m.order...)
	m.mu.RUnlock()
	for _, id := range ids {
		_ = m.Delete(id)
	}
}

func (m *Manager) infoOf(id string) VirtualPortInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.ports[id]
	if !ok {
		return VirtualPortInfo{ID: id, Key: KeyFor(id)}
	}
	selfKey := KeyFor(id)
	var children []string
	for _, other := range m.ports {
		if other.targetKey == selfKey {
			children = append(children, other.name)
		}
	}
	sort.Strings(children)
	if children == nil {
		children = []string{}
	}
	return VirtualPortInfo{
		ID:             e.id,
		Name:           e.name,
		Key:            selfKey,
		OSPath:         e.pty.OSPath(),
		SymlinkPath:    e.symlinkPath,
		TargetKey:      e.targetKey,
		TargetName:     e.targetName,
		AutoOpenTarget: e.autoOpenTarget,
		Active:         true,
		Error:          e.lastErr,
		RxBytes:        e.rxBytes,
		TxBytes:        e.txBytes,
		MappedChildren: children,
	}
}

func (m *Manager) validateNoCycleLocked(id, targetKey string) error {
	if targetKey == "" || !strings.HasPrefix(targetKey, KeyPrefix) {
		return nil
	}
	selfKey := KeyFor(id)
	if targetKey == selfKey {
		return errors.New("virtual port cannot map to itself")
	}
	seen := map[string]bool{selfKey: true}
	curKey := targetKey
	for strings.HasPrefix(curKey, KeyPrefix) {
		if seen[curKey] {
			return errors.New("mapping would create a virtual port cycle")
		}
		seen[curKey] = true
		curID := strings.TrimPrefix(curKey, KeyPrefix)
		curEntry, ok := m.ports[curID]
		if !ok {
			break
		}
		curKey = curEntry.targetKey
	}
	return nil
}

func (m *Manager) deliverRX(vportID string, data []byte, visited map[string]bool) {
	if len(data) == 0 || visited[vportID] {
		return
	}
	visited[vportID] = true

	m.mu.Lock()
	e, ok := m.ports[vportID]
	if !ok {
		m.mu.Unlock()
		return
	}
	e.rxBytes += uint64(len(data))
	selfKey := KeyFor(vportID)
	var childIDs []string
	for _, other := range m.ports {
		if other.targetKey == selfKey {
			childIDs = append(childIDs, other.id)
		}
	}
	m.mu.Unlock()

	_ = e.pty.WriteRX(data)

	e.tapMu.Lock()
	taps := make([]*tapPort, 0, len(e.taps))
	for _, tp := range e.taps {
		taps = append(taps, tp)
	}
	e.tapMu.Unlock()
	for _, tp := range taps {
		tp.deliverRX(data)
	}

	for _, cid := range childIDs {
		cp := make([]byte, len(data))
		copy(cp, data)
		m.deliverRX(cid, cp, visited)
	}
}

func (m *Manager) handleTX(vportID string, data []byte, visited map[string]bool) {
	if len(data) == 0 || visited[vportID] {
		return
	}
	visited[vportID] = true

	m.mu.Lock()
	e, ok := m.ports[vportID]
	if !ok {
		m.mu.Unlock()
		return
	}
	e.txBytes += uint64(len(data))
	targetKey := e.targetKey
	selfKey := KeyFor(vportID)

	// Collect any child virtual ports mapped to this standalone port (peer/null-modem mode).
	var peerChildren []string
	if targetKey == "" {
		for _, other := range m.ports {
			if other.targetKey == selfKey {
				peerChildren = append(peerChildren, other.id)
			}
		}
	}
	m.mu.Unlock()

	if targetKey == "" {
		// Standalone virtual port TX fans out as RX to any child ports mapped to it.
		for _, cid := range peerChildren {
			cp := make([]byte, len(data))
			copy(cp, data)
			m.deliverRX(cid, cp, visited)
		}
		return
	}

	if strings.HasPrefix(targetKey, KeyPrefix) {
		parentID := strings.TrimPrefix(targetKey, KeyPrefix)
		m.mu.RLock()
		parent, exists := m.ports[parentID]
		parentHasUpstream := exists && parent.targetKey != ""
		m.mu.RUnlock()
		if !exists {
			return
		}
		if parentHasUpstream {
			// Chain mode: V2 -> V1 -> Phys
			m.handleTX(parentID, data, visited)
		} else {
			// Standalone peer mode: V2 <-> V1 null-modem bridge
			m.deliverRX(parentID, data, visited)
		}
		return
	}

	if m.backend != nil {
		if err := m.backend.WriteToTarget(targetKey, data); err != nil {
			m.mu.Lock()
			e.lastErr = err.Error()
			m.mu.Unlock()
		}
	}
}

func (m *Manager) emitChanged() {
	if m.hooks.OnChanged != nil {
		m.hooks.OnChanged(m.List())
	}
}
