//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const shellName, shellNewline = "bash", "\n"

func shellPrompt(cwd string) string {
	if os.Geteuid() == 0 {
		return cwd + " # "
	}
	return cwd + " $ "
}

func shellHome() string {
	if h, err := os.UserHomeDir(); err == nil {
		if st, err := os.Stat(h); err == nil && st.IsDir() {
			return h
		}
	}
	return "/"
}

func shellCommand(ctx context.Context, _, _, text, cwdFile string) (*exec.Cmd, func(), error) {
	sh := "bash"
	if _, err := exec.LookPath(sh); err != nil {
		sh = "sh"
	}
	// The trap keeps the command's own exit code and remembers the folder for the next command.
	cmd := exec.CommandContext(ctx, sh, "-c", "trap 'pwd > \"$TURBO_CWD_FILE\"' EXIT\n"+text+"\n")
	cmd.Env = append(os.Environ(), "TURBO_CWD_FILE="+cwdFile, "TERM=dumb", "PAGER=cat", "SYSTEMD_PAGER=cat", "GIT_PAGER=cat", "COLUMNS=140")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, func() {}, nil
}

func killShell(cmd *exec.Cmd) error {
	pid := cmd.Process.Pid
	go func() {
		time.Sleep(3 * time.Second)
		syscall.Kill(-pid, syscall.SIGKILL)
	}()
	return syscall.Kill(-pid, syscall.SIGTERM)
}
