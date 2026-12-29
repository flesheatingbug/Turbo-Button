//go:build !windows

package main

// Fake results so the agent and the phone UI can be exercised without a real PC (TURBO_MOCK=1).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

var mockScans int

func mockMode() bool { return os.Getenv("TURBO_MOCK") == "1" }

func mockRun(ctx context.Context, name string, env map[string]string, onLine func(string)) (json.RawMessage, error) {
	onLine("Starting " + name + "...")
	time.Sleep(300 * time.Millisecond)
	// TURBO_MOCK_DELAY=ms makes each simulated job take a while (for demos and screen recordings).
	if d, _ := time.ParseDuration(os.Getenv("TURBO_MOCK_DELAY") + "ms"); d > 0 && name != "scan" {
		for i := 1; i <= 4; i++ {
			select {
			case <-time.After(d / 4):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			onLine(fmt.Sprintf("Working... step %d of 4", i))
		}
	}
	if name == "scan" {
		mockScans++
		b, err := os.ReadFile("testdata/mock_scan.json")
		if err != nil {
			return json.RawMessage(`{"system":{"computerName":"MOCK-PC"}}`), nil
		}
		if mockScans > 1 { // pretend the fixes worked
			var m map[string]any
			json.Unmarshal(b, &m)
			m["scannedAt"] = time.Now().Format("2006-01-02T15:04:05")
			if v, ok := m["volumes"].([]any); ok && len(v) > 0 {
				v[0].(map[string]any)["freeGB"] = 31.4
				v[0].(map[string]any)["freePct"] = 13.2
			}
			m["cleanupPotentialGB"] = map[string]any{"user_temp": 0.1, "windows_temp": 0, "update_cache": 0, "browser_cache": 0.2, "recycle_bin": 5.5}
			if st, ok := m["startup"].([]any); ok && len(st) > 0 {
				st[0].(map[string]any)["enabled"] = false
			}
			b, _ = json.Marshal(m)
		}
		return b, nil
	}
	canned := map[string]string{
		"sfc_verify":    `{"verdict":"corruption found","corrupt":true,"exitCode":1}`,
		"dism_check":    `{"verdict":"corruption found (repairable)","corrupt":true,"exitCode":0}`,
		"app_updates":   `{"mode":"list","available":4,"output":"4 upgrades available."}`,
		"chkdsk_scan":   `{"drive":"C","exitCode":0,"problemsFound":false,"output":"no problems"}`,
		"theft_check":   `{"items":[{"severity":"critical","title":"The user was probably tricked into running malware","detail":"A command that downloads code was typed or pasted into the Run box (Win+R). Change the passwords from another device and sign out everywhere."},{"severity":"warn","title":"Remote-access software found","detail":"AnyDesk. It lets someone see or control this PC. Scammers often leave it behind, so check the customer uses it."},{"severity":"info","title":"Extensions that can read every website","detail":"uBlock Origin (Chrome, anne)."}],"checked":["Running programs"],"failed":[],"verdict":"1 strong sign of data theft, 1 more to check"}`,
		"defender_scan": `{"scanType":"QuickScan","minutes":3.1,"detections":[{"name":"Adware:Win32/OpenCandy","resources":"file:C:\\Users\\anne\\Downloads\\setup.exe"}]}`,
		"disk_usage":    `{"folders":[{"path":"C:\\Users\\anne\\Downloads","gb":48.2},{"path":"C:\\Windows","gb":27.9}],"entries":[{"name":"C:\\Users\\anne\\Downloads","path":"C:\\Users\\anne\\Downloads","gb":48.2,"dir":true},{"name":"C:\\Windows","path":"C:\\Windows","gb":27.9,"dir":true}],"note":"Largest: Downloads 48.2 GB"}`,
	}
	if c, ok := canned[name]; ok && !(name == "app_updates" && env["PCM_mode"] == "install") {
		return json.RawMessage(c), nil
	}
	if name == "delete_path" {
		b, _ := json.Marshal(map[string]any{"deleted": true, "path": env["PCM_path"], "note": "Moved to the Recycle Bin (simulated)."})
		return b, nil
	}
	if name == "driver_updates" && env["PCM_mode"] == "check" {
		return json.RawMessage(`{"mode":"check","found":1,"drivers":[{"title":"Intel - Display - 31.0.101.5590","source":"Windows Update"}],"oemTool":"Dell Command Update","oemInstalled":false,"oldGraphics":[]}`), nil
	}
	if name == "feature_update" && env["PCM_mode"] == "check" {
		return json.RawMessage(`{"mode":"check","current":"25H2","build":26200,"os":"Windows 11","target":"26H2","upToDate":false,"managed":false,"result":"upgrade available"}`), nil
	}
	if name == "shutdown_pc" {
		return json.RawMessage(`{"note":"Shutting down in ` + env["PCM_minutes"] + ` min (simulated)."}`), nil
	}
	if name == "disk_test" {
		return json.RawMessage(`{"mode":"sample","drives":[{"device":"/dev/sda","model":"Samsung SSD 870","kind":"SSD","size":"465 GB","scannedGB":1.2,"readErrors":0,"slowRegions":0,"minMBps":410,"avgMBps":520,"verdict":"healthy","mode":"sample"}]}`), nil
	}
	if name == "stress_test" {
		return json.RawMessage(`{"target":"` + env["PCM_target"] + `","requestedSec":60,"cores":8,"idleTempC":44,"maxTempC":82,"tempAvailable":true,"stoppedEarly":false,"verdict":"stable","note":"Held up for the full run (max 82 C)."}`), nil
	}
	if name == "problem_check" {
		return json.RawMessage(`{"terms":["onedrive","sign","login"],"events":[{"log":"Microsoft-Windows-AAD/Operational","source":"Microsoft-Windows-AAD","id":1098,"level":"Error","count":14,"last":"2026-11-25T09:12:03","message":"Error: 0xCAA2000C The request requires user interaction. Code: interaction_required"}],"processes":[{"name":"OneDrive","pid":4412,"memMB":88}],"services":[],"programs":[{"name":"Microsoft OneDrive","version":"25.201.1012.0001"}],"reachable":[{"host":"login.microsoftonline.com","ok":true,"ms":31},{"host":"login.live.com","ok":true,"ms":28}],"clock":{"now":"2026-11-25T10:00:00","timeZone":"GMT Standard Time","lastSync":"25/11/2026 08:01:12"},"proxy":{"enabled":false},"oneDrive":{"installs":[{"version":"25.201.1012.0001"}],"running":true,"disabledByPolicy":false}}`), nil
	}
	if name == "windows_update" && env["PCM_mode"] == "check" {
		return json.RawMessage(`{"mode":"check","found":2,"updates":[{"title":"2026-11 Cumulative Update (KB5099999)","driver":false},{"title":"Intel - Display - 31.0.101","driver":true}]}`), nil
	}
	if name == "service_mode" && env["PCM_name"] == "FailMe" {
		return nil, fmt.Errorf("mock failure")
	}
	if name == "windows_update" {
		for _, l := range []string{"Searching Windows Update (this can take a few minutes)...", "Found: 2026-11 Cumulative Update for Windows 11 (KB5099999)", "[1/1] Downloading: 2026-11 Cumulative Update", "[1/1] Installing: 2026-11 Cumulative Update", "   installed"} {
			onLine(l)
			time.Sleep(150 * time.Millisecond)
		}
		return json.RawMessage(`{"mode":"install","found":1,"installed":1,"failed":0,"rebootRequired":true}`), nil
	}
	if name == "app_updates" { // the lines winget prints
		apps := []string{"Mozilla Firefox [Mozilla.Firefox] Version 146.0", "7-Zip [7zip.7zip] Version 25.01", "VLC media player [VideoLAN.VLC] Version 3.0.23"}
		for i, app := range apps {
			for _, l := range []string{fmt.Sprintf("(%d/%d) Found %s", i+1, len(apps), app), "Downloading https://example.com/setup.exe", "Successfully verified installer hash", "Starting package install...", "Successfully installed"} {
				onLine(l)
				select {
				case <-time.After(400 * time.Millisecond):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
		}
		return json.RawMessage(`{"mode":"install","installed":3,"exitCode":0}`), nil
	}
	res := map[string]any{"mock": true, "action": name}
	if name == "cleanup" || name == "component_cleanup" {
		res["freedBytes"] = 400000000 + int64(len(env["PCM_target"]))*97000000
	}
	out, _ := json.Marshal(res)
	return out, nil
}

// mockDisk is a made-up drive for the disk explorer, a few folders deep.
func mockDisk(path string, fresh bool) (map[string]any, error) {
	if path == "" {
		return map[string]any{"drives": true, "entries": []diskEntry{{Name: "C:", Path: `C:\`, GB: 205, Bytes: 205e9, Dir: true}}}, nil
	}
	tree := map[string][]diskEntry{
		`C:\`:                       {{Name: "Users", GB: 121, Dir: true}, {Name: "Windows", GB: 27.9, Dir: true}, {Name: "Games", GB: 18.2, Dir: true}},
		`C:\Users`:                  {{Name: "anne", GB: 121, Dir: true}},
		`C:\Users\anne`:             {{Name: "Videos", GB: 61.5, Dir: true}, {Name: "Downloads", GB: 48.2, Dir: true}},
		`C:\Users\anne\Downloads`:   {{Name: "Old backups", GB: 21.5, Dir: true}, {Name: "holiday.mp4", GB: 9.4}, {Name: "installer.iso", GB: 5.8}},
		`C:\Users\anne\Videos`:      {{Name: "2024", GB: 40.1, Dir: true}, {Name: "2025", GB: 21.4, Dir: true}},
		`C:\Users\anne\Videos\2024`: {{Name: "wedding.mov", GB: 40.1}},
	}
	es := append([]diskEntry{}, tree[strings.TrimRight(path, `\`)]...)
	if path == `C:\` {
		es = append(es, tree[path]...)
	}
	for i := range es {
		es[i].Path = strings.TrimRight(path, `\`) + `\` + es[i].Name
		es[i].Bytes = int64(es[i].GB * 1e9)
		es[i].Changed = time.Now().AddDate(0, -7*i-1, 0).Unix()
		es[i].Created = time.Now().AddDate(-3, i, 0).Unix()
		if !es[i].Dir {
			es[i].Accessed = time.Now().AddDate(0, -3*i, -2).Unix()
		}
	}
	return map[string]any{"path": path, "entries": es, "accessTracked": true, "total": len(es), "files": 412000, "seconds": 2.1, "method": "mft"}, nil
}
