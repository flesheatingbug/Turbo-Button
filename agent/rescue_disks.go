//go:build linux

package main

// Rescue mode's disks: finding partitions, opening them without changing anything, making one
// writable for a single repair, and unlocking encrypted ones.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// part is one file system (or locked container) on an attached drive.
type part struct {
	Path  string `json:"path"`
	FS    string `json:"fs"`
	Label string `json:"label,omitempty"`
	Size  int64  `json:"size"`
	Model string `json:"model,omitempty"`
	USB   bool   `json:"usb,omitempty"`

	mount, partType, disk string
	boot, open            bool // boot: on the drive this system started from. open: a locked one that has been unlocked
}

func (p part) lockName() string {
	switch {
	case strings.EqualFold(p.FS, "BitLocker"):
		return "BitLocker"
	case p.FS == "crypto_LUKS":
		return "Linux LUKS"
	}
	return ""
}

func (p part) describe() string {
	s := fmt.Sprintf("%-16s %9s  %s", p.Path, humanBytes(float64(p.Size)), firstNonEmpty(p.lockName(), p.FS))
	if p.Label != "" {
		s += " \"" + p.Label + "\""
	}
	if p.Model != "" {
		s += ", " + p.Model
	}
	if p.USB {
		s += " (USB)"
	}
	return s
}

type lsblkDev struct {
	Path     string     `json:"path"`
	FS       string     `json:"fstype"`
	Label    string     `json:"label"`
	Mount    string     `json:"mountpoint"`
	Size     int64      `json:"size"`
	Type     string     `json:"type"`
	Model    string     `json:"model"`
	Tran     string     `json:"tran"`
	PartType string     `json:"parttype"`
	Children []lsblkDev `json:"children"`
}

func rescueParts(ctx context.Context) []part {
	// NAME is what makes lsblk print a tree, with partitions and unlocked volumes under their drive.
	return parseParts([]byte(out(ctx, 20*time.Second, "lsblk", "-J", "-b", "-o", "NAME,PATH,FSTYPE,LABEL,MOUNTPOINT,SIZE,TYPE,MODEL,TRAN,PARTTYPE")), ventoyParts())
}

// ventoyParts names the partition that Ventoy started this system from. Ventoy lays the ISO over it as
// a device of its own, and hides its second partition, so its label can't be relied on.
func ventoyParts() []string {
	dm, err := filepath.EvalSymlinks("/dev/mapper/ventoy")
	if err != nil {
		return nil
	}
	ents, _ := os.ReadDir(filepath.Join("/sys/block", filepath.Base(dm), "slaves"))
	var l []string
	for _, e := range ents {
		l = append(l, "/dev/"+e.Name())
	}
	return l
}

func parseParts(b []byte, bootParts []string) []part {
	var l struct {
		Devs []lsblkDev `json:"blockdevices"`
	}
	if json.Unmarshal(b, &l) != nil {
		return nil
	}
	var parts []part
	seen := map[string]bool{}
	for _, d := range l.Devs {
		if d.Type == "loop" || d.Type == "rom" || strings.HasPrefix(d.Path, "/dev/zram") || strings.HasPrefix(d.Path, "/dev/ram") {
			continue
		}
		boot := false
		var walk func(x lsblkDev)
		first := len(parts)
		walk = func(x lsblkDev) {
			// Ventoy's stick, or one that the ISO itself was written to.
			if slices.Contains(bootParts, x.Path) || x.Path == "/dev/mapper/VentoyPart" || x.Mount == "/cdrom" {
				boot = true
			}
			if x.FS != "" && !strings.HasSuffix(x.FS, "_member") && x.FS != "swap" && !seen[x.Path] {
				seen[x.Path] = true
				parts = append(parts, part{Path: x.Path, FS: x.FS, Label: x.Label, Size: x.Size, Model: strings.TrimSpace(d.Model),
					USB: d.Tran == "usb", mount: x.Mount, partType: x.PartType, disk: d.Path, open: len(x.Children) > 0})
			}
			for _, c := range x.Children {
				walk(c)
			}
		}
		walk(d)
		for i := first; i < len(parts); i++ {
			parts[i].boot = boot
		}
	}
	return parts
}

// mountOpts opens a file system without writing to it: ext, XFS and Btrfs would otherwise replay
// their journal even when mounted read-only.
func mountOpts(fs string, write bool) []string {
	switch fs {
	case "ntfs":
		if write {
			return []string{"-t", "ntfs-3g", "-o", "rw"}
		}
		return []string{"-t", "ntfs-3g", "-o", "ro"}
	case "ext2", "ext3", "ext4":
		if !write {
			return []string{"-o", "ro,noload"}
		}
	case "xfs":
		if !write {
			return []string{"-o", "ro,norecovery"}
		}
	case "btrfs":
		if !write {
			return []string{"-o", "ro,subvolid=5,rescue=nologreplay"}
		}
		return []string{"-o", "rw,subvolid=5"}
	}
	if write {
		return []string{"-o", "rw"}
	}
	return []string{"-o", "ro"}
}

