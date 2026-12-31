package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kaixin88/qidianpansou/internal/aggregator"
	"github.com/kaixin88/qidianpansou/internal/appcatalog"
	"github.com/kaixin88/qidianpansou/internal/config"
	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
	"github.com/kaixin88/qidianpansou/internal/source/pan99"
	"github.com/kaixin88/qidianpansou/internal/source/pansou"
	"github.com/kaixin88/qidianpansou/internal/store"
	"github.com/kaixin88/qidianpansou/internal/subscription"
	"github.com/kaixin88/qidianpansou/internal/updater"
	"github.com/kaixin88/qidianpansou/internal/verifier"
	"github.com/kaixin88/qidianpansou/internal/version"
	"github.com/kaixin88/qidianpansou/internal/webui"
)

const sessionCookieName = "qidian_admin_session"

// desktopSessionHeader carries the signed admin session token in the desktop
// app. Desktop WebViews (especially macOS WKWebView custom schemes) do not
// reliably persist cookies, so the desktop build exchanges the login response
// token via this header. It is only honoured after EnableDesktopAuth is called
// by the in-process desktop entry point and is never used by the network server.
const desktopSessionHeader = "X-Qidian-Desktop-Session"

// Server serves REST API v1, SSE stream, OpenAPI, MCP, console endpoints, and embedded Web UI.
type Server struct {
	cfg           config.Config
	store         *store.Store
	pan99Eng      *pan99.Engine
	pansouEng     *pansou.Engine
	verifier      *verifier.Engine
	agg           *aggregator.Aggregator
	subs          *subscription.Manager
	catalogMgr    *appcatalog.Manager
	updaterSvc    *updater.Service
	sessionSecret string
	rateMu        sync.Mutex
	rateMap       map[string]*ipWindow
	setupMu       sync.Mutex
	mux           *http.ServeMux
	// ipv6Controller starts/stops the optional IPv6 listener when the
	// listen_ipv6 setting changes. nil means the listener is not managed here.
	ipv6Controller func(enabled bool) error
	// desktopAuth enables the desktop-only header session transport and the
	// cross-origin allowance needed when the WebView UI calls the loopback API.
	desktopAuth bool
	// requireAdminPassword is true only for the fnOS edition, where the console
	// must always be protected by an admin password (fail closed).
	requireAdminPassword bool
	// fixedEdition hides online catalog/update capabilities; fixed builds have
	// no cloud source sync and no in-app updater.
	fixedEdition bool
}

// SetRequireAdminPassword switches the console to the fnOS fail-closed policy.
// It must be called before serving requests.
func (s *Server) SetRequireAdminPassword(required bool) {
	s.requireAdminPassword = required
}

// SetCatalogManager wires the cloud search-source catalog manager.
func (s *Server) SetCatalogManager(m *appcatalog.Manager) { s.catalogMgr = m }

// SetUpdateService wires the update checker/upgrader used by console routes.
func (s *Server) SetUpdateService(u *updater.Service) { s.updaterSvc = u }

// SetFixedEdition marks this server as the offline fixed variant. Cloud
// catalog and updater endpoints are not available in that edition.
func (s *Server) SetFixedEdition(fixed bool) { s.fixedEdition = fixed }

// ConsolePasswordEnabled reports whether the console currently requires a
// password login (either a configured password or the fnOS forced policy).
func (s *Server) ConsolePasswordEnabled() bool {
	return s.store != nil && (s.store.AdminPasswordEnabled() || s.requireAdminPassword)
}

// EnableDesktopAuth switches console authentication to also accept the signed
// session token in X-Qidian-Desktop-Session and allows cross-origin requests
// from the desktop WebView. Must be called before serving requests.
func (s *Server) EnableDesktopAuth() {
	s.desktopAuth = true
}

// SetIPv6Controller registers the callback used to apply the listen_ipv6
// setting at runtime. It must be called before serving requests.
func (s *Server) SetIPv6Controller(fn func(enabled bool) error) {
	s.ipv6Controller = fn
}

type ipWindow struct {
	count int
	reset time.Time
}

