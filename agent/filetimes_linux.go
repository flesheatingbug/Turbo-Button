package main

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

func accessTime(fi os.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int64(st.Atim.Sec)
	}
	return 0
}

// birthTime asks statx for the creation time, which the older stat calls don't have. 0 = not kept.
func birthTime(p string) int64 {
	nr := map[string]uintptr{"amd64": 332, "arm64": 291}[runtime.GOARCH]
	b, err := syscall.BytePtrFromString(p)
	if nr == 0 || err != nil {
		return 0
	}
	const (
		atCwd     = -100
		noFollow  = 0x100
		wantBtime = 0x800
	)
	var stx struct {
		mask  uint32
		_     [76]byte // up to stx_btime at offset 80
		btime int64
		_     [168]byte
	}
	cwd := atCwd
	if _, _, e := syscall.Syscall6(nr, uintptr(cwd), uintptr(unsafe.Pointer(b)), noFollow, wantBtime, uintptr(unsafe.Pointer(&stx)), 0); e != 0 || stx.mask&wantBtime == 0 {
		return 0
	}
	return stx.btime
}
