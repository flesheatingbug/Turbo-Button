//go:build linux

package main

// What's left to do after a system update: leftover packages, unused Flatpaks, old downloads, a new
// kernel waiting for a restart, and services still running the old files. The update never does
// these by itself; the technician ticks the ones to run.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type followStep struct {
	Action  string            `json:"action"`
	Params  map[string]string `json:"params"`
	Title   string            `json:"title"`
	Detail  string            `json:"detail,omitempty"`
	Items   []string          `json:"items,omitempty"`
	Choices []followChoice    `json:"choices,omitempty"` // picked one by one; the names go in params.names
	Tick    bool              `json:"tick"`              // ticked to begin with
}

type followChoice struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	Tick bool   `json:"tick"`
}

func followUps(ctx context.Context, reboot bool) []followStep {
	steps := []followStep{}
	if l := orphanList(ctx); len(l) > 0 {
		steps = append(steps, followStep{Action: "orphans_remove", Title: "Remove " + plural(len(l), "leftover package"),
			Detail: "Installed for something else, and nothing needs them now.", Items: l})
	}
	if l := unusedFlatpaks(ctx); len(l) > 0 {
		steps = append(steps, followStep{Action: "flatpak_unused", Title: "Remove " + plural(len(l), "unused Flatpak runtime"),
			Detail: "No installed app uses them.", Items: l, Tick: true})
	}
	if l, size := oldDownloads(ctx); len(l) > 0 {
		steps = append(steps, followStep{Action: "cleanup", Params: map[string]string{"target": "pkg_cache"},
			Title: fmt.Sprintf("Delete %s (%.1f MB)", plural(len(l), "old package download"), float64(size)/1e6), Detail: "The newest version of each installed package is kept.", Items: l, Tick: true})
	}
	if names := staleServices("/proc"); len(names) > 0 {
		s := followStep{Action: "services_restart", Title: "Restart services still running the old version"}
		if reboot {
			s.Detail = "Restarting the PC does this too."
		}
		for _, n := range names {
			note := restartNote(n)
			s.Choices = append(s.Choices, followChoice{Name: n, Note: note, Tick: note == "" && !reboot})
		}
		steps = append(steps, s)
	}
	if reboot {
		steps = append(steps, followStep{Action: "restart_pc", Params: map[string]string{"minutes": "1"}, Title: "Restart the PC", Detail: "The update isn't fully in use until a restart. Save open work first."})
	}
	for i := range steps {
		if steps[i].Params == nil {
			steps[i].Params = map[string]string{}
		}
	}
	return steps
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func orphanList(ctx context.Context) []string {
	switch pkgManager() {
	case "pacman":
		return strings.Fields(out(ctx, 20*time.Second, "pacman", "-Qtdq"))
	case "apt-get":
		var l []string
		for _, line := range nonEmpty(out(ctx, time.Minute, "apt-get", "-s", "autoremove")) {
			if f := strings.Fields(line); len(f) > 1 && f[0] == "Remv" {
				l = append(l, f[1])
			}
		}
		return l
	}
	return nil
}

var reFlatpakRow = regexp.MustCompile(`^\s*\d+\.\s+(?:\[[^\]]*\]\s+)?([A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)+)\s+(\S+)`)

// unusedFlatpaks asks for the removal and, with no input to say yes, only gets the list.
func unusedFlatpaks(ctx context.Context) []string {
	return parseFlatpakRows(out(ctx, time.Minute, "flatpak", "uninstall", "--unused"))
}

func parseFlatpakRows(s string) []string {
	var l []string
	for _, line := range strings.Split(s, "\n") {
		if m := reFlatpakRow.FindStringSubmatch(line); m != nil {
			l = append(l, m[1]+" "+m[2])
		}
	}
	return l
}

// oldDownloads lists what cleanup's pkg_cache would delete (same paccache options, dry run).
func oldDownloads(ctx context.Context) ([]string, int64) {
	if pkgManager() != "pacman" || !have("paccache") {
		return nil, 0
	}
	seen := map[string]bool{}
	var l []string
	var size int64
	for _, args := range [][]string{{"-dvk1"}, {"-duvk0"}} {
		for _, line := range nonEmpty(out(ctx, time.Minute, "paccache", args...)) {
			n := filepath.Base(strings.TrimSpace(line))
			if !strings.Contains(n, ".pkg.tar") || strings.HasSuffix(n, ".sig") || seen[n] {
				continue
			}
			seen[n] = true
			l = append(l, n)
			if st, err := os.Stat(filepath.Join(pkgCacheDirs()[0], n)); err == nil {
				size += st.Size()
			}
		}
	}
	sort.Strings(l)
	return l, size
}

// kernelReplaced: the running kernel's files are gone, so a newer one is waiting for a restart. On
// Arch the folder itself can stay behind with DKMS modules in it, so look for the kernel image.
func kernelReplaced() bool {
	rel := readStr("/proc/sys/kernel/osrelease")
	if pkgManager() == "pacman" {
		_, err := os.Stat("/usr/lib/modules/" + rel + "/vmlinuz")
		return err != nil
	}
	_, m1 := os.Stat("/usr/lib/modules/" + rel)
	_, m2 := os.Stat("/lib/modules/" + rel)
	return m1 != nil && m2 != nil
}

func restartNote(unit string) string {
	switch {
	case regexp.MustCompile(`(?i)^(networkmanager|wpa_supplicant|iwd|dhcpcd|connman|tailscaled|zerotier|openvpn|wg-quick)`).MatchString(unit):
		return "This connection may drop for a few seconds"
	case regexp.MustCompile(`^(docker|containerd|podman)`).MatchString(unit):
		return "Can stop or restart its containers"
	}
	return ""
}

// staleServices finds system services with a process that still has a replaced program file or
// library loaded. The kernel marks those "(deleted)".
func staleServices(proc string) []string {
	own := unitOf(proc, "self")
	found := map[string]bool{}
	dirs, _ := filepath.Glob(filepath.Join(proc, "[0-9]*"))
	for _, d := range dirs {
		pid := filepath.Base(d)
		u := unitOf(proc, pid)
		if u == "" || u == own || found[u] || neverRestart.MatchString(u) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(d, "maps"))
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.HasSuffix(line, " (deleted)") {
				continue
			}
			f := strings.Fields(line)
			if len(f) >= 7 && strings.Contains(f[1], "x") && (strings.HasPrefix(f[5], "/usr/") || strings.HasPrefix(f[5], "/lib") || strings.HasPrefix(f[5], "/opt/")) {
				found[u] = true
				break
			}
		}
	}
	l := make([]string, 0, len(found))
	for u := range found {
		l = append(l, u)
	}
	sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i]) < strings.ToLower(l[j]) })
	return l
}

