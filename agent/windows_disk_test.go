//go:build windows

package main

// Runs on a real Windows machine in CI: the drive scan, and delete to the Recycle Bin.

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsDriveScan(t *testing.T) {
	if !isAdmin() {
		t.Skip("needs administrator rights")
	}
	root, quiet := systemDrive(), func(int) {}
	dir := filepath.Join(root, "turbo-test", "one", "two", "three")
	os.MkdirAll(dir, 0755)
	defer os.RemoveAll(filepath.Join(root, "turbo-test"))
	os.WriteFile(filepath.Join(dir, "known.bin"), make([]byte, 5<<20), 0644)
	exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(root, "turbo-test", "junction"), filepath.Join(root, "Windows")).Run()
	time.Sleep(3 * time.Second)
	exec.Command("fsutil", "volume", "flush", root[:2]).Run()

	start := time.Now()
	mft, err := readMFT(context.Background(), root, quiet)
	if err != nil {
		t.Fatal(err)
	}
	mftTook := time.Since(start)
	t.Logf("MFT: %d files in %v", mft.files, mftTook)
	if es, _, err := mft.list(dir); err != nil || len(es) != 1 || es[0].Bytes < 5<<20 || es[0].Bytes > 6<<20 {
		t.Errorf("known file: %+v %v", es, err)
	}
	if es, _, _ := mft.list(filepath.Join(root, "turbo-test")); len(es) != 1 {
		t.Errorf("the junction should be left out: %+v", es)
	}
	// The slow way must agree, here on one big folder (a whole drive takes minutes).
	big := root + `Program Files\`
	start = time.Now()
	walked, err := walkTree(context.Background(), big, nil, quiet)
	if err != nil {
		t.Fatal(err)
	}
	at, _ := mft.find(big)
	got, want := mft.nodes[at].size, walked.nodes[walked.top].size
	t.Logf("Program Files: MFT %.1f GB, opening every folder %.1f GB (%d files in %v)", diskGB(got), diskGB(want), walked.files, time.Since(start))
	if d := math.Abs(float64(got-want)) / float64(want); d > 0.15 {
		t.Errorf("sizes differ by %.0f%%", d*100)
	}
	for _, p := range []string{root, root + "Windows", root + `Windows\System32`, root + "Program Files"} {
		es, n, err := mft.list(p)
		if err != nil || n == 0 {
			t.Fatal(p, err)
		}
		t.Logf("%s: %d items, biggest %s %.1f GB", p, n, es[0].Name, es[0].GB)
	}
	if es, _, _ := mft.list(dir); len(es) == 1 {
		fi, _ := os.Lstat(es[0].Path)
		created, accessed := fileTimes(es[0].Path, fi)
		t.Logf("changed %d, created %d, opened %d, opening tracked: %v", es[0].Changed, created, accessed, accessTracked(root))
		if now := time.Now().Unix(); es[0].Changed < now-600 || es[0].Changed > now || created < now-600 || created > now {
			t.Error("dates are wrong")
		}
	}
	used := int64(0)
	for _, d := range listDrives() {
		t.Logf("drive %+v", d)
		if d.Path == root {
			used = d.Bytes
		}
	}
	if total := mft.nodes[mft.top].size; float64(total) < 0.8*float64(used) || float64(total) > 1.1*float64(used) {
		t.Errorf("measured %.1f GB, Windows says %.1f GB used", diskGB(total), diskGB(used))
	}
}

func TestWindowsDelete(t *testing.T) {
	if !isAdmin() {
		t.Skip("needs administrator rights")
	}
	a := &Agent{workDir: t.TempDir()}
	base := filepath.Join(systemDrive(), "turbo-test-delete")
	os.MkdirAll(filepath.Join(base, "folder one", "sub"), 0755)
	defer os.RemoveAll(base)
	file, folder := filepath.Join(base, "it's a [test] $file.txt"), filepath.Join(base, "folder one")
	os.WriteFile(file, []byte("hello"), 0644)
	os.WriteFile(filepath.Join(folder, "sub", "x.bin"), make([]byte, 1<<20), 0644)
	del := func(p string) (string, error) {
		r, err := a.runScript(context.Background(), "delete_path", map[string]string{"PCM_path": p}, 2*time.Minute, func(l string) { t.Log(l) })
		return string(r), err
	}
	recycled := func() int {
		m, _ := filepath.Glob(filepath.Join(systemDrive(), "$Recycle.Bin", "S-*", "$R*"))
		return len(m)
	}
	before := recycled()
	for _, p := range []string{file, folder} {
		r, err := del(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if _, err := os.Lstat(p); err == nil {
			t.Fatalf("%s is still there", p)
		}
		t.Log(r)
	}
	if n := recycled() - before; n != 2 {
		t.Errorf("%d items reached the Recycle Bin, want 2", n)
	}
	// Through a junction: refused, and nothing is touched.
	target := filepath.Join(base, "target")
	os.MkdirAll(target, 0755)
	keep := filepath.Join(target, "keep.txt")
	os.WriteFile(keep, []byte("x"), 0644)
	link := filepath.Join(base, "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if _, err := del(filepath.Join(link, "keep.txt")); err == nil {
		t.Error("deleted through a junction")
	}
	// Bigger than the bin: refused, because Windows would delete it for good.
	big := filepath.Join(base, "big.bin")
	f, _ := os.Create(big)
	exec.Command("fsutil", "sparse", "setflag", big).Run()
	f.Truncate(200 << 30)
	f.Close()
	if _, err := del(big); err == nil {
		t.Error("deleted a file that doesn't fit in the Recycle Bin")
	} else {
		t.Log(err)
	}
	for _, p := range []string{keep, big} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s is gone", p)
		}
	}
}

// The dashboard needs to know which physical drive holds C:.
func TestWindowsScanNamesSystemDisk(t *testing.T) {
	if !isAdmin() {
		t.Skip("needs administrator rights")
	}
	a := &Agent{workDir: t.TempDir()}
	r, err := a.runScript(context.Background(), "scan", map[string]string{}, 8*time.Minute, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Volumes       []struct{ Drive, Disk string }
		PhysicalDisks []struct{ Name, Number, MediaType string }
	}
	if err := json.Unmarshal(r, &s); err != nil {
		t.Fatal(err)
	}
	for _, v := range s.Volumes {
		for _, d := range s.PhysicalDisks {
			if v.Drive == "C" && v.Disk == d.Number && v.Disk != "" {
				t.Logf("C: is on %+v", d)
				return
			}
		}
	}
	t.Errorf("no drive found for C: %+v", s)
}
