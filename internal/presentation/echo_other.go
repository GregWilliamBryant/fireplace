//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd

package presentation

import (
	"io"
	"os"
)

// takeInput reads no keys here: a Windows console echoes only what is being
// read, and nothing reads it.
func takeInput(*os.File, io.Writer) (keys io.Reader, restore func()) { return nil, func() {} }