// NewServer constructs the HTTP API + embedded Web UI server.
func NewServer(
	cfg config.Config,
	st *store.Store,
	pan99Eng *pan99.Engine,
	pansouEng *pansou.Engine,
	ver *verifier.Engine,
	agg *aggregator.Aggregator,
	subs *subscription.Manager,
) (*Server, error) {
	sec, err := st.GetOrCreateSessionSecret()
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:           cfg,
		store:         st,
		pan99Eng:      pan99Eng,
		pansouEng:     pansouEng,
		verifier:      ver,
		agg:           agg,
		subs:          subs,
		sessionSecret: sec,
		rateMap:       make(map[string]*ipWindow),
		mux:           http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

// Handler returns the root http.Handler wrapped with CORS.
func (s *Server) Handler() http.Handler {
	return s.corsMiddleware(s.mux)
}

func (s *Server) routes() {
	// --- Public / Auth status ---
	s.mux.HandleFunc("/api/v1/health", s.handleHealth)
	s.mux.HandleFunc("/openapi.json", s.handleOpenAPI)
	s.mux.HandleFunc("/api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("/api/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)

	// --- External API v1 & MCP (API Key strictly required) ---
	s.mux.HandleFunc("/api/v1/search", s.requireAPIKey(s.handleSearch))
	s.mux.HandleFunc("/api/v1/search/stream", s.requireAPIKey(s.handleSearchStream))
	s.mux.HandleFunc("/api/v1/items/", s.requireAPIKey(s.handleGetItem))
	s.mux.HandleFunc("/api/v1/verify", s.requireAPIKey(s.handleVerify))
	s.mux.HandleFunc("/api/v1/sources", s.requireAPIKey(s.handleV1Sources))
	s.mux.HandleFunc("/api/v1/subscriptions/links", s.requireAPIKey(s.handleLinkSubs))
	s.mux.HandleFunc("/api/v1/subscriptions/keywords", s.requireAPIKey(s.handleKeywordSubs))
	s.mux.HandleFunc("/api/v1/subscriptions/updates", s.requireAPIKey(s.handleSubUpdates))
	s.mux.HandleFunc("/mcp", s.requireAPIKey(s.handleMCP))

	// --- Web UI public read-only search (no login needed; same-origin only via CORS) ---
	s.mux.HandleFunc("/api/console/search", s.handleSearch)
	s.mux.HandleFunc("/api/console/search/stream", s.handleSearchStream)
	s.mux.HandleFunc("/api/console/items/", s.handleGetItem)
	s.mux.HandleFunc("/api/console/verify", s.handleVerify)
	s.mux.HandleFunc("/api/console/stats", s.requireConsole(s.handleStats))

	// --- Web UI Console API (session cookie required; admin password is always enabled) ---

	s.mux.HandleFunc("/api/console/plugins", s.requireConsole(s.handleConsolePlugins))
	s.mux.HandleFunc("/api/console/sources-config", s.requireConsole(s.handleSourcesConfig))
	s.mux.HandleFunc("/api/console/sources-config/sync", s.requireConsole(s.handleSourcesSync))
	s.mux.HandleFunc("/api/console/update", s.requireConsole(s.handleUpdateStatus))
	s.mux.HandleFunc("/api/console/update/check", s.requireConsole(s.handleUpdateCheck))
	s.mux.HandleFunc("/api/console/update/apply", s.requireConsole(s.handleUpdateApply))
	s.mux.HandleFunc("/api/console/settings", s.requireConsole(s.handleConsoleSettings))
	s.mux.HandleFunc("/api/console/admin-password", s.requireConsole(s.handleSetAdminPassword))
	s.mux.HandleFunc("/api/console/ai-toggle", s.requireConsole(s.handleAIToggle))

	s.mux.HandleFunc("/api/console/api-keys", s.requireConsole(s.handleAPIKeys))
	s.mux.HandleFunc("/api/console/api-keys/", s.requireConsole(s.handleAPIKeyByID))

	s.mux.HandleFunc("/api/console/subscriptions/links", s.requireConsole(s.handleLinkSubs))
	s.mux.HandleFunc("/api/console/subscriptions/links/", s.requireConsole(s.handleLinkSubByID))
	s.mux.HandleFunc("/api/console/subscriptions/keywords", s.requireConsole(s.handleKeywordSubs))
	s.mux.HandleFunc("/api/console/subscriptions/keywords/", s.requireConsole(s.handleKeywordSubByID))
	s.mux.HandleFunc("/api/console/subscriptions/updates", s.requireConsole(s.handleSubUpdates))
	s.mux.HandleFunc("/api/console/subscriptions/updates/", s.requireConsole(s.handleSubUpdateByID))

	// --- Embedded Vue 3 Web UI ---
	s.mux.Handle("/", webui.Handler())
}

// --- Middlewares ---

// isConsolePath marks endpoints that rely on ambient authority (the admin
// session cookie) rather than an explicit API key. They must never be
// readable from another origin.
func isConsolePath(p string) bool {
	return strings.HasPrefix(p, "/api/console/") || strings.HasPrefix(p, "/api/auth/")
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.desktopAuth {
			s.setDesktopCORSHeaders(w, r)
			if r.Method == http.MethodOptions {
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				if origin != "" && !isDesktopWebViewOrigin(origin) {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodOptions {
			// Console/auth endpoints are same-origin only; answering a
			// cross-origin preflight for them would be pointless.
			if !isConsolePath(r.URL.Path) {
				s.setCORSHeaders(w)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !isConsolePath(r.URL.Path) {
			s.setCORSHeaders(w)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) setCORSHeaders(w http.ResponseWriter) {
	origin := s.cfg.CORSOrigins
	if origin == "" {
		origin = "*"
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, Mcp-Protocol-Version")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
}

// isDesktopWebViewOrigin reports whether origin is the Wails WebView of the
// Windows (http://wails.localhost) or macOS/Linux (wails://wails) desktop app.
func isDesktopWebViewOrigin(origin string) bool {
	o := strings.ToLower(strings.TrimRight(strings.TrimSpace(origin), "/"))
	return o == "http://wails.localhost" || o == "https://wails.localhost" || o == "wails://wails"
}

// setDesktopCORSHeaders allows only the desktop WebView origins to make
// cross-origin calls to the loopback API. The console can be passwordless in
// desktop mode, so a wildcard origin would let arbitrary websites read API
// keys from 127.0.0.1. Non-browser clients (AI assistants, curl) send no Origin
// header and are not subject to CORS.
func (s *Server) setDesktopCORSHeaders(w http.ResponseWriter, r *http.Request) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || !isDesktopWebViewOrigin(origin) {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, Mcp-Protocol-Version, Mcp-Session-Id, "+desktopSessionHeader)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
}

// sameOrigin reports whether a browser-initiated request originates from the
// page the server itself served. Requests without an Origin header (curl,
// native clients) are not subject to browser same-origin rules and pass.
func sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// decodeJSONBody parses a JSON request body with a hard size cap so a single
// request cannot exhaust server memory.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, v any) error {
	const maxBodyBytes = 1 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return err
	}
	// Reject trailing garbage so a capped stream cannot smuggle extra input.
	if dec.More() {
		return fmt.Errorf("unexpected trailing data")
	}
	return nil
}

func (s *Server) requireAPIKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.allowRate(clientIP(r, s.cfg.TrustProxy), 180) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "rate limit exceeded"})
			return
		}
		key := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if key == "" {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
				key = strings.TrimSpace(auth[7:])
			}
		}
		if key == "" {
			key = strings.TrimSpace(r.URL.Query().Get("api_key"))
		}
		if !s.store.ValidateAPIKey(key) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "缺少或无效的 API Key，请在控制台「API 与密钥」中查看"})
			return
		}
		next(w, r)
	}
}