func mountIt(ctx context.Context, dev, fs, mp string, write bool, extra ...string) error {
	if err := os.MkdirAll(mp, 0755); err != nil {
		return err
	}
	args := mountOpts(fs, write)
	if len(extra) > 0 {
		args[len(args)-1] += "," + strings.Join(extra, ",")
	}
	return tryRun(ctx, 2*time.Minute, "mount", append(args, dev, mp)...)
}

// tryRun runs a command and puts what it said into the error.
func tryRun(ctx context.Context, timeout time.Duration, name string, args ...string) error {
	c, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(c, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	b, err := cmd.CombinedOutput()
	if s := strings.TrimSpace(string(b)); err != nil && s != "" {
		return errors.New(s)
	}
	return err
}

func mountName(dev string) string {
	return "/mnt/turbo-" + strings.TrimPrefix(filepath.Base(dev), "turbo-") // an unlocked volume is named after its partition
}

// mountPart opens one partition read-only and returns where.
func mountPart(ctx context.Context, p part) (string, error) {
	if p.mount != "" {
		return p.mount, nil
	}
	mp := mountName(p.Path)
	if isMounted(mp) {
		return mp, nil
	}
	return mp, mountIt(ctx, p.Path, p.FS, mp, false)
}

// mountParts opens every partition of the given kinds read-only. It leaves out the drive this system
// started from, and returns the encrypted ones that are still locked.
func mountParts(ctx context.Context, onLine func(string), kinds ...string) (mounts []string, locked []part) {
	for _, p := range rescueParts(ctx) {
		if p.lockName() != "" && !p.open {
			locked = append(locked, p)
			continue
		}
		wanted := false
		for _, k := range kinds {
			wanted = wanted || strings.EqualFold(k, p.FS)
		}
		if !wanted || p.boot {
			continue
		}
		mp, err := mountPart(ctx, p)
		if err != nil {
			onLine("Couldn't open " + p.Path + ": " + firstLine(err.Error()))
			continue
		}
		if p.mount == "" {
			onLine("Opened " + p.Path + " read-only.")
		}
		mounts = append(mounts, mp)
	}
	return mounts, locked
}

func firstLine(s string) string { l, _, _ := strings.Cut(strings.TrimSpace(s), "\n"); return l }

// mountOf finds the mount a path is on: its device, mount point, type and options.
func mountOf(path string) (dev, mp, fs, opts string) {
	b, _ := os.ReadFile("/proc/mounts")
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		at := unescapeMount(f[1])
		if (path == at || strings.HasPrefix(path, strings.TrimSuffix(at, "/")+"/")) && len(at) >= len(mp) {
			dev, mp, fs, opts = unescapeMount(f[0]), at, f[2], f[3]
		}
	}
	return
}

func isRW(opts string) bool { return strings.HasPrefix(opts+",", "rw,") }

// errHibernated: Windows left its file system half-open (hibernation or Fast Startup).
var errHibernated = errors.New("Windows was hibernated or shut down with Fast Startup, so its drive can't be changed safely. To go ahead, that saved session has to be thrown away; unsaved work in it is lost. Files on the drive stay")

