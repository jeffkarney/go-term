package simulator

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jeffkarney/go-term/internal/parser"
	"go.bug.st/serial"
)

// DemoPort is an interactive virtual serial port emitting simulated telemetry
// in CSV, JSON, TSV, key=value, framed binary, or ANSI diagnostic modes.
type DemoPort struct {
	mu          sync.Mutex
	rxBuf       bytes.Buffer
	cmdBuf      string
	mode        string
	interval    time.Duration
	paused      bool
	headerSent  bool
	seq         uint64
	startTime   time.Time
	readTimeout time.Duration
	dtr         bool
	rts         bool
	closed      bool
	rng         *rand.Rand
	stopCh      chan struct{}
	wakeCh      chan struct{}
	wg          sync.WaitGroup
}

// NewDemoPort creates and starts a virtual DemoPort emitting CSV telemetry at 200ms.
func NewDemoPort() *DemoPort {
	d := &DemoPort{
		mode:        "csv",
		interval:    200 * time.Millisecond,
		startTime:   time.Now(),
		readTimeout: 50 * time.Millisecond,
		dtr:         true,
		rts:         true,
		rng:         rand.New(rand.NewSource(time.Now().UnixNano())),
		stopCh:      make(chan struct{}),
		wakeCh:      make(chan struct{}, 1),
	}
	d.enqueueLocked("go-term Virtual Demo Telemetry Port ready. Type 'help' for commands.\r\n")
	d.emitSampleLocked()
	d.wg.Add(1)
	go d.loop()
	return d
}

func (d *DemoPort) loop() {
	defer d.wg.Done()
	for {
		d.mu.Lock()
		interval := d.interval
		d.mu.Unlock()

		timer := time.NewTimer(interval)
		select {
		case <-d.stopCh:
			timer.Stop()
			return
		case <-timer.C:
			d.mu.Lock()
			if !d.closed && !d.paused {
				d.emitSampleLocked()
			}
			d.mu.Unlock()
		}
	}
}

func (d *DemoPort) enqueueLocked(s string) {
	if d.rxBuf.Len() > 64*1024 {
		// Drop oldest bytes if consumer stalls.
		d.rxBuf.Next(d.rxBuf.Len() - 32*1024)
	}
	d.rxBuf.WriteString(s)
	d.signalLocked()
}

func (d *DemoPort) enqueueBytesLocked(b []byte) {
	if d.rxBuf.Len() > 64*1024 {
		d.rxBuf.Next(d.rxBuf.Len() - 32*1024)
	}
	d.rxBuf.Write(b)
	d.signalLocked()
}

func (d *DemoPort) signalLocked() {
	select {
	case d.wakeCh <- struct{}{}:
	default:
	}
}

func (d *DemoPort) emitSampleLocked() {
	t := time.Since(d.startTime).Seconds()
	temp := 24.0 + 1.8*math.Sin(t*0.35) + (d.rng.Float64()-0.5)*0.18
	voltage := 3.30 + 0.045*math.Cos(t*0.8) + (d.rng.Float64()-0.5)*0.008
	freqPPB := 12.0*math.Sin(t*0.22) + 3.5*math.Cos(t*1.1) + (d.rng.Float64()-0.5)*0.8
	pressure := 1013.2 + 0.9*math.Sin(t*0.12) + (d.rng.Float64()-0.5)*0.08
	currentMA := 42.0 + 8.0*math.Sin(t*0.6) + (d.rng.Float64()-0.5)*0.5
	d.seq++

	switch d.mode {
	case "csv":
		if !d.headerSent {
			d.enqueueLocked("time_s,temp_c,voltage_v,freq_offset_ppb\r\n")
			d.headerSent = true
		}
		d.enqueueLocked(fmt.Sprintf("%.2f,%.3f,%.4f,%.3f\r\n", t, temp, voltage, freqPPB))
	case "json":
		d.enqueueLocked(fmt.Sprintf(`{"sensor":{"temp":%.3f,"pressure":%.2f},"adc":{"v":%.4f,"i_ma":%.2f}}`+"\r\n",
			temp, pressure, voltage, currentMA))
	case "tsv":
		if !d.headerSent {
			d.enqueueLocked("ch1\tch2\tch3\r\n")
			d.headerSent = true
		}
		d.enqueueLocked(fmt.Sprintf("%.3f\t%.4f\t%.3f\r\n", temp, voltage, freqPPB))
	case "kv":
		d.enqueueLocked(fmt.Sprintf("ch1=%.3f ch2=%.4f ch3=%.3f\r\n", temp, voltage, freqPPB))
	case "binary":
		// Frame: AA 55 <len=5> <seq> <float32 LE temp> <crc16_modbus LE>
		frame := make([]byte, 0, 10)
		frame = append(frame, 0xAA, 0x55, 5, byte(d.seq&0xFF))
		var fbuf [4]byte
		binary.LittleEndian.PutUint32(fbuf[:], math.Float32bits(float32(temp)))
		frame = append(frame, fbuf[:]...)
		crc := parser.CRC16Modbus(frame[2:])
		var cbuf [2]byte
		binary.LittleEndian.PutUint16(cbuf[:], crc)
		frame = append(frame, cbuf[:]...)
		d.enqueueBytesLocked(frame)
	case "ansi":
		level := "\x1b[32mINFO\x1b[0m"
		if math.Abs(freqPPB) > 10 {
			level = "\x1b[33mWARN\x1b[0m"
		}
		d.enqueueLocked(fmt.Sprintf("[%s] seq=%d \x1b[36mtemp=%.2fC\x1b[0m \x1b[35mv=%.3fV\x1b[0m offset=%.2fppb\r\n",
			level, d.seq, temp, voltage, freqPPB))
	}
}

