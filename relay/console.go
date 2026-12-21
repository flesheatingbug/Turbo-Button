package main

// Desktop-console support on the relay.
//
// The technician opens /console on their own relay (behind the relay's password+TOTP login). To
// connect to a PC remotely they type the 6-digit code shown on that PC's screen. The agent has
// registered that code with the relay as a blob = AES-GCM(token) under a key derived from the code
// itself (PBKDF2). The relay stores only sha256(code) → blob, so it never learns the code and can't
// read the token: it stays a blind relay. The browser fetches the blob, derives the same key from
// the typed code, and decrypts it to the session token. From then on /api/* calls are sealed with
// the token (end-to-end) and forwarded to the PC through /console/send, exactly like the phone.

import (
	"net/http"
	"time"
)

type codeEntry struct {
	blob string
	exp  time.Time
}

const codeTTL = 15 * time.Minute

// staticBytes serves a fixed asset (PWA manifest, service worker, icons).
func staticBytes(ctype string, body []byte, extra map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", ctype)
		for k, v := range extra {
			w.Header().Set(k, v)
		}
		w.Write(body)
	}
}

func (r *Relay) serveConsole(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// worker-src lets the page register /console-sw.js, so the installed app has its offline shell (some browsers also need it to install).
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:; connect-src 'self' https://api.anthropic.com https://generativelanguage.googleapis.com https://openrouter.ai https://api.openai.com http://localhost:11434; worker-src 'self'; frame-ancestors 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Write(consoleHTML)
}

// consoleGate requires the relay web login, plus the X-Turbo header on writes (CSRF guard).
func (r *Relay) consoleGate(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if !r.loggedIn(req) {
			fail(w, 401, "sign in to the relay first, then open the console")
			return
		}
		if req.Method == "POST" && req.Header.Get("X-Turbo") != "1" {
			fail(w, 403, "missing header")
			return
		}
		h(w, req)
	}
}

// agentCode: a connected agent registers (or refreshes) its 6-digit code. We only ever see
// sha256(code) and the sealed blob.
func (r *Relay) agentCode(w http.ResponseWriter, req *http.Request) {
	var in struct{ H, Blob string }
	if readJSON(req, &in, maxBlob) != nil || len(in.H) != 64 || in.Blob == "" || len(in.Blob) > 4096 {
		fail(w, 400, "bad request")
		return
	}
	r.mu.Lock()
	if len(r.codes) >= 2000 {
		for k, e := range r.codes { // make room by dropping something expired
			if time.Now().After(e.exp) {
				delete(r.codes, k)
			}
		}
	}
	r.codes[in.H] = codeEntry{blob: in.Blob, exp: time.Now().Add(codeTTL)}
	r.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "ttlMin": int(codeTTL.Minutes())})
}

// consoleCode hands back the sealed blob for a code hash. The browser turns it into the token.
// Not single-use (so a dropped console can reconnect while the code is live); IP rate-limited.
func (r *Relay) consoleCode(w http.ResponseWriter, req *http.Request) {
	h := req.PathValue("h")
	ip := r.clientIP(req)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tooMany(ip) {
		fail(w, 429, "too many attempts, wait 15 minutes")
		return
	}
	e, ok := r.codes[h]
	if !ok || time.Now().After(e.exp) {
		r.failed(ip)
		fail(w, 404, "that code is wrong or has expired — check the 6 digits on the PC's screen")
		return
	}
	writeJSON(w, 200, map[string]string{"blob": e.blob})
}

// consoleSend forwards a sealed /api/* request to the PC and returns its sealed reply — the same
// blind bridge as phoneSend, but authenticated by the relay web session instead of a phone token.
func (r *Relay) consoleSend(w http.ResponseWriter, req *http.Request) {
	var in relayMsg
	if readJSON(req, &in, maxBlob) != nil || in.Blob == "" {
		fail(w, 400, "bad request")
		return
	}
	id := req.PathValue("id")
	r.mu.Lock()
	a := r.agents[id]
	if a == nil {
		r.mu.Unlock()
		fail(w, 404, "that PC isn't connected to the relay")
		return
	}
	rid := randHex(8)
	ch := make(chan string, 1)
	a.pending[rid] = ch
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(a.pending, rid); r.mu.Unlock() }()
	select {
	case a.inbox <- relayMsg{RID: rid, Blob: in.Blob}:
	default:
		fail(w, 503, "the PC is busy, try again")
		return
	}
	select {
	case reply := <-ch:
		writeJSON(w, 200, relayMsg{RID: rid, Blob: reply})
	case <-time.After(replyTimeout):
		fail(w, 504, "the PC didn't answer in time")
	case <-req.Context().Done():
	}
}
