package main

import (
	"net/http/httptest"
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