// makeWritable reopens the drive that root is on for writing. The returned function puts it back to
// read-only. Only drives that rescue mode opened itself are touched.
func makeWritable(ctx context.Context, root string, dropHibernation bool, onLine func(string)) (func(), error) {
	dev, mp, fs, opts := mountOf(root)
	if isRW(opts) {
		return func() { exec.Command("sync").Run() }, nil
	}
	if !strings.HasPrefix(mp, "/mnt/turbo-") {
		return nil, fmt.Errorf("%s is read-only, and wasn't opened by Turbo Button", root)
	}
	if strings.HasPrefix(fs, "fuse") {
		fs = "ntfs"
	}
	readOnly := func() {
		exec.Command("sync").Run()
		bg := context.Background()
		if err := tryRun(bg, 2*time.Minute, "umount", mp); err != nil {
			onLine("Couldn't close " + mp + ": " + firstLine(err.Error()))
			return
		}
		if err := mountIt(bg, dev, fs, mp, false); err != nil {
			onLine("Couldn't reopen " + dev + ": " + firstLine(err.Error()))
		}
	}
	if err := tryRun(ctx, 2*time.Minute, "umount", mp); err != nil {
		return nil, fmt.Errorf("couldn't reopen %s for writing: %s", dev, firstLine(err.Error()))
	}
	writable := func() bool { _, at, _, o := mountOf(mp); return at == mp && isRW(o) }
	// ntfs-3g falls back to read-only by itself when Windows is hibernated, and still reports success.
	err := mountIt(ctx, dev, fs, mp, true)
	if err == nil && writable() {
		return readOnly, nil
	}
	if fs == "ntfs" && dropHibernation {
		if isMounted(mp) {
			tryRun(ctx, 2*time.Minute, "umount", mp)
		}
		onLine("Throwing away the saved Windows session...")
		if err = mountIt(ctx, dev, fs, mp, true, "remove_hiberfile"); err == nil && writable() {
			return readOnly, nil
		}
	}
	if isMounted(mp) {
		readOnly()
	} else {
		mountIt(ctx, dev, fs, mp, false)
	}
	switch {
	case err != nil:
		return nil, fmt.Errorf("couldn't open %s for writing: %s", dev, firstLine(err.Error()))
	case fs == "ntfs" && !dropHibernation:
		return nil, errHibernated
	}
	return nil, fmt.Errorf("%s only opens read-only, so it can't be changed. Its file system may be damaged, or the drive may be failing", dev)
}

// unlockPart opens a BitLocker or LUKS partition with its recovery key or password. Nothing is
// written to it. The key goes over stdin, so it isn't in the process list, and it isn't stored.
func unlockPart(ctx context.Context, p part, key string) error {
	kind := "luks"
	if p.lockName() == "BitLocker" {
		kind = "bitlk"
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(c, "cryptsetup", "open", "--type", kind, "--key-file", "-", p.Path, "turbo-"+filepath.Base(p.Path))
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdin = strings.NewReader(key)
	b, err := cmd.CombinedOutput()
	if err == nil {
		exec.Command("udevadm", "settle", "--timeout=10").Run()
		return nil
	}
	var ex *exec.ExitError
	if errors.As(err, &ex) && ex.ExitCode() == 2 {
		return errors.New("that key doesn't fit this drive")
	}
	return errors.New(firstNonEmpty(firstLine(string(b)), err.Error()))
}

const espType = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"

// efiHealth looks at the small EFI partitions, where a UEFI PC starts from.
func efiHealth(ctx context.Context) []map[string]any {
	var l []map[string]any
	for _, p := range rescueParts(ctx) {
		if p.boot || p.FS != "vfat" || !strings.EqualFold(p.partType, espType) {
			continue
		}
		mp, err := mountPart(ctx, p)
		if err != nil {
			l = append(l, map[string]any{"device": p.Path, "error": firstLine(err.Error())})
			continue
		}
		l = append(l, map[string]any{"device": p.Path,
			"windowsLoader": casePath(mp, "EFI", "Microsoft", "Boot", "bootmgfw.efi") != "",
			"windowsBCD":    fileSize(casePath(mp, "EFI", "Microsoft", "Boot", "BCD")) > 0})
	}
	return l
}

// linuxRoot is an installed Linux system on an opened partition.
type linuxRoot struct{ Root, Name, Home string }

func findLinuxRoots(mounts []string) []linuxRoot {
	var l []linuxRoot
	for _, m := range mounts {
		for _, r := range []string{m, filepath.Join(m, "@"), filepath.Join(m, "root"), filepath.Join(m, "@rootfs")} {
			b, err := os.ReadFile(filepath.Join(r, "etc", "os-release"))
			if err != nil { // often a link to ../usr/lib
				if b, err = os.ReadFile(filepath.Join(r, "usr", "lib", "os-release")); err != nil {
					continue
				}
			}
			x := linuxRoot{Root: r, Name: "Linux", Home: filepath.Join(r, "home")}
			for _, line := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
					x.Name = strings.Trim(v, `"'`)
				}
			}
			for _, h := range []string{"@home", "home"} { // Btrfs keeps homes in a volume of their own
				if fi, err := os.Stat(filepath.Join(m, h)); err == nil && fi.IsDir() && r != m {
					x.Home = filepath.Join(m, h)
					break
				}
			}
			l = append(l, x)
			break
		}
	}
	return l
}

// linuxUsers lists the accounts people sign in with, root first.
func linuxUsers(root string) []string {
	users := []string{"root"}
	b, _ := os.ReadFile(filepath.Join(root, "etc", "passwd"))
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, ":")
		var uid int
		if len(f) > 2 {
			fmt.Sscan(f[2], &uid)
		}
		if uid >= 1000 && uid < 60000 {
			users = append(users, f[0])
		}
	}
	return users
}
