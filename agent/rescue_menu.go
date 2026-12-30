//go:build linux

package main

// `turbobutton rescue`: the numbered menu that the bootable rescue USB starts into. It works
// without a network, and asks before anything changes the PC.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const linuxFS = "ext4 ext3 ext2 btrfs xfs"

type rescueMenu struct {
	*cli
	ctx context.Context
}

func (c *cli) rescue([]string) error {
	if !isTTY(os.Stdin) {
		return errors.New("rescue is a menu, so it needs a terminal")
	}
	c.noSnapshot = true
	// Ctrl+C stops the step that is running, never the menu.
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	go func() {
		for range sig {
		}
	}()
	m := &rescueMenu{c, context.Background()}
	items := []struct {
		title string
		run   func() error
	}{
		{"Check why this PC won't start      changes nothing", m.check},
		{"Copy files to another drive", m.copyFiles},
		{"Unlock an encrypted drive          BitLocker or Linux", m.unlock},
		{"Clear a forgotten password         Windows or Linux", m.password},
		{"Restore the Windows registry       from its own backup", m.registry},
		{"Drive health", m.health},
		{"Use the phone app                  needs a network cable", m.phone},
		{"Command line                       for experts", m.shell},
		{"Restart or shut down", m.power},
	}
	for {
		fmt.Fprint(c.ui, "\x1b[H\x1b[2J")
		c.say("%s  %s\n", c.style(green, "TURBO BUTTON RESCUE"), c.style(dim, Version+" build "+Build+", works offline"))
		for i, it := range items {
			c.say("  %s  %s", c.style(bold, strconv.Itoa(i+1)), it.title)
		}
		fmt.Fprint(c.ui, "\nType a number and press Enter: ")
		line, err := c.in.ReadString('\n')
		if err != nil { // the terminal went away
			return nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || n < 1 || n > len(items) {
			continue
		}
		c.say("")
		switch err := items[n-1].run(); {
		case errors.Is(err, errCancelled):
			c.say("Cancelled. Nothing was changed.")
		case err != nil:
			c.say("%s", c.style(red, "That didn't work: "+err.Error()))
		}
		fmt.Fprint(c.ui, "\nPress Enter for the menu. ")
		if _, err := c.in.ReadString('\n'); err != nil {
			return nil
		}
	}
}

func (m *rescueMenu) quiet(l string) { m.say("  %s", m.style(dim, l)) }

// pick shows a numbered list and returns the chosen index. Enter cancels.
func (m *rescueMenu) pick(title string, choices []string) (int, error) {
	m.say("%s", m.style(bold, title))
	for i, x := range choices {
		m.say("  %s  %s", m.style(bold, strconv.Itoa(i+1)), plain(x))
	}
	for {
		fmt.Fprint(m.ui, "\nNumber, or Enter to go back: ")
		s := m.readLine()
		if s == "" {
			return 0, errCancelled
		}
		if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= len(choices) {
			return n - 1, nil
		}
		m.say("Type a number from 1 to %d.", len(choices))
	}
}

func (m *rescueMenu) warnLocked(locked []part) {
	for _, p := range locked {
		m.say("%s", m.style(yellow, p.Path+" is locked with "+p.lockName()+". To look inside, go back and choose 3."))
	}
}

// ---- 1: check ----

func (m *rescueMenu) check() error {
	raw, err := m.do("rescue_scan", nil, m.quiet)
	if err != nil {
		return err
	}
	var r struct {
		Windows []struct {
			Root   string `json:"root"`
			Blue   []bsod `json:"blueScreens"`
			Boot   map[string]any
			Advice []string `json:"recommended"`
		} `json:"windows"`
		Locked []part `json:"locked"`
		EFI    []struct {
			Device string `json:"device"`
			Error  string `json:"error"`
			Loader bool   `json:"windowsLoader"`
			BCD    bool   `json:"windowsBCD"`
		} `json:"efi"`
		Disks []rescueDisk `json:"disks"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	problems := 0
	bad := func(col, s string) { problems++; m.say("  %s", m.style(col, s)) }
	m.say("\n%s", m.style(bold, "What I found"))
	for _, d := range r.Disks {
		if d.Smart == "FAILING" || d.Smart == "warning" {
			bad(map[bool]string{true: red, false: yellow}[d.Smart == "FAILING"], d.line())
		}
	}
	for _, p := range r.Locked {
		bad(yellow, p.Path+" is locked with "+p.lockName()+", so it wasn't checked. Unlock it with 3, then check again.")
	}
	loader := false
	for _, e := range r.EFI {
		loader = loader || e.Loader
		switch {
		case e.Error != "":
			bad(red, "The start-up partition "+e.Device+" can't be read: "+e.Error)
		case e.Loader && !e.BCD:
			bad(red, "Windows' start-up settings (BCD) are missing on "+e.Device+". Rebuild them with bcdboot from a Windows USB.")
		}
	}
	if len(r.EFI) > 0 && !loader && len(r.Windows) > 0 {
		bad(red, "Windows' boot loader is missing from the start-up partition. Rebuild it with bcdboot from a Windows USB.")
	}
	for _, w := range r.Windows {
		m.say("  Windows on %s", plain(strings.TrimPrefix(w.Root, "/mnt/turbo-")))
		for _, a := range w.Advice {
			bad(yellow, "  "+a)
		}
		for i, b := range w.Blue {
			if i == 5 {
				break
			}
			m.say("    Blue screen %s  %s %s", plain(b.When), plain(b.Code), plain(b.Name))
		}
	}
	mounts, _ := mountParts(m.ctx, func(string) {}, strings.Fields(linuxFS)...)
	linux := findLinuxRoots(mounts)
	for _, l := range linux {
		m.say("  %s on %s", plain(l.Name), plain(strings.TrimPrefix(l.Root, "/mnt/turbo-")))
	}
	if len(r.Windows)+len(linux) == 0 && len(r.Locked) == 0 {
		bad(yellow, "No Windows or Linux was found. If a drive is missing from 6 (Drive health), it may be dead or unplugged, or the BIOS may have it in RAID mode.")
	}
	if problems == 0 {
		m.say("  %s", m.style(green, "Nothing wrong that this check can see."))
	}
	return nil
}

// ---- 2: copy files ----

func (m *rescueMenu) copyFiles() error {
	ntfs, locked := mountParts(m.ctx, func(string) {}, "ntfs")
	other, _ := mountParts(m.ctx, func(string) {}, strings.Fields(linuxFS)...)
	m.warnLocked(locked)
	var names, paths []string
	add := func(dir, what string) {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			switch strings.ToLower(e.Name()) {
			case "all users", "default", "default user", "lost+found":
				continue
			}
			if e.IsDir() {
				names, paths = append(names, e.Name()+"  ("+what+")"), append(paths, filepath.Join(dir, e.Name()))
			}
		}
	}
	for _, w := range findWindowsRoots(ntfs) {
		if u := casePath(w, "Users"); u != "" {
			add(u, "Windows user on "+strings.TrimPrefix(w, "/mnt/turbo-"))
		}
	}
	for _, l := range findLinuxRoots(other) {
		add(l.Home, l.Name)
	}
	names = append(names, "Another folder")
	paths = append(paths, "")
	i, err := m.pick("Copy whose files?", names)
	if err != nil {
		return err
	}
	src := paths[i]
	if src == "" {
		m.say("Opened drives:")
		for _, mp := range append(ntfs, other...) {
			m.say("  %s", plain(mp))
		}
		fmt.Fprint(m.ui, "Folder to copy: ")
		if src = m.readLine(); src == "" {
			return errCancelled
		}
		if src, err = filepath.EvalSymlinks(src); err != nil {
			return err
		}
	}
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s isn't a folder", src)
	}
	srcDev, _, _, _ := mountOf(src)

	var to []part
	var labels []string
	boot := false
	for _, p := range rescueParts(m.ctx) {
		boot = boot || p.boot
		if p.boot || p.Path == srcDev || p.lockName() != "" || p.mount == "/" || strings.EqualFold(p.partType, espType) ||
			!slices.Contains(append(strings.Fields(linuxFS), "ntfs", "exfat", "vfat"), p.FS) {
			continue
		}
		to, labels = append(to, p), append(labels, p.describe())
	}
	if boot {
		m.say("%s", m.style(dim, "The stick you started from can't be used, so plug in another USB drive if you need one."))
	}
	if len(to) == 0 {
		return errors.New("there's no other drive to copy to. Plug one in and choose 2 again")
	}
	if i, err = m.pick("Copy to which drive?", labels); err != nil {
		return err
	}
	dst := to[i]
	m.say("Measuring...")
	args := []string{"-s", "-B1"}
	appData := casePath(src, "AppData")
	if appData != "" {
		args = append(args, "--exclude="+filepath.Base(appData))
	}
	var need int64
	fmt.Sscan(out(m.ctx, 30*time.Minute, "du", append(args, src)...), &need)

	mp, err := mountPart(m.ctx, dst)
	if err != nil {
		return err
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(mp, &st); err != nil {
		return err
	}
	free := int64(st.Bavail) * int64(st.Bsize)
	m.say("%s to copy, %s free on %s.", humanBytes(float64(need)), humanBytes(float64(free)), dst.Path)
	if appData != "" {
		m.say("AppData (program settings and caches) is left out.")
	}
	if dst.FS == "vfat" {
		m.say("%s", m.style(yellow, "That drive is FAT32, which can't hold files over 4 GB. Those will be skipped."))
	}
	if need > free {
		return errors.New("it won't fit on that drive")
	}
	if err := m.confirm("Start copying?"); err != nil {
		return err
	}
	done, err := m.writable(mp)
	if err != nil {
		return err
	}
	defer done()
	folder := filepath.Join(mp, "Rescued "+filepath.Base(src)+" "+time.Now().Format("2006-01-02 1504"))
	if err := os.Mkdir(folder, 0755); err != nil {
		return err
	}
	// No owners or links: FAT and exFAT can't hold them. Files that can't be read are skipped and listed.
	rs := []string{"-rt", "--modify-window=2", "--info=progress2", "--no-inc-recursive"}
	if appData != "" {
		rs = append(rs, "--exclude=/"+filepath.Base(appData))
	}
	cmd := exec.Command("rsync", append(rs, src+"/", folder+"/")...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err = cmd.Run()
	m.say("\nWriting the last of it to the drive...")
	exec.Command("sync").Run()
	at := plain(filepath.Base(folder)) + " on " + dst.Path
	var ex *exec.ExitError
	switch {
	case err == nil:
		m.say("%s", m.style(green, "✓ Copied to \""+at+"\"."))
	case errors.As(err, &ex) && (ex.ExitCode() == 23 || ex.ExitCode() == 24):
		m.say("%s", m.style(yellow, "Copied to \""+at+"\", but the files named above couldn't be copied."))
	default:
		return fmt.Errorf("the copy stopped early. What was copied is in \"%s\"", at)
	}
	return nil
}

// writable is makeWritable with the hibernation question.
func (m *rescueMenu) writable(root string) (func(), error) {
	done, err := makeWritable(m.ctx, root, false, m.quiet)
	if errors.Is(err, errHibernated) {
		m.say("%s", m.style(yellow, err.Error()+"."))
		if err := m.confirm("Throw it away and go ahead?"); err != nil {
			return nil, err
		}
		return makeWritable(m.ctx, root, true, m.quiet)
	}
	return done, err
}

// repair runs a catalog fix on an offline system, asking about hibernation if that's in the way.
func (m *rescueMenu) repair(id string, params map[string]string) error {
	_, err := m.do(id, params, m.quiet)
	if errors.Is(err, errHibernated) {
		m.say("%s", m.style(yellow, err.Error()+"."))
		if err := m.confirm("Throw it away and go ahead?"); err != nil {
			return err
		}
		params["drop_hibernation"] = "true"
		_, err = m.do(id, params, m.quiet)
	}
	if err == nil {
		m.say("%s", m.style(green, "✓ Done."))
	}
	return err
}

// ---- 3: unlock ----

func (m *rescueMenu) unlock() error {
	var locked []part
	var labels []string
	for _, p := range rescueParts(m.ctx) {
		if p.lockName() != "" && !p.open {
			locked, labels = append(locked, p), append(labels, p.describe())
		}
	}
	if len(locked) == 0 {
		m.say("No locked drives were found.")
		return nil
	}
	i, err := m.pick("Unlock which drive?", labels)
	if err != nil {
		return err
	}
	p := locked[i]
	if p.lockName() == "BitLocker" {
		m.say("Type the 48-digit recovery key, or the drive's password if it has one.")
		m.say("The key is usually at https://account.microsoft.com/devices/recoverykey, or with the company's IT.")
		fmt.Fprint(m.ui, "Key: ")
	} else {
		fmt.Fprint(m.ui, "Password (it shows as you type): ")
	}
	line, _ := m.in.ReadString('\n')
	key := strings.TrimRight(line, "\r\n")
	if p.lockName() == "BitLocker" {
		key = bitlockerKey(key)
	}
	if key == "" {
		return errCancelled
	}
	m.say("Unlocking...")
	if err := unlockPart(m.ctx, p, key); err != nil {
		return err
	}
	m.say("%s", m.style(green, "✓ Unlocked until this PC restarts. The other choices now see it."))
	return nil
}

// bitlockerKey accepts the 48 digits with spaces, dashes or nothing between them.
func bitlockerKey(s string) string {
	digits := strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(digits) != 48 || strings.Trim(digits, "0123456789") != "" {
		return s // a password
	}
	var g []string
	for i := 0; i < 48; i += 6 {
		g = append(g, digits[i:i+6])
	}
	return strings.Join(g, "-")
}

// ---- 4 and 5: password, registry ----

func (m *rescueMenu) password() error {
	ntfs, locked := mountParts(m.ctx, func(string) {}, "ntfs")
	other, _ := mountParts(m.ctx, func(string) {}, strings.Fields(linuxFS)...)
	m.warnLocked(locked)
	type target struct {
		root, user string
		windows    bool
	}
	var l []target
	var labels []string
	for _, w := range findWindowsRoots(ntfs) {
		accs, err := rescueAccounts(m.ctx, w, func(string) {})
		if err != nil {
			m.say("%s", m.style(yellow, "Couldn't list the accounts on "+w+": "+err.Error()))
		}
		for _, a := range accs {
			name := a["name"].(string)
			note := "Windows"
			if a["admin"] == true {
				note += ", administrator"
			}
			if a["disabled"] == true {
				note += ", disabled"
			}
			if a["locked"] == true {
				note += ", locked out"
			}
			if a["blank"] == true {
				note += ", already blank"
			}
			l, labels = append(l, target{w, name, true}), append(labels, name+"  ("+note+")")
		}
	}
	for _, r := range findLinuxRoots(other) {
		for _, u := range linuxUsers(r.Root) {
			l, labels = append(l, target{r.Root, u, false}), append(labels, u+"  ("+r.Name+")")
		}
	}
	if len(l) == 0 {
		return errors.New("no accounts were found")
	}
	i, err := m.pick("Clear whose password?", labels)
	if err != nil {
		return err
	}
	t := l[i]
	id := "rescue_clear_linux_password"
	if t.windows {
		id = "rescue_clear_password"
		m.say("This only works for a local account. If %s signs in with a Microsoft account, reset", plain(t.user))
		m.say("it at https://account.live.com/password/reset instead.")
		m.say("%s", m.style(yellow, "Files that Windows encrypted for this user (EFS) and passwords saved in Windows can be lost."))
	}
	if err := m.confirm("Clear the password of " + plain(t.user) + "?"); err != nil {
		return err
	}
	return m.repair(id, map[string]string{"root": t.root, "user": t.user})
}

func (m *rescueMenu) registry() error {
	ntfs, locked := mountParts(m.ctx, func(string) {}, "ntfs")
	m.warnLocked(locked)
	roots := findWindowsRoots(ntfs)
	if len(roots) == 0 {
		return errors.New("no Windows was found")
	}
	root := roots[0]
	if len(roots) > 1 {
		i, err := m.pick("Which Windows?", roots)
		if err != nil {
			return err
		}
		root = roots[i]
	}
	usable := false
	for _, h := range regHives {
		p := casePath(root, "Windows", "System32", "config", "RegBack", h)
		if n := fileSize(p); n > 0 {
			usable = true
			fi, _ := os.Stat(p)
			m.say("  Backup of %-9s %9s  from %s", h, humanBytes(float64(n)), fi.ModTime().Format("2 Jan 2006 15:04"))
		}
	}
	if !usable {
		m.say("This Windows has no registry backup. Windows 10 and 11 stopped making them by default.")
		return nil
	}
	m.say("Only do this if Windows won't start because its registry is damaged. Programs and settings")
	m.say("changed since that date may stop working. The current registry is kept as a backup.")
	if err := m.confirm("Restore it?"); err != nil {
		return err
	}
	return m.repair("rescue_restore_registry", map[string]string{"root": root})
}

// ---- 6: drive health ----

type rescueDisk struct {
	Device   string   `json:"device"`
	Size     string   `json:"size"`
	Model    string   `json:"model"`
	Smart    string   `json:"smart"`
	Problems []string `json:"problems"`
	Hours    int      `json:"hours"`
	TempC    int      `json:"tempC"`
	Wear     *int     `json:"wearPct"`
}

func (d rescueDisk) line() string {
	s := d.Device + " (" + strings.TrimSpace(d.Size+" "+d.Model) + "): "
	switch d.Smart {
	case "FAILING":
		s += "FAILING. Copy the files off before anything else"
	case "warning":
		s += "showing its age"
	case "passed":
		s += "healthy"
	default:
		return s + "doesn't report its health"
	}
	for _, p := range d.Problems {
		s += ", " + p
	}
	if d.Wear != nil {
		s += fmt.Sprintf(", %d%% worn", *d.Wear)
	}
	if d.Hours > 0 {
		s += fmt.Sprintf(", %d hours used", d.Hours)
	}
	if d.TempC > 0 {
		s += fmt.Sprintf(", %d°C", d.TempC)
	}
	return s
}

func (m *rescueMenu) health() error {
	b, err := json.Marshal(rescueSmart(m.ctx, func(string) {}))
	if err != nil {
		return err
	}
	var l []rescueDisk
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	for _, d := range l {
		m.say("  %s", m.style(map[string]string{"FAILING": red, "warning": yellow, "passed": green}[d.Smart], d.line()))
	}
	if len(l) == 0 {
		m.say("No drives were found.")
	}
	m.say("\nTo test the memory, restart and choose \"Memory test\" on the first screen.")
	return nil
}

// ---- 7, 8 and 9: phone, command line, power ----

func (m *rescueMenu) phone() error {
	if len(lanIPs()) == 0 {
		return errors.New("there's no network. Plug in a network cable, wait 10 seconds and choose 7 again. Wi-Fi isn't supported here")
	}
	m.say("Scan the code with the Turbo Button app on the same network. Press Ctrl+C here to end it.")
	cmd := exec.Command(selfPath(), "--headless", "--rescue", "--no-update")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func (m *rescueMenu) shell() error {
	m.say("You are root. Drives that this menu opened are in /mnt, read-only. Type exit to come back.")
	m.say("%s", m.style(dim, "Also here: testdisk, photorec, ddrescue, smartctl, cryptsetup, nano. Keyboard layout: keyboard gb"))
	cmd := exec.Command("bash")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Run() // its exit code is just the last command's
	return nil
}

func (m *rescueMenu) power() error {
	i, err := m.pick("Restart or shut down?", []string{"Restart", "Shut down"})
	if err != nil {
		return err
	}
	exec.Command("sync").Run()
	m.say("Take the USB stick out once the screen goes dark.")
	return tryRun(m.ctx, time.Minute, "systemctl", []string{"reboot", "poweroff"}[i])
}
