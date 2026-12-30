//go:build linux

package main

// theft_check on Linux: looks for things that could steal data. Read-only, and it never puts what
// a file says into the result, only where it is and why it matters.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type threatItem struct {
	Severity string `json:"severity"` // critical | warn | info
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

type theftReport struct {
	items []threatItem
	root  string // "" on a real PC; a test folder in tests
}

func (r *theftReport) add(sev, title, detail string, a ...any) {
	if len(a) > 0 {
		detail = fmt.Sprintf(detail, a...)
	}
	r.items = append(r.items, threatItem{sev, title, short(detail, 600)})
}

func actTheftCheck(ctx context.Context, onLine func(string)) (any, error) {
	r := &theftReport{}
	checked, failed := []string{}, []string{}
	for _, c := range []struct {
		name string
		run  func()
	}{
		{"Running programs", func() { r.programs(ctx) }},
		{"Things that start by themselves", func() { r.autoruns(ctx) }},
		{"Logins and passwords", func() { r.logins(ctx) }},
		{"Browser extensions", func() { r.extensions() }},
		{"Added certificates", func() { r.certificates() }},
		{"Unprotected keys and passwords", func() { r.looseSecrets() }},
	} {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		onLine("Checking: " + c.name)
		func() {
			defer func() {
				if e := recover(); e != nil {
					failed = append(failed, c.name)
					onLine(fmt.Sprintf("%s: couldn't be checked: %v", c.name, e))
				} else {
					checked = append(checked, c.name)
				}
			}()
			c.run()
		}()
	}
	return theftResult(r.items, checked, failed), nil
}

func theftResult(items []threatItem, checked, failed []string) map[string]any {
	rank := map[string]int{"critical": 0, "warn": 1, "info": 2}
	sort.SliceStable(items, func(a, b int) bool { return rank[items[a].Severity] < rank[items[b].Severity] })
	crit, warn := 0, 0
	for _, i := range items {
		switch i.Severity {
		case "critical":
			crit++
		case "warn":
			warn++
		}
	}
	verdict := "No signs of data theft found"
	if crit > 0 {
		verdict = plural(crit, "strong sign") + " of data theft"
		if warn > 0 {
			verdict += fmt.Sprintf(", %d more to check", warn)
		}
	} else if warn > 0 {
		verdict = plural(warn, "thing") + " to check"
	}
	if items == nil {
		items = []threatItem{}
	}
	return map[string]any{"items": items, "checked": checked, "failed": failed, "verdict": verdict}
}

// ---- running programs ----

type process struct {
	pid             int
	comm, exe, args string
}

// label is the program's name, or the script's when an interpreter runs it.
func (p process) label() string {
	if regexp.MustCompile(`/(python|perl|ruby|node|bash|sh|dash|zsh)[0-9.]*$`).MatchString(p.exe) {
		for _, a := range strings.Fields(p.args)[min(1, len(strings.Fields(p.args))):] {
			if !strings.HasPrefix(a, "-") {
				return filepath.Base(a)
			}
		}
	}
	return firstNonEmpty(strings.TrimSuffix(filepath.Base(p.exe), " (deleted)"), p.comm)
}

func processes() []process {
	var l []process
	self, _ := os.Readlink("/proc/self/exe") // an AppImage or a copy in /tmp must not flag itself
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		exe, err := os.Readlink(d + "/exe")
		if err != nil {
			continue // a kernel thread, or gone already
		}
		pid, _ := strconv.Atoi(filepath.Base(d))
		if pid == os.Getpid() || exe == self {
			continue
		}
		l = append(l, process{pid, readStr(d + "/comm"), exe, strings.ReplaceAll(readStr(d+"/cmdline"), "\x00", " ")})
	}
	return l
}

