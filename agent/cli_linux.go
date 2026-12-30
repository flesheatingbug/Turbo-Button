//go:build linux

package main

// The command line: scan, fix, update and the rest typed on the machine itself, with no phone, desktop
// or open port. Commands use the same catalog, parameter checks and fixes as the phone and the console.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const cliHelp = `Turbo Button %s, the command line

  %[2]s COMMAND [options]

Look (changes nothing)
  scan                  Check this machine and list numbered fixes
  disk [FOLDER]         What's using the disk space
  check WORDS           Search logs, services and packages, e.g. check nginx
  security [quick|full]  Look for malware and things that could steal data
  update --check        List the updates that are waiting

Fix (asks first)
  fix [NUMBERS|all]     Run fixes from the last scan, e.g. fix 1 3
  update                Install all system updates
  clean [WHAT...|all]   Clear caches, logs and old files
  run ACTION [k=v...]   Run any single action
  actions               List every action and its options

Rescue a PC that won't start (from the rescue USB or another live Linux)
  rescue                Open the numbered rescue menu

Turbo Button itself
  serve                 Start a session for the phone and web console (same as --headless)
  self-update           Get the newest Turbo Button
  version, help

Options
  -y, --yes             Don't ask, for scripts. "all" still leaves out anything marked "pick by number"
  --json                Print the result as JSON (scan, security, disk, check, run, actions)
  --no-snapshot         Skip the Snapper/Timeshift snapshot before the first change
  --no-color            Plain text

