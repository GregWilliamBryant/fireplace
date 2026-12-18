//go:build darwin || freebsd || netbsd || openbsd

package presentation

import "golang.org/x/sys/unix"

const getModes, setModes, flushModes = unix.TIOCGETA, unix.TIOCSETA, unix.TIOCSETAF
