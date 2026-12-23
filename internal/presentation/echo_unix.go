//go:build linux || darwin || freebsd || netbsd || openbsd

package presentation

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// silenceEcho stops the terminal drawing what is typed, which would scroll a
// pinned display, until restore is called. The terminal still turns Ctrl-C into
// an interrupt.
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