Exit codes: 0 done, 1 something failed or was cancelled, 2 the command was wrong.
`

type cli struct {
	yes, json, check, noSnapshot bool
	color, live                  bool // live: progress may be redrawn on one line
	ui                           io.Writer
	in                           *bufio.Reader
	snapshotDone                 bool
}

// usageError is a mistake in what was typed (exit code 2).
type usageError string

func (e usageError) Error() string { return string(e) }

var errCancelled = errors.New("cancelled, nothing was changed")

// runCLI handles `turbobutton COMMAND`. Anything starting with a dash is left to the normal start-up,
// apart from help and version.
func runCLI() (code int, handled bool) {
	if len(os.Args) < 2 {
		return 0, false
	}
	cmd, rest := os.Args[1], os.Args[2:]
	switch cmd {
	case "-h", "--help":
		cmd = "help"
	case "-v", "--version":
		cmd = "version"
	case "serve":
		os.Args = append([]string{os.Args[0], "--headless"}, rest...)
		return 0, false
	}
	if strings.HasPrefix(cmd, "-") {
		return 0, false
	}
	c := &cli{color: isTTY(os.Stdout) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
		live: isTTY(os.Stderr) && os.Getenv("TERM") != "dumb", ui: os.Stdout, in: bufio.NewReader(os.Stdin)}
	err := c.dispatch(cmd, rest)
	var usage usageError
	switch {
	case err == nil:
		return 0, true
	case errors.As(err, &usage):
		fmt.Fprintf(os.Stderr, "%s\nSee: %s help\n", plain(err.Error()), me())
		return 2, true
	}
	fmt.Fprintln(os.Stderr, plain(err.Error()))
	return 1, true
}

func (c *cli) dispatch(cmd string, rest []string) error {
	var args []string
	for _, a := range rest {
		switch a {
		case "-y", "--yes":
			c.yes = true
		case "--json":
			c.json, c.ui = true, os.Stderr
		case "--check":
			c.check = true
		case "--no-snapshot":
			c.noSnapshot = true
		case "--no-color":
			c.color = false
		case "-h", "--help":
			cmd = "help"
		case "--updated": // added when a self-update starts the new build
		default:
			if strings.HasPrefix(a, "-") {
				return usageError("unknown option " + a)
			}
			args = append(args, a)
		}
	}
	commands := map[string]struct {
		run        func([]string) error
		root, json bool
		maxArgs    int
	}{
		"help":        {c.help, false, false, 99},
		"version":     {c.version, false, false, 0},
		"actions":     {c.actions, false, true, 0},
		"scan":        {c.scan, true, true, 0},
		"fix":         {c.fix, true, false, 99},
		"update":      {c.update, true, false, 0},
		"clean":       {c.clean, true, false, 99},
		"disk":        {c.disk, true, true, 1},
		"check":       {c.look, true, true, 99},
		"security":    {c.security, true, true, 1},
		"run":         {c.runAction, true, true, 99},
		"rescue":      {c.rescue, true, false, 0},
		"self-update": {c.selfUpdate, false, false, 0},
	}
	x, ok := commands[cmd]
	switch {
	case !ok:
		return usageError("unknown command " + strconv.Quote(cmd))
	case c.json && !x.json && cmd != "help":
		return usageError(cmd + " has no --json output")
	case c.check && cmd != "update" && cmd != "help":
		return usageError("--check only goes with update")
	case len(args) > x.maxArgs:
		return usageError(fmt.Sprintf("%s doesn't take %q", cmd, args[x.maxArgs]))
	}
	if x.root && os.Geteuid() != 0 {
		return becomeRoot()
	}
	return x.run(args)
}

// becomeRoot replaces this process with the same command under sudo, so output, Ctrl+C and the exit
// code all stay as they are.
func becomeRoot() error {
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		return fmt.Errorf("this needs root, and sudo isn't installed. Become root with: su -")
	}
	// selfPath is the AppImage file when run from one: root can't read this user's mount of it.
	err = syscall.Exec(sudo, append([]string{"sudo", selfPath()}, os.Args[1:]...), os.Environ())
	return fmt.Errorf("couldn't start sudo: %w", err)
}

// me is what to type to run this program again.
func me() string {
	self := selfPath()
	if p, err := exec.LookPath(filepath.Base(self)); err == nil {
		if p, err = filepath.EvalSymlinks(p); err == nil && p == self {
			return filepath.Base(self)
		}
	}
	return self
}

// ---- output ----

func isTTY(f *os.File) bool {
	var ws [4]uint16
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	return e == 0
}

// plain drops control characters. Log lines and names in a scan can come from anyone who reaches this
// machine, and must not be able to send commands to the terminal.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

const (
	bold   = "1"
	dim    = "2"
	red    = "1;31"
	green  = "32"
	yellow = "33"
)

func (c *cli) style(code, s string) string {
	if s = plain(s); !c.color || c.json {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (c *cli) say(format string, a ...any) { fmt.Fprintf(c.ui, format+"\n", a...) }

func (c *cli) printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// progress redraws one line on a terminal, and stays quiet otherwise. "" clears it.
func (c *cli) progress(s string) {
	if c.live {
		fmt.Fprint(os.Stderr, "\r\x1b[K"+clip(plain(s), 76))
	}
}

func (c *cli) confirm(q string) error {
	if c.yes {
		return nil
	}
	if !isTTY(os.Stdin) {
		return errors.New("this asks before changing anything, and there's no terminal to ask in. Add --yes to go ahead")
	}
	fmt.Fprint(c.ui, q+" [y/N] ")
	switch strings.ToLower(c.readLine()) {
	case "y", "yes":
		return nil
	}
	return errCancelled
}

func (c *cli) readLine() string {
	s, _ := c.in.ReadString('\n')
	return strings.TrimSpace(s)
}

// ---- running one action ----

// do checks and runs one catalog action (or the scan). onLine gets its live output.
func (c *cli) do(id string, params map[string]string, onLine func(string)) (json.RawMessage, error) {
	env, timeout, modifies := map[string]string{}, 15*time.Minute, false
	if id != "scan" {
		act := findAction(id)
		if act == nil {
			return nil, usageError("unknown action " + strconv.Quote(id))
		}
		in := map[string]any{}
		for k, v := range params {
			in[k] = v
		}
		vals, err := ValidateParams(act, in)
		if err != nil {
			return nil, usageError(id + ": " + err.Error())
		}
		for k, v := range vals {
			env["PCM_"+k] = v
		}
		modifies = act.Modifies
		if timeout = time.Duration(act.TimeoutMin) * time.Minute; timeout == 0 {
			timeout = 30 * time.Minute
		}
	}
	if modifies && !c.noSnapshot && !c.snapshotDone {
		c.snapshotDone = true
		if have("snapper") || have("timeshift") {
			c.say("%s", c.style(dim, "Making a snapshot first..."))
			if _, err := c.guarded("restore_point", nil, 30*time.Minute, true, onLine); err != nil {
				c.say("%s", c.style(yellow, "No snapshot: "+err.Error()))
			}
		}
	}
	return c.guarded(id, env, timeout, modifies, onLine)
}

// guarded runs an action so that a closed SSH connection or a stray Ctrl+C can't stop a system change
// halfway. Checks stop at once; a change stops only on a second Ctrl+C.
func (c *cli) guarded(id string, env map[string]string, timeout time.Duration, modifies bool, onLine func(string)) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	streamDetached = modifies
	defer func() { streamDetached = false }()
	var stopped atomic.Bool
	sig, done := make(chan os.Signal, 4), make(chan struct{})
	// SIGPIPE is caught so that writing to a terminal or pipe that has gone doesn't end the program.
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)
	defer signal.Stop(sig)
	defer close(done)
	go func() {
		asked := false
		for {
			select {
			case <-done:
				return
			case s := <-sig:
				switch {
				case !modifies, asked && s == os.Interrupt:
					stopped.Store(true)
					cancel()
				case s == os.Interrupt:
					asked = true
					c.say("\n%s", c.style(yellow, "This is changing the system, so it will finish first. Press Ctrl+C again to stop it anyway."))
				}
			}
		}
	}()
	res, err := nativeRun(ctx, id, env, onLine)
	switch {
	case stopped.Load() && modifies:
		return nil, errors.New("stopped halfway through a change. Check it finished cleanly; after an update, run: dpkg --configure -a")
	case stopped.Load():
		return nil, errors.New("stopped")
	case ctx.Err() == context.DeadlineExceeded:
		return nil, fmt.Errorf("stopped after %v (time limit)", timeout)
	}
	return res, err
}

// step runs an action with a heading, its live output and a result line.
func (c *cli) step(id string, params map[string]string) (json.RawMessage, error) {
	title := id
	if act := findAction(id); act != nil {
		title = act.Title
	}
	shown := map[string]any{}
	for k, v := range params {
		shown[k] = v
	}
	title += paramText(shown)
	c.say("%s", c.style(bold, "> "+title))
	res, err := c.do(id, params, func(l string) { c.say("  %s", c.style(dim, l)) })
	if err != nil {
		c.say("%s", c.style(red, "✗ Failed: "+err.Error()))
		return nil, err
	}
	c.say("%s", c.style(green, "✓ Done"+summarize(&Job{Result: res})))
	return res, nil
}

// ---- scan and fix ----

// savedPlan remembers the last scan's numbered fixes, so `fix 2` means what the screen said.
type savedPlan struct {
	At  time.Time `json:"at"`
	Fix []planFix `json:"fixes"`
}

const planLife = 24 * time.Hour

func planFile() string { return filepath.Join(resumeDir(), "cli-plan.json") }

func (p *savedPlan) save() error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(resumeDir(), 0700); err != nil {
		return err
	}
	tmp := planFile() + ".new"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, planFile())
}

func loadPlan() *savedPlan {
	var p savedPlan
	b, err := os.ReadFile(planFile())
	if err != nil || json.Unmarshal(b, &p) != nil || time.Since(p.At) > planLife || time.Since(p.At) < 0 {
		return nil
	}
	return &p
}

func (c *cli) scan([]string) error {
	raw, err := c.do("scan", nil, c.progress)
	c.progress("")
	if err != nil {
		return err
	}
	s, q, err := makePlan(raw)
	if err != nil {
		return err
	}
	saveErr := (&savedPlan{At: time.Now(), Fix: q.Fixes}).save()
	if c.json {
		return c.printJSON(map[string]any{"health": q.Health, "findings": q.Findings, "fixes": q.Fixes, "manual": q.Manual, "scan": raw})
	}
	y := s.System
	c.say("%s", c.style(bold, fmt.Sprintf("%s: %s, up %s", y.ComputerName, firstNonEmpty(y.OS, "Linux"), upText(y.UptimeHours))))
	c.say("  %-7s %s", "CPU", plain(fmt.Sprintf("%s, %d threads, %v%% busy", firstNonEmpty(y.CPU, "unknown"), y.Threads, s.Performance.CPUNowPct)))
	c.say("  %-7s %v GB, %v GB free", "Memory", y.RamGB, y.FreeRamGB)
	for i, v := range s.Volumes {
		c.say("  %-7s %s", map[bool]string{true: "Disk"}[i == 0], plain(fmt.Sprintf("%s: %v of %v GB free (%v%%)", v.Drive, v.FreeGB, v.SizeGB, v.FreePct)))
	}
	c.say("  %-7s %s", "Health", c.style(map[string]string{"good": green, "fair": yellow, "poor": red}[q.Health], q.Health))
	c.say("\n%s", c.style(bold, "Findings"))
	for _, sev := range []struct{ id, label, col string }{{"critical", "CRITICAL", red}, {"warn", "warning ", yellow}, {"info", "info    ", dim}} {
		for _, f := range q.Findings {
			if f.Severity == sev.id {
				c.say("  %s  %s. %s", c.style(sev.col, sev.label), plain(f.Title), plain(f.Detail))
			}
		}
	}
	if len(q.Findings) == 0 {
		c.say("  Nothing to report.")
	}
	if len(s.Errors) > 0 {
		c.say("  %s  %s", c.style(yellow, "skipped "), plain(strings.Join(s.Errors, "; ")))
	}
	if len(q.Manual) > 0 {
		c.say("\n%s", c.style(bold, "To do by hand"))
		for _, m := range q.Manual {
			c.say("  %s. %s", plain(m.Title), plain(m.Detail))
		}
	}
	c.listFixes(q.Fixes)
	if saveErr != nil {
		return fmt.Errorf("the scan is done, but its list couldn't be saved for the fix command: %w", saveErr)
	}
	if len(q.Fixes) > 0 {
		c.say("\nNothing has been changed. To choose fixes: %s fix", me())
	}
	return nil
}

func upText(hours float64) string {
	switch {
	case hours >= 48:
		return fmt.Sprintf("%d days", int(hours/24))
	case hours >= 1:
		return fmt.Sprintf("%d h", int(hours))
	}
	return "less than an hour"
}

func (c *cli) listFixes(fixes []planFix) {
	c.say("\n%s", c.style(bold, "Suggested fixes"))
	if len(fixes) == 0 {
		c.say("  None.")
	}
	for i, f := range fixes {
		title := f.Action
		if act := findAction(f.Action); act != nil {
			title = act.Title
		}
		tag := ""
		switch {
		case f.Done:
			tag = c.style(green, " [done]")
		case f.AskFirst:
			tag = c.style(yellow, " [pick by number]")
		}
		c.say("  %2d  %s%s\n      %s", i+1, plain(title), tag, c.style(dim, f.Reason))
	}
}

// pickFixes reads "1 3", "1,3" or "all". "all" leaves out what is marked "pick by number" or already done.
func pickFixes(words []string, fixes []planFix) ([]int, error) {
	picked := map[int]bool{}
	for _, w := range strings.FieldsFunc(strings.Join(words, " "), func(r rune) bool { return r == ' ' || r == ',' }) {
		if strings.EqualFold(w, "all") {
			for i, f := range fixes {
				if !f.AskFirst && !f.Done {
					picked[i] = true
				}
			}
			continue
		}
		n, err := strconv.Atoi(w)
		if err != nil || n < 1 || n > len(fixes) {
			return nil, usageError(fmt.Sprintf("%q isn't one of the fixes. Use numbers from 1 to %d, or all", w, len(fixes)))
		}
		picked[n-1] = true
	}
	var l []int // in list order: the restart is always last
	for i := range fixes {
		if picked[i] {
			l = append(l, i)
		}
	}
	return l, nil
}

func (c *cli) fix(args []string) error {
	p := loadPlan()
	if p == nil {
		if len(args) > 0 && !(len(args) == 1 && strings.EqualFold(args[0], "all")) {
			return fmt.Errorf("there's no scan from the last 24 hours, so the numbers mean nothing yet. Run: %s scan", me())
		}
		if err := c.scan(nil); err != nil {
			return err
		}
		if p = loadPlan(); p == nil {
			return errors.New("couldn't read back the scan's list of fixes")
		}
	} else if len(args) == 0 {
		c.say("From the scan at %s:", p.At.Local().Format("15:04 on 2 Jan"))
		c.listFixes(p.Fix)
	}
	if len(p.Fix) == 0 {
		return nil
	}
	typed := len(args) == 0
	if typed {
		if !isTTY(os.Stdin) {
			return usageError("say which fixes to run, e.g. fix 1 3 --yes, or fix all --yes")
		}
		fmt.Fprint(c.ui, "\nWhich ones? Numbers, or all. Enter to cancel: ")
		if args = []string{c.readLine()}; args[0] == "" {
			return errCancelled
		}
	}
	picked, err := pickFixes(args, p.Fix)
	if err != nil {
		return err
	}
	if len(picked) == 0 {
		c.say("Nothing left to run from this scan.")
		return nil
	}
	if !typed || strings.EqualFold(args[0], "all") {
		c.say("This will run:")
		for _, i := range picked {
			c.say("  %2d  %s", i+1, plain(findTitle(p.Fix[i])))
		}
		if err := c.confirm("Go ahead?"); err != nil {
			return err
		}
	}
	bad := 0
	for _, i := range picked {
		f := p.Fix[i]
		c.say("")
		if f.Action == "restart_pc" && bad > 0 {
			c.say("%s", c.style(yellow, "Not restarting, because something above failed."))
			continue
		}
		res, err := c.step(f.Action, f.Params)
		if err != nil {
			bad++
			continue
		}
		p.Fix[i].Done = true
		if err := p.save(); err != nil {
			c.say("%s", c.style(yellow, "Couldn't note that this one is done: "+err.Error()))
		}
		c.after(f.Action, res)
	}
	if bad > 0 {
		return fmt.Errorf("\n%d of %d didn't work", bad, len(picked))
	}
	c.say("\nAll done. To see the difference: %s scan", me())
	return nil
}

func findTitle(f planFix) string {
	if act := findAction(f.Action); act != nil {
		return act.Title + " (" + strings.TrimSuffix(f.Reason, ".") + ")"
	}
	return f.Action
}

// after says what's left to do once an action has run.
func (c *cli) after(action string, res json.RawMessage) {
	switch action {
	case "restart_pc":
		c.say("To call it off: %s run cancel_restart", me())
	case "system_update":
		var r struct {
			FollowUp []followStep `json:"followUp"`
		}
		if json.Unmarshal(res, &r) != nil || len(r.FollowUp) == 0 {
			return
		}
		c.say("\n%s", c.style(bold, "Left to do after the update"))
		for _, s := range r.FollowUp {
			c.say("  %s", plain(strings.TrimSpace(s.Title+". "+s.Detail)))
			if len(s.Items) > 0 {
				c.say("      %s", c.style(dim, clip(strings.Join(s.Items, ", "), 300)))
			}
			line := "run " + s.Action
			for k, v := range s.Params {
				line += " " + k + "=" + v
			}
			if len(s.Choices) > 0 {
				var names []string
				for _, x := range s.Choices {
					names = append(names, x.Name)
					if x.Note != "" {
						c.say("      %s", c.style(yellow, x.Name+": "+x.Note))
					}
				}
				line += " names='" + strings.Join(names, " ") + "'"
			}
			c.say("      %s %s", me(), plain(line))
		}
	case "disk_usage":
		c.printEntries(res)
	case "theft_check", "malware_scan":
		c.printSecurity("Result", res)
	}
}

// ---- update ----

func (c *cli) update([]string) error {
	c.say("Looking for updates...")
	raw, err := c.do("updates_check", nil, func(l string) {
		if u, ok := strings.CutPrefix(l, "Update: "); ok {
			c.say("  %s", plain(u))
		} else {
			c.progress(l)
		}
	})
	c.progress("")
	if err != nil {
		return err
	}
	var r struct {
		Found    int `json:"found"`
		Flatpak  int `json:"flatpakUpdates"`
		Firmware int `json:"firmwareUpdates"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	if r.Firmware > 0 {
		c.say("%s with firmware updates. To install them: %s run fwupd_update", plural(r.Firmware, "device"), me())
	}
	if r.Found+r.Flatpak == 0 {
		c.say("%s", c.style(green, "No system updates are waiting."))
		return nil
	}
	c.say("%s waiting.", plural(r.Found+r.Flatpak, "update"))
	if c.check {
		return nil
	}
	if err := c.confirm("Install them?"); err != nil {
		return err
	}
	res, err := c.step("system_update", nil)
	if err != nil {
		return errors.New("the update didn't finish")
	}
	c.after("system_update", res)
	return nil
}

