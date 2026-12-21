package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Guards for the disk explorer's delete. Items go to the Recycle Bin / Trash, but some places are
// refused outright: moving them would break the PC or a user's account.

var (
	reShortName   = regexp.MustCompile(`(?i)~\d+(\.|$)`) // 8.3 alias (PROGRA~1) - could hide a protected folder
	winSystemTree = map[string]bool{}
	winUserFolder = map[string]bool{}
	nixUserFolder = map[string]bool{}
)

func init() {
	for _, s := range []string{"windows", "program files", "program files (x86)", "programdata", "recovery", "boot", "efi",
		"system volume information", "$recycle.bin", "$winreagent", "config.msi", "documents and settings", "perflogs",
		"pagefile.sys", "hiberfil.sys", "swapfile.sys", "dumpstack.log.tmp", "bootmgr", "bootnxt"} {
		winSystemTree[s] = true
	}
	for _, s := range []string{"desktop", "documents", "downloads", "pictures", "videos", "music", "onedrive", "favorites", "contacts",
		"links", "saved games", "searches", "appdata", `appdata\local`, `appdata\locallow`, `appdata\roaming`,
		`appdata\local\microsoft`, `appdata\local\packages`, `appdata\roaming\microsoft`} {
		winUserFolder[s] = true
	}
	for _, s := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Videos", "Music", "Public", "Templates",
		".config", ".local", ".local/share", ".local/state", ".local/bin", ".cache", ".var", ".var/app", ".mozilla", ".profile", ".bashrc", ".bash_profile"} {
		nixUserFolder[s] = true
	}
}

// checkWindowsDelete says why a Windows path can't be deleted from the explorer (nil = allowed).
// checkNoLinks and the script add the checks that need the real disk.
func checkWindowsDelete(p string) error {
	if len(p) < 4 || p[1:3] != `:\` {
		return fmt.Errorf("a whole drive can't be deleted")
	}
	parts := strings.Split(strings.ToLower(strings.TrimSuffix(p[3:], `\`)), `\`)
	for _, c := range parts {
		if c == "" || strings.HasSuffix(c, ".") || strings.HasSuffix(c, " ") || strings.ContainsAny(c, `/:*?"<>|`) {
			return fmt.Errorf("%q isn't a plain full path", p)
		}
		if reShortName.MatchString(c) {
			return fmt.Errorf("%q uses a shortened name; delete it on the PC instead", p)
		}
	}
	if winSystemTree[parts[0]] {
		return fmt.Errorf("%s is protected (Windows or installed programs)", p)
	}
	if parts[0] == "users" {
		if len(parts) < 3 {
			return fmt.Errorf("%s is protected (a user's whole profile)", p)
		}
		if winUserFolder[strings.Join(parts[2:], `\`)] || strings.HasPrefix(parts[2], "ntuser.") {
			return fmt.Errorf("%s is protected (a standard user folder); open it and pick items inside", p)
		}
	}
	return nil
}

// checkLinuxDelete allows only items inside a user's home folder, and not the folders the desktop
// or logins rely on. home is that user's home folder.
func checkLinuxDelete(home, p string) error {
	if path.Clean(p) != p || !strings.HasPrefix(p, home+"/") {
		return fmt.Errorf("only items inside a user's home folder can be deleted")
	}
	rel := strings.TrimPrefix(p, home+"/")
	if nixUserFolder[rel] {
		return fmt.Errorf("%s is protected (a standard user folder); open it and pick items inside", p)
	}
	for _, t := range []string{".ssh", ".gnupg", ".local/share/keyrings", ".local/share/Trash"} {
		if rel == t || strings.HasPrefix(rel, t+"/") {
			return fmt.Errorf("%s is protected (keys, passwords or the Trash itself)", p)
		}
	}
	return nil
}

// checkNoLinks refuses a path that goes through a linked folder: it could really be somewhere protected.
func checkNoLinks(p string) error {
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		fi, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !fi.IsDir() { // links and junctions aren't plain folders
			return fmt.Errorf("%s is reached through a linked folder (%s); delete it on the PC instead", p, dir)
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}
