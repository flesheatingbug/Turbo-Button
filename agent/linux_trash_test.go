//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrashAndList(t *testing.T) {
	home := t.TempDir()
	u := luser{"me", home, os.Getuid()}
	quiet := func(string) {}
	os.MkdirAll(home+"/Downloads/old stuff", 0755)
	os.WriteFile(home+"/Downloads/old stuff/50% done.txt", make([]byte, 20e6), 0644)
	os.WriteFile(home+"/Downloads/small", []byte("x"), 0644)
	os.Symlink("/etc", home+"/Downloads/link")

	r, err := listDisk(context.Background(), home+"/Downloads", quiet)
	if err != nil {
		t.Fatal(err)
	}
	es := r.(map[string]any)["entries"].([]diskEntry)
	if len(es) != 2 || es[0].Name != "old stuff" || !es[0].Dir || es[0].GB != 0.02 {
		t.Fatalf("entries: %+v", es)
	}

	item := home + "/Downloads/old stuff/50% done.txt"
	if _, err := trashFor(context.Background(), u, item, quiet); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(item); err == nil {
		t.Fatal("still there")
	}
	files, _ := filepath.Glob(home + "/.local/share/Trash/files/*")
	infos, _ := filepath.Glob(home + "/.local/share/Trash/info/*.trashinfo")
	if len(files) != 1 || len(infos) != 1 {
		t.Fatal(files, infos)
	}
	if b, _ := os.ReadFile(infos[0]); !strings.Contains(string(b), "old%20stuff/50%25%20done.txt\n") {
		t.Fatalf("%s", b)
	}
	// Through a link to another folder: refused.
	if _, err := trashFor(context.Background(), u, home+"/Downloads/link/hostname", quiet); err == nil {
		t.Fatal("followed a link")
	}
	// The link itself can go, and its target stays.
	if _, err := trashFor(context.Background(), u, home+"/Downloads/link", quiet); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("/etc/passwd"); err != nil {
		t.Fatal(err)
	}
}
