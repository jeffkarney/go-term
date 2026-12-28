package session

import (
	"bytes"
	"encoding/base64"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/jeffkarney/go-term/internal/parser"
	"github.com/jeffkarney/go-term/internal/serialport"
	"go.bug.st/serial"
)

type mockPort struct {
	mu          sync.Mutex
	rxBuf       bytes.Buffer
	txLog       bytes.Buffer
	mode        *serial.Mode
	dtr, rts    bool
	modem       serial.ModemStatusBits
	breaks      int
	closed      bool
	readTimeout time.Duration
	wakeCh      chan struct{}
}

func newMockPort(mode *serial.Mode) *mockPort {
	return &mockPort{
		mode:   mode,
		modem:  serial.ModemStatusBits{CTS: true, DSR: true},
		wakeCh: make(chan struct{}, 1),
	}
}

func (m *mockPort) injectRX(data []byte) {
	m.mu.Lock()
	m.rxBuf.Write(data)
	m.mu.Unlock()
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *mockPort) Read(p []byte) (int, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0, io.EOF
	}
	if m.rxBuf.Len() > 0 {
		n, err := m.rxBuf.Read(p)
		m.mu.Unlock()
		return n, err
	}
	t := m.readTimeout
	m.mu.Unlock()

	if t <= 0 {
		t = 20 * time.Millisecond
	}
	select {
	case <-m.wakeCh:
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.closed {
			return 0, io.EOF
		}
		if m.rxBuf.Len() == 0 {
			return 0, nil
		}
		return m.rxBuf.Read(p)
	case <-time.After(t):
		return 0, nil
	}
}

func (m *mockPort) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, io.ErrClosedPipe
	}
	return m.txLog.Write(p)
}

func (m *mockPort) SetMode(mode *serial.Mode) error {
	m.mu.Lock()
	m.mode = mode
	m.mu.Unlock()
	return nil
}

func (m *mockPort) SetDTR(dtr bool) error {
	m.mu.Lock()
	m.dtr = dtr
	m.mu.Unlock()
	return nil
}

func (m *mockPort) SetRTS(rts bool) error {
	m.mu.Lock()
	m.rts = rts
	m.mu.Unlock()
	return nil
}

func (m *mockPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := m.modem
	return &cp, nil
}

func (m *mockPort) Break(time.Duration) error {
	m.mu.Lock()
	m.breaks++
	m.mu.Unlock()
	return nil
}

func (m *mockPort) SetReadTimeout(t time.Duration) error {
	m.mu.Lock()
	m.readTimeout = t
	m.mu.Unlock()
	return nil
}

func (m *mockPort) ResetInputBuffer() error  { return nil }
func (m *mockPort) ResetOutputBuffer() error { return nil }
func (m *mockPort) Close() error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	return nil
}

