//go:build linux

package vport

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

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

	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("unlock pty (TIOCSPTLCK): %w", err)
	}

	ptyNum, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("query pty index (TIOCGPTN): %w", err)
	}
	slavePath := fmt.Sprintf("/dev/pts/%d", ptyNum)

	// Set raw mode on the slave side so binary payloads pass untouched.
	if sfd, err := unix.Open(slavePath, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0); err == nil {
		if t, err := unix.IoctlGetTermios(sfd, unix.TCGETS); err == nil {
			t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF
			t.Oflag &^= unix.OPOST
			t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
			t.Cflag &^= unix.CSIZE | unix.PARENB
			t.Cflag |= unix.CS8
			t.Cc[unix.VMIN] = 1
			t.Cc[unix.VTIME] = 0
			_ = unix.IoctlSetTermios(sfd, unix.TCSETS, t)
		}
		_ = unix.Close(sfd)
	}

	createdLink := ""
	if symlinkPath != "" {
		dir := filepath.Dir(symlinkPath)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("create symlink dir %s: %w", dir, err)
		}
		if fi, err := os.Lstat(symlinkPath); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				_ = os.Remove(symlinkPath)
			} else {
				_ = unix.Close(fd)
				return nil, fmt.Errorf("symlink path %s already exists and is not a symlink", symlinkPath)
			}
		}
		if err := os.Symlink(slavePath, symlinkPath); err != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("create symlink %s -> %s: %w", symlinkPath, slavePath, err)
		}
		createdLink = symlinkPath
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
	// Non-blocking write with short retry so an unattached slave never stalls routing.
	offset := 0
	for offset < len(data) {
		n, err := unix.Write(d.masterFd, data[offset:])
		if n > 0 {
			offset += n
			continue
		}
		if err == unix.EINTR {
			continue
		}
		if err == unix.EAGAIN || err == unix.EIO {
			return nil
		}
		return err
	}
	return nil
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
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			time.Sleep(40 * time.Millisecond)
			continue
		}
		if nReady <= 0 {
			continue
		}
		if fds[0].Revents&(unix.POLLHUP|unix.POLLERR) != 0 && fds[0].Revents&unix.POLLIN == 0 {
			// No external process currently holds slave open; stay alive and retry.
			time.Sleep(40 * time.Millisecond)
			continue
		}
		if fds[0].Revents&unix.POLLIN == 0 {
			continue
		}

		n, err := unix.Read(d.masterFd, buf)
		if n > 0 {
			if d.onTX != nil {
				cp := make([]byte, n)
				copy(cp, buf[:n])
				d.onTX(cp)
			}
			continue
		}
		if err == unix.EIO || err == unix.EAGAIN || err == unix.EINTR {
			time.Sleep(40 * time.Millisecond)
			continue
		}
		if err != nil {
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
