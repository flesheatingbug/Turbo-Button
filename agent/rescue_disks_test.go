//go:build linux

package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Windows PC started from Ventoy, with one drive unlocked and one still locked.
const lsblkSample = `{"blockdevices":[
 {"name":"loop0","path":"/dev/loop0","fstype":"squashfs","label":null,"mountpoint":"/rofs","size":1,"type":"loop","model":null,"tran":null,"parttype":null},
 {"name":"sda","path":"/dev/sda","fstype":null,"label":null,"mountpoint":null,"size":64000000000,"type":"disk","model":"Ultra Fit ","tran":"usb","parttype":null,"children":[
  {"name":"sda1","path":"/dev/sda1","fstype":"exfat","label":"Ventoy","mountpoint":null,"size":63000000000,"type":"part","model":null,"tran":null,"parttype":"0x7"},
  {"name":"sda2","path":"/dev/sda2","fstype":null,"label":null,"mountpoint":null,"size":33554432,"type":"part","model":null,"tran":null,"parttype":"0xef"}]},
 {"name":"nvme0n1","path":"/dev/nvme0n1","fstype":null,"label":null,"mountpoint":null,"size":512000000000,"type":"disk","model":"SSD","tran":"nvme","parttype":null,"children":[
  {"name":"nvme0n1p1","path":"/dev/nvme0n1p1","fstype":"vfat","label":null,"mountpoint":null,"size":104857600,"type":"part","model":null,"tran":"nvme","parttype":"c12a7328-f81f-11d2-ba4b-00a0c93ec93b"},
  {"name":"nvme0n1p3","path":"/dev/nvme0n1p3","fstype":"BitLocker","label":null,"mountpoint":null,"size":400000000000,"type":"part","model":null,"tran":"nvme","parttype":"x","children":[
   {"name":"turbo-nvme0n1p3","path":"/dev/mapper/turbo-nvme0n1p3","fstype":"ntfs","label":"Windows","mountpoint":null,"size":400000000000,"type":"crypt","model":null,"tran":null,"parttype":null}]},
  {"name":"nvme0n1p4","path":"/dev/nvme0n1p4","fstype":"BitLocker","label":null,"mountpoint":null,"size":1000000000,"type":"part","model":null,"tran":"nvme","parttype":"x"},
  {"name":"nvme0n1p5","path":"/dev/nvme0n1p5","fstype":"swap","label":null,"mountpoint":null,"size":1,"type":"part","model":null,"tran":"nvme","parttype":"x"}]}]}`

func TestParseParts(t *testing.T) {
	got := map[string]part{}
	for _, p := range parseParts([]byte(lsblkSample), []string{"/dev/sda1"}) {
		got[p.Path] = p
	}
	if len(got) != 5 {
		t.Fatalf("got %d parts: %+v", len(got), got)
	}
	if !got["/dev/sda1"].boot || !got["/dev/sda1"].USB || got["/dev/nvme0n1p1"].boot {
		t.Error("the stick it started from isn't told apart from the PC's drive")
	}
	if !got["/dev/nvme0n1p3"].open || got["/dev/nvme0n1p4"].open || got["/dev/nvme0n1p4"].lockName() != "BitLocker" {
		t.Error("locked and unlocked are mixed up")
	}
	if w := got["/dev/mapper/turbo-nvme0n1p3"]; w.FS != "ntfs" || w.Model != "SSD" {
		t.Errorf("unlocked volume: %+v", w)
	}
}

func TestMountOptsNeverWriteByDefault(t *testing.T) {
	for fs, want := range map[string]string{"ntfs": "ro", "ext4": "ro,noload", "xfs": "ro,norecovery", "btrfs": "ro,subvolid=5,rescue=nologreplay", "exfat": "ro"} {
		o := mountOpts(fs, false)
		if o[len(o)-1] != want {
			t.Errorf("%s: %v", fs, o)
		}
	}
}

func TestBitlockerKey(t *testing.T) {
	want := "042647-302313-590458-071500-554323-116567-412181-516978"
	for _, s := range []string{want, strings.ReplaceAll(want, "-", ""), strings.ReplaceAll(want, "-", " ")} {
		if got := bitlockerKey(s); got != want {
			t.Errorf("%q became %q", s, got)
		}
	}
	if got := bitlockerKey("my pass-word 1"); got != "my pass-word 1" {
		t.Errorf("a password was changed to %q", got)
	}
}

func TestParseSmart(t *testing.T) {
	for in, want := range map[string]string{
		`{"smart_status":{"passed":true}}`:  "passed",
		`{"smart_status":{"passed":false}}`: "FAILING",
		`{"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":197,"raw":{"value":8}}]}}`: "warning",
		`{"smart_status":{"passed":true},"nvme_smart_health_information_log":{"percentage_used":104}}`:     "warning",
		`{}`: "unknown", ``: "unknown",
	} {
		if got := parseSmart([]byte(in))["smart"]; got != want {
			t.Errorf("%s: %v, want %s", in, got, want)
		}
	}
}

func TestMinidump32(t *testing.T) {
	h := make([]byte, 0x70)
	copy(h, "PAGEDUMP")
	binary.LittleEndian.PutUint32(h[0x28:], 0x7B)
	p := filepath.Join(t.TempDir(), "x.dmp")
	os.WriteFile(p, h, 0644)
	if b, err := parseMinidump(p); err != nil || b.Name != "INACCESSIBLE_BOOT_DEVICE" {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestFindLinuxRootsOnBtrfs(t *testing.T) {
	m := t.TempDir()
	os.MkdirAll(filepath.Join(m, "@", "etc"), 0755)
	os.MkdirAll(filepath.Join(m, "@home", "sam"), 0755)
	os.WriteFile(filepath.Join(m, "@", "etc", "os-release"), []byte("NAME=x\nPRETTY_NAME=\"CachyOS\"\n"), 0644)
	l := findLinuxRoots([]string{m})
	if len(l) != 1 || l[0].Name != "CachyOS" || l[0].Home != filepath.Join(m, "@home") {
		t.Fatalf("%+v", l)
	}
}

func TestParseAccounts(t *testing.T) {
	l := parseAccounts("01f4:Administrator:1:211:18\n03e9:Zoe Test:1:214:38\n03ea:Old:0:410:14\n| RID -|---- Username ----|\nerror: x\n")
	if len(l) != 3 {
		t.Fatalf("%v", l)
	}
	if l[0]["disabled"] != true || l[0]["blank"] != true || l[1]["admin"] != true || l[1]["blank"] != false || l[1]["name"] != "Zoe Test" || l[2]["locked"] != true || l[2]["blank"] != false {
		t.Errorf("%v", l)
	}
}
