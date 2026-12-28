package vport

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/jeffkarney/go-term/internal/config"
)

type fakeBackend struct {
	mu      sync.Mutex
	writes  map[string][]byte
	rxSubs  map[string]map[string]func([]byte)
	ensured []string
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		writes: make(map[string][]byte),
		rxSubs: make(map[string]map[string]func([]byte)),
	}
}

func (f *fakeBackend) WriteToTarget(portKey string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes[portKey] = append(f.writes[portKey], data...)
	return nil
}

func (f *fakeBackend) EnsureTargetOpen(portKey, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensured = append(f.ensured, portKey)
	return nil
}

func (f *fakeBackend) SubscribeRX(portKey, subID string, fn func([]byte)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rxSubs[portKey] == nil {
		f.rxSubs[portKey] = make(map[string]func([]byte))
	}
	f.rxSubs[portKey][subID] = fn
}

func (f *fakeBackend) UnsubscribeRX(portKey, subID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m, ok := f.rxSubs[portKey]; ok {
		delete(m, subID)
	}
}

func (f *fakeBackend) injectRX(portKey string, data []byte) {
	f.mu.Lock()
	var fns []func([]byte)
	for _, fn := range f.rxSubs[portKey] {
		fns = append(fns, fn)
	}
	f.mu.Unlock()
	for _, fn := range fns {
		fn(data)
	}
}

func (f *fakeBackend) written(portKey string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte{}, f.writes[portKey]...)
}

