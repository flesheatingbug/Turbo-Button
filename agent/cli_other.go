//go:build !linux

package main

// runCLI: typed commands exist on Linux only.
func runCLI() (code int, handled bool) { return 0, false }