func (s *Server) requireConsole(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Console state changes issued from a browser must come from our own
		// page or the desktop WebView. Native clients without an Origin header
		// (curl) are allowed so local scripts still work.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			allowed := origin == ""
			if !allowed && s.desktopAuth && isDesktopWebViewOrigin(origin) {
				allowed = true
			}
			if !allowed && sameOrigin(r) {
				allowed = true
			}
			if !allowed {
				writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "跨站请求被拒绝"})
				return
			}
		}
		enabled := s.requireAdminPassword || s.store.AdminPasswordEnabled()
		if !enabled {
			next(w, r)
			return
		}
		hash := s.store.AdminPasswordHash()
		if hash == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要管理密码登录", "auth_required": true})
			return
		}
		if !s.isAdminSessionValid(r, hash) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要管理密码登录", "auth_required": true})
			return
		}
		next(w, r)
	}
}

const rateMapSweepThreshold = 4096

func (s *Server) allowRate(ip string, limitPerMin int) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	now := time.Now()
	// Drop finished windows before the per-IP table grows without bound.
	if len(s.rateMap) >= rateMapSweepThreshold {
		for k, w := range s.rateMap {
			if now.After(w.reset) {
				delete(s.rateMap, k)
			}
		}
	}
	win, ok := s.rateMap[ip]
	if !ok || now.After(win.reset) {
		s.rateMap[ip] = &ipWindow{count: 1, reset: now.Add(time.Minute)}
		return true
	}
	win.count++
	return win.count <= limitPerMin
}

