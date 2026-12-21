//go:build linux

package main

// Disk explorer on Linux: list what's inside a folder, and move items to the user's Trash.

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type diskEntry struct {
	Name string  `json:"name"`
	Path string  `json:"path"`
	GB   float64 `json:"gb"`
	Dir  bool    `json:"dir"`
}

const maxDiskEntries = 200

// listDisk measures everything directly inside dir, biggest first.
func listDisk(ctx context.Context, dir string, onLine func(string)) (any, error) {
	dir = filepath.Clean(dir)
	for _, v := range []string{"/proc", "/sys", "/dev"} {
		if dir == v || strings.HasPrefix(dir, v+"/") {
			return nil, fmt.Errorf("%s isn't on a disk", dir)
		}
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	res := []diskEntry{}
	for _, e := range es {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		p := filepath.Join(dir, e.Name())
		if p == "/proc" || p == "/sys" || p == "/dev" {
			continue
		}
		if e.IsDir() {
			onLine("Measuring " + p)
			res = append(res, diskEntry{e.Name(), p, gb(dirSize(p)), true})
		} else if e.Type().IsRegular() {
			if fi, err := e.Info(); err == nil {
				res = append(res, diskEntry{e.Name(), p, gb(fi.Size()), false})
			}
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].GB > res[j].GB })
	total := len(res)
	if total > maxDiskEntries {
		res = res[:maxDiskEntries]
	}
	return map[string]any{"path": dir, "entries": res, "total": total, "note": fmt.Sprintf("%d items in %s", total, dir)}, nil
}

// trashScript runs as the owner of the home folder, never as root: a link swapped in at the last
// moment then can't reach anything that user couldn't already move. $1 = item, $2 = name in the
// Trash, $3 = encoded original path, $4 = date.
const trashScript = `set -e
t="$HOME/.local/share/Trash"
mkdir -p -m 700 "$t/files" "$t/info"
[ ! -e "$t/files/$2" ]
printf '[Trash Info]\nPath=%s\nDeletionDate=%s\n' "$3" "$4" > "$t/info/$2.trashinfo"
if ! mv -nT -- "$1" "$t/files/$2" || [ -e "$1" ] || [ -L "$1" ]; then
  rm -f -- "$t/info/$2.trashinfo"
  exit 1
fi`

func actDeletePath(ctx context.Context, p string, onLine func(string)) (any, error) {
	p = filepath.Clean(p)
	for _, u := range humans() {
		if strings.HasPrefix(p, u.home+"/") {
			return trashFor(ctx, u, p, onLine)
		}
	}
	return nil, fmt.Errorf("only items inside a user's home folder can be deleted")
}

func trashFor(ctx context.Context, u luser, p string, onLine func(string)) (any, error) {
	if err := checkLinuxDelete(u.home, p); err != nil {
		return nil, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	// The path must be what it looks like: no linked folder on the way that leads elsewhere.
	home, err := filepath.EvalSymlinks(u.home)
	if err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return nil, err
	}
	want := filepath.Join(home, strings.TrimPrefix(filepath.Dir(p), u.home))
	if parent != want {
		return nil, fmt.Errorf("%s is reached through a linked folder; delete it on the PC instead", p)
	}
	hi, err := os.Stat(home)
	if err != nil {
		return nil, err
	}
	a, ok1 := fi.Sys().(*syscall.Stat_t)
	b, ok2 := hi.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 || a.Dev != b.Dev {
		return nil, fmt.Errorf("%s is on another drive, so it can't go to the Trash", p)
	}
	size := fi.Size()
	if fi.IsDir() {
		size = dirSize(p)
	}
	name := filepath.Base(p)
	if len(name) > 200 { // leave room for the suffixes
		name = "item"
	}
	name += "." + strconv.FormatInt(time.Now().UnixNano(), 36)
	onLine("Moving to the Trash: " + p)
	cmd := exec.CommandContext(ctx, "sh", "-c", trashScript, "sh", p, name, (&url.URL{Path: p}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
	cmd.Dir = "/"
	cmd.Env = []string{"HOME=" + u.home, "PATH=/usr/bin:/bin", "LC_ALL=C"}
	if os.Geteuid() == 0 {
		lu, err := user.LookupId(strconv.Itoa(u.uid))
		if err != nil {
			return nil, err
		}
		gid, err := strconv.ParseUint(lu.Gid, 10, 32)
		if err != nil {
			return nil, err
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(u.uid), Gid: uint32(gid)}}
	}
	if o, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("couldn't move %s to the Trash: %s", p, strings.TrimSpace(string(o)+" "+err.Error()))
	}
	return map[string]any{"deleted": true, "path": p, "movedBytes": size, "note": "Moved to the Trash. Space is freed when the Trash is emptied."}, nil
}