var (
	tempExe    = regexp.MustCompile(`^/(tmp|var/tmp|dev/shm)/`)
	appImage   = regexp.MustCompile(`^/tmp/\.mount_[^/]+/`)
	shellExe   = regexp.MustCompile(`/(ba|da|z|k|a|fi)?sh$|/busybox$|/python[0-9.]*$|/perl$`)
	minerName  = regexp.MustCompile(`(?i)^(xmrig|kdevtmpfsi|kinsing|minerd|cpuminer|ccminer)`)
	spyName    = regexp.MustCompile(`(?i)(keylog|logkeys|^lkl$|uberkey|^xspy$|keysniff)`)
	monitorApp = regexp.MustCompile(`(?i)(teramind|activtrak|veriato|staffcop|kickidler|hubstaff|timedoctor|desktime|interguard)`)
	remoteApp  = regexp.MustCompile(`(?i)^(anydesk|teamviewerd?|rustdesk|x11vnc|xvnc|x0vncserver|vncserver.*|wayvnc|krfb|xrdp|meshagent|dwagent|screenconnect.*|splashtop.*|srstreamer|ngrok|cloudflared|frpc|tmate|chrome-remote-desktop.*)$`)
	// Programs that are meant to read input devices or raw network traffic.
	inputApp   = regexp.MustCompile(`(?i)^(xorg|x|kwin.*|gnome-shell|mutter.*|sway|hyprland|weston.*|wayfire|river|niri|labwc|cage|gamescope.*|cosmic-comp|phoc|systemd-logind|elogind.*|seatd|acpid|upowerd|thermald|keyd|kanata|xremap|kmonad|input-remapper.*|ydotoold|fusuma|touchegg|logid|solaar|ratbagd|brltty|gpm|spice-vdagentd?|interception|intercept|udevmon|swhkd|evremap|steam.*|sunshine|triggerhappy|thd|actkbd|libinput.*|plasmashell|kglobalacceld|ddcui.*|openrazer.*|openrgb|ckb-next.*|inputattach|plover|espanso|qemu.*|inputplug|hyprland.*|barrier.*|input-leap.*|deskflow.*|dde-.*|muffin|cinnamon|xfwm4|mir.*)$`)
	captureApp = regexp.MustCompile(`(?i)^(dhclient|dhcpcd|dhcpd|udhcpc|networkmanager|nm-.*|systemd-networkd|wpa_supplicant|iwd|hostapd|lldpd|lldpad|connmand|avahi-.*|arpwatch|suricata|snort|zeek|tcpdump|dumpcap|wireshark|ntopng|pppoe.*|pppd|kea-.*|dnsmasq|keepalived|qemu.*|zerotier.*|cilium.*|frr.*|vnstatd|nmap|radvd|isc-.*)$`)
	browserDir = regexp.MustCompile(`/(google-chrome[^/]*|chromium|BraveSoftware|microsoft-edge[^/]*|vivaldi[^/]*|opera[^/]*|\.mozilla/firefox|firefox|\.librewolf|\.zen|\.thunderbird)/.*(Login Data|Cookies|cookies\.sqlite|key4\.db|logins\.json|Web Data)$`)
	browserApp = regexp.MustCompile(`(?i)(chrome|chromium|brave|edge|vivaldi|opera|firefox|librewolf|zen|thunderbird|webextension)`)
	backupApp  = regexp.MustCompile(`(?i)^(rsync|restic|borg.*|duplicity|deja-dup.*|timeshift|kup.*|tar|cp|clamscan|clamd|clamdscan|baloo.*|tracker.*|localsearch.*|rclone|syncthing|btrbk|updatedb|plocate.*)$`)
)

