//go:build darwin || freebsd || netbsd || openbsd

package presentation

import "golang.org/x/sys/unix"

const getModes, setModes = unix.TIOCGETA, unix.TIOCSETA
