//go:build linux

package main

// The customer screen on Linux: an app-style browser window opened as the desktop user, and a
// watch on that browser. If it crashes, the session would carry on with nothing to see, so the
// screen is reopened in the next browser, and finally as a tab in the user's own browser.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Browsers that can show a page as a window of its own (--app), in order of preference.
var screenBrowsers = []string{"chromium", "chromium-browser", "google-chrome-stable", "google-chrome", "brave-browser", "brave",
	"microsoft-edge-stable", "microsoft-edge", "vivaldi-stable", "vivaldi"}

var (
	screenSettle  = time.Second      // time for the page's own "I was closed" message to arrive
	screenTabWait = 45 * time.Second // time for the user's browser to start and load the tab
	screenLasted  = time.Minute      // a window that crashed after this long worked: same browser again
)

// screenClosing is set once we close the window ourselves.
var screenClosing atomic.Bool

// screenProc is the running screen. exited is nil for a tab: that process isn't ours to follow.
type screenProc struct {
	next    int // index in screenBrowsers to try after this one
	name    string
	started time.Time
	exited  chan int
}

var curScreen *screenProc // written by openScreen, then used by watchScreen only

func screenDir(workDir string) string {
	return filepath.Join(os.TempDir(), "turbobutton-screen-"+filepath.Base(workDir))
}

// openScreen opens the customer screen as the desktop user (never as root).
func openScreen(url, workDir string) error {
	if mockMode() {
		return fmt.Errorf("mock")
	}
	g := desktopUser()
	if g == nil || !have("runuser") {
		return fmt.Errorf("no desktop user")
	}
	prof := screenDir(workDir)
	os.MkdirAll(prof, 0700)
	os.Chown(prof, g.uid, g.uid)
	addDesktopEntry(g, prof)
	curScreen = openScreenFrom(0, g, url, workDir)
	if curScreen == nil {
		return fmt.Errorf("no browser found")
	}
	return nil
}

// openScreenFrom starts the first browser that is installed, from index i on, or else a tab in
// the default browser. nil: nothing left to try.
func openScreenFrom(i int, g *guiUser, url, workDir string) *screenProc {
	for ; i < len(screenBrowsers); i++ {
		b := screenBrowsers[i]
		if !have(b) {
			continue
		}
		// --class names the window "TurboButton" (X11 WM_CLASS / Wayland app_id), so the desktop
		// shows our icon from the temporary TurboButton.desktop instead of the browser's.
		// Each browser gets its own profile: they can't share one.
		c := asDesktopUser(g, windowEnv(g.env), b, "--class=TurboButton", "--app="+url, "--user-data-dir="+filepath.Join(screenDir(workDir), b),
			"--window-size=1100,780", "--no-first-run", "--no-default-browser-check", "--hide-crash-restore-bubble")
		if c.Start() != nil {
			continue
		}
		p := &screenProc{next: i + 1, name: b, started: time.Now(), exited: make(chan int, 1)}
		go func() {
			var ee *exec.ExitError
			if err := c.Wait(); err == nil {
				p.exited <- 0
			} else if errors.As(err, &ee) && ee.ExitCode() > 0 {
				p.exited <- ee.ExitCode()
			} else {
				p.exited <- -1
			}
		}()
		return p
	}
	if i == len(screenBrowsers) && have("xdg-open") {
		c := asDesktopUser(g, g.env, "xdg-open", url)
		if c.Start() == nil {
			go c.Wait()
			return &screenProc{next: i + 1, name: "xdg-open", started: time.Now()}
		}
	}
	return nil
}

func asDesktopUser(g *guiUser, env []string, args ...string) *exec.Cmd {
	full := append([]string{"-u", g.name, "--", "env", "HOME=" + homeOf(g.name)}, env...)
	c := exec.Command("runuser", append(full, args...)...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c
}

// windowEnv leaves out the desktop's name. xdg-open needs it to find the default browser, but with
// it a browser may ask to unlock the desktop's password wallet for our throwaway profile.
func windowEnv(env []string) []string {
	var out []string
	for _, e := range env {
		if !strings.HasPrefix(e, "XDG_CURRENT_DESKTOP=") && !strings.HasPrefix(e, "KDE_") {
			out = append(out, e)
		}
	}
	return out
}

// watchScreen follows the screen opened by openScreen until the session ends.
func (a *Agent) watchScreen(url string) {
	g, p := desktopUser(), curScreen
	reopened := 0
	for p != nil {
		if p.exited == nil { // a tab: all we can check is that it loaded
			if a.screenLoaded(p.started, screenTabWait) {
				return
			}
			a.screenNote("The screen didn't open in the default browser.")
			break
		}
		var code int
		select {
		case code = <-p.exited:
		case <-a.ctx.Done():
			return
		}
		time.Sleep(screenSettle)
		a.mu.Lock()
		closed, seen := !a.screenClosed.IsZero(), a.screenSeen.After(p.started)
		a.mu.Unlock()
		if closed || screenClosing.Load() || a.ctx.Err() != nil {
			return // closed by the user (the page told us, and the session is ending) or by us
		}
		if code == 0 && seen {
			a.screenNote("Customer screen closed — ending the session.")
			a.Finish()
			return
		}
		a.screenNote(fmt.Sprintf("The screen window stopped unexpectedly (%s, exit code %d). Reopening it.", p.name, code))
		next := p.next
		if seen && time.Since(p.started) > screenLasted && reopened < 3 {
			next--
			reopened++
		}
		p = openScreenFrom(next, g, url, a.workDir)
	}
	if screenClosing.Load() || a.ctx.Err() != nil {
		return
	}
	// Nothing could show the screen.
	if !hasArg("--gui") {
		a.screenNote("The screen can't be shown. This terminal keeps the session: use the QR code above, and Ctrl+C to end.")
		return
	}
	a.mu.Lock()
	phone := a.phoneSeen
	a.mu.Unlock()
	msg := "Turbo Button's window keeps closing because the browser that shows it crashes. "
	if !phone {
		desktopAlert(msg + "The session has ended. Install Chromium, Chrome or Brave, or run Turbo Button from a terminal with --console --no-screen.")
		a.Finish()
		return
	}
	go desktopAlert(msg + "The technician is still connected, and the session ends when they're done.")
	a.finishWhenIdle(10*time.Minute, 15*time.Second)
}

// screenLoaded waits for the screen page to ask for its state.
func (a *Agent) screenLoaded(since time.Time, wait time.Duration) bool {
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		a.mu.Lock()
		ok := a.screenSeen.After(since)
		a.mu.Unlock()
		if ok || a.ctx.Err() != nil {
			return true
		}
	}
	return false
}

// finishWhenIdle ends a session that has no window once the technician has been gone for a while and no work is running.
func (a *Agent) finishWhenIdle(idle, every time.Duration) {
	for a.ctx.Err() == nil {
		a.mu.Lock()
		busy := time.Since(a.lastSeen) < idle
		for _, j := range a.jobs {
			busy = busy || j.Status == "running" || j.Status == "queued"
		}
		a.mu.Unlock()
		if !busy {
			a.Finish()
			return
		}
		time.Sleep(every)
	}
}

func (a *Agent) screenNote(text string) { a.emit(Event{Kind: "line", Job: &Job{}, Text: text}) }
