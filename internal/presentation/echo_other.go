//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd

package presentation

import "io"

// silenceEcho does nothing here: a Windows console echoes only what is being
// read, and nothing reads it.
func silenceEcho(io.Writer) (restore func()) { return func() {} }