func (r *theftReport) programs(ctx context.Context) {
	keyboards := keyboardDevices(readStr("/proc/bus/input/devices"))
	remote := remoteSockets(readStr("/proc/net/tcp") + "\n" + readStr("/proc/net/tcp6"))
	capture := map[string]bool{}
	for _, l := range strings.Split(readStr("/proc/net/packet"), "\n") {
		if f := strings.Fields(l); len(f) >= 9 && f[0] != "sk" {
			capture[f[8]] = true
		}
	}
	listed := map[string]bool{}
	once := func(key string) bool { was := listed[key]; listed[key] = true; return !was }
	for _, p := range processes() {
		name, base := p.label(), strings.TrimSuffix(filepath.Base(p.exe), " (deleted)")
		if tempExe.MatchString(p.exe) && !appImage.MatchString(p.exe) && once("tmp"+p.exe) {
			r.add("critical", "Program running from a temporary folder", "%s (process %d) runs from %s. Real programs are rarely installed there; malware often is.", name, p.pid, p.exe)
		}
		if strings.HasPrefix(p.args, "[") && !strings.HasPrefix(p.comm, "[") && once("fake"+p.exe) {
			r.add("critical", "Program pretending to be part of the system", "%s (process %d) shows itself as %q, a name only the Linux kernel uses.", p.exe, p.pid, short(p.args, 40))
		}
		if (spyName.MatchString(base) || spyName.MatchString(name)) && once("spy"+name) {
			r.add("critical", "Keylogger running", "%s (process %d), from %s. It can record everything that's typed.", name, p.pid, p.exe)
		}
		if minerName.MatchString(base) && once("mine"+base) {
			r.add("critical", "Hidden coin miner running", "%s (process %d), from %s. Whoever put it there can probably read the files too.", name, p.pid, p.exe)
		}
		if monitorApp.MatchString(base) && once("mon"+base) {
			r.add("warn", "Monitoring software running", "%s records what the user does. An employer may have installed it. If not, talk to the customer in private before removing it: the person watching may notice.", name)
		}
		if remoteApp.MatchString(name) && once("remote"+name) {
			r.add("warn", "Remote-access software running", "%s lets someone see or reach this PC from elsewhere. Check the customer knows about it.", name)
		}
		fds, _ := os.ReadDir(fmt.Sprintf("/proc/%d/fd", p.pid))
		link := map[string]string{}
		for _, fd := range fds {
			if t, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", p.pid, fd.Name())); err == nil {
				link[fd.Name()] = t
			}
		}
		if at := remote[link["0"]]; at != "" && link["0"] == link["1"] && shellExe.MatchString(p.exe) && once("rev"+strconv.Itoa(p.pid)) {
			r.add("critical", "Someone may be controlling this PC", "%s (process %d) takes its commands straight from %s over the network. That's how a remote attacker's shell looks. Disconnect the PC from the network.", name, p.pid, at)
		}
		for _, t := range link {
			switch {
			case keyboards[t] && !keepsForLogind(p) && !inputApp.MatchString(name) && !inputApp.MatchString(p.comm) && once("keys"+name):
				r.add("warn", "Program reading the keyboard directly", "%s (process %d), from %s, reads every key pressed. Key-remapping tools do this, and so do keyloggers.", name, p.pid, p.exe)
			case strings.HasPrefix(t, "socket:[") && capture[strings.Trim(t[7:], "[]")] && !captureApp.MatchString(name) && !captureApp.MatchString(p.comm) && once("cap"+name):
				r.add("warn", "Program capturing network traffic", "%s (process %d), from %s, can read the network traffic of this PC.", name, p.pid, p.exe)
			case browserDir.MatchString(t) && !browserApp.MatchString(p.exe) && !backupApp.MatchString(name) && once("br"+name):
				r.add("critical", "Program reading the browser's saved logins", "%s (process %d), from %s, has the browser's password or cookie store open. Only the browser itself should.", name, p.pid, p.exe)
			}
		}
	}
}

// keyboardDevices picks the devices with letter keys from /proc/bus/input/devices. Going by the keys
// and not the device type also finds keyboards without lights, and leaves out power and media buttons.
func keyboardDevices(list string) map[string]bool {
	const letters = 0x3ff<<16 | 0x1ff<<30 | 0x7f<<44 // Q-P, A-L, Z-M by key number
	m := map[string]bool{}
	for _, dev := range strings.Split(list, "\n\n") {
		k := regexp.MustCompile(`(?m)^B: KEY=(.*)$`).FindStringSubmatch(dev)
		if k == nil {
			continue
		}
		f := strings.Fields(k[1]) // the last word has the lowest 64 keys
		if len(f) == 0 {
			continue
		}
		if low, err := strconv.ParseUint(f[len(f)-1], 16, 64); err != nil || low&letters != letters {
			continue
		}
		for _, e := range regexp.MustCompile(`event\d+`).FindAllString(dev, -1) {
			m["/dev/input/"+e] = true
		}
	}
	return m
}

// keepsForLogind: systemd, as process 1, holds copies of the keyboards logind opened for the desktop,
// so that logind can restart without losing them (its "file descriptor store"). It never reads them.
// The number is what counts: only the program the kernel started first has it, while anything can be
// named systemd. A program that hands its keyboard to systemd this way is still reported itself.
func keepsForLogind(p process) bool {
	return p.pid == 1 && strings.TrimSuffix(filepath.Base(p.exe), " (deleted)") == "systemd"
}

