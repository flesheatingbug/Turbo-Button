//go:build linux

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const snapperLog = "/var/log/snapper.log"

// snapperSubvolume is the folder Snapper's "root" config covers, normally "/". Empty = no such config.
func snapperSubvolume(ctx context.Context) string {
	return parseSnapperRoot(out(ctx, 10*time.Second, "snapper", "list-configs"))
}

func parseSnapperRoot(list string) string {
	for _, l := range strings.Split(list, "\n") {
		name, at, ok := strings.Cut(strings.ReplaceAll(l, "│", "|"), "|")
		if ok && strings.TrimSpace(name) == "root" {
			return strings.TrimSpace(at)
		}
	}
	return ""
}

// swapFileBlocking finds a swap file in use on the same Btrfs subvolume as dir. Btrfs refuses to
// snapshot such a subvolume, and Snapper then only says "Creating snapshot failed."
func swapFileBlocking(dir string) string {
	const btrfsMagic = 0x9123683E
	var fs syscall.Statfs_t
	var sub, st syscall.Stat_t
	if syscall.Statfs(dir, &fs) != nil || uint32(fs.Type) != btrfsMagic || syscall.Stat(dir, &sub) != nil {
		return ""
	}
	b, _ := os.ReadFile("/proc/swaps")
	for _, p := range swapFiles(string(b)) {
		if syscall.Stat(p, &st) == nil && st.Dev == sub.Dev { // each subvolume has its own device number
			return p
		}
	}
	return ""
}

func swapFiles(procSwaps string) []string {
	var files []string
	for _, l := range strings.Split(procSwaps, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[1] == "file" {
			files = append(files, decodeMountPath(f[0]))
		}
	}
	return files
}

func swapFileError(p string) error {
	return fmt.Errorf("no snapshot was made: the swap file %s is in use on the same Btrfs subvolume as the system, and Btrfs can't snapshot that. Move the swap file to a subvolume of its own and snapshots will work", p)
}

func snapperCreate(ctx context.Context, dir string, onLine func(string)) error {
	if p := swapFileBlocking(dir); p != "" {
		return swapFileError(p)
	}
	var from int64
	if fi, err := os.Stat(snapperLog); err == nil {
		from = fi.Size()
	}
	err := stream(ctx, onLine, nil, "snapper", "-c", "root", "create", "-d", "Turbo Button - before changes", "--cleanup-algorithm", "number")
	if err == nil {
		return nil
	}
	// Snapper keeps the reason (disk full, read-only...) in its log.
	if f, e := os.Open(snapperLog); e == nil {
		defer f.Close()
		if fi, e := f.Stat(); e == nil && fi.Size() < from {
			from = 0 // the log was rotated
		}
		f.Seek(from, io.SeekStart)
		b, _ := io.ReadAll(io.LimitReader(f, 256*1024))
		if why := snapperReason(string(b)); why != "" {
			onLine("Snapper's log: " + why)
			return fmt.Errorf("%w (%s)", err, why)
		}
	}
	return err
}

// Older versions write "… ERR libsnapper(1) Btrfs.cc(f):3 - why", newer ones "… <3> Btrfs.cc(f):3 why".
var snapperErr = regexp.MustCompile(`(?m)^\S.*? (?:ERR|<3>) .*?\):\d+ (?:- )?(.+)$`)

func snapperReason(log string) string {
	m := snapperErr.FindAllStringSubmatch(log, -1)
	if len(m) == 0 {
		return ""
	}
	return strings.TrimSpace(m[len(m)-1][1])
}