// clientIP returns the client address, honouring X-Forwarded-For only when
// the operator has declared a trusted reverse proxy in front of the server.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if first, _, found := strings.Cut(xff, ","); found {
				xff = first
			}
			if v := strings.TrimSpace(xff); v != "" {
				return v
			}
		}
	}
	host := r.RemoteAddr
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		host = host[:idx]
	}
	return strings.Trim(host, "[]")
}

// isHTTPS reports whether the request reached the user over TLS, trusting the
// forwarded scheme header only behind a declared trusted proxy.
func (s *Server) isHTTPS(r *http.Request) bool {
	return r.TLS != nil || (s.cfg.TrustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// signSession signs a timestamp bound to the current admin password hash so
// that changing the password invalidates every previously issued session.
func (s *Server) signSession(hash string) string {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(s.sessionSecret))
	mac.Write([]byte("admin:" + ts + ":" + hash))
	return ts + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) adminSessionToken(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	if s.desktopAuth {
		return strings.TrimSpace(r.Header.Get(desktopSessionHeader))
	}
	return ""
}

func (s *Server) isAdminSessionValid(r *http.Request, hash string) bool {
	token := s.adminSessionToken(r)
	if token == "" {
		return false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Since(time.Unix(ts, 0)) > 14*24*time.Hour {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.sessionSecret))
	mac.Write([]byte("admin:" + parts[0] + ":" + hash))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(parts[1]))
}

// --- Handlers: Health / OpenAPI / Auth ---

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "qidianpansou",
		"name":    "起点聚合网盘搜索",
		"version": version.Version,
		"time":    model.NowISO(),
	})
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	scheme := "http"
	if s.isHTTPS(r) {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, r.Host)
	writeJSON(w, http.StatusOK, BuildOpenAPISpec(serverURL))
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	hash := s.store.AdminPasswordHash()
	enabled := s.requireAdminPassword || s.store.AdminPasswordEnabled()
	authed := !enabled
	if enabled && hash != "" {
		authed = s.isAdminSessionValid(r, hash)
	}
	settings, _ := s.store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                     true,
		"admin_password_enabled": enabled,
		"authenticated":          authed,
		"setup_required":         s.setupRequired(),
		"password_forced":        s.requireAdminPassword,
		"ai_enabled":             settings.AIEnabled,
		"desktop":                s.desktopAuth,
		"fixed":                  s.fixedEdition,
	})
}

// setupRequired reports whether the first-run password setup must be completed
// before console endpoints can be used. It only applies when protection is on
// (always for fnOS) and no password hash has been configured yet.
func (s *Server) setupRequired() bool {
	if s.store == nil {
		return false
	}
	return (s.requireAdminPassword || s.store.AdminPasswordEnabled()) && !s.store.HasAdminPassword()
}

// validateStrongAdminPassword enforces the managed-install password policy:
// at least 8 characters, with both letters and digits, and within bcrypt's
// 72-byte input limit.
func validateStrongAdminPassword(pw string) string {
	if utf8.RuneCountInString(pw) < 8 {
		return "管理密码至少 8 位"
	}
	if len(pw) > 72 {
		return "管理密码不能超过 72 个字符"
	}
	hasLetter, hasDigit := false, false
	for _, r := range pw {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return "管理密码需同时包含字母和数字"
	}
	return ""
}

