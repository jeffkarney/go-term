package session

import (
	"fmt"
	"strings"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/jeffkarney/go-term/internal/serialport"
	"github.com/jeffkarney/go-term/internal/simulator"
	"go.bug.st/serial"
)

// SerialPort matches go.bug.st/serial.Port methods used by Manager.
type SerialPort interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	SetMode(mode *serial.Mode) error
	SetDTR(dtr bool) error
	SetRTS(rts bool) error
	GetModemStatusBits() (*serial.ModemStatusBits, error)
	Break(d time.Duration) error
	SetReadTimeout(t time.Duration) error
	ResetInputBuffer() error
	ResetOutputBuffer() error
	Close() error
}

// Opener opens a serial port by OS path (or virtual DEMO://telemetry).
type Opener func(portName string, mode *serial.Mode) (SerialPort, error)

// DefaultOpener routes DEMO://telemetry to simulator.NewDemoPort and real ports to serial.Open.
func DefaultOpener(portName string, mode *serial.Mode) (SerialPort, error) {
	if portName == serialport.DemoPortName {
		return simulator.NewDemoPort(), nil
	}
	return serial.Open(portName, mode)
}

// EffectiveBaud returns CustomBaudRate when positive, else BaudRate (defaulting to 115200).
func EffectiveBaud(cfg config.SerialConfig) int {
	if cfg.CustomBaudRate > 0 {
		return cfg.CustomBaudRate
	}
	if cfg.BaudRate > 0 {
		return cfg.BaudRate
	}
	return 115200
}

// ToSerialMode converts config.SerialConfig into a go.bug.st/serial.Mode.
func ToSerialMode(cfg config.SerialConfig) (*serial.Mode, error) {
	baud := EffectiveBaud(cfg)
	dataBits := cfg.DataBits
	if dataBits < 5 || dataBits > 8 {
		dataBits = 8
	}

	var parity serial.Parity
	switch strings.ToLower(cfg.Parity) {
	case "", "none":
		parity = serial.NoParity
	case "odd":
		parity = serial.OddParity
	case "even":
		parity = serial.EvenParity
	case "mark":
		parity = serial.MarkParity
	case "space":
		parity = serial.SpaceParity
	default:
		return nil, fmt.Errorf("invalid parity %q", cfg.Parity)
	}

	var stopBits serial.StopBits
	switch strings.TrimSpace(cfg.StopBits) {
	case "", "1":
		stopBits = serial.OneStopBit
	case "1.5":
		stopBits = serial.OnePointFiveStopBits
	case "2":
		stopBits = serial.TwoStopBits
	default:
		return nil, fmt.Errorf("invalid stop bits %q", cfg.StopBits)
	}

	return &serial.Mode{
		BaudRate: baud,
		DataBits: dataBits,
		Parity:   parity,
		StopBits: stopBits,
		InitialStatusBits: &serial.ModemOutputBits{
			DTR: cfg.DTR,
			RTS: cfg.RTS,
		},
	}, nil
}

// LineEndingBytes translates a line ending setting into raw bytes.
func LineEndingBytes(mode string) []byte {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "crlf":
		return []byte("\r\n")
	case "cr":
		return []byte("\r")
	case "none":
		return nil
	default: // "lf"
		return []byte("\n")
	}
}
