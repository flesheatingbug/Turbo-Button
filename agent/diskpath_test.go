package main

import "testing"

func TestCheckWindowsDelete(t *testing.T) {
	for p, ok := range map[string]bool{
		`C:\Users\anne\Downloads\setup.iso`: true,
		`C:\Users\anne\Documents\Old`:       true,
		`D:\Backups\2019`:                   true,
		`C:\Games`:                          true,
		`C:\`:                               false,
		`C:\Windows`:                        false,
		`c:\WINDOWS\System32\drivers`:       false,
		`C:\Windows\`:                       false,
		`C:\Windows.`:                       false,
		`C:\Windows \System32`:              false,
		`C:\Games\..\Windows`:               false,
		`C:\Games\.\x`:                      false,
		`C:\\Windows`:                       false,
		`C:\Games/../Windows`:               false,
		`C:\PROGRA~1\App`:                   false,
		`C:\Program Files (x86)\App`:        false,
		`C:\Users`:                          false,
		`C:\Users\anne`:                     false,
		`C:\Users\anne\Documents`:           false,
		`C:\Users\anne\AppData\Local`:       false,
		`C:\Users\anne\NTUSER.DAT`:          false,
		`C:\Games\*`:                        false,
		`C:\Games\a.txt:stream`:             false,
		`\\server\share\x`:                  false,
	} {
		if err := checkWindowsDelete(p); (err == nil) != ok {
			t.Errorf("%s: err=%v", p, err)
		}
	}
}

func TestCheckLinuxDelete(t *testing.T) {
	for p, ok := range map[string]bool{
		"/home/anne/Downloads/a.iso":      true,
		"/home/anne/.cache/thumbnails":    true,
		"/home/anne":                      false,
		"/home/anne/":                     false,
		"/home/anne/Documents":            false,
		"/home/anne/.config":              false,
		"/home/anne/.ssh/id_ed25519":      false,
		"/home/anne/../bob/x":             false,
		"/home/annex/file":                false,
		"/etc/passwd":                     false,
		"/home/anne/.local/share/Trash/x": false,
	} {
		if err := checkLinuxDelete("/home/anne", p); (err == nil) != ok {
			t.Errorf("%s: err=%v", p, err)
		}
	}
}
