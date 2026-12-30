//go:build !windows

package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func diskGB(b int64) float64 { return math.Round(float64(b)/1e9*100) / 100 } // decimal, like df -H

func systemDrive() string { return "/" }

func listDrives() []diskEntry {
	var st syscall.Statfs_t
	var used int64
	if syscall.Statfs("/", &st) == nil {
		used = int64(st.Blocks-st.Bfree) * int64(st.Bsize)
	}
	return []diskEntry{{Name: "/", Path: "/", GB: diskGB(used), Bytes: used, Dir: true}}
}

func measureDrive(ctx context.Context, root string, progress func(int)) (*diskTree, error) {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	leave := mountsToSkip(string(b))
	t, err := walkTree(ctx, root, func(p string) bool { return leave[p] }, progress)
	if t != nil {
		t.how = "folders"
	}
	return t, err
}

// mountsToSkip: everything that isn't a real local disk (kernel, memory, network and image mounts),
// and second mounts of a disk that's already counted.
func mountsToSkip(mountinfo string) map[string]bool {
	leave, seen := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(mountinfo, "\n") {
		left, right, ok := strings.Cut(l, " - ")
		f, r := strings.Fields(left), strings.Fields(right)
		if !ok || len(f) < 5 || len(r) < 2 {
			continue
		}
		at := decodeMountPath(f[4])
		if at == "/" {
			seen[f[2]] = true
			if r[0] == "btrfs" {
				seen[f[2]] = false
				seen[f[2]+f[3]] = true
			}
			continue
		}
		key := f[2] // device
		if r[0] == "btrfs" {
			key += f[3] // subvolumes share a device but hold different files
		}
		switch r[0] {
		case "ext2", "ext3", "ext4", "btrfs", "xfs", "f2fs", "jfs", "reiserfs", "bcachefs", "zfs", "vfat", "exfat", "ntfs", "ntfs3", "fuseblk":
			leave[at] = seen[key]
			seen[key] = true
		default:
			leave[at] = true
		}
	}
	return leave
}

const btrfsMagic = 0x9123683E

// snapshotsIn is how many Btrfs snapshots a folder keeps, in the layouts of Snapper
// (.snapshots/<number>/snapshot) and Timeshift (timeshift-btrfs/snapshots/<date>). Each one looks
// like a full copy of the system but shares most of its data with it, so adding them up would
// give many times the space they really take.
func snapshotsIn(p string) int {
	var pattern string
	switch filepath.Base(p) {
	case ".snapshots":
		pattern = "*/snapshot"
	case "timeshift-btrfs":
		pattern = "snapshots/*/@*"
	default:
		return 0
	}
	var fs syscall.Statfs_t
	if syscall.Statfs(p, &fs) != nil || uint32(fs.Type) != btrfsMagic {
		return 0
	}
	found, _ := filepath.Glob(filepath.Join(p, pattern))
	in := map[string]bool{}
	for _, f := range found {
		var st syscall.Stat_t
		if syscall.Lstat(f, &st) == nil && st.Ino == 256 { // the top of a subvolume
			in[filepath.Dir(f)] = true
		}
	}
	return len(in)
}

// fileUse is the disk space a file takes, and its identity when it has several names.
func fileUse(fi os.FileInfo) (size int64, link [2]uint64, ok bool) {
	if !fi.Mode().IsRegular() {
		return 0, link, false
	}
	st, isUnix := fi.Sys().(*syscall.Stat_t)
	if !isUnix {
		return fi.Size(), link, true
	}
	if st.Nlink > 1 {
		link = [2]uint64{uint64(st.Dev), uint64(st.Ino)}
	}
	return int64(st.Blocks) * 512, link, true
}

func fileTimes(p string, fi os.FileInfo) (created, accessed int64) {
	return birthTime(p), accessTime(fi)
}

// accessTracked: many Linux systems mount with noatime, which never records when files are opened.
func accessTracked(p string) bool {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	return atimeOn(string(b), p)
}

func atimeOn(mountinfo, p string) bool {
	best, on := "", false
	for _, l := range strings.Split(mountinfo, "\n") {
		f := strings.Fields(l)
		if len(f) < 6 {
			continue
		}
		at := decodeMountPath(f[4])
		if len(at) >= len(best) && (p == at || strings.HasPrefix(p, strings.TrimSuffix(at, "/")+"/")) {
			best, on = at, !strings.Contains(","+f[5]+",", ",noatime,")
		}
	}
	return on
}

func decodeMountPath(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

func usualFolders(t *diskTree) []string {
	var out []string
	for _, u := range userHomes() {
		for _, d := range t.children(u) {
			out = append(out, filepath.Join(u, d))
		}
		for _, sub := range []string{".local/share", ".var/app"} {
			out = append(out, filepath.Join(u, sub))
		}
	}
	return append(out, "/var/lib", "/var/cache", "/var/log", "/opt", "/usr", "/srv", "/var/lib/docker", "/var/lib/flatpak", "/var/lib/snapd")
}