// ---- clean ----

func (c *cli) clean(args []string) error {
	labels := append(slices.Clone(cleanLabels), struct{ target, label string }{"trash", "every user's Trash, deleted for good"})
	var targets []string
	for _, a := range args {
		if strings.EqualFold(a, "all") {
			for _, l := range cleanLabels {
				targets = append(targets, l.target)
			}
		} else if slices.ContainsFunc(labels, func(l struct{ target, label string }) bool { return l.target == a }) {
			targets = append(targets, a)
		} else {
			var ok []string
			for _, l := range labels {
				ok = append(ok, l.target)
			}
			return usageError(fmt.Sprintf("can't clean %q. Choose from: %s, or all", a, strings.Join(ok, ", ")))
		}
	}
	c.progress("Measuring...")
	sizes, _ := scanCleanup(context.Background()).(map[string]any)
	c.progress("")
	for _, l := range labels {
		if len(targets) == 0 || slices.Contains(targets, l.target) {
			g, _ := sizes[l.target].(float64)
			c.say("  %-11s %7.2f GB  %s", l.target, g, l.label)
		}
	}
	if len(targets) == 0 {
		c.say("\nNothing has been changed. To clear some: %s clean pkg_cache journal. \"all\" leaves the Trash alone.", me())
		return nil
	}
	if err := c.confirm("Clear this?"); err != nil {
		return err
	}
	bad := 0
	slices.Sort(targets)
	for _, t := range slices.Compact(targets) {
		if _, err := c.step("cleanup", map[string]string{"target": t}); err != nil {
			bad++
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d of them didn't work", bad)
	}
	return nil
}

// ---- disk, check ----

func (c *cli) disk(args []string) error {
	params := map[string]string{}
	if len(args) == 1 {
		p, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		params["path"] = p
	}
	c.progress("Measuring the drive...")
	res, err := c.do("disk_usage", params, func(string) {})
	c.progress("")
	if err != nil {
		return err
	}
	if c.json {
		return c.printJSON(res)
	}
	c.printEntries(res)
	return nil
}

func (c *cli) printEntries(res json.RawMessage) {
	var r struct {
		Entries []diskEntry `json:"entries"`
	}
	if json.Unmarshal(res, &r) != nil {
		return
	}
	const most = 25
	for i, e := range r.Entries {
		if i == most {
			c.say("  ...and %d smaller", len(r.Entries)-most)
			break
		}
		name := e.Path
		if e.Dir && name != "/" {
			name += "/"
		}
		if e.Snapshots > 0 {
			c.say("  %9s  %s (%s, not counted: they share most of their data with the system)", "?", plain(name), plural(e.Snapshots, "snapshot"))
			continue
		}
		c.say("  %9s  %s", humanBytes(float64(e.Bytes)), plain(name))
	}
	if len(r.Entries) == 0 {
		c.say("  It's empty.")
	}
}

var notTerm = regexp.MustCompile(`[^a-z0-9._+-]+`)

func (c *cli) look(args []string) error {
	terms := strings.TrimSpace(notTerm.ReplaceAllString(strings.ToLower(strings.Join(args, " ")), " "))
	if len(terms) < 3 {
		return usageError("say what to look for, e.g. check nginx")
	}
	res, err := c.do("problem_check", map[string]string{"terms": terms}, c.progress)
	c.progress("")
	if err != nil {
		return err
	}
	if c.json {
		return c.printJSON(res)
	}
	var r struct {
		Events []struct {
			Source  string `json:"source"`
			Count   int    `json:"count"`
			Last    string `json:"last"`
			Message string `json:"message"`
		} `json:"events"`
		Processes []struct {
			Name string `json:"name"`
			PID  string `json:"pid"`
			Cmd  string `json:"cmd"`
		} `json:"processes"`
		Units     []string `json:"units"`
		Packages  []string `json:"packages"`
		Reachable []struct {
			Host string `json:"host"`
			OK   bool   `json:"ok"`
		} `json:"reachable"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return err
	}
	list := func(title string, lines []string) {
		c.say("%s", c.style(bold, title))
		if len(lines) == 0 {
			lines = []string{"none"}
		}
		for _, l := range lines {
			c.say("  %s", plain(l))
		}
	}
	var ev, procs, reach []string
	for _, e := range r.Events {
		ev = append(ev, fmt.Sprintf("%dx %s, last %s: %s", e.Count, e.Source, e.Last, e.Message))
	}
	for _, p := range r.Processes {
		if p.PID != strconv.Itoa(os.Getpid()) && p.PID != strconv.Itoa(os.Getppid()) { // this command has the words in it too
			procs = append(procs, p.PID+" "+firstNonEmpty(p.Cmd, p.Name))
		}
	}
	for _, h := range r.Reachable {
		reach = append(reach, h.Host+map[bool]string{true: " answers", false: " doesn't answer"}[h.OK])
	}
	list("Warnings and errors in the last 7 days", ev)
	list("Services", r.Units)
	list("Processes", procs)
	list("Packages", r.Packages)
	if len(reach) > 0 {
		list("Internet", reach)
	}
	return nil
}

// ---- security ----

func (c *cli) security(args []string) error {
	kind := "quick"
	if len(args) == 1 {
		if kind = args[0]; kind != "quick" && kind != "full" {
			return usageError("choose quick or full, e.g. security full")
		}
	}
	theft, err := c.do("theft_check", nil, c.progress)
	c.progress("")
	if err != nil {
		return err
	}
	c.printSecurity("Things that could steal data", theft)
	var virus json.RawMessage
	if have("clamscan") {
		virus, err = c.do("malware_scan", map[string]string{"type": kind}, c.progress)
		c.progress("")
		if err != nil {
			return err
		}
		c.printSecurity("Virus scan ("+kind+")", virus)
	} else {
		c.say("\n%s\n  Not done: ClamAV isn't installed. To add it: %s run clamav_install", c.style(bold, "Virus scan"), me())
	}
	if c.json {
		return c.printJSON(map[string]any{"theft": theft, "virus": virus})
	}
	return nil
}

func (c *cli) printSecurity(title string, res json.RawMessage) {
	var r struct {
		Items      []threatItem `json:"items"`
		Failed     []string     `json:"failed"`
		Detections []detection  `json:"detections"`
		Verdict    string       `json:"verdict"`
		Note       string       `json:"note"`
	}
	if json.Unmarshal(res, &r) != nil {
		return
	}
	col := green
	if len(r.Detections) > 0 || slices.ContainsFunc(r.Items, func(i threatItem) bool { return i.Severity == "critical" }) {
		col = red
	} else if slices.ContainsFunc(r.Items, func(i threatItem) bool { return i.Severity == "warn" }) {
		col = yellow
	}
	c.say("\n%s\n  %s", c.style(bold, title), c.style(col, strings.TrimSuffix(r.Verdict+". "+r.Note, " ")))
	label := map[string][2]string{"critical": {"CRITICAL", red}, "warn": {"warning ", yellow}, "info": {"info    ", dim}}
	for _, i := range r.Items {
		c.say("  %s  %s. %s", c.style(label[i.Severity][1], label[i.Severity][0]), plain(i.Title), plain(i.Detail))
	}
	for _, d := range r.Detections {
		c.say("  %s  %s in %s", c.style(red, "CRITICAL"), plain(d.Name), plain(d.Path))
		if d.ByHand {
			c.say("            It's a system file: reinstall the package it belongs to.")
		} else {
			c.say("            Move it away: %s run malware_quarantine path='%s'", me(), plain(strings.ReplaceAll(d.Path, "'", `'\''`)))
		}
	}
	if len(r.Failed) > 0 {
		c.say("  %s  %s", c.style(yellow, "skipped "), strings.Join(r.Failed, "; "))
	}
}

// ---- single actions ----

func (c *cli) actions([]string) error {
	if c.json {
		return c.printJSON(LinuxCatalog)
	}
	for _, a := range LinuxCatalog {
		head := a.ID
		for _, p := range a.Params {
			v := strings.ToUpper(p.Name)
			if len(p.Enum) > 0 {
				v = strings.Join(p.Enum, "|")
			}
			if v = p.Name + "=" + v; p.Opt {
				v = "[" + v + "]"
			}
			head += " " + v
		}
		c.say("%s\n    %s (%s risk)", c.style(bold, head), a.Title, a.Risk)
	}
	c.say("\nRun one with: %s run ACTION name=value", me())
	return nil
}

func (c *cli) runAction(args []string) error {
	if len(args) == 0 {
		return usageError("say which action to run; the actions command lists them")
	}
	act := findAction(args[0])
	if act == nil {
		return usageError("unknown action " + strconv.Quote(args[0]) + "; the actions command lists them")
	}
	params := map[string]string{}
	for _, a := range args[1:] {
		k, v, ok := strings.Cut(a, "=")
		if !ok {
			return usageError(fmt.Sprintf("%q should look like name=value", a))
		}
		params[k] = v
	}
	in := map[string]any{}
	for k, v := range params {
		in[k] = v
	}
	if _, err := ValidateParams(act, in); err != nil { // before asking, not after
		return usageError(act.ID + ": " + err.Error())
	}
	if act.Modifies || act.Reboot || act.Risk != "low" {
		c.say("%s%s\n  %s", c.style(bold, act.Title), plain(paramText(in)), c.style(dim, act.Desc))
		if err := c.confirm("Go ahead?"); err != nil {
			return err
		}
	}
	res, err := c.step(act.ID, params)
	if err != nil {
		return errors.New(act.ID + " didn't work")
	}
	if c.json {
		return c.printJSON(res)
	}
	c.after(act.ID, res)
	return nil
}

// ---- Turbo Button itself ----

func (c *cli) help([]string) error {
	fmt.Printf(cliHelp, Version, me())
	return nil
}

func (c *cli) version([]string) error {
	fmt.Printf("Turbo Button %s (build %s)\n", Version, Build)
	return nil
}

func (c *cli) selfUpdate([]string) error {
	if Build == "0" {
		return errors.New("this copy was built by hand, so it can't update itself")
	}
	if hasArg("--updated") { // the new build, started by the old one
		return c.version(nil)
	}
	if os.Geteuid() != 0 && syscall.Access(filepath.Dir(selfPath()), 2) != nil {
		return becomeRoot()
	}
	selfUpdate() // says what it did
	return nil
}