// remoteSockets maps "socket:[inode]" to the other end, for open connections that leave this PC.
func remoteSockets(tcp string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(tcp, "\n") {
		f := strings.Fields(l)
		if len(f) < 10 || f[3] != "01" {
			continue
		}
		hexIP, port, _ := strings.Cut(f[2], ":")
		var ip net.IP
		for i := 0; i+8 <= len(hexIP); i += 8 { // each 4 bytes are the wrong way round
			w, err := strconv.ParseUint(hexIP[i:i+8], 16, 32)
			if err != nil {
				break
			}
			ip = append(ip, byte(w), byte(w>>8), byte(w>>16), byte(w>>24))
		}
		if n, err := strconv.ParseUint(port, 16, 16); err == nil && len(ip) >= 4 && !ip.IsLoopback() {
			m["socket:["+f[9]+"]"] = net.JoinHostPort(ip.String(), strconv.FormatUint(n, 10))
		}
	}
	return m
}

// ---- autoruns ----

var (
	redirect    = regexp.MustCompile(`[0-9&]?>>?\s*\S+`)
	pipeToShell = regexp.MustCompile(`\b(curl|wget)\b[^\n;]*\|\s*(sudo\s+)?(env\s+)?(ba|z|da|k)?sh\b|\b(ba|z|da)?sh\s+(-c\s+["']?\$|<)\((curl|wget)\b|\beval\s+["']?(\$\(|` + "`" + `)\s*(curl|wget)\b`)
	hiddenCode  = regexp.MustCompile(`\bbase64\s+(-d|-D|--decode)\b[^\n;]*\|\s*(sudo\s+)?((ba|z|da|k)?sh|python[0-9.]*|perl)\b`)
	netShell    = regexp.MustCompile(`/dev/(tcp|udp)/|\b(nc|ncat|netcat)\b[^\n;|]*\s(-e|-c|--exec)\b|\bsocket\b.*\b(dup2|subprocess|pty\.spawn)\b`)
	runsFromTmp = regexp.MustCompile(`(^|[;|&(]\s*|\b(ba|z|da)?sh\s+|\bpython[0-9.]*\s+|\bperl\s+|^Exec\w*=[-@:+!]*|@\w+\s+|[\d*]\s+|\broot\s+|\bnohup\s+)["']?/(tmp|var/tmp|dev/shm)/[^\s"']`)
	aliasLogin  = regexp.MustCompile(`^\s*(alias\s+(sudo|su|ssh|passwd)=["']?(.*)|(function\s+)?(sudo|su|ssh|passwd)\s*\(\))`)
	preload     = regexp.MustCompile(`\bLD_PRELOAD=["']?[^\s"']`)
)

// badCommand says why a line that runs by itself looks like malware, or "".
func badCommand(line string) (sev, why string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", ""
	}
	l := redirect.ReplaceAllString(line, " ")
	switch {
	case netShell.MatchString(line):
		return "critical", "gives someone on the network control of a shell"
	case hiddenCode.MatchString(l):
		return "critical", "runs code that's been scrambled so nobody can read it"
	case pipeToShell.MatchString(line):
		return "critical", "downloads code from the internet and runs it straight away"
	case runsFromTmp.MatchString(l):
		return "critical", "runs a program from a temporary folder"
	case preload.MatchString(l):
		return "warn", "loads an extra library into every program (LD_PRELOAD), which can read what they do"
	}
	if m := aliasLogin.FindStringSubmatch(line); m != nil {
		v := strings.Trim(m[3], `"' `)
		if m[5] != "" {
			return "warn", "replaces the " + m[5] + " command with its own code, which can catch the password"
		}
		if strings.HasPrefix(v, "/") && !regexp.MustCompile(`^/(usr/)?(local/)?s?bin/`).MatchString(v) {
			return "warn", "replaces the " + m[2] + " command with another program, which can catch the password"
		}
	}
	return "", ""
}

// readSmall reads a small ordinary file. It never waits on a pipe or a device someone put there.
func readSmall(p string) string {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, 512<<10))
	return string(b)
}

func (r *theftReport) homes() []string {
	if r.root != "" {
		m, _ := filepath.Glob(r.root + "/home/*")
		return append(m, r.root+"/root")
	}
	return append(userHomes(), "/root")
}

