package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The console registers /console-sw.js; without worker-src the browser falls back to script-src,
// which has no 'self', and blocks it.
func TestConsoleAllowsItsServiceWorker(t *testing.T) {
	w := httptest.NewRecorder()
	(&Relay{}).serveConsole(w, httptest.NewRequest("GET", "/console", nil))
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "worker-src 'self'") {
		t.Fatalf("console CSP blocks its service worker: %s", csp)
	}
}

// The console calls the AI provider straight from the browser. With connect-src 'self' alone the
// browser blocks every one of them, the free ones included.
func TestConsoleMayCallAIProviders(t *testing.T) {
	w := httptest.NewRecorder()
	(&Relay{}).serveConsole(w, httptest.NewRequest("GET", "/console", nil))
	csp := w.Header().Get("Content-Security-Policy")
	for _, base := range []string{"https://api.anthropic.com", "https://generativelanguage.googleapis.com", "https://openrouter.ai", "https://api.openai.com"} {
		if !strings.Contains(csp, base) {
			t.Errorf("console CSP blocks %s", base)
		}
		if !strings.Contains(string(consoleHTML), base) {
			t.Errorf("%s is no longer in the console; drop it from the CSP", base)
		}
	}
}

// go:embed can't reach outside this folder, so the relay carries its own copy of the PC's console.
// Without this check the copy falls behind and new screens are missing when a PC is opened through
// the relay. Fix a failure with: cp agent/web/console* relay/web/
func TestConsoleMatchesTheAgents(t *testing.T) {
	files, err := filepath.Glob("../agent/web/console*")
	if err != nil || len(files) == 0 {
		t.Fatalf("no console files in ../agent/web (%v)", err)
	}
	for _, f := range files {
		want, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join("web", filepath.Base(f)))
		if err != nil {
			t.Error(err)
		} else if !bytes.Equal(got, want) {
			t.Errorf("relay/web/%s differs from agent/web/%[1]s: copy it over", filepath.Base(f))
		}
	}
}
