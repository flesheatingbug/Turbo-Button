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
