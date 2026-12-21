package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWalkDrillAndForget(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b", "c", "d")
	os.MkdirAll(deep, 0755)
	os.WriteFile(filepath.Join(deep, "big.bin"), make([]byte, 3e6), 0644)
	os.WriteFile(filepath.Join(root, "a", "small.bin"), make([]byte, 1e5), 0644)
	tr, err := walkTree(context.Background(), root, nil, func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	// every level opens, not just the first
	at := root
	for _, want := range []string{"a", "b", "c", "d", "big.bin"} {
		es, _, err := tr.list(at)
		if err != nil || len(es) == 0 || es[0].Name != want || es[0].Bytes < 3e6 {
			t.Fatalf("%s: %+v %v", at, es, err)
		}
		at = es[0].Path
	}
	// a folder's date is its newest file's
	old, newer := time.Unix(1500000000, 0), time.Unix(1600000000, 0)
	os.Chtimes(filepath.Join(deep, "big.bin"), old, old)
	os.Chtimes(filepath.Join(root, "a", "small.bin"), newer, newer)
	tr, _ = walkTree(context.Background(), root, nil, func(int) {})
	if es, _, _ := tr.list(root); es[0].Changed != newer.Unix() {
		t.Fatalf("folder date: %+v", es)
	}
	if es, _, _ := tr.list(filepath.Join(root, "a")); es[0].Name != "b" || es[0].Changed != old.Unix() {
		t.Fatalf("folder date: %+v", es)
	}
	fi, _ := os.Lstat(filepath.Join(deep, "big.bin"))
	if created, _ := fileTimes(filepath.Join(deep, "big.bin"), fi); created != 0 && time.Since(time.Unix(created, 0)).Abs() > time.Hour {
		t.Errorf("created: %v", time.Unix(created, 0))
	} else {
		t.Logf("created: %d", created)
	}
	before := tr.nodes[tr.top].size
	tr.forget(at)
	if es, _, _ := tr.list(deep); len(es) != 0 || tr.nodes[tr.top].size > before-3e6 {
		t.Fatalf("delete not reflected: %+v", es)
	}
	if _, _, err := tr.list(filepath.Join(root, "nope")); err == nil {
		t.Fatal("listed a missing folder")
	}
}

func TestCheckNoLinks(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.MkdirAll(filepath.Join(root, "real"), 0755)
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	if err := checkNoLinks(filepath.Join(root, "real", "x")); err != nil {
		t.Error(err)
	}
	if err := checkNoLinks(filepath.Join(root, "link", "x")); err == nil {
		t.Error("followed a link")
	}
}

func TestOptionalPath(t *testing.T) {
	for _, in := range []map[string]any{{}, {"path": ""}} {
		if _, err := ValidateParams(findAction("disk_usage"), in); err != nil {
			t.Error(in, err)
		}
	}
	if _, err := ValidateParams(findAction("delete_path"), map[string]any{"path": ""}); err == nil {
		t.Error("delete needs a path")
	}
}

// NTFS_IMAGE: a disk image to read, with NTFS_MOUNT the same image mounted, to compare.
func TestMFTImage(t *testing.T) {
	img := os.Getenv("NTFS_IMAGE")
	if img == "" {
		t.Skip("no NTFS_IMAGE")
	}
	f, err := os.Open(img)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	v, err := openNTFS(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := v.tree(context.Background(), "/", func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	mnt, n := os.Getenv("NTFS_MOUNT"), 0
	filepath.WalkDir(mnt, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(mnt, p)
		if err != nil || rel == "." {
			return err
		}
		at, ok := tr.find("/" + rel)
		if !ok {
			t.Errorf("missing %s", rel)
			return nil
		}
		n++
		if fi, _ := d.Info(); !d.IsDir() && fi.Size() > 4096 {
			if got := int64(tr.nodes[at].mtime); got < fi.ModTime().Unix()-1 || got > fi.ModTime().Unix()+1 {
				t.Errorf("%s: changed %d, want %d", rel, got, fi.ModTime().Unix())
			}
			if got := tr.nodes[at].size; got < fi.Size() || got > fi.Size()+4096 {
				t.Errorf("%s: %d, want about %d", rel, got, fi.Size())
			}
		}
		return nil
	})
	if n < 100 || len(v.runs) == 0 {
		t.Fatalf("only %d entries", n)
	}
	t.Logf("%d entries match, %d records, MFT in %d pieces", n, v.records, len(v.runs))
}