// unitOf: the system service a process belongs to, or "" (a desktop app, a container, the kernel).
func unitOf(proc, pid string) string {
	for _, line := range strings.Split(readStr(filepath.Join(proc, pid, "cgroup")), "\n") {
		p := strings.SplitN(line, ":", 3)
		if len(p) != 3 || (p[0] != "0" && p[1] != "name=systemd") || !strings.HasPrefix(p[2], "/system.slice/") {
			continue
		}
		unit := ""
		for _, part := range strings.Split(p[2], "/") {
			if strings.HasSuffix(part, ".scope") {
				return ""
			}
			if unit == "" && strings.HasSuffix(part, ".service") {
				unit = part
			}
		}
		if unit != "" {
			return unit
		}
	}
	return ""
}

func actServicesRestart(ctx context.Context, names string, onLine func(string)) (any, error) {
	units := strings.Fields(names)
	// Anything that can cut the connection goes last, so the rest is done and reported by then.
	sort.SliceStable(units, func(i, j int) bool { return restartNote(units[i]) == "" && restartNote(units[j]) != "" })
	ok, failed := []string{}, []string{}
	for i, u := range units {
		onLine(fmt.Sprintf("(%d/%d) Restarting %s", i+1, len(units), u))
		err := stream(ctx, onLine, nil, "systemctl", "restart", "--", u)
		if err != nil || strings.TrimSpace(out(ctx, 5*time.Second, "systemctl", "is-active", "--", u)) == "failed" {
			failed = append(failed, u)
			continue
		}
		ok = append(ok, u)
	}
	res := map[string]any{"restarted": ok, "failed": failed, "note": plural(len(ok), "service") + " restarted"}
	if len(failed) > 0 {
		return res, fmt.Errorf("%d restarted, but these didn't start again: %s", len(ok), strings.Join(failed, ", "))
	}
	return res, nil
}
