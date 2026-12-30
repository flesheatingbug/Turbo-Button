//go:build linux

package main

// Rescue (offline) mode: boots on a live Linux (e.g. SystemRescue on a Ventoy USB) next to a
// Windows PC that won't boot or keeps blue-screening, and reads that Windows off the disk
// read-only: blue-screen bugcheck codes from the minidumps, whether the boot files and registry
// are intact (and recoverable), and drive SMART health. Nothing on the patient disk is changed.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// bugcheckName maps common Windows stop codes to their name and a plain-language hint.
var bugcheckName = map[uint32][2]string{
	0x0000000A: {"IRQL_NOT_LESS_OR_EQUAL", "a driver touched memory it shouldn't — usually a bad/old driver"},
	0x0000001E: {"KMODE_EXCEPTION_NOT_HANDLED", "a driver crashed — often graphics or a recently updated driver"},
	0x00000050: {"PAGE_FAULT_IN_NONPAGED_AREA", "bad RAM or a faulty driver — run a memory test"},
	0x0000007E: {"SYSTEM_THREAD_EXCEPTION_NOT_HANDLED", "a driver threw an unhandled error — note the driver named on the blue screen"},
	0x0000007B: {"INACCESSIBLE_BOOT_DEVICE", "Windows can't reach the boot disk — storage driver, BIOS SATA/RAID mode changed, or disk failing"},
	0x000000D1: {"DRIVER_IRQL_NOT_LESS_OR_EQUAL", "a driver accessed bad memory — frequently network or storage drivers"},
	0x0000003B: {"SYSTEM_SERVICE_EXCEPTION", "a driver or system service faulted — often graphics or antivirus"},
	0x0000009F: {"DRIVER_POWER_STATE_FAILURE", "a driver mishandled sleep/wake — usually a power or chipset driver"},
	0x00000133: {"DPC_WATCHDOG_VIOLATION", "a driver (often storage/SSD firmware) stalled — update storage drivers/firmware"},
	0x000000EF: {"CRITICAL_PROCESS_DIED", "a key Windows process died — often corrupt system files"},
	0x00000124: {"WHEA_UNCORRECTABLE_ERROR", "a hardware fault reported by the CPU — heat, failing CPU/RAM, or power"},
	0x00000139: {"KERNEL_SECURITY_CHECK_FAILURE", "corrupt data structure — bad driver, RAM, or system files"},
	0x000000C2: {"BAD_POOL_CALLER", "a driver misused memory — usually a bad/old driver"},
	0x00000019: {"BAD_POOL_HEADER", "memory corruption — bad driver or failing RAM"},
	0x000000F4: {"CRITICAL_OBJECT_TERMINATION", "a critical process ended — often a failing disk or corrupt files"},
	0x000000BE: {"ATTEMPTED_WRITE_TO_READONLY_MEMORY", "a driver wrote to read-only memory — a bad driver"},
	0x0000001A: {"MEMORY_MANAGEMENT", "memory error — test the RAM; sometimes a driver"},
	0x00000109: {"CRITICAL_STRUCTURE_CORRUPTION", "kernel memory was corrupted — bad driver or RAM"},
	0x000000FC: {"ATTEMPTED_EXECUTE_OF_NOEXECUTE_MEMORY", "a driver executed bad memory — a bad driver"},
	0x0000004A: {"IRQL_GT_ZERO_AT_SYSTEM_SERVICE", "a driver returned at the wrong IRQL — a bad driver"},
	0x000000C4: {"DRIVER_VERIFIER_DETECTED_VIOLATION", "Driver Verifier caught a bad driver — turn it off and note the driver"},
	0x0000007A: {"KERNEL_DATA_INPAGE_ERROR", "couldn't read a page from disk — failing disk or cabling"},
	0x00000077: {"KERNEL_STACK_INPAGE_ERROR", "couldn't read from disk — failing disk or bad block"},
}

var regHives = []string{"SYSTEM", "SOFTWARE", "SAM", "SECURITY", "DEFAULT"}

