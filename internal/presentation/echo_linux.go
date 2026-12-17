package presentation

import "golang.org/x/sys/unix"

const getModes, setModes, flushModes = unix.TCGETS, unix.TCSETS, unix.TCSETSF
