#!/usr/bin/env python3
"""Boots the rescue ISO in a virtual machine next to a made-up broken PC, and works through the menu.

Usage, as root: boot-test.py RESCUE.iso WORKDIR [--ventoy VENTOY-FOLDER] [--sam SAM --user NAME]
                [--bitlocker IMG KEY SHA256] [--firmware uefi|secureboot|bios]
With --ventoy the ISO is started from a real Ventoy stick; otherwise from a stick it was written to.
--sam is a real Windows accounts file with a password on NAME; without it that part is left out.
Needs qemu-system-x86, ovmf, mtools, dosfstools, ntfs-3g, exfatprogs, parted, cryptsetup, chntpw, python3-pexpect.
"""
import argparse, hashlib, json, os, re, shutil, socket, struct, subprocess, sys, time
import pexpect.fdpexpect

a = argparse.ArgumentParser()
a.add_argument("iso"); a.add_argument("work"); a.add_argument("--ventoy"); a.add_argument("--sam")
a.add_argument("--user"); a.add_argument("--bitlocker", nargs=3); a.add_argument("--firmware", default="uefi")
o = a.parse_args()
iso = os.path.abspath(o.iso)
for k in ("ventoy", "sam"):
    if getattr(o, k): setattr(o, k, os.path.abspath(getattr(o, k)))
os.makedirs(o.work, exist_ok=True); os.chdir(o.work); os.makedirs("m", exist_ok=True)
MB = 1 << 20

def sh(*c, **k): return subprocess.run(c, check=True, stdout=subprocess.PIPE, text=True, **k).stdout.strip()

def image(name, size, label, *parts):
    """A disk image with partitions (start MB, end MB, type)."""
    if os.path.exists(name): os.remove(name)
    with open(name, "wb") as f: f.truncate(size * MB)
    sh("parted", "-s", name, "mklabel", label, *sum((["mkpart", "primary" if label == "msdos" else f"p{i}", t, f"{s}MiB", f"{e}MiB"] for i, (s, e, t) in enumerate(parts)), []))

def loop(name, s, e): return sh("losetup", "-f", "--show", "-o", str(s * MB), "--sizelimit", str((e - s) * MB), name)