type bsod struct {
	File   string `json:"file"`
	When   string `json:"when"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Hint   string `json:"hint"`
	Param1 string `json:"param1"`
	Is64   bool   `json:"is64"`
}

// parseMinidump reads the DUMP_HEADER at the start of a Windows kernel dump and returns the
// bug-check code and first parameter. Works for the small dumps in \Windows\Minidump and MEMORY.DMP.
func parseMinidump(path string) (*bsod, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hdr := make([]byte, 0x70)
	if _, err := f.ReadAt(hdr, 0); err != nil {
		return nil, err
	}
	sig := string(hdr[0:8])
	is64 := strings.HasPrefix(sig, "PAGEDU64")
	is32 := strings.HasPrefix(sig, "PAGEDUMP")
	if !is64 && !is32 {
		return nil, fmt.Errorf("not a Windows dump")
	}
	code := binary.LittleEndian.Uint32(hdr[0x38:0x3c])
	p1 := binary.LittleEndian.Uint64(hdr[0x40:0x48])
	if is32 { // the 32-bit header is laid out differently
		code = binary.LittleEndian.Uint32(hdr[0x28:0x2c])
		p1 = uint64(binary.LittleEndian.Uint32(hdr[0x2c:0x30]))
	}
	b := &bsod{File: filepath.Base(path), Code: fmt.Sprintf("0x%08X", code), Param1: fmt.Sprintf("0x%X", p1), Is64: is64}
	if nm, ok := bugcheckName[code]; ok {
		b.Name, b.Hint = nm[0], nm[1]
	} else {
		b.Name = "(uncommon stop code)"
	}
	if fi, err := f.Stat(); err == nil {
		b.When = fi.ModTime().UTC().Format("2006-01-02 15:04")
	}
	return b, nil
}

// findWindowsRoots returns directories that look like a Windows installation (case-insensitive
// Windows\System32\config\SYSTEM) under the given mount points.
func findWindowsRoots(mounts []string) []string {
	var roots []string
	for _, m := range mounts {
		win := casePath(m, "Windows", "System32", "config", "SYSTEM")
		if win != "" {
			roots = append(roots, m)
		}
	}
	return roots
}

// casePath resolves a path case-insensitively one segment at a time (Windows dirs vary in case on
// ntfs-3g). Returns the real path if every segment is found, else "".
func casePath(base string, segs ...string) string {
	cur := base
	for _, want := range segs {
		ents, err := os.ReadDir(cur)
		if err != nil {
			return ""
		}
		found := ""
		for _, e := range ents {
			if strings.EqualFold(e.Name(), want) {
				found = filepath.Join(cur, e.Name())
				break
			}
		}
		if found == "" {
			return ""
		}
		cur = found
	}
	return cur
}

func fileSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return -1
}

// offlineScan examines one offline Windows installation (its root, e.g. /mnt/win).
func offlineScan(ctx context.Context, root string, onLine func(string)) map[string]any {
	res := map[string]any{"root": root}
	onLine("Reading Windows at " + root)

	// Blue screens.
	var dumps []*bsod
	if md := casePath(root, "Windows", "Minidump"); md != "" {
		ents, _ := os.ReadDir(md)
		for _, e := range ents {
			if strings.HasSuffix(strings.ToLower(e.Name()), ".dmp") {
				if b, err := parseMinidump(filepath.Join(md, e.Name())); err == nil {
					dumps = append(dumps, b)
				}
			}
		}
	}
	if mem := casePath(root, "Windows", "MEMORY.DMP"); mem != "" {
		if b, err := parseMinidump(mem); err == nil {
			dumps = append(dumps, b)
		}
	}
	sort.Slice(dumps, func(i, j int) bool { return dumps[i].When > dumps[j].When })
	if len(dumps) > 15 {
		dumps = dumps[:15]
	}
	res["blueScreens"] = dumps
	if len(dumps) > 0 {
		onLine(fmt.Sprintf("%d crash dump(s); newest: %s %s", len(dumps), dumps[0].Code, dumps[0].Name))
	} else {
		onLine("No crash dumps found (blue screens may be disabled, or the crash was too early to save one).")
	}

	// Boot / registry health.
	boot := map[string]any{}
	sysHive := casePath(root, "Windows", "System32", "config", "SYSTEM")
	boot["systemHiveBytes"] = fileSize(sysHive)
	for _, h := range regHives {
		p := casePath(root, "Windows", "System32", "config", h)
		rb := casePath(root, "Windows", "System32", "config", "RegBack", h)
		if (p == "" || fileSize(p) == 0) && rb != "" && fileSize(rb) > 0 {
			boot["recoverableHive_"+h] = true
			onLine("Registry hive " + h + " is missing/empty but a backup exists in RegBack — recoverable.")
		}
	}
	boot["winload"] = casePath(root, "Windows", "System32", "winload.efi") != "" || casePath(root, "Windows", "System32", "winload.exe") != ""
	boot["ntoskrnl"] = casePath(root, "Windows", "System32", "ntoskrnl.exe") != ""
	pend := casePath(root, "Windows", "WinSxS", "pending.xml")
	boot["pendingUpdate"] = pend != "" && fileSize(pend) > 0
	res["boot"] = boot
	if sz, _ := boot["systemHiveBytes"].(int64); sz == 0 {
		onLine("The SYSTEM registry hive is 0 bytes — a classic 'won't boot' cause; often fixable from RegBack.")
	}
	if boot["pendingUpdate"] == true {
		onLine("A Windows update was mid-install (pending.xml) — a stuck update can block boot.")
	}

	res["recommended"] = offlineAdvice(dumps, boot)
	return res
}

func offlineAdvice(dumps []*bsod, boot map[string]any) []string {
	var a []string
	if sz, _ := boot["systemHiveBytes"].(int64); sz == 0 {
		a = append(a, "Restore the SYSTEM registry hive from Windows\\System32\\config\\RegBack, then try booting.")
	}
	if boot["pendingUpdate"] == true {
		a = append(a, "Clear the stuck pending update (DISM /Image:… /Cleanup-Image /RevertPendingActions from WinPE) if boot hangs on updates.")
	}
	if boot["winload"] == false || boot["ntoskrnl"] == false {
		a = append(a, "Core boot files are missing — repair with bootrec/bcdboot from Windows install media.")
	}
	// Group blue screens by name for a steer.
	seen := map[string]int{}
	for _, d := range dumps {
		seen[d.Name]++
	}
	for name, n := range seen {
		if h := firstHint(dumps, name); h != "" {
			a = append(a, fmt.Sprintf("%d× %s — %s.", n, name, h))
		}
	}
	return a
}

func firstHint(dumps []*bsod, name string) string {
	for _, d := range dumps {
		if d.Name == name {
			return d.Hint
		}
	}
	return ""
}

// rescueScan mounts Windows partitions read-only, scans each Windows found, and adds SMART health.
func rescueScan(ctx context.Context, onLine func(string)) map[string]any {
	onLine("Rescue mode: looking for Windows installations on the attached disks...")
	parts, locked := mountParts(ctx, onLine, "ntfs")
	var wins []map[string]any
	for _, root := range findWindowsRoots(parts) {
		w := offlineScan(ctx, root, onLine)
		if accs, err := rescueAccounts(ctx, root, onLine); err == nil {
			w["accounts"] = accs
		}
		wins = append(wins, w)
	}
	if len(wins) == 0 {
		onLine("No Windows installation found.")
	}
	for _, p := range locked {
		onLine(p.Path + " is encrypted (" + p.lockName() + "). Unlock it first to look inside.")
	}
	return map[string]any{
		"mode":      "rescue",
		"windows":   wins,
		"locked":    locked,
		"efi":       efiHealth(ctx),
		"disks":     rescueSmart(ctx, onLine),
		"scannedAt": time.Now().UTC().Format(time.RFC3339),
	}
}

func rescueSmart(ctx context.Context, onLine func(string)) []map[string]any {
	if !have("smartctl") {
		return nil
	}
	var disks []map[string]any
	for _, l := range strings.Split(out(ctx, 15*time.Second, "lsblk", "-rndo", "NAME,TYPE,SIZE"), "\n") {
		f := strings.Fields(l)
		if len(f) != 3 || f[1] != "disk" || f[2] == "0B" || strings.HasPrefix(f[0], "zram") {
			continue
		}
		d := parseSmart([]byte(out(ctx, 30*time.Second, "smartctl", "-j", "-a", "/dev/"+f[0])))
		d["device"], d["size"] = "/dev/"+f[0], f[2]
		if d["smart"] == "FAILING" {
			onLine("SMART says /dev/" + f[0] + " is FAILING. Copy the files off before anything else.")
		}
		disks = append(disks, d)
	}
	return disks
}

// parseSmart boils smartctl's JSON down to a verdict and the numbers that show a dying drive.
func parseSmart(b []byte) map[string]any {
	var s struct {
		Model  string `json:"model_name"`
		Status *struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		Temp struct {
			Current int `json:"current"`
		} `json:"temperature"`
		Power struct {
			Hours int `json:"hours"`
		} `json:"power_on_time"`
		ATA struct {
			Table []struct {
				ID  int `json:"id"`
				Raw struct {
					Value int64 `json:"value"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
		NVMe *struct {
			Used        int   `json:"percentage_used"`
			MediaErrors int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
	}
	d := map[string]any{"smart": "unknown"}
	if json.Unmarshal(b, &s) != nil {
		return d
	}
	bad := []string{}
	for _, a := range s.ATA.Table {
		if what := map[int]string{5: "bad sectors already replaced", 197: "sectors waiting to be replaced", 198: "sectors that can't be read"}[a.ID]; what != "" && a.Raw.Value > 0 {
			bad = append(bad, fmt.Sprintf("%d %s", a.Raw.Value, what))
		}
	}
	if n := s.NVMe; n != nil {
		d["wearPct"] = n.Used
		if n.MediaErrors > 0 {
			bad = append(bad, fmt.Sprintf("%d read or write errors", n.MediaErrors))
		}
		if n.Used >= 100 {
			bad = append(bad, "past its rated life")
		}
	}
	switch {
	case s.Status != nil && !s.Status.Passed:
		d["smart"] = "FAILING"
	case len(bad) > 0:
		d["smart"] = "warning"
	case s.Status != nil:
		d["smart"] = "passed"
	}
	d["problems"], d["model"], d["hours"], d["tempC"] = bad, s.Model, s.Power.Hours, s.Temp.Current
	return d
}