func (r *theftReport) autoruns(ctx context.Context) {
	var files []string
	glob := func(pats ...string) {
		for _, p := range pats {
			m, _ := filepath.Glob(p)
			files = append(files, m...)
		}
	}
	for _, p := range []string{"/etc/crontab", "/etc/cron.d/*", "/etc/cron.hourly/*", "/etc/cron.daily/*", "/etc/cron.weekly/*", "/etc/cron.monthly/*", "/var/spool/cron/*", "/var/spool/cron/crontabs/*",
		"/etc/systemd/system/*.service", "/etc/systemd/system/*/*.conf", "/etc/systemd/user/*.service", "/usr/local/lib/systemd/system/*.service", "/etc/rc.local", "/etc/rc.d/rc.local",
		"/etc/profile", "/etc/profile.d/*.sh", "/etc/bash.bashrc", "/etc/bashrc", "/etc/zsh/*", "/etc/environment", "/etc/xdg/autostart/*.desktop", "/etc/udev/rules.d/*.rules", "/etc/update-motd.d/*"} {
		glob(r.root + p)
	}
	for _, h := range r.homes() {
		for _, p := range []string{".bashrc", ".bash_profile", ".bash_login", ".profile", ".zshrc", ".zprofile", ".zshenv", ".xprofile", ".xinitrc", ".xsessionrc", ".ssh/rc", ".config/autostart/*.desktop",
			".config/systemd/user/*.service", ".config/plasma-workspace/env/*", ".config/fish/config.fish", ".config/environment.d/*.conf"} {
			glob(filepath.Join(h, p))
		}
	}
	for _, f := range files {
		seen := map[string]bool{}
		for _, l := range strings.Split(readSmall(f), "\n") {
			if sev, why := badCommand(strings.TrimPrefix(l, "Exec=")); why != "" && !seen[why] {
				seen[why] = true
				r.add(sev, "Suspicious command that runs by itself", "%s %s.", f, why)
			}
		}
	}
	if s := strings.TrimSpace(readSmall(r.root + "/etc/ld.so.preload")); s != "" {
		libs := strings.Fields(s)
		if owned := packageOwned(ctx, libs); owned == nil || slices.ContainsFunc(libs, func(l string) bool { return !owned[l] }) {
			r.add("critical", "A library is forced into every program", "/etc/ld.so.preload loads %s, which didn't come from a package. Rootkits hide and steal passwords this way.", strings.Join(libs, ", "))
		} else {
			r.add("info", "A library is loaded into every program", "/etc/ld.so.preload loads %s. It comes from an installed package.", strings.Join(libs, ", "))
		}
	}
	if r.root != "" {
		return
	}
	// Programs that run as root whoever starts them, and didn't come from a package.
	var suid []string
	for _, d := range []string{"/usr/bin", "/usr/sbin", "/usr/local", "/tmp", "/var/tmp", "/dev/shm"} {
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil && e.Type().IsRegular() {
				if fi, err := e.Info(); err == nil && fi.Mode()&os.ModeSetuid != 0 {
					if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid == 0 {
						suid = append(suid, p)
					}
				}
			}
			return nil
		})
	}
	if owned := packageOwned(ctx, suid); owned != nil {
		for _, p := range suid {
			if owned[p] {
				continue
			}
			sev := "warn"
			if tempExe.MatchString(p) {
				sev = "critical"
			}
			r.add(sev, "Program that gives anyone full control", "%s always runs as root and didn't come from a package. It can be a back door.", p)
		}
	}
}

// packageOwned says which files belong to an installed package. nil: this system can't tell.
func packageOwned(ctx context.Context, files []string) map[string]bool {
	if pkgManager() == "" {
		return nil
	}
	owned := map[string]bool{}
	for chunk := range slices.Chunk(files, 200) {
		switch pkgManager() {
		case "apt-get":
			args := []string{"-S"}
			for _, f := range chunk { // the package may list the file under /lib or /usr/lib
				args = append(args, f, strings.TrimPrefix(f, "/usr"))
			}
			for _, l := range strings.Split(out(ctx, time.Minute, "dpkg-query", args...), "\n") {
				if _, p, ok := strings.Cut(l, ": "); ok {
					owned[p], owned["/usr"+p] = true, true
				}
			}
		case "pacman":
			for _, l := range strings.Split(out(ctx, time.Minute, "pacman", append([]string{"-Qo"}, chunk...)...), "\n") {
				if p, _, ok := strings.Cut(l, " is owned by "); ok {
					owned[p] = true
				}
			}
		default:
			for _, f := range chunk {
				owned[f] = strings.HasPrefix(out(ctx, 20*time.Second, "rpm", "-qf", "--qf", "owned", f), "owned")
			}
		}
	}
	return owned
}

