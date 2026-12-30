//go:build linux

package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestSnapperParsing(t *testing.T) {
	for in, want := range map[string]string{
		"Config | Subvolume\n-------+----------\nhome   | /home\nroot   | /\n": "/",
		"Config │ Subvolume\n───────┼──────────\nroot   │ /\n":                 "/",
		"Config | Subvolume\n-------+----------\nmyroot | /srv\n":              "",
		"": "",
	} {
		if got := parseSnapperRoot(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	got := swapFiles("Filename\t\t\t\tType\t\tSize\n/dev/zram0 partition 1 0 100\n/swap/my\\040file file 2 0 -2\n")
	if len(got) != 1 || got[0] != "/swap/my file" {
		t.Errorf("swap files: %q", got)
	}
	log := `2026-12-30 00:49:22 ERR libsnapper(28504) Btrfs.cc(createSnapshot):328 - create snapshot failed, ioctl(BTRFS_IOC_SNAP_CREATE_V2) failed, errno:28 (No space left on device)
2026-12-30 00:49:22 WAR libsnapper(28504) Client.cc(dispatch):1935 - CAUGHT: create snapshot failed
`
	if why := snapperReason(log); !strings.HasSuffix(why, "errno:28 (No space left on device)") || strings.Contains(why, "Btrfs.cc") {
		t.Errorf("reason: %q", why)
	}
	log = `Wed Dec 30 00:43:04 2026 <2> Btrfs.cc(checkSnapshot):489 CAUGHT: open failed path://.snapshots/1106 errno:2 (No such file or directory)
Wed Dec 30 00:43:04 2026 <3> Btrfs.cc(createSnapshot):342 create snapshot failed, btrfs_util_create_snapshot_fd2() failed, errno:26 (Text file busy)
Wed Dec 30 00:43:04 2026 <2> Client.cc(dispatch):1935 CAUGHT: create snapshot failed
`
	if why := snapperReason(log); why != "create snapshot failed, btrfs_util_create_snapshot_fd2() failed, errno:26 (Text file busy)" {
		t.Errorf("reason, newer log: %q", why)
	}
}

// Needs a real Btrfs with a Snapper "root" config on TURBO_SNAPPER_DIR, see the snapshot-test CI job.
// TURBO_SNAPPER_WANT is the expected error text, empty when the snapshot must succeed.
func TestSnapperReal(t *testing.T) {
	dir := os.Getenv("TURBO_SNAPPER_DIR")
	if dir == "" {
		t.Skip("set TURBO_SNAPPER_DIR")
	}
	if got := snapperSubvolume(context.Background()); got != dir {
		t.Fatalf("subvolume %q, want %q", got, dir)
	}
	_, err := actSnapshot(context.Background(), func(l string) { t.Log(l) })
	want := os.Getenv("TURBO_SNAPPER_WANT")
	if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
	t.Log(err)
}