func isMounted(mp string) bool {
	for _, l := range strings.Split(readStr("/proc/mounts"), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && unescapeMount(f[1]) == mp {
			return true
		}
	}
	return false
}

func unescapeMount(s string) string {
	s = strings.ReplaceAll(s, `\040`, " ")
	s = strings.ReplaceAll(s, `\011`, "\t")
	return s
}

// ---- Offline account & password tools (rescue mode) ----

// rescueAccounts lists local Windows accounts from the offline SAM hive (read-only).
func rescueAccounts(ctx context.Context, root string, onLine func(string)) ([]map[string]any, error) {
	sam := casePath(root, "Windows", "System32", "config", "SAM")
	if sam == "" {
		return nil, fmt.Errorf("no SAM hive at %s", root)
	}
	if !have("sampasswd") {
		onLine("chntpw isn't installed on this rescue system, so accounts can't be listed. (SystemRescue has it.)")
		return nil, fmt.Errorf("chntpw not available")
	}
	accs := parseAccounts(out(ctx, 20*time.Second, "sampasswd", "-l", sam))
	onLine(fmt.Sprintf("%d local Windows account(s).", len(accs)))
	return accs, nil
}

// parseAccounts reads sampasswd's table, "03e9:Alice:1:214:38": number in hex, name, administrator,
// account flags in hex, and the length of the stored password hash in hex.
func parseAccounts(table string) []map[string]any {
	var accs []map[string]any
	for _, l := range strings.Split(table, "\n") {
		f := strings.Split(strings.TrimSpace(l), ":")
		if len(f) != 5 || f[1] == "" {
			continue
		}
		_, badRID := strconv.ParseUint(f[0], 16, 32)
		flags, badFlags := strconv.ParseUint(f[3], 16, 32)
		hash, badHash := strconv.ParseUint(f[4], 16, 32)
		if badRID != nil || badFlags != nil || badHash != nil {
			continue
		}
		// Windows stores an empty password as a bare header: 4 bytes, or 24 since Windows 10.
		accs = append(accs, map[string]any{"name": f[1], "rid": f[0], "admin": f[2] == "1",
			"disabled": flags&1 != 0, "locked": flags&0x400 != 0, "blank": hash == 0 || hash == 4 || hash == 24})
	}
	return accs
}

