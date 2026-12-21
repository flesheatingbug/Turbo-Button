package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The command line on the real shell of this system (bash here, PowerShell on the Windows CI run).
func TestWindowsAndLinuxCommandLine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &Agent{ctx: ctx, cancel: cancel, workDir: t.TempDir(), token: "t"}
	win := runtime.GOOS == "windows"
	pick := func(w, l string) string {
		if win {
			return w
		}
		return l
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out: %s\n%s", what, a.shell.read(0)["data"])
			}
		}
	}
	idle := func() bool { return a.shell.read(0)["running"] == false }
	run := func(c string) (string, *Job) {
		t.Helper()
		from := a.shell.read(0)["next"].(int64)
		j, err := a.shellRun(c)
		if err != nil {
			t.Fatal(err)
		}
		wait(c, idle)
		out := a.shell.read(from)["data"].(string)
		t.Logf("%s", out)
		return out, j
	}

	if _, err := a.shellRun("echo hi"); err != errShellOff {
		t.Fatal("ran while it was off:", err)
	}
	a.shellSwitch(true)
	if o, j := run("echo 'héllo wörld'"); !strings.Contains(o, "\nhéllo wörld") || j.Status != "done" || !strings.Contains(j.Output, "héllo") {
		t.Fatalf("%q %+v", o, j)
	}
	dir := t.TempDir() + pick(`\a b`, "/a b")
	os.Mkdir(dir, 0755)
	run(`cd "` + dir + `"`)
	if o, _ := run("pwd"); !strings.Contains(strings.SplitN(o, "\n", 2)[1], "a b") {
		t.Fatalf("folder not kept: %q", o)
	}
	if _, j := run(pick("cmd /c exit 3", "exit 3")); j.Status != "failed" || j.Error != "Exit code 3" {
		t.Fatalf("%+v", j)
	}
	if o, _ := run("no-such-program-here"); !strings.Contains(o, "no-such-program-here") || len(strings.Split(o, "\n")) < 3 {
		t.Fatalf("no error text: %q", o)
	}

	if win {
		if o, j := run("Get-Service | Select-Object -First 3"); !strings.Contains(o, "Status") || j.Status != "done" {
			t.Fatalf("table lost: %q", o)
		}
		if o, j := run("exit 4"); j.Error != "Exit code 4" {
			t.Fatalf("%q %+v", o, j)
		}
	}

	// A question shows up before it is answered.
	j, err := a.shellRun(pick(`cmd /c "set /p X=Proceed?& call echo got %^X%"`, `read -p 'Proceed?' X; echo "got $X"`))
	if err != nil {
		t.Fatal(err)
	}
	wait("the question", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return strings.Contains(j.Output, "Proceed?") })
	a.shell.mu.Lock()
	in := a.shell.stdin
	a.shell.mu.Unlock()
	in.Write([]byte("yes" + shellNewline))
	wait("the answer", idle)
	if !strings.Contains(j.Output, "got yes") {
		t.Fatalf("%q", j.Output)
	}

	// Stop ends the command and anything it started.
	start := time.Now()
	j, _ = a.shellRun(pick("ping -n 60 127.0.0.1", "sleep 60; echo no"))
	time.Sleep(1500 * time.Millisecond)
	if _, err := a.shellRun("echo two"); err == nil {
		t.Fatal("two commands at once")
	}
	a.shellSwitch(false)
	wait("the stop", idle)
	if j.Status != "cancelled" || time.Since(start) > 20*time.Second {
		t.Fatalf("%+v after %v", j, time.Since(start))
	}
	if _, err := a.shellRun("echo hi"); err != errShellOff {
		t.Fatal("ran after it was turned off")
	}

	// It needs the token, and no repair plan can reach it.
	mux := http.NewServeMux()
	a.shellRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/shell", strings.NewReader(`{"on":true}`)))
	if w.Code != http.StatusUnauthorized || a.shell.isOn() {
		t.Fatal("turned on without the token")
	}
	for _, id := range []string{"command", "command_line", "shell"} {
		if findAction(id) != nil {
			t.Fatal(id + " is in the action list")
		}
	}
}