func TestManagerBasicIOChartsAndModem(t *testing.T) {
	var (
		mu       sync.Mutex
		rxChunks []RawChunk
		points   []parser.DataPoint
		ports    = map[string]*mockPort{}
	)

	opener := func(name string, mode *serial.Mode) (SerialPort, error) {
		mp := newMockPort(mode)
		mu.Lock()
		ports[name] = mp
		mu.Unlock()
		return mp, nil
	}

	mgr := NewManager(opener, Hooks{
		OnDataBatch: func(ev DataBatchEvent) {
			mu.Lock()
			rxChunks = append(rxChunks, ev.Chunks...)
			mu.Unlock()
		},
		OnChartPoints: func(ev ChartBatchEvent) {
			mu.Lock()
			points = append(points, ev.Points...)
			mu.Unlock()
		},
	})
	defer mgr.CloseAll()

	p := config.DefaultPortProfile()
	snap, err := mgr.Connect("k1", "MOCK1", p.Serial, p.Chart)
	if err != nil || !snap.Connected {
		t.Fatalf("Connect failed: %v", err)
	}

	mu.Lock()
	mp := ports["MOCK1"]
	mu.Unlock()

	mp.injectRX([]byte("temp,volt\n23.5,3.30\n24.0,3.29\n"))
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	gotPts := len(points)
	gotChunks := len(rxChunks)
	mu.Unlock()
	if gotPts != 2 {
		t.Fatalf("got %d chart points, want 2", gotPts)
	}
	if gotChunks == 0 {
		t.Fatalf("expected RX chunks emitted")
	}

	if err := mgr.WriteBytes("k1", []byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SetDTR("k1", false); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SetRTS("k1", false); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SendBreak("k1", 50); err != nil {
		t.Fatal(err)
	}
	p.Serial.BaudRate = 57600
	p.Serial.DTR = false
	p.Serial.RTS = false
	if err := mgr.UpdateSerialConfig("k1", p.Serial); err != nil {
		t.Fatal(err)
	}

	mp.mu.Lock()
	tx := mp.txLog.String()
	baud := mp.mode.BaudRate
	breaks := mp.breaks
	dtr, rts := mp.dtr, mp.rts
	mp.mu.Unlock()
	if tx != "ping\n" || baud != 57600 || breaks != 1 || dtr || rts {
		t.Fatalf("unexpected port state: tx=%q baud=%d breaks=%d dtr=%v rts=%v", tx, baud, breaks, dtr, rts)
	}

	// Retroactive re-parse with custom header check
	p.Chart.ParserFormat = "csv"
	p.Chart.HasHeader = true
	reparsed := mgr.UpdateChartConfig("k1", p.Chart)
	if len(reparsed) != 2 || reparsed[0].Values["temp"] != 23.5 {
		t.Fatalf("unexpected reparsed points: %+v", reparsed)
	}
}

func TestManagerXONXOFFAndConcurrentPorts(t *testing.T) {
	ports := map[string]*mockPort{}
	var mu sync.Mutex
	mgr := NewManager(func(name string, mode *serial.Mode) (SerialPort, error) {
		mp := newMockPort(mode)
		mu.Lock()
		ports[name] = mp
		mu.Unlock()
		return mp, nil
	}, Hooks{})
	defer mgr.CloseAll()

	p1 := config.DefaultPortProfile()
	p1.Serial.FlowControl = "xonxoff"
	p2 := config.DefaultPortProfile()

	if _, err := mgr.Connect("k1", "M1", p1.Serial, p1.Chart); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Connect("k2", "M2", p2.Serial, p2.Chart); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	m1 := ports["M1"]
	mu.Unlock()

	m1.injectRX([]byte{xoffByte})
	time.Sleep(80 * time.Millisecond)

	writeDone := make(chan error, 1)
	go func() {
		writeDone <- mgr.WriteBytes("k1", []byte("hello"))
	}()

	time.Sleep(50 * time.Millisecond)
	select {
	case err := <-writeDone:
		t.Fatalf("expected write to pause on XOFF, returned %v", err)
	default:
	}

	// Second port remains completely unaffected while k1 is XOFF-paused!
	if err := mgr.WriteBytes("k2", []byte("ok")); err != nil {
		t.Fatalf("second concurrent port write failed: %v", err)
	}

	// Resume k1 with XON
	m1.injectRX([]byte{xonByte})
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("write after XON failed: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("write did not resume after XON")
	}
}

func TestManagerDemoPortEndToEnd(t *testing.T) {
	mgr := NewManager(DefaultOpener, Hooks{})
	defer mgr.CloseAll()

	p := config.DefaultPortProfile()
	snap, err := mgr.Connect(serialport.DemoPortKey, serialport.DemoPortName, p.Serial, p.Chart)
	if err != nil || !snap.Connected {
		t.Fatalf("demo connect failed: %v", err)
	}

	if err := mgr.WriteBytes(serialport.DemoPortKey, []byte("rate 50\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(180 * time.Millisecond)

	full := mgr.GetSessionSnapshot(serialport.DemoPortKey)
	if len(full.Points) == 0 {
		t.Fatalf("expected demo CSV chart points, got 0")
	}

	if err := mgr.WriteBytes(serialport.DemoPortKey, []byte("mode json\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)

	full = mgr.GetSessionSnapshot(serialport.DemoPortKey)
	var joined strings.Builder
	for _, c := range full.Chunks {
		if c.Direction == "rx" {
			b, _ := base64.StdEncoding.DecodeString(c.DataBase64)
			joined.Write(b)
		}
	}
	if !strings.Contains(joined.String(), `"sensor"`) {
		t.Fatalf("expected JSON mode telemetry in demo RX, got: %s", joined.String())
	}
}