// rescueClearWinPassword blanks a local Windows account's password offline. It cannot show the old
// password (passwords are hashed) - it only clears it. Does not defeat BitLocker.
func rescueClearWinPassword(ctx context.Context, root, user string, dropHibernation bool, onLine func(string)) (map[string]any, error) {
	if user == "" {
		return nil, fmt.Errorf("no account name given")
	}
	accs, err := rescueAccounts(ctx, root, func(string) {})
	if err != nil {
		return nil, err
	}
	rid := ""
	for _, a := range accs {
		if strings.EqualFold(a["name"].(string), user) {
			rid = a["rid"].(string)
		}
	}
	if rid == "" {
		return nil, fmt.Errorf("there's no local account called %s in this Windows", user)
	}
	done, err := makeWritable(ctx, root, dropHibernation, onLine)
	if err != nil {
		return nil, err
	}
	defer done()
	sam := casePath(root, "Windows", "System32", "config", "SAM")
	bak := sam + "." + time.Now().Format("20060102-150405") + ".bak"
	if err := copyFileLocal(sam, bak); err != nil {
		return nil, fmt.Errorf("couldn't back up the accounts file, so nothing was changed: %w", err)
	}
	onLine("Clearing the password for " + user + "...")
	// By number: names with accents don't survive the tool's own lookup.
	if err := streamStdin(ctx, onLine, "", "sampasswd", "-r", "-H", "-u", "0x"+rid, sam); err != nil {
		if e := copyFileLocal(bak, sam); e != nil {
			return nil, fmt.Errorf("clearing the password failed (%v), and putting the accounts file back failed too (%v). The backup is %s", err, e, filepath.Base(bak))
		}
		return nil, fmt.Errorf("clearing the password failed, so the accounts file was put back: %w", err)
	}
	after, err := rescueAccounts(ctx, root, func(string) {})
	if err != nil {
		return nil, err
	}
	for _, a := range after {
		if a["rid"] == rid && a["blank"] != true {
			return nil, fmt.Errorf("the password still doesn't read as blank. The original accounts file is kept as %s", filepath.Base(bak))
		}
	}
	onLine("Done. " + user + " can sign in with a blank password. Set a new one in Windows afterwards.")
	return map[string]any{"user": user, "cleared": true, "backup": filepath.Base(bak), "note": "Password blanked. This works for local accounts only; a Microsoft-account login can't be reset this way."}, nil
}

