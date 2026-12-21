//go:build !linux

package main

import (
	"io"
	"os/exec"
)

func runShell(cmd *exec.Cmd, w io.Writer, stdin func(io.WriteCloser)) error {
	return runPiped(cmd, w, stdin)
}
