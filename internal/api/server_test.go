package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaixin88/qidianpansou/internal/config"
	"github.com/kaixin88/qidianpansou/internal/store"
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
		mux:           http.NewServeMux(),
	}
	s.routes()
	return s, st
}

func TestConsoleFailsClosedAndRequiresLogin(t *testing.T) {
	s, st := newAuthTestServer(t)
	s.SetRequireAdminPassword(true)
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
	if res := login(""); res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty password login must fail before setup, got %d", res.StatusCode)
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

	// The fnOS policy cannot be disabled.
	delReq := httptest.NewRequest("DELETE", "http://nas.local:8520/api/console/admin-password", nil)
	delReq.Host = "nas.local:8520"
	delReq.Header.Set("Origin", "http://nas.local:8520")
	delReq.AddCookie(session)
	rr = httptest.NewRecorder()
	s.requireConsole(s.handleSetAdminPassword)(rr, delReq)
	if rr.Code != http.StatusForbidden || !st.HasAdminPassword() {
		t.Fatalf("fnOS password must not be removable: code=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestFnOSFirstRunSetupFlow(t *testing.T) {
	s, st := newAuthTestServer(t)
	s.SetRequireAdminPassword(true)
	if _, err := st.EnsureDefaultAPIKey("ag_test_fnosis_key_1234567890"); err != nil {
		t.Fatalf("seed api key: %v", err)
	}
	h := s.Handler()

	// Fresh fnOS install: console locked, setup required, no API key exposed.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "http://nas.local:8520/api/auth/status", nil))
	if rr.Code != http.StatusOK ||
		!strings.Contains(rr.Body.String(), `"admin_password_enabled":true`) ||
		!strings.Contains(rr.Body.String(), `"authenticated":false`) ||
		!strings.Contains(rr.Body.String(), `"setup_required":true`) ||
		strings.Contains(rr.Body.String(), "ag_test_fnosis_key") {
		t.Fatalf("unexpected fresh fnOS auth status: code=%d body=%s", rr.Code, rr.Body.String())
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil))
	if rr.Code != http.StatusUnauthorized || strings.Contains(rr.Body.String(), "ag_test_fnosis_key") {
		t.Fatalf("unauthenticated fnOS api-keys must be blocked: code=%d body=%s", rr.Code, rr.Body.String())
	}
	for _, path := range []string{"/api/console/settings", "/api/console/ai-toggle", "/api/console/sources-config", "/api/console/subscriptions/links"} {
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", "http://nas.local:8520"+path, nil))
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated fnOS %s must be blocked: code=%d body=%s", path, rr.Code, rr.Body.String())
		}
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("POST", "http://nas.local:8520/api/console/settings", strings.NewReader(`{"ai_enabled":true}`)))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated fnOS settings write must be blocked: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Login before setup is rejected with a clear setup hint.
	loginBefore := httptest.NewRequest("POST", "http://nas.local:8520/api/auth/login", strings.NewReader(`{"password":"123456"}`))
	loginBefore.Host = "nas.local:8520"
	loginBefore.RemoteAddr = "192.0.2.31:1234"
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, loginBefore)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"setup_required":true`) {
		t.Fatalf("login before setup must be rejected: code=%d body=%s", rr.Code, rr.Body.String())
	}

	setup := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://nas.local:8520/api/auth/setup", strings.NewReader(body))
		req.Host = "nas.local:8520"
		req.RemoteAddr = "192.0.2.32:1234"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	for _, weak := range []string{`{"password":"123456"}`, `{"password":"abcdefgh"}`, `{"password":"12345678"}`, `{"password":"Ab1"}`} {
		rr = setup(weak)
		if rr.Code != http.StatusBadRequest || st.HasAdminPassword() {
			t.Fatalf("weak password must be rejected (%s): code=%d body=%s", weak, rr.Code, rr.Body.String())
		}
	}
	rr = setup(`{"password":"StrongPass123","confirm":"Different123"}`)
	if rr.Code != http.StatusBadRequest || st.HasAdminPassword() {
		t.Fatalf("mismatched confirm must be rejected: code=%d body=%s", rr.Code, rr.Body.String())
	}

	rr = setup(`{"password":"StrongPass123","confirm":"StrongPass123"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"authenticated":true`) {
		t.Fatalf("valid first-run setup failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	if !st.HasAdminPassword() || !st.VerifyAdminPassword("StrongPass123") || !st.AdminPasswordEnabled() {
		t.Fatal("first-run setup must persist and enable the chosen password")
	}
	var setupCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookieName {
			setupCookie = c
		}
	}
	if setupCookie == nil {
		t.Fatal("first-run setup must sign the user in")
	}

	// Setup is one-time only.
	rr = setup(`{"password":"AnotherPass456","confirm":"AnotherPass456"}`)
	if rr.Code != http.StatusBadRequest || !st.VerifyAdminPassword("StrongPass123") {
		t.Fatalf("completed setup must not be repeatable: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Authenticated console can read the full API key; unauthenticated stays blocked.
	authed := httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil)
	authed.AddCookie(setupCookie)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, authed)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ag_test_fnosis_key_1234567890") {
		t.Fatalf("authenticated api-keys failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "http://nas.local:8520/api/console/api-keys", nil))
	if rr.Code != http.StatusUnauthorized || strings.Contains(rr.Body.String(), "ag_test_fnosis_key") {
		t.Fatalf("unauthenticated api-keys after setup must stay blocked: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Changing the password later also enforces the strong rule on fnOS.
	weakChange := httptest.NewRequest("POST", "http://nas.local:8520/api/console/admin-password", strings.NewReader(`{"password":"123456"}`))
	weakChange.Host = "nas.local:8520"
	weakChange.Header.Set("Origin", "http://nas.local:8520")
	weakChange.AddCookie(setupCookie)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, weakChange)
	if rr.Code != http.StatusBadRequest || !st.VerifyAdminPassword("StrongPass123") {
		t.Fatalf("weak password change must be rejected on fnOS: code=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestConsolePasswordlessOnNonFnOSAndOptionalPassword(t *testing.T) {
	s, st := newAuthTestServer(t)
	if _, err := st.EnsureDefaultAPIKey("ag_test_passwordless_key_123456"); err != nil {
		t.Fatalf("seed api key: %v", err)
	}

	// Fresh non-fnOS deployment: no password, console is open, status reports it.
	rec := httptest.NewRecorder()
	s.handleAuthStatus(rec, httptest.NewRequest("GET", "http://nas.local:8080/api/auth/status", nil))
	if !strings.Contains(rec.Body.String(), `"admin_password_enabled":false`) ||
		!strings.Contains(rec.Body.String(), `"authenticated":true`) ||
		!strings.Contains(rec.Body.String(), `"password_forced":false`) {
		t.Fatalf("passwordless auth status mismatch: %s", rec.Body.String())
	}
	guard := s.requireConsole(s.handleAPIKeys)
	rr := httptest.NewRecorder()
	guard(rr, httptest.NewRequest("GET", "http://nas.local:8080/api/console/api-keys", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ag_test_passwordless_key_123456") {
		t.Fatalf("passwordless console should be readable: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// AI switch defaults to off and can be toggled from the passwordless console.
	aiGuard := s.requireConsole(s.handleAIToggle)
	rr = httptest.NewRecorder()
	aiGuard(rr, httptest.NewRequest("GET", "http://nas.local:8080/api/console/ai-toggle", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ai_enabled":false`) {
		t.Fatalf("AI switch must default to off: code=%d body=%s", rr.Code, rr.Body.String())
	}
	toggleReq := httptest.NewRequest("POST", "http://nas.local:8080/api/console/ai-toggle", strings.NewReader(`{"enabled":true}`))
	toggleReq.Host = "nas.local:8080"
	rr = httptest.NewRecorder()
	aiGuard(rr, toggleReq)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ai_enabled":true`) {
		t.Fatalf("AI toggle on failed: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Enabling an optional password locks the console until login.
	pwReq := httptest.NewRequest("POST", "http://nas.local:8080/api/console/admin-password", strings.NewReader(`{"password":"secret123"}`))
	pwReq.Host = "nas.local:8080"
	rr = httptest.NewRecorder()
	s.requireConsole(s.handleSetAdminPassword)(rr, pwReq)
	if rr.Code != http.StatusOK || !st.HasAdminPassword() {
		t.Fatalf("enable optional password failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = httptest.NewRecorder()
	guard(rr, httptest.NewRequest("GET", "http://nas.local:8080/api/console/api-keys", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("console must lock after password enabled, got %d", rr.Code)
	}
	loginReq := httptest.NewRequest("POST", "http://nas.local:8080/api/auth/login", strings.NewReader(`{"password":"secret123"}`))
	loginReq.Host = "nas.local:8080"
	loginReq.RemoteAddr = "192.0.2.20:1234"
	rr = httptest.NewRecorder()
	s.handleAuthLogin(rr, loginReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("login after optional password failed: %d %s", rr.Code, rr.Body.String())
	}
	var session *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookieName {
			session = c
		}
	}
	if session == nil {
		t.Fatal("optional password login did not set session cookie")
	}

	// Non-fnOS owner can turn the password back off; console becomes open again.
	delReq := httptest.NewRequest("DELETE", "http://nas.local:8080/api/console/admin-password", nil)
	delReq.Host = "nas.local:8080"
	delReq.Header.Set("Origin", "http://nas.local:8080")
	delReq.AddCookie(session)
	rr = httptest.NewRecorder()
	s.requireConsole(s.handleSetAdminPassword)(rr, delReq)
	if rr.Code != http.StatusOK || st.HasAdminPassword() {
		t.Fatalf("disable optional password failed: code=%d body=%s has=%v", rr.Code, rr.Body.String(), st.HasAdminPassword())
	}
	rr = httptest.NewRecorder()
	guard(rr, httptest.NewRequest("GET", "http://nas.local:8080/api/console/api-keys", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("console should be passwordless again, got %d", rr.Code)
	}
}

func TestDesktopCORSIsRestrictedAndPasswordlessFlow(t *testing.T) {
	s, st := newAuthTestServer(t)
	s.EnableDesktopAuth()
	if _, err := st.EnsureDefaultAPIKey("ag_test_desktop_key_1234567890"); err != nil {
		t.Fatalf("seed api key: %v", err)
	}
	h := s.Handler()

	// Wails WebView origin is echoed (never wildcard); foreign origins are blocked.
	opt := httptest.NewRequest("OPTIONS", "http://127.0.0.1:8520/api/console/api-keys", nil)
	opt.Header.Set("Origin", "http://wails.localhost")
	opt.Header.Set("Access-Control-Request-Method", "GET")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, opt)
	if rr.Code != http.StatusNoContent || rr.Header().Get("Access-Control-Allow-Origin") != "http://wails.localhost" {
		t.Fatalf("allowed Wails preflight failed: code=%d hdr=%q", rr.Code, rr.Header().Get("Access-Control-Allow-Origin"))
	}
	badOpt := httptest.NewRequest("OPTIONS", "http://127.0.0.1:8520/api/console/api-keys", nil)
	badOpt.Header.Set("Origin", "http://evil.example")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, badOpt)
	if rr.Code != http.StatusForbidden || rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("foreign preflight must be rejected: code=%d hdr=%q", rr.Code, rr.Header().Get("Access-Control-Allow-Origin"))
	}

	// Foreign site cannot read or mutate the passwordless desktop console.
	getEvil := httptest.NewRequest("GET", "http://127.0.0.1:8520/api/console/api-keys", nil)
	getEvil.Header.Set("Origin", "http://evil.example")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, getEvil)
	if rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("foreign GET must not receive CORS permission")
	}
	postEvil := httptest.NewRequest("POST", "http://127.0.0.1:8520/api/console/ai-toggle", strings.NewReader(`{"enabled":true}`))
	postEvil.Header.Set("Origin", "http://evil.example")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, postEvil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("foreign console POST must be rejected, got %d", rr.Code)
	}
	postWails := httptest.NewRequest("POST", "http://127.0.0.1:8520/api/console/ai-toggle", strings.NewReader(`{"enabled":true}`))
	postWails.Header.Set("Origin", "http://wails.localhost")
	postWails.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, postWails)
	if rr.Code != http.StatusOK || rr.Header().Get("Access-Control-Allow-Origin") != "http://wails.localhost" {
		t.Fatalf("Wails console POST failed: code=%d body=%s hdr=%q", rr.Code, rr.Body.String(), rr.Header().Get("Access-Control-Allow-Origin"))
	}

	// Skipping a password works; enabling one returns a desktop_token that the
	// WebView can send back via header.
	pwReq := httptest.NewRequest("POST", "http://127.0.0.1:8520/api/console/admin-password", strings.NewReader(`{"password":"desk-secret"}`))
	pwReq.Header.Set("Origin", "http://wails.localhost")
	pwReq.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, pwReq)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"desktop_token"`) {
		t.Fatalf("desktop enable password failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	var setResp struct {
		DesktopToken string `json:"desktop_token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &setResp)
	if setResp.DesktopToken == "" {
		t.Fatal("desktop enable password must return desktop_token")
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "http://127.0.0.1:8520/api/console/api-keys", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("desktop console should require session after enabling password, got %d", rr.Code)
	}
	authed := httptest.NewRequest("GET", "http://127.0.0.1:8520/api/console/api-keys", nil)
	authed.Header.Set("X-Qidian-Desktop-Session", setResp.DesktopToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, authed)
	if rr.Code != http.StatusOK {
		t.Fatalf("desktop header token rejected: %d %s", rr.Code, rr.Body.String())
	}
	delReq := httptest.NewRequest("DELETE", "http://127.0.0.1:8520/api/console/admin-password", nil)
	delReq.Header.Set("Origin", "wails://wails")
	delReq.Header.Set("X-Qidian-Desktop-Session", setResp.DesktopToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, delReq)
	if rr.Code != http.StatusOK || st.HasAdminPassword() {
		t.Fatalf("desktop disable password failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestMCPFeatureSwitchAndProtocol(t *testing.T) {
	s, st := newAuthTestServer(t)
	if _, err := st.EnsureDefaultAPIKey("ag_test_mcp_key_1234567890"); err != nil {
		t.Fatalf("seed api key: %v", err)
	}
	h := s.Handler()
	callMCP := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8520/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("X-API-Key", "ag_test_mcp_key_1234567890")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Default off: MCP refuses even with a valid API key.
	rr := callMCP(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"ai_disabled":true`) {
		t.Fatalf("MCP must be off by default: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Missing API key still fails before the feature switch.
	noKey := httptest.NewRequest("POST", "http://127.0.0.1:8520/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, noKey)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("MCP without API key must be 401, got %d", rr.Code)
	}

	// Enable AI via console toggle (passwordless server).
	aiGuard := s.requireConsole(s.handleAIToggle)
	rr = httptest.NewRecorder()
	aiGuard(rr, httptest.NewRequest("POST", "http://nas.local:8520/api/console/ai-toggle", strings.NewReader(`{"enabled":true}`)))
	if rr.Code != http.StatusOK {
		t.Fatalf("enable AI failed: code=%d body=%s", rr.Code, rr.Body.String())
	}

	rr = callMCP(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"protocolVersion":"2025-03-26"`) || !strings.Contains(rr.Body.String(), `"tools"`) {
		t.Fatalf("initialize failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	// Notifications must return 202 with no JSON-RPC body.
	rr = callMCP(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if rr.Code != http.StatusAccepted || strings.TrimSpace(rr.Body.String()) != "" {
		t.Fatalf("notifications/initialized should be 202 empty: code=%d body=%q", rr.Code, rr.Body.String())
	}
	rr = callMCP(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"result":{}`) {
		t.Fatalf("ping failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = callMCP(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"search_resources"`) || !strings.Contains(rr.Body.String(), `"verify_links"`) {
		t.Fatalf("tools/list failed: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Turning the switch off closes MCP again.
	rr = httptest.NewRecorder()
	aiGuard(rr, httptest.NewRequest("POST", "http://nas.local:8520/api/console/ai-toggle", strings.NewReader(`{"enabled":false}`)))
	if rr.Code != http.StatusOK {
		t.Fatalf("disable AI failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	rr = callMCP(`{"jsonrpc":"2.0","id":4,"method":"ping"}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("MCP should be disabled again, got %d", rr.Code)
	}
}

func TestAdminPasswordToggleUsesDefaultAndKeepsHash(t *testing.T) {
	s, st := newAuthTestServer(t)
	handler := s.requireConsole(s.handleSetAdminPassword)

	req := httptest.NewRequest("PATCH", "http://nas.local:8080/api/console/admin-password", strings.NewReader(`{"enabled":true}`))
	req.Host = "nas.local:8080"
	rr := httptest.NewRecorder()
	handler(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"admin_password_enabled":true`) {
		t.Fatalf("enable toggle failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	if !st.AdminPasswordEnabled() || !st.HasAdminPassword() || !st.VerifyAdminPassword("123456") {
		t.Fatal("enabling without a custom password must activate the default 123456")
	}
	var session *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookieName {
			session = c
		}
	}
	if session == nil {
		t.Fatal("enable toggle must sign the owner in")
	}

	req = httptest.NewRequest("PATCH", "http://nas.local:8080/api/console/admin-password", strings.NewReader(`{"enabled":false}`))
	req.Host = "nas.local:8080"
	req.AddCookie(session)
	rr = httptest.NewRecorder()
	handler(rr, req)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"admin_password_enabled":true`) {
		t.Fatalf("disable toggle failed: code=%d body=%s", rr.Code, rr.Body.String())
	}
	if st.AdminPasswordEnabled() {
		t.Fatal("toggle off must disable protection")
	}
	if !st.HasAdminPassword() || !st.VerifyAdminPassword("123456") {
		t.Fatal("toggle off must keep the stored password for re-enabling")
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
	if err := st.SetAdminPasswordEnabled(true); err != nil {
		t.Fatalf("enable admin password: %v", err)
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
	if err := netStore.SetAdminPasswordEnabled(true); err != nil {
		t.Fatalf("enable net admin password: %v", err)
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

func TestFixedEditionDisablesUpdateAndCloudCatalogEndpoints(t *testing.T) {
	s, _ := newAuthTestServer(t)
	s.SetFixedEdition(true)
	h := s.Handler()
	for _, path := range []string{
		"/api/console/update",
		"/api/console/update/check",
		"/api/console/update/apply",
		"/api/console/sources-config",
		"/api/console/sources-config/sync",
	} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8520"+path, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("fixed edition %s must return 404, got %d body=%s", path, rr.Code, rr.Body.String())
		}
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8520/api/auth/status", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"fixed":true`) {
		t.Fatalf("auth status should report fixed edition: code=%d body=%s", rr.Code, rr.Body.String())
	}
}
