package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"juhe-pan-search/internal/config"
	"juhe-pan-search/internal/store"
)

func TestSameOrigin(t *testing.T) {
	mk := func(method, host, origin string) *http.Request {
		r := httptest.NewRequest(method, "http://nas.local:8080/api/console/settings", nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return r
	}
	cases := []struct {
		name string
		req  *http.Request
		want bool
	}{
		{"no origin header", mk("POST", "nas.local:8080", ""), true},
		{"same host", mk("POST", "nas.local:8080", "http://nas.local:8080"), true},
		{"same host different case", mk("POST", "nas.local:8080", "http://NAS.local:8080"), true},
		{"foreign site", mk("POST", "nas.local:8080", "http://evil.example"), false},
		{"foreign port", mk("POST", "nas.local:8080", "http://nas.local:9999"), false},
		{"malformed origin", mk("POST", "nas.local:8080", "::bad"), false},
	}
	for _, c := range cases {
		if got := sameOrigin(c.req); got != c.want {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestConsolePathIsolation(t *testing.T) {
	if !isConsolePath("/api/console/api-keys") || !isConsolePath("/api/auth/login") {
		t.Fatalf("console and auth paths must be isolated")
	}
	if isConsolePath("/api/v1/search") || isConsolePath("/mcp") || isConsolePath("/") {
		t.Fatalf("public API paths must not be isolated")
	}
}

func TestDecodeJSONBodyCapsSize(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("a", 2<<20)))
	var v map[string]any
	if err := decodeJSONBody(w, r, &v); err == nil {
		t.Fatalf("expected oversized body to be rejected")
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/", bytes.NewReader([]byte(`{"a":1} {"b":2}`)))
	if err := decodeJSONBody(w, r, &v); err == nil {
		t.Fatalf("expected trailing data to be rejected")
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/", bytes.NewReader([]byte(`{"a":1}`)))
	if err := decodeJSONBody(w, r, &v); err != nil {
		t.Fatalf("valid body rejected: %v", err)
	}
}

func TestClientIPTrustsForwardedHeaderOnlyWhenEnabled(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.9:1234"
	r.Header.Set("X-Forwarded-For", "203.0.113.5, 10.0.0.1")
	if got := clientIP(r, false); got != "10.0.0.9" {
		t.Fatalf("untrusted proxy must use remote addr, got %q", got)
	}
	if got := clientIP(r, true); got != "203.0.113.5" {
		t.Fatalf("trusted proxy must use forwarded addr, got %q", got)
	}
	r.RemoteAddr = "[::1]:80"
	if got := clientIP(r, false); got != "::1" {
		t.Fatalf("ipv6 loopback should be normalised, got %q", got)
	}
}

func newAuthTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := &Server{
		cfg:           config.Config{DataDir: dir},
		store:         st,
		sessionSecret: "test-secret",
		rateMap:       make(map[string]*ipWindow),
	}
	return s, st
}

func TestConsoleFailsClosedAndRequiresLogin(t *testing.T) {
	s, st := newAuthTestServer(t)
	if _, err := st.EnsureDefaultAPIKey("ag_test_full_key_1234567890"); err != nil {
		t.Fatalf("seed api key: %v", err)
	}

	// Without any admin password hash the console must stay locked (fail closed).
	called := false
	guard := s.requireConsole(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	guard(rec, httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil))
	if rec.Code != http.StatusUnauthorized || called {
		t.Fatalf("console without password hash: code=%d called=%v", rec.Code, called)
	}
	if strings.Contains(rec.Body.String(), "ag_test_full_key") {
		t.Fatal("unauthorized response must not leak api keys")
	}

	rec = httptest.NewRecorder()
	s.handleAuthStatus(rec, httptest.NewRequest("GET", "http://nas.local:8520/api/auth/status", nil))
	if !strings.Contains(rec.Body.String(), `"admin_password_enabled":true`) || !strings.Contains(rec.Body.String(), `"authenticated":false`) {
		t.Fatalf("auth status must report protection enabled and unauthenticated: %s", rec.Body.String())
	}

	// Passwordless login attempts must fail.
	login := func(pw string) *http.Response {
		body, _ := json.Marshal(map[string]string{"password": pw})
		req := httptest.NewRequest("POST", "http://nas.local:8520/api/auth/login", bytes.NewReader(body))
		req.Host = "nas.local:8520"
		req.RemoteAddr = "192.0.2.10:1234"
		rr := httptest.NewRecorder()
		s.handleAuthLogin(rr, req)
		return rr.Result()
	}
	if res := login(""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("empty password login must fail, got %d", res.StatusCode)
	}

	initial, created, err := st.EnsureAdminPassword(s.cfg.DataDir)
	if err != nil || !created {
		t.Fatalf("ensure admin password: %v created=%v", err, created)
	}
	if res := login("wrong-password"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password must fail, got %d", res.StatusCode)
	}
	res := login(initial)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("initial password login failed: %d", res.StatusCode)
	}
	var session *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == sessionCookieName {
			session = c
		}
	}
	if session == nil {
		t.Fatal("login did not set session cookie")
	}

	// Unauthenticated API key listing stays blocked and leaks nothing.
	keysHandler := s.requireConsole(s.handleAPIKeys)
	rr := httptest.NewRecorder()
	keysHandler(rr, httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil))
	if rr.Code != http.StatusUnauthorized || strings.Contains(rr.Body.String(), "ag_test_full_key") {
		t.Fatalf("unauthenticated api-keys: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Authenticated session can read API keys.
	req := httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil)
	req.AddCookie(session)
	rr = httptest.NewRecorder()
	keysHandler(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ag_test_full_key_1234567890") {
		t.Fatalf("authenticated api-keys: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Changing the admin password to an empty value (trying to disable it) must be rejected.
	pwReq := httptest.NewRequest("POST", "http://nas.local:8520/api/console/admin-password", strings.NewReader(`{"password":""}`))
	pwReq.Host = "nas.local:8520"
	pwReq.Header.Set("Origin", "http://nas.local:8520")
	pwReq.AddCookie(session)
	rr = httptest.NewRecorder()
	s.requireConsole(s.handleSetAdminPassword)(rr, pwReq)
	if rr.Code != http.StatusBadRequest || !st.HasAdminPassword() {
		t.Fatalf("empty password change must be rejected: code=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestDesktopSessionHeaderOnlyWhenEnabled(t *testing.T) {
	// Desktop-enabled server: login returns a token that authenticates console
	// requests via the dedicated header, even without cookies or same-origin Origin.
	s, st := newAuthTestServer(t)
	s.EnableDesktopAuth()
	initial, _, err := st.EnsureAdminPassword(s.cfg.DataDir)
	if err != nil {
		t.Fatalf("ensure admin password: %v", err)
	}
	body, _ := json.Marshal(map[string]string{"password": initial})
	req := httptest.NewRequest("POST", "http://127.0.0.1:43210/api/auth/login", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleAuthLogin(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("desktop login failed: %d %s", rr.Code, rr.Body.String())
	}
	var loginResp struct {
		DesktopToken string `json:"desktop_token"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &loginResp); err != nil || loginResp.DesktopToken == "" {
		t.Fatalf("desktop login must return desktop_token: %s", rr.Body.String())
	}

	called := false
	guard := s.requireConsole(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	req = httptest.NewRequest("POST", "http://127.0.0.1:43210/api/console/admin-password", strings.NewReader(`{"password":"new-password-123"}`))
	req.Host = "127.0.0.1:43210"
	req.Header.Set("Origin", "http://wails.localhost")
	req.Header.Set(desktopSessionHeader, loginResp.DesktopToken)
	rr = httptest.NewRecorder()
	guard(rr, req)
	if rr.Code != http.StatusOK || !called {
		t.Fatalf("desktop header token must authenticate cross-origin console POST: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// A normal network server must never accept the desktop header token.
	netSrv, netStore := newAuthTestServer(t)
	if _, _, err := netStore.EnsureAdminPassword(netSrv.cfg.DataDir); err != nil {
		t.Fatalf("ensure net password: %v", err)
	}
	netToken := netSrv.signSession(netStore.AdminPasswordHash())
	req = httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil)
	req.Header.Set(desktopSessionHeader, netToken)
	rr = httptest.NewRecorder()
	netSrv.requireConsole(netSrv.handleAPIKeys)(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("network server must ignore desktop header token, got %d", rr.Code)
	}
}
