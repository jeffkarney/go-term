//go:build darwin

package vport

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

type ptyDevice struct {
	masterFd    int
	slavePath   string
	symlinkPath string
	onTX        func([]byte)
	stopCh      chan struct{}
	doneCh      chan struct{}
	mu          sync.Mutex
	closed      bool
}

func openPTY(symlinkPath string, onTX func([]byte)) (*ptyDevice, error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.TIOCPTYGRANT), 0); errno != 0 {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("grant pty: %w", errno)
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.TIOCPTYUNLK), 0); errno != 0 {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("unlock pty: %w", errno)
	}
	var nameBuf [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.TIOCPTYGNAME), uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("query pty name: %w", errno)
	}
	slavePath := strings.TrimRight(string(nameBuf[:]), "\x00")

	if sfd, err := unix.Open(slavePath, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0); err == nil {
		if t, err := unix.IoctlGetTermios(sfd, unix.TIOCGETA); err == nil {
			t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF
			t.Oflag &^= unix.OPOST
			t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
			t.Cflag &^= unix.CSIZE | unix.PARENB
			t.Cflag |= unix.CS8
			t.Cc[unix.VMIN] = 1
			t.Cc[unix.VTIME] = 0
			_ = unix.IoctlSetTermios(sfd, unix.TIOCSETA, t)
		}
		_ = unix.Close(sfd)
	}

	createdLink := ""
	if symlinkPath != "" {
		if err := os.MkdirAll(filepath.Dir(symlinkPath), 0o755); err == nil {
			if fi, err := os.Lstat(symlinkPath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
				_ = os.Remove(symlinkPath)
			}
			if err := os.Symlink(slavePath, symlinkPath); err == nil {
				createdLink = symlinkPath
			}
		}
	}

	d := &ptyDevice{
		masterFd:    fd,
		slavePath:   slavePath,
		symlinkPath: createdLink,
		onTX:        onTX,
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}
	go d.readLoop()
	return d, nil
}

func (d *ptyDevice) OSPath() string { return d.slavePath }

func (d *ptyDevice) WriteRX(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return unix.EBADF
	}
	_, err := unix.Write(d.masterFd, data)
	if err == unix.EAGAIN || err == unix.EIO {
		return nil
	}
	return err
}

func (d *ptyDevice) readLoop() {
	defer close(d.doneCh)
	buf := make([]byte, 4096)
	for {
		select {
		case <-d.stopCh:
			return
		default:
		}
		fds := []unix.PollFd{{Fd: int32(d.masterFd), Events: unix.POLLIN}}
		nReady, err := unix.Poll(fds, 50)
		if err != nil || nReady <= 0 || fds[0].Revents&unix.POLLIN == 0 {
			time.Sleep(25 * time.Millisecond)
			continue
		}
		n, err := unix.Read(d.masterFd, buf)
		if n > 0 && d.onTX != nil {
			cp := make([]byte, n)
			copy(cp, buf[:n])
			d.onTX(cp)
		} else if err != nil {
			time.Sleep(40 * time.Millisecond)
		}
	}
}

func (d *ptyDevice) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.stopCh)
	fd := d.masterFd
	link := d.symlinkPath
	d.mu.Unlock()

	<-d.doneCh
	err := unix.Close(fd)
	if link != "" {
		if fi, lerr := os.Lstat(link); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(link)
		}
	}
	return err
}
