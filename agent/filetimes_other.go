//go:build !linux && !windows

package main

import "os"

func accessTime(os.FileInfo) int64 { return 0 }
func birthTime(string) int64       { return 0 }