def write(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f: f.write(data)

class Mounted:
    def __init__(self, name, s, e, *how): self.a = (name, s, e, how)
    def __enter__(self):
        n, s, e, how = self.a; self.l = loop(n, s, e); sh(*how, self.l, "m"); return "m"
    def __exit__(self, *_): sh("umount", "m"); time.sleep(1); sh("losetup", "-d", self.l)

ESP, WIN, LIN, LUKS = (1, 65), (65, 465), (465, 695), (695, 735)
photo = os.urandom(20 * MB)
hive = {h: os.urandom(100000) for h in ("SYSTEM", "SOFTWARE", "SECURITY", "DEFAULT")}
cfg = "Windows/System32/config/"

def make_pc():
    image("pc.img", 740, "gpt", (*ESP, "fat32"), (*WIN, "ntfs"), (*LIN, "ext4"), (*LUKS, "ext4"))
    sh("parted", "-s", "pc.img", "set", "1", "esp", "on")
    l = loop("pc.img", *ESP); sh("mkfs.vfat", l); write("tmp/loader", b"x")
    sh("mmd", "-i", l, "::/EFI", "::/EFI/Microsoft", "::/EFI/Microsoft/Boot")
    sh("mcopy", "-i", l, "tmp/loader", "::/EFI/Microsoft/Boot/bootmgfw.efi"); sh("losetup", "-d", l)
    l = loop("pc.img", *WIN); sh("mkfs.ntfs", "-Fq", "-L", "Windows", l, stderr=subprocess.DEVNULL); sh("losetup", "-d", l)
    with Mounted("pc.img", *WIN, "ntfs-3g") as m:
        write(f"{m}/{cfg}SYSTEM", b"")  # empty: Windows can't start
        for h, d in hive.items(): write(f"{m}/{cfg}RegBack/{h}", d)
        for h in ("SOFTWARE", "SECURITY", "DEFAULT"): write(f"{m}/{cfg}{h}", b"old" + h.encode())
        write(f"{m}/{cfg}SAM", open(o.sam, "rb").read() if o.sam else b"none")
        for f in ("ntoskrnl.exe", "winload.efi"): write(f"{m}/Windows/System32/{f}", b"x")
        d = bytearray(0x70); d[:8] = b"PAGEDU64"; d[0x38:0x3c] = struct.pack("<I", 0x7B)
        write(f"{m}/Windows/Minidump/122826-1.dmp", bytes(d))
        write(f"{m}/Users/anne/Pictures/Été/holiday photo.jpg", photo)
        write(f"{m}/Users/anne/AppData/Local/cache", b"c")
        write(f"{m}/hiberfil.sys", b"hibr" * 2000)  # Fast Startup
    l = loop("pc.img", *LIN); sh("mkfs.ext4", "-q", l); sh("losetup", "-d", l)
    with Mounted("pc.img", *LIN, "mount") as m:
        write(f"{m}/etc/os-release", b'PRETTY_NAME="Test Arch"\n')
        write(f"{m}/etc/passwd", b"root:x:0:0::/root:/bin/sh\ntomcat:x:900:900::/:/bin/false\nsam:x:1000:1000::/home/sam:/bin/sh\n")
        write(f"{m}/etc/shadow", b"root:$6$abc:1::::::\nsam:$6$def:1::::::\n"); write(f"{m}/home/sam/notes.txt", b"hi")
    l = loop("pc.img", *LUKS)
    sh("cryptsetup", "luksFormat", "-q", "--type", "luks2", "--pbkdf", "pbkdf2", "--pbkdf-force-iterations", "1000", l, "-", input="open sesame")
    sh("losetup", "-d", l)
    image("usb.img", 201, "msdos", (1, 200, "ntfs"))
    l = loop("usb.img", 1, 200); sh("mkfs.exfat", "-L", "BACKUP", l); sh("losetup", "-d", l)

def make_stick():
    if not o.ventoy: return iso
    if os.path.exists("stick.img"): os.remove("stick.img")
    with open("stick.img", "wb") as f: f.truncate(700 * MB)
    l = sh("losetup", "-fP", "--show", "stick.img")
    r = subprocess.run(["bash", "Ventoy2Disk.sh", "-I", "-s", l], cwd=o.ventoy, input="y\ny\n", capture_output=True, text=True)
    assert "successfully finished" in r.stdout, r.stdout + r.stderr
    start, size = (int(open(f"/sys/block/{l[5:]}/{l[5:]}p1/{x}").read()) for x in ("start", "size")); sh("losetup", "-d", l)
    p = sh("losetup", "-f", "--show", "-o", str(start * 512), "--sizelimit", str(size * 512), "stick.img")
    if subprocess.run(["mount", "-t", "exfat", p, "m"], stderr=subprocess.DEVNULL).returncode: sh("mount.exfat-fuse", p, "m")
    shutil.copy(iso, "m/TurboButton-Rescue.iso")
    write("m/ventoy/ventoy.json", json.dumps({"control": [{"VTOY_DEFAULT_IMAGE": "/TurboButton-Rescue.iso"}, {"VTOY_MENU_TIMEOUT": "0"}, {"VTOY_SECONDARY_BOOT_MENU": "0"}]}).encode())
    sh("umount", "m"); time.sleep(1); sh("losetup", "-d", p)
    return "stick.img"

def connect(path):
    for _ in range(100):
        try: s = socket.socket(socket.AF_UNIX); s.connect(path); return s
        except OSError: time.sleep(.2)
    sys.exit("the virtual machine didn't start")

def start(stick):
    q = ["qemu-system-x86_64", "-m", "2048", "-smp", "4", "-display", "none", "-vga", "std", "-nic", "user",
         "-serial", "unix:ser,server=on,wait=on", "-monitor", "unix:mon,server=on,wait=off", "-device", "qemu-xhci",
         "-drive", f"if=none,id=stick,format=raw,snapshot=on,file={stick}", "-device", "usb-storage,drive=stick,bootindex=0"]
    q += ["-enable-kvm", "-cpu", "host"] if os.path.exists("/dev/kvm") else ["-cpu", "max", "-accel", "tcg,thread=multi"]
    for i, d in enumerate(["pc.img", "usb.img"] + ([o.bitlocker[0]] if o.bitlocker else [])):
        q += ["-drive", f"if=none,id=d{i},format=raw,file={d}", "-device", ["nvme,serial=pc,drive=d0", "usb-storage,drive=d1", "virtio-blk,drive=d2"][i]]
    if o.firmware != "bios":
        sb = o.firmware == "secureboot"; shutil.copy(f"/usr/share/OVMF/OVMF_VARS_4M{'.ms' if sb else ''}.fd", "vars.fd")
        q += ["-machine", "q35" + (",smm=on" if sb else "")] + (["-global", "driver=cfi.pflash01,property=secure,value=on"] if sb else [])
        q += ["-drive", f"if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M{'.secboot' if sb else ''}.fd", "-drive", "if=pflash,format=raw,file=vars.fd"]
    return subprocess.Popen(q, stderr=open("qemu.log", "w"))

class VM:
    def __init__(self, stick):
        for f in ("ser", "mon"):
            if os.path.exists(f): os.remove(f)
        self.p = start(stick); self.s = connect("ser"); self.m = connect("mon")
        self.t = pexpect.fdpexpect.fdspawn(self.s.fileno(), timeout=120, encoding="utf-8", codec_errors="replace")
        self.log = open("serial.log", "w"); self.t.logfile_read = self.log
    def key(self, *ks):
        for k in ks: self.m.sendall(f"sendkey {k}\n".encode()); time.sleep(.1)
    def boot(self):
        """Ventoy starts the ISO by itself (ventoy.json); then S picks the serial port in our boot menu."""
        end = time.time() + 240
        while time.time() < end:
            self.key("s")
            try: self.t.expect("TURBO BUTTON RESCUE", timeout=1); return
            except pexpect.TIMEOUT: pass
        self.m.sendall(b"screendump failed.ppm\n"); time.sleep(2); sys.exit("the rescue menu never came up; see failed.ppm")
    def menu(self, n): self.t.expect("press Enter: "); self.t.send(f"{n}\r")
    def back(self): self.t.expect("Press Enter for the menu"); out = self.t.before; self.t.send("\r"); return re.sub(r"\x1b\[[0-9;?]*[a-zA-Z]", "", out)
    def answer(self, ask, reply): self.t.expect(ask); self.t.send(reply + "\r")
    def choose(self, item, ask="Enter to go back: "):
        self.t.expect(ask); n = re.findall(r"(\d+)\S*\s+" + item, re.sub(r"\x1b\[[0-9;]*m", "", self.t.before)); assert n, f"{item} isn't offered:\n{self.t.before}"
        self.t.send(n[-1] + "\r")

def has(text, *want):
    for w in want: assert w in text, f"missing {w!r} in:\n{text}"

def hashes():
    data = open("pc.img", "rb").read()
    return [hashlib.sha256(data[s * MB:e * MB]).hexdigest() for s, e in (ESP, WIN, LIN, LUKS)]

make_pc(); before = hashes(); vm = VM(make_stick())
try:
    vm.boot(); print("started")
    vm.menu(1); r = vm.back()
    has(r, "SYSTEM registry hive is 0 bytes", "INACCESSIBLE_BOOT_DEVICE", "(BCD) are missing", "Test Arch on nvme0n1p3", "locked with Linux LUKS")
    vm.menu(6); has(vm.back(), "/dev/nvme0n1", "healthy")
    assert hashes() == before, "looking changed the PC's drive"; print("check: ok, nothing changed")

    vm.menu(2); vm.choose("anne"); vm.t.expect("started from can't be used"); vm.t.expect("to which drive"); vm.choose("/dev/sd"); vm.answer(r"copying\? \[y/N\] ", "y"); has(vm.back(), "Copied to")
    vm.menu(3); vm.choose("/dev/nvme0n1p4"); vm.answer("as you type\\): ", "wrong"); has(vm.back(), "doesn't fit")
    vm.menu(3); vm.choose("/dev/nvme0n1p4"); vm.answer("as you type\\): ", "open sesame"); has(vm.back(), "Unlocked until")
    if o.bitlocker:
        vm.menu(3); vm.choose("/dev/vda"); vm.answer("Key: ", o.bitlocker[1].replace("-", " ")); has(vm.back(), "Unlocked until")
        vm.menu(8); vm.t.expect("# "); vm.t.send("sha256sum /dev/mapper/turbo-vda; exit\r"); has(vm.back(), o.bitlocker[2])
    # A Windows inside the unlocked volume must show up in the menu.
    vm.menu(8); vm.t.expect("# ")
    vm.t.send("v=/dev/mapper/turbo-nvme0n1p4; mkfs.ntfs -Fq $v; mount $v /media; mkdir -p /media/Users/bea /media/Windows/System32/config; echo x > /media/Windows/System32/config/SYSTEM; umount /media; udevadm trigger --settle; exit\r"); vm.back()
    vm.menu(2); vm.t.expect(r"bea.*nvme0n1p4"); assert "locked" not in vm.t.before, vm.t.before; vm.answer("Enter to go back: ", ""); vm.back()
    print("copy and unlock: ok")

    vm.menu(5); vm.choose("/mnt/turbo-nvme0n1p2"); vm.answer(r"Restore it\? \[y/N\] ", "y"); vm.answer(r"Throw it away and go ahead\? \[y/N\] ", "n"); has(vm.back(), "Nothing was changed")
    vm.menu(5); vm.choose("/mnt/turbo-nvme0n1p2"); vm.answer(r"Restore it\? \[y/N\] ", "y"); vm.answer(r"Throw it away and go ahead\? \[y/N\] ", "y"); has(vm.back(), "Restored SYSTEM", "Done")
    vm.menu(4); vm.choose(r"sam  \(Test Arch"); vm.answer(r"\[y/N\] ", "y"); has(vm.back(), "Done")
    print("registry and Linux password: ok")
    if o.sam:
        vm.menu(4); vm.choose(re.escape(o.user)); vm.answer(r"\[y/N\] ", "y"); has(vm.back(), "Done")
        vm.menu(4); vm.t.expect("already blank"); vm.answer("Enter to go back: ", ""); vm.back()
        print("Windows password: ok")
    vm.menu(7); vm.t.expect("DESKTOP CONSOLE"); time.sleep(2); vm.t.send("\x03"); vm.t.expect("ENDING SESSION"); vm.back()
    print("phone session: ok")
    vm.menu(9); vm.choose("Shut down"); vm.p.wait(120)
finally:
    vm.log.flush()
    if vm.p.poll() is None: vm.p.kill()

with Mounted("pc.img", *WIN, "ntfs-3g") as m:
    for h, d in hive.items(): assert open(f"{m}/{cfg}{h}", "rb").read() == d, h
    assert any(f.startswith("SOFTWARE.") for f in os.listdir(f"{m}/{cfg}")), "no backup of the old hive"
with Mounted("pc.img", *LIN, "mount") as m:
    assert open(f"{m}/etc/shadow").read() == "root:$6$abc:1::::::\nsam::1::::::\n"
l = loop("usb.img", 1, 200)
if subprocess.run(["mount", "-t", "exfat", l, "m"], stderr=subprocess.DEVNULL).returncode: sh("mount.exfat-fuse", l, "m")
d = [f"m/{x}" for x in os.listdir("m") if x.startswith("Rescued anne")][0]
assert open(f"{d}/Pictures/Été/holiday photo.jpg", "rb").read() == photo and not os.path.exists(f"{d}/AppData")
sh("umount", "m"); sh("losetup", "-d", l)
print("all good")
