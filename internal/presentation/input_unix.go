//go:build linux || darwin || freebsd || netbsd || openbsd

package presentation

import (
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// takeInput stops the terminal drawing what is typed, which would scroll a
// pinned display, until restore is called. keys delivers what is typed, or is
// nil if in is not a terminal fp is in the foreground of.
//
// The terminal is not put in raw mode: it still turns Ctrl-C into an interrupt
// for the whole foreground process group, claude included.
func takeInput(in *os.File, out io.Writer) (keys io.Reader, restore func()) {
	if in != nil {
		if k := newKeyReader(int(in.Fd())); k != nil {
			return k, k.restore
		}
	}
	return nil, silenceEcho(out)
}

func silenceEcho(out io.Writer) (restore func()) {
	f, ok := out.(*os.File)
	if !ok {
		return func() {}
	}
	fd := int(f.Fd())
	modes, err := unix.IoctlGetTermios(fd, getModes)
	if err != nil {
		return func() {}
	}
	quiet := *modes
	quiet.Lflag &^= unix.ECHO | unix.ECHONL
	if unix.IoctlSetTermios(fd, setModes, &quiet) != nil {
		return func() {}
	}
	return func() { _ = unix.IoctlSetTermios(fd, setModes, modes) }
}

func foreground(fd int) bool {
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err == nil && int(int32(group)) == unix.Getpgrp()
}

// keyReader reads a terminal a key at a time. It is deliberately not a file:
// bubbletea puts a terminal file it is given into raw mode.
type keyReader struct {
	fd      int
	saved   unix.Termios
	reading unix.Termios
	done    atomic.Bool
	mu      sync.Mutex // held while the terminal is touched
}

func newKeyReader(fd int) *keyReader {
	modes, err := unix.IoctlGetTermios(fd, getModes)
	if err != nil || !foreground(fd) {
		return nil
	}
	k := &keyReader{fd: fd, saved: *modes, reading: *modes}
	k.reading.Lflag &^= unix.ICANON | unix.ECHO | unix.ECHONL | unix.IEXTEN
	k.reading.Iflag &^= unix.ICRNL | unix.INLCR | unix.IGNCR
	// A read gives up after a tenth of a second, so that restore is not kept
	// waiting for a key.
	k.reading.Cc[unix.VMIN], k.reading.Cc[unix.VTIME] = 0, 1
	if unix.IoctlSetTermios(fd, setModes, &k.reading) != nil {
		return nil
	}
	return k
}

func (k *keyReader) Read(p []byte) (int, error) {
	for {
		started := time.Now()
		n, err := k.read(p)
		if n > 0 || err != nil {
			return n, err
		}
		// Nothing typed. Pause if that was known at once: fp is in the
		// background, or the terminal has gone.
		if time.Since(started) < 10*time.Millisecond {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func (k *keyReader) read(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.done.Load() {
		return 0, io.EOF
	}
	// Reading from the background would stop fp.
	if !foreground(k.fd) {
		return 0, nil
	}
	// A shell puts its own modes back while fp is suspended.
	if modes, err := unix.IoctlGetTermios(k.fd, getModes); err == nil && modes.Lflag&unix.ICANON != 0 {
		_ = unix.IoctlSetTermios(k.fd, setModes, &k.reading)
	}
	n, err := unix.Read(k.fd, p)
	if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
		return 0, nil
	}
	return max(n, 0), err
}

// restore puts the terminal back as it was, discarding keys not yet read so
// that they do not reach the shell.
func (k *keyReader) restore() {
	k.done.Store(true)
	k.mu.Lock()
	defer k.mu.Unlock()
	_ = unix.IoctlSetTermios(k.fd, flushModes, &k.saved)
}
