//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

const shellName, shellNewline = "PowerShell", "\r\n"

func shellPrompt(cwd string) string { return "PS " + cwd + "> " }

func shellHome() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return `C:\`
}

func shellCommand(ctx context.Context, dir, stamp, text, cwdFile string) (*exec.Cmd, func(), error) {
	path := filepath.Join(dir, "command-"+stamp+".ps1")
	// The command sits in the script as typed, so a program at the end of a line gets the output
	// directly and its questions show up before they're answered.
	// It must not end with "exit": that throws away tables PowerShell is still laying out. The exit
	// code of the last program goes in the file next to the folder instead.
	script := "\ufeff[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false\r\n$ProgressPreference = 'SilentlyContinue'\r\n$global:LASTEXITCODE = 0\r\ntry {\r\n" +
		text + "\r\n} finally { [IO.File]::WriteAllText($env:TURBO_CWD_FILE, (Get-Location -PSProvider FileSystem).ProviderPath + [char]10 + $LASTEXITCODE) }\r\n"
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path)
	cmd.Env = append(os.Environ(), "TURBO_CWD_FILE="+cwdFile)
	hideWindow(cmd)
	return cmd, func() { os.Remove(path) }, nil
}

func killShell(cmd *exec.Cmd) error { return killTree(cmd) }