// ---- logins ----

func (r *theftReport) logins(ctx context.Context) {
	for _, l := range strings.Split(readSmall(r.root+"/etc/passwd"), "\n") {
		if f := strings.Split(l, ":"); len(f) >= 7 && f[2] == "0" && f[0] != "root" {
			r.add("critical", "Second administrator account", "%q has the same full rights as root. Attackers add these to get back in.", f[0])
		}
	}
	for _, l := range strings.Split(readSmall(r.root+"/etc/shadow"), "\n") {
		if f := strings.Split(l, ":"); len(f) >= 3 && f[1] == "" {
			r.add("warn", "Account without a password", "Anyone can log in as %q without a password.", f[0])
		}
	}
	pam, _ := filepath.Glob(r.root + "/etc/pam.d/*")
	for _, f := range pam {
		for _, l := range strings.Split(readSmall(f), "\n") {
			if l = strings.TrimSpace(l); !strings.HasPrefix(l, "#") && strings.Contains(l, "pam_exec") && strings.Contains(l, "expose_authtok") {
				r.add("warn", "A program is given passwords at login", "%s passes the password that's typed to another program. Some encrypted-folder tools need this, and password stealers use it.", f)
			}
		}
	}
	for _, h := range r.homes() {
		var names []string
		n := 0
		for _, l := range strings.Split(readSmall(filepath.Join(h, ".ssh/authorized_keys")), "\n") {
			if m := regexp.MustCompile(`(?:^|\s)(?:ssh-|ecdsa-|sk-)\S+\s+AAAA\S+\s*(.*)$`).FindStringSubmatch(strings.TrimSpace(l)); m != nil && !strings.HasPrefix(l, "#") {
				n++
				names = append(names, firstNonEmpty(m[1], "no name"))
			}
		}
		if n > 0 {
			r.add("info", "Keys that can log in over SSH", "%s for %s: %s. Remove any the customer doesn't know from %s.", plural(n, "key"), filepath.Base(h), strings.Join(names[:min(8, n)], ", "), filepath.Join(h, ".ssh/authorized_keys"))
		}
	}
	if r.root != "" {
		return
	}
	var mods []string
	for _, p := range []string{"/usr/lib/security/*.so", "/usr/lib64/security/*.so", "/usr/lib/*/security/*.so", "/lib/security/*.so"} {
		m, _ := filepath.Glob(p)
		for _, f := range m {
			if real, err := filepath.EvalSymlinks(f); err == nil && !slices.Contains(mods, real) {
				mods = append(mods, real)
			}
		}
	}
	if owned := packageOwned(ctx, mods); owned != nil {
		for _, m := range mods {
			if !owned[m] {
				r.add("critical", "Unknown login module", "%s handles passwords at login and didn't come from a package. Back doors are hidden this way.", m)
			}
		}
	}
}

// ---- browser extensions ----

type extension struct {
	name, where string
	reach       []string
	allSites    bool
	outside     string // how it got in, when that wasn't the browser's own store
}

var (
	everySite = regexp.MustCompile(`^(<all_urls>|(\*|https?)://\*/.*)$`)
	strongest = []struct{ perm, says string }{{"debugger", "control the browser"}, {"cookies", "copy logins (cookies)"}, {"webRequest", "watch traffic"}, {"clipboardRead", "read the clipboard"},
		{"desktopCapture", "record the screen"}, {"history", "read the history"}, {"proxy", "redirect traffic"}, {"nativeMessaging", "talk to programs on the PC"}}
)

// setReach works out what an extension's permissions let it do.
func (e *extension) setReach(perms []string) {
	for _, p := range perms {
		e.allSites = e.allSites || everySite.MatchString(p)
	}
	for _, s := range strongest {
		if slices.Contains(perms, s.perm) {
			e.reach = append(e.reach, s.says)
		}
	}
}