func (d *DemoPort) Read(p []byte) (int, error) {
	deadline := time.Time{}
	d.mu.Lock()
	if d.readTimeout > 0 {
		deadline = time.Now().Add(d.readTimeout)
	}
	d.mu.Unlock()

	for {
		d.mu.Lock()
		if d.closed {
			d.mu.Unlock()
			return 0, io.EOF
		}
		if d.rxBuf.Len() > 0 {
			n, err := d.rxBuf.Read(p)
			d.mu.Unlock()
			return n, err
		}
		timeout := d.readTimeout
		d.mu.Unlock()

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
			case <-d.wakeCh:
				timer.Stop()
			case <-d.stopCh:
				timer.Stop()
				return 0, io.EOF
			case <-timer.C:
				return 0, nil
			}
		} else {
			select {
			case <-d.wakeCh:
			case <-d.stopCh:
				return 0, io.EOF
			}
		}
	}
}

func (d *DemoPort) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, io.ErrClosedPipe
	}

	for _, b := range p {
		if b == '\r' || b == '\n' {
			cmd := strings.TrimSpace(d.cmdBuf)
			d.cmdBuf = ""
			if cmd != "" {
				d.handleCommandLocked(cmd)
			}
			continue
		}
		if len(d.cmdBuf) < 256 {
			d.cmdBuf += string(b)
		}
	}
	return len(p), nil
}

func (d *DemoPort) handleCommandLocked(raw string) {
	fields := strings.Fields(strings.ToLower(raw))
	if len(fields) == 0 {
		return
	}
	switch fields[0] {
	case "help":
		d.enqueueLocked(
			"Commands:\r\n" +
				"  mode csv|json|tsv|kv|binary|ansi  Switch telemetry output format\r\n" +
				"  rate <ms>                         Set sample interval (50..5000 ms)\r\n" +
				"  pause                             Pause automatic emission\r\n" +
				"  resume                            Resume automatic emission\r\n" +
				"  help                              Show this help\r\n",
		)
	case "mode":
		if len(fields) < 2 {
			d.enqueueLocked(fmt.Sprintf("Current mode: %s\r\n", d.mode))
			return
		}
		switch fields[1] {
		case "csv", "json", "tsv", "kv", "binary", "ansi":
			d.mode = fields[1]
			d.headerSent = false
			d.enqueueLocked(fmt.Sprintf("Switched mode to %s\r\n", d.mode))
			d.emitSampleLocked()
		default:
			d.enqueueLocked(fmt.Sprintf("Unknown mode %q. Use csv|json|tsv|kv|binary|ansi\r\n", fields[1]))
		}
	case "rate":
		if len(fields) < 2 {
			d.enqueueLocked(fmt.Sprintf("Current rate: %d ms\r\n", d.interval.Milliseconds()))
			return
		}
		ms, err := strconv.Atoi(fields[1])
		if err != nil || ms < 50 || ms > 5000 {
			d.enqueueLocked("Rate must be an integer between 50 and 5000 ms\r\n")
			return
		}
		d.interval = time.Duration(ms) * time.Millisecond
		d.enqueueLocked(fmt.Sprintf("Sample interval set to %d ms\r\n", ms))
	case "pause":
		d.paused = true
		d.enqueueLocked("Telemetry paused\r\n")
	case "resume":
		d.paused = false
		d.enqueueLocked("Telemetry resumed\r\n")
	default:
		d.enqueueLocked(fmt.Sprintf("ECHO: %s\r\n", raw))
	}
}

func (d *DemoPort) SetMode(*serial.Mode) error { return nil }
func (d *DemoPort) Drain() error               { return nil }

func (d *DemoPort) ResetInputBuffer() error {
	d.mu.Lock()
	d.rxBuf.Reset()
	d.mu.Unlock()
	return nil
}

func (d *DemoPort) ResetOutputBuffer() error { return nil }

func (d *DemoPort) SetDTR(dtr bool) error {
	d.mu.Lock()
	d.dtr = dtr
	d.mu.Unlock()
	return nil
}

func (d *DemoPort) SetRTS(rts bool) error {
	d.mu.Lock()
	d.rts = rts
	d.mu.Unlock()
	return nil
}

func (d *DemoPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return &serial.ModemStatusBits{
		CTS: true,
		DSR: true,
		DCD: d.dtr,
		RI:  false,
	}, nil
}

func (d *DemoPort) SetReadTimeout(t time.Duration) error {
	d.mu.Lock()
	d.readTimeout = t
	d.mu.Unlock()
	return nil
}

func (d *DemoPort) Break(time.Duration) error {
	d.mu.Lock()
	d.enqueueLocked("<BREAK>\r\n")
	d.mu.Unlock()
	return nil
}

func (d *DemoPort) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.stopCh)
	d.mu.Unlock()
	d.wg.Wait()
	return nil
}
