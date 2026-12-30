//go:build windows

package main

import (
	"context"
	"math"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

func diskGB(b int64) float64 { return math.Round(float64(b)/(1<<30)*100) / 100 } // like Explorer

func snapshotsIn(string) int { return 0 }

func systemDrive() string {
	if d := os.Getenv("SystemDrive"); len(d) == 2 {
		return strings.ToUpper(d) + `\`
	}
	return `C:\`
}

// listDrives: fixed and removable drives with a lettered volume, and how much of each is used.
func listDrives() []diskEntry {
	mask, _, _ := kernel32.NewProc("GetLogicalDrives").Call()
	out := []diskEntry{}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := syscall.UTF16PtrFromString(root)
		if t, _, _ := kernel32.NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(p))); t != 2 && t != 3 {
			continue
		}
		var avail, total, free uint64
		if r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free))); r == 0 {
			continue
		}
		used := int64(total - free)
		out = append(out, diskEntry{Name: root[:2], Path: root, GB: diskGB(used), Bytes: used, Dir: true})
	}
	return out
}

// measureDrive reads the MFT; any drive without one (or with one we can't read) is walked instead.
func measureDrive(ctx context.Context, root string, progress func(int)) (*diskTree, error) {
	if t, err := readMFT(ctx, root, progress); err == nil {
		return t, nil
	} else if mftProblem != nil {
		mftProblem(err)
	}
	t, err := walkTree(ctx, root, nil, progress)
	if t != nil {
		t.how = "folders"
	}
	return t, err
}

var mftProblem func(error) // for tests

func readMFT(ctx context.Context, root string, progress func(int)) (*diskTree, error) {
	f, err := os.Open(`\\.\` + root[:2])
	if err != nil {
		return nil, err
	}
	defer f.Close()
	v, err := openNTFS(f)
	if err != nil {
		return nil, err
	}
	t, err := v.tree(ctx, root, progress)
	if t != nil {
		t.how = "mft"
	}
	return t, err
}

// fileUse is a file's size; ok is false for junctions, which look like odd files.
func fileUse(fi os.FileInfo) (size int64, link [2]uint64, ok bool) {
	if d, isWin := fi.Sys().(*syscall.Win32FileAttributeData); isWin && !fi.IsDir() && d.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return 0, link, false
	}
	return fi.Size(), link, true
}

func fileTimes(_ string, fi os.FileInfo) (created, accessed int64) {
	d, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return 0, 0
	}
	return max(d.CreationTime.Nanoseconds()/1e9, 0), max(d.LastAccessTime.Nanoseconds()/1e9, 0)
}

// accessTracked: Windows can be set not to record when files are opened (often so on big drives).
func accessTracked(string) bool {
	var key syscall.Handle
	p, _ := syscall.UTF16PtrFromString(`SYSTEM\CurrentControlSet\Control\FileSystem`)
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, p, 0, syscall.KEY_READ, &key) != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	name, _ := syscall.UTF16PtrFromString("NtfsDisableLastAccessUpdate")
	var typ, v uint32
	n := uint32(4)
	if syscall.RegQueryValueEx(key, name, nil, &typ, (*byte)(unsafe.Pointer(&v)), &n) != nil {
		return false
	}
	return v&1 == 0 // 1 and 3: off, by the user or by Windows
}

// usualFolders are the places that usually hold the space: user folders, programs, Windows, and
// anything unusual at the top of the drive.
func usualFolders(t *diskTree) []string {
	var out []string
	users := t.root + `Users\`
	for _, u := range t.children(t.root + "Users") {
		switch strings.ToLower(u) {
		case "public", "default", "default user", "all users":
			continue
		}
		for _, sub := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Videos", "Music", "OneDrive", `AppData\Local`, `AppData\Roaming`} {
			out = append(out, users+u+`\`+sub)
		}
	}
	for _, d := range t.children(t.root) {
		switch strings.ToLower(d) {
		case "users", "$recycle.bin", "system volume information", "recovery", "$winreagent", "perflogs", "config.msi":
		default:
			out = append(out, t.root+d)
		}
	}
	return out
}