func strs(v any) []string {
	var l []string
	a, _ := v.([]any)
	for _, x := range a {
		if s, ok := x.(string); ok {
			l = append(l, s)
		}
	}
	return l
}

func chromeExtension(manifest, where string) *extension {
	var m map[string]any
	if json.Unmarshal([]byte(readSmall(manifest)), &m) != nil || m["theme"] != nil {
		return nil
	}
	e := &extension{name: firstNonEmpty(extName(manifest), filepath.Base(filepath.Dir(manifest))), where: where}
	perms := append(strs(m["permissions"]), strs(m["host_permissions"])...)
	cs, _ := m["content_scripts"].([]any)
	for _, c := range cs {
		perms = append(perms, strs(obj(c)["matches"])...)
	}
	e.setReach(perms)
	up, _ := m["update_url"].(string)
	if !regexp.MustCompile(`^https://([a-z0-9-]+\.)*(google\.com|googleapis\.com|microsoft\.com|opera\.com|vivaldi\.com|brave\.com)/`).MatchString(up) {
		e.outside = "didn't come from the browser's store"
	}
	return e
}

func (r *theftReport) extensions() {
	var all []*extension
	for _, h := range r.homes() {
		user := filepath.Base(h)
		for _, b := range []struct{ name, dir string }{{"Chrome", ".config/google-chrome"}, {"Chromium", ".config/chromium"}, {"Brave", ".config/BraveSoftware/Brave-Browser"}, {"Edge", ".config/microsoft-edge"}, {"Vivaldi", ".config/vivaldi"},
			{"Chromium", "snap/chromium/common/chromium"}, {"Chrome", ".var/app/com.google.Chrome/config/google-chrome"}, {"Chromium", ".var/app/org.chromium.Chromium/config/chromium"}, {"Brave", ".var/app/com.brave.Browser/config/BraveSoftware/Brave-Browser"}, {"Edge", ".var/app/com.microsoft.Edge/config/microsoft-edge"}} {
			where := b.name + ", " + user
			profs, _ := filepath.Glob(filepath.Join(h, b.dir, "*", "Preferences"))
			for _, pref := range profs {
				prof := filepath.Dir(pref)
				ids, _ := filepath.Glob(filepath.Join(prof, "Extensions", "*"))
				for _, id := range ids {
					if vers, _ := filepath.Glob(filepath.Join(id, "*", "manifest.json")); len(vers) > 0 {
						if e := chromeExtension(vers[len(vers)-1], where); e != nil {
							all = append(all, e)
						}
					}
				}
				for _, f := range []string{pref, filepath.Join(prof, "Secure Preferences")} {
					b, err := os.ReadFile(f)
					var j map[string]any
					if err != nil || json.Unmarshal(b, &j) != nil {
						continue
					}
					for _, v := range obj(obj(j["extensions"])["settings"]) {
						if loc, _ := num(obj(v)["location"]); loc == 4 || loc == 8 { // loaded from a folder, or by a start-up option
							path, _ := obj(v)["path"].(string)
							if e := chromeExtension(filepath.Join(path, "manifest.json"), where); e != nil && filepath.IsAbs(path) {
								e.outside = "is loaded from the folder " + path
								all = append(all, e)
							}
						}
					}
				}
			}
		}
		for _, d := range []string{".mozilla/firefox", "snap/firefox/common/.mozilla/firefox", ".var/app/org.mozilla.firefox/.mozilla/firefox", ".config/mozilla/firefox"} {
			fs, _ := filepath.Glob(filepath.Join(h, d, "*", "extensions.json"))
			for _, f := range fs {
				b, _ := os.ReadFile(f)
				all = append(all, firefoxExtensions(b, "Firefox, "+user)...)
			}
		}
	}
	r.reportExtensions(all)
}

func firefoxExtensions(b []byte, where string) (l []*extension) {
	var j struct {
		Addons []struct {
			Type, Location string
			Active         bool
			SignedState    *int
			DefaultLocale  struct{ Name string }
			Perms          struct{ Permissions, Origins []string } `json:"userPermissions"`
		}
	}
	json.Unmarshal(b, &j)
	for _, a := range j.Addons {
		if a.Type != "extension" || a.Location != "app-profile" || !a.Active {
			continue
		}
		e := &extension{name: a.DefaultLocale.Name, where: where}
		e.setReach(append(a.Perms.Permissions, a.Perms.Origins...))
		if a.SignedState != nil && *a.SignedState < 1 {
			e.outside = "isn't signed by Mozilla"
		}
		l = append(l, e)
	}
	return l
}