// handleAuthSetup completes the first-run secure password setup. It is only
// available while setupRequired() is true and never exposes API keys or lets
// an unauthenticated caller change any other setting.
func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "跨站请求被拒绝"})
		return
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if !s.setupRequired() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "首次设置已完成，请直接登录"})
		return
	}
	if !s.allowRate("setup:"+clientIP(r, s.cfg.TrustProxy), 10) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "尝试过于频繁，请稍后再试"})
		return
	}
	var body struct {
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	pw := strings.TrimSpace(body.Password)
	if msg := validateStrongAdminPassword(pw); msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": msg})
		return
	}
	if strings.TrimSpace(body.Confirm) != "" && strings.TrimSpace(body.Confirm) != pw {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "两次输入的密码不一致"})
		return
	}
	if err := s.store.SetAdminPassword(pw); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := s.store.SetAdminPasswordEnabled(true); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	store.ClearInitialPasswordFile(s.cfg.DataDir)
	token := s.signSession(s.store.AdminPasswordHash())
	s.setSessionCookie(w, r, token)
	resp := map[string]any{"ok": true, "admin_password_enabled": true, "authenticated": true}
	if s.desktopAuth {
		resp["desktop_token"] = token
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !s.requireAdminPassword && !s.store.AdminPasswordEnabled() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "当前未启用管理密码，无需登录"})
		return
	}
	if s.setupRequired() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请先完成首次管理密码设置", "setup_required": true})
		return
	}
	// Slow down password guessing: at most 10 attempts per minute per client IP.
	if !s.allowRate("login:"+clientIP(r, s.cfg.TrustProxy), 10) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "尝试过于频繁，请稍后再试"})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	_ = decodeJSONBody(w, r, &body)
	if !s.store.VerifyAdminPassword(body.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "管理密码错误"})
		return
	}
	token := s.signSession(s.store.AdminPasswordHash())
	s.setSessionCookie(w, r, token)
	resp := map[string]any{"ok": true}
	if s.desktopAuth {
		resp["desktop_token"] = token
	}
	writeJSON(w, http.StatusOK, resp)
}

// setSessionCookie writes the signed admin session cookie. Secure is set when
// the request arrived over HTTPS (directly or via a trusted reverse proxy).
func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   14 * 86400,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Handlers: Search / SSE / Item / Verify ---

func parseSearchReq(r *http.Request) model.SearchRequest {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	ps, _ := strconv.Atoi(q.Get("page_size"))
	var sources []string
	if s := strings.TrimSpace(q.Get("sources")); s != "" {
		for _, p := range strings.Split(s, ",") {
			if t := strings.TrimSpace(p); t != "" {
				sources = append(sources, t)
			}
		}
	}
	onlyValid := q.Get("only_valid") == "1" || strings.EqualFold(q.Get("only_valid"), "true")
	forceCheck := q.Get("force_check") == "1" || strings.EqualFold(q.Get("force_check"), "true")
	verifyMode := strings.TrimSpace(q.Get("verify"))
	if verifyMode == "" {
		// Default to full verification: every link returned to any caller has
		// been probed and dead/undetermined links are filtered out. Callers can
		// still explicitly opt out with verify=cache or verify=none.
		verifyMode = "stream"
	}
	return model.SearchRequest{
		Query:      q.Get("q"),
		Page:       page,
		PageSize:   ps,
		Category:   q.Get("category"),
		Platform:   q.Get("platform"),
		Sort:       q.Get("sort"),
		OnlyValid:  onlyValid,
		Sources:    sources,
		VerifyMode: verifyMode,
		Format:     q.Get("format"),
		ForceCheck: forceCheck,
	}
}

