package main

import "testing"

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