func (r *theftReport) reportExtensions(all []*extension) {
	var wide []string
	for _, e := range all {
		can := strings.Join(e.reach, ", ")
		if e.allSites {
			can = strings.TrimPrefix(strings.Join([]string{can, "read and change every website"}, ", "), ", ")
		}
		if e.outside != "" {
			sev := "info"
			if e.allSites || len(e.reach) > 0 {
				sev = "warn"
			}
			r.add(sev, "Browser extension from outside the store", "%s (%s) %s. It can: %s.", short(e.name, 80), e.where, e.outside, firstNonEmpty(can, "do little"))
		} else if e.allSites {
			line := short(e.name, 60) + " (" + e.where + ")"
			if !slices.Contains(wide, line) {
				wide = append(wide, line)
			}
		}
	}
	if len(wide) > 0 {
		more := ""
		if len(wide) > 15 {
			more = fmt.Sprintf(" and %d more", len(wide)-15)
		}
		r.add("info", "Extensions that can read every website", "%s%s. Ad blockers and password managers need this. Remove any the customer doesn't know.", strings.Join(wide[:min(15, len(wide))], ", "), more)
	}
}

// ---- certificates and loose secrets ----

func (r *theftReport) certificates() {
	var names []string
	for _, d := range []string{"/usr/local/share/ca-certificates", "/etc/pki/ca-trust/source/anchors", "/etc/ca-certificates/trust-source/anchors", "/etc/pki/trust/anchors"} {
		filepath.WalkDir(r.root+d, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && regexp.MustCompile(`(?i)\.(crt|pem|cer|der|p11-kit)$`).MatchString(p) {
				names = append(names, filepath.Base(p))
			}
			return nil
		})
	}
	if len(names) > 0 {
		r.add("warn", "Added certificates can open encrypted traffic", "%s. Whoever owns one can read secure websites opened on this PC. Companies, antivirus and developer tools add these. Check who did.", strings.Join(names[:min(10, len(names))], ", "))
	}
}

var passwordFile = regexp.MustCompile(`(?i)^(my |all )?(passwords?|passwort|logins?|credentials|seed ?phrase|recovery ?(phrase|codes?|key)|pin ?codes?|wallet)[^/]*\.(txt|docx?|xlsx?|csv|odt|ods|rtf|md|pdf)$`)

func (r *theftReport) looseSecrets() {
	for _, h := range r.homes() {
		hi, err := os.Stat(h)
		if err != nil {
			continue
		}
		if hi.Mode().Perm()&0o011 != 0 { // others can get into the home folder
			var open []string
			for _, p := range []string{".ssh/id_*", ".aws/credentials", ".git-credentials", ".netrc", ".pgpass", ".docker/config.json", ".kube/config", ".config/gh/hosts.yml", ".config/rclone/rclone.conf"} {
				m, _ := filepath.Glob(filepath.Join(h, p))
				for _, f := range m {
					if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o044 != 0 && !strings.HasSuffix(f, ".pub") {
						open = append(open, f)
					}
				}
			}
			if len(open) > 0 {
				r.add("warn", "Keys other accounts can read", "%s. Any account on this PC can copy them. Fix with: chmod 600", strings.Join(open, ", "))
			}
		}
		n := 0
		for _, d := range []string{"Desktop", "Documents", "Downloads"} {
			top := filepath.Join(h, d)
			filepath.WalkDir(top, func(p string, e fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if e.IsDir() && strings.Count(strings.TrimPrefix(p, top), "/") >= 3 {
					return fs.SkipDir
				}
				if e.Type().IsRegular() && passwordFile.MatchString(e.Name()) {
					n++
				}
				return nil
			})
		}
		if n > 0 { // the names stay out of the result: it can be sent to an AI or into a report
			r.add("info", "Files that look like password lists", "%s in %s's Desktop, Documents or Downloads. Malware looks for these first. A password manager is safer.", plural(n, "file"), filepath.Base(h))
		}
	}
}
