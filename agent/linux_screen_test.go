//go:build linux

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Stand-ins for the browsers: each writes its name to a log, and may load the page, crash or exit.
func screenSetup(t *testing.T, scripts map[string]string) (*Agent, string, func() string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "tb-screen-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	log := filepath.Join(dir, "log")
	// runuser needs root: here it only drops its own arguments (-u name --).
	scripts["runuser"] = `shift 3; exec "$@"`
	for name, body := range scripts {
		if name != "runuser" {
			body = "echo " + name + " >> " + log + "\nfor u in \"$@\"; do case $u in *http*) u=${u#--app=}; break;; esac; done\nload() { curl -s -o /dev/null \"${u%%/screen*}/screen/state?v=${u##*v=}\"; }\n" + body
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/bash\n"+body+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"env", "bash", "curl", "sleep"} {
		for _, d := range []string{"/usr/bin/", "/bin/"} {
			if _, err := os.Stat(d + tool); err == nil {
				os.Symlink(d+tool, filepath.Join(dir, tool))
				break
			}
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", dir)
	u, _ := user.Current()
	oldArgs, settle, tab := os.Args, screenSettle, screenTabWait
	os.Args = []string{"turbobutton", "--gui", "--gui-user=" + u.Username, "--gui-env=XDG_CURRENT_DESKTOP=KDE"}
	screenSettle, screenTabWait = 100*time.Millisecond, 3*time.Second
	screenClosing.Store(false)
	a, err := NewAgent()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(func() {
		srv.Close()
		a.Cleanup()
		os.Args, screenSettle, screenTabWait = oldArgs, settle, tab
	})
	g := desktopUser()
	url := fmt.Sprintf("%s/screen#v=%s", srv.URL, a.viewToken)
	if curScreen = openScreenFrom(0, g, url, a.workDir); curScreen == nil {
		t.Fatal("no screen opened")
	}
	go a.watchScreen(url)
	return a, srv.URL, func() string { b, _ := os.ReadFile(log); return strings.Join(strings.Fields(string(b)), " ") }
}

func finished(a *Agent, within time.Duration) bool {
	select {
	case <-a.finishing:
		return true
	case <-time.After(within):
		return false
	}
}

const crash = "kill -TRAP $$"

func TestScreenCrashMovesToATab(t *testing.T) {
	a, _, log := screenSetup(t, map[string]string{"vivaldi-stable": "load\n" + crash, "vivaldi": "load\n" + crash,
		"xdg-open": `[ "$XDG_CURRENT_DESKTOP" = KDE ] && load`})
	if finished(a, 2*time.Second) {
		t.Fatal("the session ended, but the tab shows the screen")
	}
	if log() != "vivaldi-stable vivaldi xdg-open" {
		t.Fatalf("opened: %q", log())
	}
}

func TestScreenCrashMovesToTheNextBrowser(t *testing.T) {
	a, _, log := screenSetup(t, map[string]string{"chromium": crash, "vivaldi": "load; sleep 3", "xdg-open": "load"})
	if finished(a, time.Second) || log() != "chromium vivaldi" {
		t.Fatalf("opened: %q", log())
	}
}

func TestScreenClosedByTheUserIsNotReopened(t *testing.T) {
	a, _, log := screenSetup(t, map[string]string{"chromium": "load", "xdg-open": "load"})
	if !finished(a, 3*time.Second) || log() != "chromium" {
		t.Fatalf("opened: %q", log())
	}
}

func TestScreenClosedByUsIsNotReopened(t *testing.T) {
	a, _, log := screenSetup(t, map[string]string{"chromium": "load; sleep 0.5; " + crash, "xdg-open": "load"})
	screenClosing.Store(true)
	if finished(a, 1500*time.Millisecond) || log() != "chromium" {
		t.Fatalf("opened: %q", log())
	}
}

func TestNoScreenAtAllEndsTheSession(t *testing.T) {
	a, _, log := screenSetup(t, map[string]string{"chromium": crash, "xdg-open": "exit 3"})
	if !finished(a, 6*time.Second) || log() != "chromium xdg-open" {
		t.Fatalf("opened: %q", log())
	}
}

func TestNoScreenKeepsAConnectedTechnician(t *testing.T) {
	a, base, _ := screenSetup(t, map[string]string{"chromium": "sleep 0.5; " + crash})
	req, _ := http.NewRequest("GET", base+"/api/info", nil)
	req.Header.Set("X-Token", a.token)
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != 200 {
		t.Fatal(err, r)
	}
	if finished(a, 2*time.Second) {
		t.Fatal("the session ended while a phone was connected")
	}
	a.mu.Lock()
	a.lastSeen = time.Now().Add(-time.Hour)
	a.jobs = []*Job{{Status: "running"}}
	a.mu.Unlock()
	go a.finishWhenIdle(time.Minute, 50*time.Millisecond)
	if finished(a, 300*time.Millisecond) {
		t.Fatal("the session ended during a job")
	}
	a.mu.Lock()
	a.jobs[0].Status = "done"
	a.mu.Unlock()
	if !finished(a, time.Second) {
		t.Fatal("the session should end once idle")
	}
}