// searchTimeout returns the request deadline; stream verification probes every
// candidate link so it gets a much larger budget than the merged search alone.
func (s *Server) searchTimeout(req model.SearchRequest) time.Duration {
	ms := s.cfg.RequestTimeoutMS
	if req.VerifyMode == "stream" {
		extra := s.cfg.StreamVerifyTimeoutMS
		if extra <= 0 {
			extra = 45000
		}
		ms += extra
	} else {
		ms += 3000
	}
	return time.Duration(ms) * time.Millisecond
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	req := parseSearchReq(r)
	ctx, cancel := context.WithTimeout(r.Context(), s.searchTimeout(req))
	defer cancel()
	resp := s.agg.Search(ctx, req, false)

	if strings.EqualFold(req.Format, "text") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		var sb strings.Builder
		fmt.Fprintf(&sb, "查询: %s | 共 %d 条 | 耗时 %dms\n\n", resp.Query, resp.Total, resp.TookMS)
		for i, it := range resp.Items {
			fmt.Fprintf(&sb, "%d. [%s] %s\n", i+1, it.BestStatus, it.Title)
			for _, l := range it.Links {
				fmt.Fprintf(&sb, "   - %s: %s", l.Platform, l.URL)
				if l.Pwd != "" {
					fmt.Fprintf(&sb, " 提取码:%s", l.Pwd)
				}
				fmt.Fprintf(&sb, " [%s]\n", l.Status)
			}
		}
		_, _ = w.Write([]byte(sb.String()))
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSearchStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.handleSearch(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	req := parseSearchReq(r)
	ctx, cancel := context.WithTimeout(r.Context(), s.searchTimeout(req))
	defer cancel()

	var wmu sync.Mutex
	s.agg.SearchStream(ctx, req, false, func(ev aggregator.StreamEvent) {
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		wmu.Lock()
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Stage, b)
		flusher.Flush()
		wmu.Unlock()
	})
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/items/")
	id = strings.TrimPrefix(id, "/api/console/items/")
	id = strings.Trim(id, "/")
	it, ok := s.agg.GetItem(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未找到该缓存资源，请重新搜索"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": it})
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		Force bool                 `json:"force"`
		Links []model.ResourceLink `json:"links"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if len(body.Links) > 20 {
		body.Links = body.Links[:20]
	}
	for i := range body.Links {
		if netutil.IsMagnetURL(body.Links[i].URL) {
			continue
		}
		p := netutil.ParseShareURL(body.Links[i].URL)
		body.Links[i].Platform = p.Platform
		body.Links[i].ShareID = p.ShareID
		body.Links[i].URL = p.URL
		if body.Links[i].Pwd == "" {
			body.Links[i].Pwd = p.Pwd
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	out := s.verifier.VerifyBatch(ctx, body.Links, body.Force, len(body.Links))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "links": out})
}

func (s *Server) handleStats(w http.ResponseWriter, _ *http.Request) {
	st := s.store.StatsSummary()
	st["pan99"] = s.pan99Eng.Status()
	st["plugins_enabled"] = countEnabledPlugins(s.pansouEng.ListStatuses())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stats": st})
}

func countEnabledPlugins(list []model.PluginConfig) int {
	n := 0
	for _, p := range list {
		if p.Enabled {
			n++
		}
	}
	return n
}

// --- Handlers: Sources / Plugins / Settings ---

func (s *Server) handleV1Sources(w http.ResponseWriter, _ *http.Request) {
	resp := map[string]any{
		"ok":      true,
		"pan99":   s.pan99Eng.Status(),
		"plugins": s.pansouEng.ListStatuses(),
	}
	if s.catalogMgr != nil {
		resp["catalog"] = s.catalogMgr.Status()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleConsolePlugins(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "plugins": s.pansouEng.ListStatuses()})
	case http.MethodPut, http.MethodPost:
		var p model.PluginConfig
		if err := decodeJSONBody(w, r, &p); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if err := s.store.UpsertPlugin(p); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.reloadRuntimeConfigs()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "plugins": s.pansouEng.ListStatuses()})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleConsoleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, _ := s.store.GetSettings()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": cfg})
	case http.MethodPut, http.MethodPost:
		var cfg model.AppSettings
		if err := decodeJSONBody(w, r, &cfg); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if err := s.store.SaveSettings(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		updated, _ := s.store.GetSettings()
		if err := s.reloadRuntimeConfigs(); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"settings": updated,
				"warning":  "设置已保存，但监听配置未生效：" + err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": updated})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

// handleAIToggle reads or updates the AI (MCP) switch. The switch is off by
// default and only gates the MCP endpoint; REST API v1 stays key-protected.
func (s *Server) handleAIToggle(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.store.GetSettings()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ai_enabled": cfg.AIEnabled})
	case http.MethodPost, http.MethodPut:
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeJSONBody(w, r, &body); err != nil || body.Enabled == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json: enabled is required"})
			return
		}
		cfg, err := s.store.GetSettings()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		cfg.AIEnabled = *body.Enabled
		if err := s.store.SaveSettings(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ai_enabled": cfg.AIEnabled})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleSetAdminPassword(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost, http.MethodPut:
		var body struct {
			Password string `json:"password"`
		}
		_ = decodeJSONBody(w, r, &body)
		pw := strings.TrimSpace(body.Password)
		if pw == "" {
			if s.requireAdminPassword {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "管理密码不能为空，飞牛端必须启用管理密码"})
			} else {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "管理密码不能为空"})
			}
			return
		}
		if len([]rune(pw)) < 4 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "管理密码至少 4 位"})
			return
		}
		if s.requireAdminPassword {
			if msg := validateStrongAdminPassword(pw); msg != "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": msg})
				return
			}
		}
		if err := s.store.SetAdminPassword(pw); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := s.store.SetAdminPasswordEnabled(true); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		store.ClearInitialPasswordFile(s.cfg.DataDir)
		token := s.signSession(s.store.AdminPasswordHash())
		s.setSessionCookie(w, r, token)
		resp := map[string]any{"ok": true, "admin_password_enabled": true}
		if s.desktopAuth {
			resp["desktop_token"] = token
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPatch:
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeJSONBody(w, r, &body); err != nil || body.Enabled == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少 enabled 参数"})
			return
		}
		if !*body.Enabled {
			if s.requireAdminPassword {
				writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "飞牛端默认启用管理密码，不可关闭"})
				return
			}
			if err := s.store.SetAdminPasswordEnabled(false); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookieName,
				Value:    "",
				Path:     "/",
				HttpOnly: true,
				MaxAge:   -1,
			})
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "admin_password_enabled": false})
			return
		}
		if s.store.AdminPasswordHash() == "" {
			if err := s.store.SetAdminPassword(store.DefaultInitialAdminPassword); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		if err := s.store.SetAdminPasswordEnabled(true); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		store.ClearInitialPasswordFile(s.cfg.DataDir)
		token := s.signSession(s.store.AdminPasswordHash())
		s.setSessionCookie(w, r, token)
		resp := map[string]any{"ok": true, "admin_password_enabled": true}
		if s.desktopAuth {
			resp["desktop_token"] = token
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodDelete:
		if s.requireAdminPassword {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "飞牛端默认启用管理密码，不可关闭"})
			return
		}
		if err := s.store.ClearAdminPassword(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		store.ClearInitialPasswordFile(s.cfg.DataDir)
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			MaxAge:   -1,
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "admin_password_enabled": false})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) reloadRuntimeConfigs() error {
	cfg, _ := s.store.GetSettings()
	proxyURL := cfg.ProxyURL
	if proxyURL == "" {
		proxyURL = s.cfg.HTTPProxy
	}
	s.pan99Eng.UpdateConfig(pan99.Config{
		Enabled:   cfg.Pan99Enabled,
		BaseURL:   cfg.Pan99BaseURL,
		Level:     cfg.Pan99Level,
		TimeoutMS: cfg.Pan99TimeoutMS,
		ProxyURL:  proxyURL,
	})
	plugins, _ := s.store.ListPlugins()
	s.pansouEng.SyncConfigs(plugins, proxyURL, cfg.MaxPanSouConcurrency)
	s.verifier.UpdateConfig(proxyURL, cfg.VerifyEnabled)
	s.agg.UpdateOptions(cfg.VerifyTopN)
	if s.ipv6Controller != nil {
		return s.ipv6Controller(cfg.ListenIPv6)
	}
	return nil
}

// --- Handlers: API Keys ---

func (s *Server) handleAPIKeys(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		keys, err := s.store.ListAPIKeys(true)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		scheme := "http"
		if s.isHTTPS(r) {
			scheme = "https"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"base_url": fmt.Sprintf("%s://%s", scheme, r.Host),
			"keys":     keys,
		})
	case http.MethodPost:
		var body struct {
			Name string `json:"name"`
		}
		_ = decodeJSONBody(w, r, &body)
		rec, err := s.store.CreateAPIKey(body.Name)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": rec})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleAPIKeyByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/console/api-keys/"), "/")
	if strings.HasSuffix(rest, "/rotate") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(rest, "/rotate")
		rec, err := s.store.RotateAPIKey(id)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "密钥不存在"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": rec})
		return
	}
	if r.Method == http.MethodDelete {
		_ = s.store.DeleteAPIKey(rest)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
}

// --- Handlers: Subscriptions ---

func (s *Server) handleLinkSubs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.store.ListLinkSubscriptions()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"items":            list,
			"has_update_total": s.store.CountLinkUpdates(),
		})
	case http.MethodPost, http.MethodPut:
		// auto_check 缺省时按 true 处理，未显式关闭就保持“保存即检测”的行为。
		var body struct {
			model.LinkSubscription
			AutoCheck *bool `json:"auto_check"`
		}
		if err := decodeJSONBody(w, r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		sub := body.LinkSubscription
		sub.AutoCheck = true
		if body.AutoCheck != nil {
			sub.AutoCheck = *body.AutoCheck
		}
		saved, err := s.subs.AddOrUpdateLink(r.Context(), sub, sub.AutoCheck)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": saved})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleLinkSubByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/console/subscriptions/links/"), "/")
	if rest == "check-all" && r.Method == http.MethodPost {
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		items, err := s.subs.CheckAllLinks(ctx)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"items":            items,
			"has_update_total": s.store.CountLinkUpdates(),
		})
		return
	}
	if strings.HasSuffix(rest, "/ack") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(rest, "/ack")
		if err := s.store.AckLinkSubscriptionUpdate(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "has_update_total": s.store.CountLinkUpdates()})
		return
	}
	if strings.HasSuffix(rest, "/check") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(rest, "/check")
		item, err := s.subs.CheckLinkByID(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"item":             item,
			"has_update_total": s.store.CountLinkUpdates(),
		})
		return
	}
	if r.Method == http.MethodDelete {
		_ = s.store.DeleteLinkSubscription(rest)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
}

func (s *Server) handleKeywordSubs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.store.ListKeywordSubscriptions()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": list, "unread_total": s.store.CountUnreadUpdates()})
	case http.MethodPost, http.MethodPut:
		// auto_search 缺省时按 true 处理，避免只传 keyword 的调用方建出不会自动巡检的订阅。
		var body struct {
			model.KeywordSubscription
			AutoSearch *bool `json:"auto_search"`
		}
		if err := decodeJSONBody(w, r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		sub := body.KeywordSubscription
		sub.AutoSearch = true
		if body.AutoSearch != nil {
			sub.AutoSearch = *body.AutoSearch
		}
		if strings.TrimSpace(sub.Keyword) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "订阅关键词不能为空"})
			return
		}
		saved, err := s.store.UpsertKeywordSubscription(sub)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": saved})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleKeywordSubByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/console/subscriptions/keywords/"), "/")
	if strings.HasSuffix(rest, "/run") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(rest, "/run")
		added, summary, err := s.subs.RunKeywordCheck(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": added, "summary": summary})
		return
	}
	if r.Method == http.MethodDelete {
		_ = s.store.DeleteKeywordSubscription(rest)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
}

func (s *Server) handleSubUpdates(w http.ResponseWriter, r *http.Request) {
	subID := r.URL.Query().Get("subscription_id")
	state := r.URL.Query().Get("state")
	items, err := s.store.ListSubscriptionUpdates(subID, state, 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"unread_total": s.store.CountUnreadUpdates(),
		"items":        items,
	})
}

func (s *Server) handleSubUpdateByID(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/console/subscriptions/updates/"), "/")
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		var body struct {
			State string `json:"state"` // unread | saved | seen | ignored
		}
		_ = decodeJSONBody(w, r, &body)
		if body.State == "" {
			body.State = "seen"
		}
		switch body.State {
		case "unread", "saved", "seen", "ignored":
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无效的状态"})
			return
		}
		_ = s.store.SetSubscriptionUpdateState(id, body.State)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unread_total": s.store.CountUnreadUpdates()})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
