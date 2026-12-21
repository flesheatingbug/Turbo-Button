package main

// The console's command line: the technician types a command, it runs here as administrator/root and
// its output streams back. It is off until turned on from the console, and off again when Turbo
// Button closes. It isn't part of the action catalog, so no repair plan (AI or built-in) can use it.
// Every command is kept in the job list like any other job, and the PC's own screen shows when it's on.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	shellKeep   = 512 << 10 // bytes of output kept for the console
	shellCmdMax = 16 << 10
	shellLimit  = 6 * time.Hour
)

type shellState struct {
	mu    sync.Mutex
	on    bool
	cwd   string
	buf   []byte // the end of the transcript
	base  int64  // transcript offset of buf[0]
	job   *Job   // the running command
	stdin io.WriteCloser
	exit  *int // of the last finished command
}

func (s *shellState) write(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, b...)
	if n := len(s.buf) - shellKeep; n > 0 {
		s.buf = append([]byte(nil), s.buf[n:]...)
		s.base += int64(n)
	}
}

func (s *shellState) isOn() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.on }

// read returns what came after offset from, never splitting a character.
func (s *shellState) read(from int64) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	end := s.base + int64(len(s.buf))
	if from > end { // the agent was restarted
		from = 0
	}
	if from < s.base {
		from = s.base
	}
	b := s.buf[from-s.base:]
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b, from = b[1:], from+1
	}
	if s.job != nil { // the last character may still be arriving
		for i := 1; i <= 3 && i <= len(b); i++ {
			if c := b[len(b)-i]; utf8.RuneStart(c) {
				if !utf8.FullRune(b[len(b)-i:]) {
					b = b[:len(b)-i]
				}
				break
			}
		}
	}
	out := map[string]any{"on": s.on, "shell": shellName, "cwd": s.cwd, "admin": isAdmin(), "data": string(b), "next": from + int64(len(b)), "running": s.job != nil, "exit": s.exit}
	return out
}

func (a *Agent) shellSwitch(on bool) {
	s := &a.shell
	s.mu.Lock()
	was, job := s.on, s.job
	s.on = on
	if on && s.cwd == "" {
		s.cwd = shellHome()
	}
	s.mu.Unlock()
	if on != was {
		a.logCommandLine(map[bool]string{true: "Command line turned on", false: "Command line turned off"}[on])
	}
	if !on && job != nil {
		a.shellStop()
	}
}

// logCommandLine records turning it on and off among the jobs.
func (a *Agent) logCommandLine(title string) {
	now := time.Now()
	a.mu.Lock()
	a.nextID++
	j := &Job{ID: a.nextID, Action: "command_line", Title: title, Params: map[string]any{}, Status: "done", Queued: now, Started: &now, Finished: &now}
	a.jobs = append(a.jobs, j)
	a.mu.Unlock()
	a.emit(Event{Kind: "done", Job: j})
}

func (a *Agent) shellStop() bool {
	a.shell.mu.Lock()
	j := a.shell.job
	a.shell.mu.Unlock()
	if j == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if j.stop == nil {
		return false
	}
	j.stopped = true
	j.stop()
	return true
}

var errShellOff = errors.New("the command line is off")

func (a *Agent) shellRun(text string) (*Job, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" || len(text) > shellCmdMax || strings.ContainsRune(text, 0) {
		return nil, errors.New("type a command (up to 16 KB)")
	}
	s := &a.shell
	s.mu.Lock()
	if !s.on {
		s.mu.Unlock()
		return nil, errShellOff
	}
	if s.job != nil {
		s.mu.Unlock()
		return nil, errors.New("a command is still running")
	}
	if st, err := os.Stat(s.cwd); err != nil || !st.IsDir() {
		s.cwd = shellHome()
	}
	ctx, stop := context.WithTimeout(a.ctx, shellLimit)
	now := time.Now()
	title := strings.SplitN(text, "\n", 2)[0]
	if r := []rune(title); len(r) > 120 {
		title = string(r[:120]) + "…"
	}
	a.mu.Lock()
	a.nextID++
	j := &Job{ID: a.nextID, Action: "command", Title: "Command: " + title, Params: map[string]any{"command": text, "folder": s.cwd}, Status: "running",
		Queued: now, Started: &now, Stoppable: true, stop: stop}
	a.jobs = append(a.jobs, j)
	a.mu.Unlock()
	s.job, s.exit = j, nil
	cwd := s.cwd
	s.mu.Unlock()
	s.write([]byte(shellPrompt(cwd) + strings.ReplaceAll(text, "\n", "\n> ") + "\n"))
	go a.shellExec(ctx, stop, j, text, cwd)
	return j, nil
}

