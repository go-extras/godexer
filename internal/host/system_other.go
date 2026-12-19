//go:build !unix

package host

import (
	"io/fs"
	"os"
)

// interrupt ends a process. This system has no signal that asks for it.
func interrupt(p *os.Process) error { return p.Kill() }

// keepOwner does nothing. This system gives a file its owner.
func keepOwner(*os.File, fs.FileInfo) error { return nil }
