package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMountsToSkip(t *testing.T) {
	m := mountsToSkip(`22 1 259:2 / / rw - ext4 /dev/nvme0n1p2 rw
23 22 0:21 / /proc rw - proc proc rw
24 22 259:3 / /home rw - ext4 /dev/nvme0n1p3 rw
25 22 0:40 / /mnt/my\040nas rw - cifs //nas/x rw
26 22 259:2 /srv/data /bind rw - ext4 /dev/nvme0n1p2 rw`)
	for p, want := range map[string]bool{"/proc": true, "/home": false, "/mnt/my nas": true, "/bind": true, "/usr": false} {
		if m[p] != want {
			t.Errorf("%s: %v", p, m[p])
		}
	}
	m = mountsToSkip(`1 0 0:30 /@ / rw - btrfs /dev/sda2 rw
2 1 0:30 /@home /home rw - btrfs /dev/sda2 rw
3 1 0:30 /@home /again rw - btrfs /dev/sda2 rw`)
	if m["/home"] || !m["/again"] {
		t.Error(m)
	}
}

func TestAtimeOn(t *testing.T) {
	m := `22 1 259:2 / / rw,relatime - ext4 /dev/a rw
24 22 259:3 / /home rw,noatime - ext4 /dev/b rw`
	if !atimeOn(m, "/usr/bin") || atimeOn(m, "/home/anne") || !atimeOn(m, "/homework") {
		t.Error("wrong mount")
	}
}

// Snapper's snapshots on a real Btrfs disk: listed, but not added up. TURBO_BTRFS_TEST is a mounted one.
func TestBtrfsSnapshotsNotCounted(t *testing.T) {
	root := os.Getenv("TURBO_BTRFS_TEST")
	if root == "" {
		t.Skip("needs a Btrfs disk")
	}
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
	}
	os.WriteFile(filepath.Join(root, "big"), make([]byte, 5e6), 0o644)
	os.MkdirAll(filepath.Join(root, "mine", ".snapshots", "1"), 0o755) // someone's own folder with that name
	os.WriteFile(filepath.Join(root, "mine", ".snapshots", "1", "snapshot"), make([]byte, 2e6), 0o644)
	run("btrfs", "subvolume", "create", filepath.Join(root, ".snapshots"))
	for _, n := range []string{"1", "2", "3"} {
		os.Mkdir(filepath.Join(root, ".snapshots", n), 0o755)
		run("btrfs", "subvolume", "snapshot", "-r", root, filepath.Join(root, ".snapshots", n, "snapshot"))
	}
	run("sync")
	tr, err := walkTree(context.Background(), root, nil, func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	es, _, err := tr.list(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]diskEntry{}
	for _, e := range es {
		got[e.Name] = e
	}
	if s := got[".snapshots"]; s.Snapshots != 3 || s.Bytes != 0 {
		t.Errorf("snapshots: %+v", s)
	}
	if got["big"].Bytes < 5e6 || got["mine"].Bytes < 2e6 || got["mine"].Snapshots != 0 {
		t.Errorf("%+v", got)
	}
}
