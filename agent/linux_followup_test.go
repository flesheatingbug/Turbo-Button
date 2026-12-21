//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStaleServices(t *testing.T) {
	proc := t.TempDir()
	add := func(pid, cgroup, maps string) {
		d := filepath.Join(proc, pid)
		os.MkdirAll(d, 0755)
		os.WriteFile(filepath.Join(d, "cgroup"), []byte(cgroup+"\n"), 0644)
		os.WriteFile(filepath.Join(d, "maps"), []byte(maps+"\n"), 0644)
	}
	old := "7f00-7f01 r-xp 00000000 00:1c 123  /usr/lib/libssl.so.3 (deleted)"
	add("self", "0::/system.slice/turbo.service", old)
	add("10", "0::/system.slice/turbo.service", old)
	add("11", "0::/system.slice/upower.service", old)
	add("12", "0::/system.slice/NetworkManager.service", old)
	add("13", "0::/system.slice/cups.service", "7f00-7f01 r-xp 00000000 00:1c 123  /usr/lib/libssl.so.3")
	add("14", "0::/system.slice/sddm.service", old)
	add("15", "0::/system.slice/docker-0123.scope", old)
	add("16", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/kde.service", old)
	add("17", "0::/system.slice/bluetooth.service", "7f00-7f01 rw-s 00000000 00:05 123  /dev/zero (deleted)")
	add("18", "0::/system.slice/system-ollama.slice/ollama@1.service", old)
	add("19", "0::/system.slice/dbus-broker.service", old)
	got := staleServices(proc)
	if want := []string{"NetworkManager.service", "ollama@1.service", "upower.service"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseFlatpakRows(t *testing.T) {
	s := `

        ID                                              Branch                Op
 1. [-] org.kde.KStyle.Adwaita                          5.15-25.08            r
 2.     org.kde.Platform                                5.15-25.08            r

Proceed with these changes to the system installation? [Y/n]: n`
	if got, want := parseFlatpakRows(s), []string{"org.kde.KStyle.Adwaita 5.15-25.08", "org.kde.Platform 5.15-25.08"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestServicesRestartParams(t *testing.T) {
	var act *Action
	for i := range LinuxCatalog {
		if LinuxCatalog[i].ID == "services_restart" {
			act = &LinuxCatalog[i]
		}
	}
	for names, ok := range map[string]bool{
		"upower.service": true, "docker.service NetworkManager.service": true, `systemd-x\x2dy.service`: false,
		"sddm.service": false, "upower.service dbus-broker.service": false, "--force": false, "a;reboot": false, "": false,
	} {
		if _, err := ValidateParams(act, map[string]any{"names": names}); (err == nil) != ok {
			t.Errorf("%q: %v", names, err)
		}
	}
}

// Runs in CI on real Arch (TURBO_ARCH_TEST=1), where a package has been left orphaned and an old
// download put in the cache.
func TestArchFollowUps(t *testing.T) {
	if os.Getenv("TURBO_ARCH_TEST") == "" {
		t.Skip("needs a prepared Arch container")
	}
	ctx := context.Background()
	res, err := linuxRun(ctx, "system_update", nil, func(l string) { t.Log(l) })
	if err != nil || !strings.Contains(string(res), `"followUp":[{"action":"orphans_remove"`) {
		t.Fatalf("%v %s", err, res)
	}
	steps := followUps(ctx, false)
	find := func(action string) *followStep {
		for i := range steps {
			if steps[i].Action == action {
				return &steps[i]
			}
		}
		return nil
	}
	for _, s := range steps {
		t.Logf("%+v", s)
	}
	if s := find("orphans_remove"); s == nil || !strings.Contains(strings.Join(s.Items, " "), "vulkan-headers") {
		t.Fatal("orphaned package not found")
	}
	if s := find("cleanup"); s == nil || !strings.Contains(strings.Join(s.Items, " "), "vulkan-headers-0") {
		t.Fatal("old download not found")
	}
	for _, name := range []string{"orphans_remove", "cleanup"} {
		if _, err := linuxRun(ctx, name, map[string]string{"PCM_target": "pkg_cache"}, func(l string) { t.Log(l) }); err != nil {
			t.Fatal(err)
		}
	}
	if steps = followUps(ctx, false); find("orphans_remove") != nil || find("cleanup") != nil {
		t.Fatalf("still listed after running them: %+v", steps)
	}
}

// On real systemd in CI: a service whose program was replaced is found, restarted, and then clean.
func TestStaleServiceRestart(t *testing.T) {
	if os.Getenv("TURBO_SYSTEMD_TEST") == "" {
		t.Skip("needs root and systemd")
	}
	const bin, unit = "/usr/local/bin/turbo-stale-test", "turbo-stale-test.service"
	run := func(name string, args ...string) {
		if o, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, o)
		}
	}
	has := func() bool { return strings.Contains(strings.Join(staleServices("/proc"), " "), unit) }
	run("cp", "/bin/bash", bin) // not sleep: some distros build it as one program under many names
	os.WriteFile("/etc/systemd/system/"+unit, []byte("[Service]\nExecStart="+bin+" -c 'while true; do sleep 5; done'\n"), 0644)
	defer func() {
		exec.Command("systemctl", "stop", unit).Run()
		os.Remove("/etc/systemd/system/" + unit)
		os.Remove(bin)
		exec.Command("systemctl", "daemon-reload").Run()
	}()
	run("systemctl", "daemon-reload")
	run("systemctl", "start", unit)
	time.Sleep(time.Second)
	if has() {
		t.Fatal("listed before anything changed")
	}
	run("cp", "/bin/bash", bin+".new")
	run("mv", bin+".new", bin)
	if !has() {
		o, _ := exec.Command("sh", "-c", "systemctl status "+unit+"; p=$(systemctl show -P MainPID "+unit+"); cat /proc/$p/cgroup; grep -i deleted /proc/$p/maps").CombinedOutput()
		t.Fatalf("replaced program not noticed\n%s", o)
	}
	res, err := actServicesRestart(context.Background(), unit, func(l string) { t.Log(l) })
	time.Sleep(time.Second)
	if err != nil || has() {
		t.Fatalf("%v %v, still stale: %v", res, err, has())
	}
}

// Force-stopping ends the job even when the command left a child behind that keeps its output open.
func TestStreamStopsWithChildLeft(t *testing.T) {
	defer func(d time.Duration) { streamGrace = d }(streamGrace)
	streamGrace = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := stream(ctx, func(string) {}, nil, "sh", "-c", "sleep 20 & echo started; wait"); err == nil || time.Since(start) > 8*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}