// rescueRestoreRegistry copies intact hives from Windows\System32\config\RegBack over the live
// config hives - the standard fix for a 0-byte/corrupt SYSTEM hive stopping boot. Backs up first.
func rescueRestoreRegistry(ctx context.Context, root string, dropHibernation bool, onLine func(string)) (map[string]any, error) {
	cfg := casePath(root, "Windows", "System32", "config")
	if cfg == "" {
		return nil, fmt.Errorf("no config folder at %s", root)
	}
	rb := casePath(root, "Windows", "System32", "config", "RegBack")
	if rb == "" {
		return nil, fmt.Errorf("no RegBack folder - nothing to restore from")
	}
	usable := false
	for _, h := range regHives {
		usable = usable || fileSize(casePath(rb, h)) > 0
	}
	if !usable {
		return nil, fmt.Errorf("RegBack has no usable copies (Windows 10 and 11 stopped making them by default)")
	}
	done, err := makeWritable(ctx, root, dropHibernation, onLine)
	if err != nil {
		return nil, err
	}
	defer done()
	restored := []string{}
	stamp := time.Now().Format("20060102-150405")
	for _, h := range regHives {
		src, dst := casePath(rb, h), filepath.Join(cfg, h)
		if fileSize(src) <= 0 {
			continue
		}
		if cur := casePath(cfg, h); cur != "" {
			dst = cur
			if err := copyFileLocal(dst, dst+"."+stamp+".bak"); err != nil {
				onLine("Left " + h + " alone, because it couldn't be backed up: " + err.Error())
				continue
			}
		}
		if err := copyFileLocal(src, dst); err != nil {
			onLine("Couldn't restore " + h + ": " + err.Error())
			continue
		}
		restored = append(restored, h)
		onLine("Restored " + h + " from RegBack (old one kept as ." + stamp + ".bak).")
	}
	if len(restored) == 0 {
		return nil, fmt.Errorf("nothing could be restored; see the lines above")
	}
	return map[string]any{"restored": restored, "note": "Restored registry hives from RegBack. Try booting Windows now."}, nil
}

// rescueClearLinuxPassword blanks root's password in an offline Linux install's /etc/shadow.
func rescueClearLinuxPassword(ctx context.Context, root, user string, onLine func(string)) (map[string]any, error) {
	if user == "" {
		user = "root"
	}
	done, err := makeWritable(ctx, root, false, onLine)
	if err != nil {
		return nil, err
	}
	defer done()
	shadow := filepath.Join(root, "etc", "shadow")
	b, err := os.ReadFile(shadow)
	if err != nil {
		return nil, fmt.Errorf("no %s (is this a Linux root?): %v", shadow, err)
	}
	lines := strings.Split(string(b), "\n")
	found := false
	for i, l := range lines {
		f := strings.Split(l, ":")
		if len(f) > 1 && f[0] == user {
			f[1] = "" // empty = no password
			lines[i] = strings.Join(f, ":")
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("user %s not found in shadow", user)
	}
	if err := copyFileLocal(shadow, shadow+".bak"); err != nil {
		return nil, fmt.Errorf("couldn't back up the password file, so nothing was changed: %w", err)
	}
	if err := os.WriteFile(shadow, []byte(strings.Join(lines, "\n")), 0640); err != nil {
		return nil, err
	}
	onLine(user + "'s password cleared in " + shadow + " (original saved as shadow.bak).")
	return map[string]any{"user": user, "cleared": true}, nil
}

func copyFileLocal(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}
