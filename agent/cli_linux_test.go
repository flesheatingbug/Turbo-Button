//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Scans that between them set off every rule of the Quick plan.
var planCases = map[string]string{
	"empty": `{}`,
	"healthy server": `{"system":{"edition":"debian","packageManager":"apt-get","ramGB":8.2},"volumes":[{"drive":"/","freeGB":30,"freePct":75,"disk":"/dev/vda"}],
		"physicalDisks":[{"name":"vda","device":"/dev/vda","mediaType":"HDD","bus":"virtio","health":"unknown (install smartmontools)"}],
		"cleanupPotentialGB":{"pkg_cache":0.1,"journal":0.4},"updates":{"daysSinceLastUpdate":2,"pendingFromCache":0},
		"performance":{"availableMB":7000,"cpuNowPct":3},"security":{"firewall":"ufw active"},"restorePoints":{"tool":"none","count":0}}`,
	"everything wrong": `{"system":{"edition":"cachyos","idLike":"arch","packageManager":"pacman","ramGB":2},
		"volumes":[{"drive":"/boot","freeGB":1,"freePct":50},{"drive":"/","freeGB":2,"freePct":4,"disk":"/dev/sda"}],
		"physicalDisks":[{"name":"A","device":"/dev/sda","mediaType":"HDD","bus":"sata","health":"FAILING"},
			{"name":"B","device":"/dev/sdb","mediaType":"HDD","health":"Healthy","reallocatedSectors":4,"tempC":71},
			{"name":"C","device":"/dev/nvme0n1","mediaType":"SSD","health":"Healthy","wearPct":85},{"name":"D","device":"/dev/sdd","mediaType":"SSD","health":"Healthy","wearPct":60}],
		"cleanupPotentialGB":{"pkg_cache":3,"journal":0.5,"user_cache":0.2,"thumbnails":0.2,"coredumps":1,"tmp":0.3,"trash":0.5},
		"startup":[{"name":"Spotify","command":"spotify","path":"/home/a/.config/autostart/s.desktop","enabled":true},{"name":"Update Notifier","command":"x","path":"/etc/xdg/autostart/u.desktop","enabled":true},
			{"name":"AnyDesk","command":"anydesk","path":"/etc/xdg/autostart/anydesk.desktop","enabled":true},{"name":"Polkit agent","command":"p","path":"/etc/xdg/autostart/p.desktop","enabled":true},{"name":"Steam","command":"steam","path":"/x","enabled":false}],
		"services":[{"name":"ssh.service","failed":true},{"name":"nginx.service","failed":true},{"name":"NetworkManager-wait-online.service"}],
		"updates":{"flatpak":true,"daysSinceLastUpdate":45,"pendingFromCache":12,"rebootPending":true},
		"events":{"errorsLast7Days":900,"topSources":[{"source":"a","count":500}],"oomKills30d":2,"diskErrors30d":3,"kernelPanicsOrOops30d":1,"appCrashes30d":["a x1","b x2","c x1"]},
		"bootPerformance":{"recentBoots":[{"bootSec":95}],"slowdowns":[{"name":"x.service","worstDelaySec":40}]},
		"performance":{"availableMB":100,"swapUsedPct":80,"cpuNowPct":90,"topCpu":["x 90%"],"thermalZonesC":[50,90]},"battery":{"healthPct":55},
		"security":{"firewall":"none detected","sshRunning":true,"sshRootLogin":true,"sshPasswordAuth":true,"listeningOnNetwork":["0.0.0.0:22 sshd"]},
		"browsersAndNetwork":{"browserSettings":[{"browser":"chrome","user":"a","searchUrl":"https://evil.example/?q="}],"extensions":[{"name":"Coupon finder","browser":"chrome","user":"a"}],
			"browserPolicies":[{"key":"/etc/x.json","forcedExtensions":["a"]}],"hostsEntries":["0.0.0.0 deb.debian.org"]},
		"restorePoints":{"tool":"snapper","count":3}}`,
	"snapshots blocked": `{"restorePoints":{"tool":"snapper","count":0,"blockedBySwapFile":"/swap/swapfile"}}`,
	"in between": `{"system":{"edition":"ubuntu","packageManager":"apt-get","ramGB":4},"volumes":[{"drive":"/","freeGB":9,"freePct":15,"disk":"/dev/sda"}],
		"physicalDisks":[{"name":"A","device":"/dev/sda","mediaType":"HDD","bus":"sata","health":"Healthy"},{"name":"B","device":"/dev/sdb","mediaType":"SSD","health":"Healthy"}],
		"updates":{"pendingFromCache":0},"bootPerformance":{"recentBoots":[{"bootSec":50}]},"battery":{"healthPct":70},
		"performance":{"availableMB":700,"swapUsedPct":10},"security":{"sshRunning":true,"sshPasswordAuth":true,"listeningOnNetwork":["0.0.0.0:2222 sshd"]},
		"browsersAndNetwork":{"hostsEntries":["127.0.0.1 localhost","10.0.0.5 nas"]}}`,
}