func TestMultiMappingFanOutFanInAndDynamicRemap(t *testing.T) {
	fb := newFakeBackend()
	mgr := NewManager(fb, Hooks{})
	defer mgr.CloseAll()

	v1, err := mgr.Create(config.VirtualPortConfig{ID: "v1", Name: "V1", TargetKey: "phys:A", TargetName: "MOCK_A", AutoOpenTarget: true})
	if err != nil {
		t.Fatal(err)
	}
	v2, err := mgr.Create(config.VirtualPortConfig{ID: "v2", Name: "V2", TargetKey: "phys:A", TargetName: "MOCK_A"})
	if err != nil {
		t.Fatal(err)
	}

	tap1, err := mgr.OpenTap(v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer tap1.Close()
	tap2, err := mgr.OpenTap(v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer tap2.Close()

	// 1-to-2 RX fan-out
	fb.injectRX("phys:A", []byte("HELLO_A"))
	buf1, buf2 := make([]byte, 32), make([]byte, 32)
	n1, _ := tap1.Read(buf1)
	n2, _ := tap2.Read(buf2)
	if string(buf1[:n1]) != "HELLO_A" || string(buf2[:n2]) != "HELLO_A" {
		t.Fatalf("fan-out mismatch: v1=%q v2=%q", buf1[:n1], buf2[:n2])
	}

	// 2-to-1 TX fan-in
	_, _ = tap1.Write([]byte("FROM1;"))
	_, _ = tap2.Write([]byte("FROM2;"))
	if got := string(fb.written("phys:A")); got != "FROM1;FROM2;" {
		t.Fatalf("fan-in mismatch: got %q", got)
	}

	// Dynamic remap v1 from phys:A -> phys:B without closing tap1
	if _, err := mgr.Remap("v1", "phys:B", "MOCK_B", false); err != nil {
		t.Fatal(err)
	}
	fb.injectRX("phys:B", []byte("HELLO_B"))
	n1, _ = tap1.Read(buf1)
	if string(buf1[:n1]) != "HELLO_B" {
		t.Fatalf("expected v1 to receive HELLO_B after live remap, got %q", buf1[:n1])
	}
	_, _ = tap1.Write([]byte("TO_B"))
	if got := string(fb.written("phys:B")); got != "TO_B" {
		t.Fatalf("expected TX routed to phys:B after remap, got %q", got)
	}
}

func TestChainingPeerModeAndCycleRejection(t *testing.T) {
	fb := newFakeBackend()
	mgr := NewManager(fb, Hooks{})
	defer mgr.CloseAll()

	if _, err := mgr.Create(config.VirtualPortConfig{ID: "a", Name: "A", TargetKey: "phys:1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Create(config.VirtualPortConfig{ID: "b", Name: "B", TargetKey: KeyFor("a")}); err != nil {
		t.Fatal(err)
	}

	// Self-map & cycle rejection
	if _, err := mgr.Remap("a", KeyFor("a"), "A", false); err == nil {
		t.Fatal("expected self-map to be rejected")
	}
	if _, err := mgr.Remap("a", KeyFor("b"), "B", false); err == nil {
		t.Fatal("expected cycle A->B->A to be rejected")
	}

	// Chain test: phys:1 -> A -> B
	tapB, err := mgr.OpenTap("b")
	if err != nil {
		t.Fatal(err)
	}
	defer tapB.Close()
	fb.injectRX("phys:1", []byte("CHAIN"))
	buf := make([]byte, 32)
	n, _ := tapB.Read(buf)
	if string(buf[:n]) != "CHAIN" {
		t.Fatalf("chain RX failed: got %q", buf[:n])
	}
	_, _ = tapB.Write([]byte("UP"))
	if got := string(fb.written("phys:1")); got != "UP" {
		t.Fatalf("chain TX failed: got %q", got)
	}

	// Remap A to unmapped -> A <-> B becomes a live peer null-modem bridge!
	if _, err := mgr.Remap("a", "", "", false); err != nil {
		t.Fatal(err)
	}
	tapA, err := mgr.OpenTap("a")
	if err != nil {
		t.Fatal(err)
	}
	defer tapA.Close()
	_, _ = tapB.Write([]byte("PING"))
	nA, _ := tapA.Read(buf)
	if string(buf[:nA]) != "PING" {
		t.Fatalf("peer B->A failed: got %q", buf[:nA])
	}
	_, _ = tapA.Write([]byte("PONG"))
	nB, _ := tapB.Read(buf)
	if string(buf[:nB]) != "PONG" {
		t.Fatalf("peer A->B failed: got %q", buf[:nB])
	}
}

func TestLinuxPTYOpenCloseReopenAndBinaryIntegrity(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux PTY test")
	}
	fb := newFakeBackend()
	mgr := NewManager(fb, Hooks{})
	defer mgr.CloseAll()

	link := filepath.Join(t.TempDir(), "virtual-tty")
	info, err := mgr.Create(config.VirtualPortConfig{
		ID:          "ptytest",
		Name:        "PTY Test",
		SymlinkPath: link,
		TargetKey:   "phys:1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if info.OSPath == "" {
		t.Fatal("expected non-empty OSPath on Linux")
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("expected symlink at %s: %v", link, err)
	}

	// Open, write binary bytes including CR/LF/CTRL-C/XOFF, close, reopen!
	payload := []byte{0xAA, 0x55, 0x0D, 0x0A, 0x03, 0x11, 0x13, 0xFF}
	slave, err := os.OpenFile(info.OSPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open slave %s: %v", info.OSPath, err)
	}
	if _, err := slave.Write(payload); err != nil {
		_ = slave.Close()
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	_ = slave.Close()

	if got := fb.written("phys:1"); !bytes.Equal(got, payload) {
		t.Fatalf("binary PTY TX mismatch: got %x want %x", got, payload)
	}

	// Reopen slave after EIO cycle and verify RX still arrives.
	time.Sleep(100 * time.Millisecond)
	slave2, err := os.OpenFile(link, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("reopen symlink %s: %v", link, err)
	}
	defer slave2.Close()
	fb.injectRX("phys:1", []byte("REOPEN_OK"))
	buf := make([]byte, 32)
	_ = slave2.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	n, err := slave2.Read(buf)
	if err != nil || string(buf[:n]) != "REOPEN_OK" {
		t.Fatalf("reopened slave RX failed: n=%d got=%q err=%v", n, buf[:n], err)
	}
}