func (a *Agent) shellExec(ctx context.Context, stop context.CancelFunc, j *Job, text, cwd string) {
	defer stop()
	a.emit(Event{Kind: "start", Job: j})
	s := &a.shell
	code, err := 0, error(nil)
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	cwdFile := filepath.Join(a.workDir, "cwd-"+stamp)
	defer os.Remove(cwdFile)
	cmd, cleanup, err := shellCommand(ctx, a.workDir, stamp, text, cwdFile)
	if err == nil {
		defer cleanup()
		cmd.Dir = cwd
		cmd.Cancel = func() error { return killShell(cmd) }
		cmd.WaitDelay = 5 * time.Second
		w := writerFunc(func(b []byte) (int, error) {
			s.write(b)
			a.mu.Lock()
			j.Output += strings.ToValidUTF8(string(b), "")
			if len(j.Output) > 12000 {
				j.Output = strings.ToValidUTF8(j.Output[len(j.Output)-12000:], "")
			}
			a.mu.Unlock()
			return len(b), nil
		})
		err = runShell(cmd, w, func(in io.WriteCloser) {
			s.mu.Lock()
			s.stdin = in
			s.mu.Unlock()
		})
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
			if errors.Is(err, exec.ErrWaitDelay) { // it finished; something it left running holds the output
				err = nil
			}
		}
	}
	if b, e := os.ReadFile(cwdFile); e == nil {
		d, last, _ := strings.Cut(strings.TrimPrefix(string(b), "\ufeff"), "\n")
		if filepath.IsAbs(d) {
			cwd = d
		}
		if n, e := strconv.Atoi(strings.TrimSpace(last)); e == nil && code == 0 { // Windows only
			code = n
		}
	}
	end := time.Now()
	a.mu.Lock()
	j.Finished, j.stop, j.Stoppable = &end, nil, false
	kind := "done"
	switch {
	case j.stopped:
		j.Status, j.Error, kind = "cancelled", "Stopped by the technician", "failed"
	case ctx.Err() == context.DeadlineExceeded:
		j.Status, j.Error, kind = "failed", "stopped after 6 hours", "failed"
	case code != 0:
		j.Status, j.Error, kind = "failed", fmt.Sprintf("Exit code %d", code), "failed"
	case err != nil:
		j.Status, j.Error, kind = "failed", err.Error(), "failed"
	default:
		j.Status = "done"
	}
	msg := j.Error
	a.mu.Unlock()
	s.mu.Lock()
	nl := len(s.buf) > 0 && s.buf[len(s.buf)-1] != '\n'
	s.mu.Unlock()
	if nl {
		s.write([]byte("\n"))
	}
	if msg != "" {
		s.write([]byte("[" + msg + "]\n"))
	}
	s.mu.Lock()
	s.job, s.stdin, s.cwd, s.exit = nil, nil, cwd, &code
	s.mu.Unlock()
	a.emit(Event{Kind: kind, Job: j, Text: msg})
}

func runPiped(cmd *exec.Cmd, w io.Writer, stdin func(io.WriteCloser)) error {
	cmd.Stdout, cmd.Stderr = w, w // the same writer, so exec never calls it from two places at once
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdin(in)
	return cmd.Run()
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

func (a *Agent) shellRoutes(mux *http.ServeMux) {
	body := func(w http.ResponseWriter, r *http.Request, v any) bool {
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v); err != nil {
			writeErr(w, 400, "bad request")
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/shell", a.authed(func(w http.ResponseWriter, r *http.Request) {
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		writeJSON(w, a.shell.read(max(from, 0)))
	}))
	mux.HandleFunc("POST /api/shell", a.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if body(w, r, &in) {
			a.shellSwitch(in.On)
			writeJSON(w, map[string]any{"on": in.On})
		}
	}))
	mux.HandleFunc("POST /api/shell/run", a.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Command string `json:"command"`
		}
		if !body(w, r, &in) {
			return
		}
		j, err := a.shellRun(in.Command)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, map[string]any{"id": j.ID})
	}))
	// Answers for a command that asks something, such as "Proceed? [y/n]".
	mux.HandleFunc("POST /api/shell/input", a.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if !body(w, r, &in) {
			return
		}
		a.shell.mu.Lock()
		p, on := a.shell.stdin, a.shell.on
		a.shell.mu.Unlock()
		if !on || p == nil {
			writeErr(w, 409, "no command is waiting for an answer")
			return
		}
		go io.WriteString(p, in.Text+shellNewline) // a command that never reads must not block this
		writeJSON(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("POST /api/shell/stop", a.authed(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"stopped": a.shellStop()})
	}))
}