// The console page's own rules, run with Node, must come to the same findings and fixes.
func TestPlanMatchesConsole(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node")
	}
	page, err := os.ReadFile("web/console.html")
	if err != nil {
		t.Fatal(err)
	}
	_, js, ok1 := strings.Cut(string(page), "const SEARCH_OK")
	js, _, ok2 := strings.Cut(js, "// ---- AI assistant")
	if !ok1 || !ok2 {
		t.Fatal("the console's Quick plan has moved; update the markers in this test")
	}
	js = "const SEARCH_OK" + js + `
const cases = JSON.parse(require("fs").readFileSync(0, "utf8")), out = {};
for (const [k, s] of Object.entries(cases)) { const q = quickPlanLinux(JSON.parse(s));
  out[k] = { health: q.health, findings: q.findings.map(f => f.severity + ": " + f.title), manual: q.manual.map(m => m.title),
    fixes: q.proposals.map(p => [p.action, JSON.stringify(p.params), p.risk, p.askCustomer].join(" ")) }; }
console.log(JSON.stringify(out));`
	f := filepath.Join(t.TempDir(), "plan.js")
	if err := os.WriteFile(f, []byte(js), 0600); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(planCases)
	cmd := exec.Command(node, f)
	cmd.Stdin, cmd.Stderr = strings.NewReader(string(in)), os.Stderr
	b, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	type digest struct {
		Health                  string
		Findings, Manual, Fixes []string
	}
	var want map[string]digest
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for name, scan := range planCases {
		_, q, err := makePlan(json.RawMessage(scan))
		if err != nil {
			t.Fatal(name, err)
		}
		got := digest{q.Health, []string{}, []string{}, []string{}}
		for _, f := range q.Findings {
			got.Findings = append(got.Findings, f.Severity+": "+f.Title)
		}
		for _, m := range q.Manual {
			got.Manual = append(got.Manual, m.Title)
		}
		for _, f := range q.Fixes {
			p, _ := json.Marshal(f.Params)
			got.Fixes = append(got.Fixes, strings.Join([]string{f.Action, string(p), f.Risk, map[bool]string{true: "true", false: "false"}[f.AskFirst]}, " "))
		}
		if !reflect.DeepEqual(got, want[name]) {
			t.Errorf("%s:\n command line %+v\n console      %+v", name, got, want[name])
		}
	}
}

// Every fix the plan can suggest must be accepted by the catalog.
func TestPlanFixesAreValid(t *testing.T) {
	for name, scan := range planCases {
		_, q, _ := makePlan(json.RawMessage(scan))
		for _, f := range q.Fixes {
			act, in := findAction(f.Action), map[string]any{}
			for k, v := range f.Params {
				in[k] = v
			}
			if act == nil {
				t.Errorf("%s: %s isn't in the catalog", name, f.Action)
			} else if _, err := ValidateParams(act, in); err != nil {
				t.Errorf("%s: %s: %v", name, f.Action, err)
			}
		}
	}
}

func TestPickFixes(t *testing.T) {
	fixes := []planFix{{Action: "a"}, {Action: "b", Done: true}, {Action: "c", AskFirst: true}, {Action: "d"}}
	for in, want := range map[string][]int{"all": {0, 3}, "4 1": {0, 3}, "1,3": {0, 2}, "all 3": {0, 2, 3}, "2 2": {1}, "": nil} {
		if got, err := pickFixes([]string{in}, fixes); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v %v, want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "5", "-1", "1 x"} {
		if got, err := pickFixes([]string{in}, fixes); err == nil {
			t.Errorf("%q was accepted: %v", in, got)
		}
	}
}

func TestPlainDropsTerminalCodes(t *testing.T) {
	if got := plain("a\x1b]0;x\x07b\u009bc\rd\ne"); got != "a]0;xbcd\ne" {
		t.Errorf("got %q", got)
	}
}

// A change runs away from the terminal, so Ctrl+C and a dropped connection can't reach it.
func TestDetachedCommandHasOwnSession(t *testing.T) {
	streamDetached = true
	defer func() { streamDetached = false }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var got string
	if err := stream(ctx, func(l string) { got = l }, nil, "sh", "-c", `set -- $(cat /proc/self/stat); [ "$6" != "$(cut -d" " -f6 /proc/`+itoa(os.Getpid())+`/stat)" ] && echo own`); err != nil || got != "own" {
		t.Errorf("not in its own session: %q %v", got, err)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
