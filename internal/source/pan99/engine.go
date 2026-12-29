// Package pan99 provides a client for the 99pan aggregate search API.
package pan99

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
	"github.com/kaixin88/qidianpansou/internal/store"
)

const (
	// DefaultBaseURL is the production 99pan API base URL.
	DefaultBaseURL = "https://api.99pan.cn"
	// SourceID is the stable source identifier surfaced in search responses.
	SourceID = "99pan"
	// SourceName is the human readable source name.
	SourceName = "99盘搜索"
	// Type is the model.SourceType value for 99pan results.
	Type = model.SourceTypePan99

	defaultTimeoutMS = 18000
	minQueryRunes    = 2
	maxQueryRunes    = 60
	maxResultsPerReq = 20
	maxRetries       = 2
	retryDelay       = time.Second

	cacheTTL        = 60 * time.Minute // API guidance: cache the same keyword up to 1 hour
	popularCacheTTL = 5 * time.Minute  // "popular" fallback is cached briefly only
	staleGrace      = 6 * time.Hour    // serve expired cached results when API fails/rate limited
	cacheKeyPrefix  = "p99:search:"
)

// Config holds runtime options for the 99pan engine.
type Config struct {
	Enabled   bool
	BaseURL   string
	Level     int
	TimeoutMS int
	ProxyURL  string
}

// DefaultConfig returns the opinionated default config (enabled, official API).
func DefaultConfig() Config {
	return Config{Enabled: true, BaseURL: DefaultBaseURL, Level: 1, TimeoutMS: defaultTimeoutMS}
}

// Status reports live state of the 99pan source for status APIs / console.
type Status struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Type           string  `json:"type"`
	Tier           int     `json:"tier"`
	Enabled        bool    `json:"enabled"`
	BaseURL        string  `json:"base_url"`
	State          string  `json:"state"` // ready | degraded | disabled
	LastErr        string  `json:"last_error,omitempty"`
	LatencyMS      int64   `json:"latency_ms,omitempty"`
	LastOKAt       string  `json:"last_ok_at,omitempty"`
	MinuteRemain   int     `json:"minute_remaining"`
	HourRemain     int     `json:"hour_remaining"`
	CachedQueries  int     `json:"cached_queries"`
	CooldownUntil  string  `json:"cooldown_until,omitempty"`
	OpenUntil      string  `json:"breaker_open_until,omitempty"`
	TimeoutSeconds float64 `json:"timeout_seconds"`
}

type cachedResult struct {
	res     model.SourceResult
	expires time.Time
}

type runtimeState struct {
	failCount   int
	openUntil   time.Time
	lastErr     string
	lastLatency int64
	lastOKAt    string
}

type inflightCall struct {
	done chan struct{}
	res  model.SourceResult
}

// Engine is the 99pan search adapter with cache, singleflight, rate limiting and circuit breaker.
type Engine struct {
	mu       sync.RWMutex
	store    *store.Store
	enabled  bool
	level    int
	baseURL  string
	timeout  time.Duration
	proxyURL string
	client   *http.Client
	memCache map[string]cachedResult
	rt       runtimeState
	limiter  *rateLimiter
	inflight map[string]*inflightCall
}

// NewEngine creates the 99pan engine.
func NewEngine(st *store.Store, cfg Config) *Engine {
	baseURL := normalizeBaseURL(cfg.BaseURL)
	timeout := timeoutFromMS(cfg.TimeoutMS)
	level := normalizeLevel(cfg.Level)
	return &Engine{
		store:    st,
		enabled:  cfg.Enabled,
		level:    level,
		baseURL:  baseURL,
		timeout:  timeout,
		proxyURL: strings.TrimSpace(cfg.ProxyURL),
		client:   netutil.NewHTTPClientWithFallback(cfg.ProxyURL, timeout),
		memCache: make(map[string]cachedResult),
		limiter:  newRateLimiter(time.Now()),
		inflight: make(map[string]*inflightCall),
	}
}

// UpdateConfig refreshes enabled/base URL/timeout/proxy settings at runtime.
func (e *Engine) UpdateConfig(cfg Config) {
	proxy := strings.TrimSpace(cfg.ProxyURL)
	timeout := timeoutFromMS(cfg.TimeoutMS)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.enabled = cfg.Enabled
	e.level = normalizeLevel(cfg.Level)
	e.baseURL = normalizeBaseURL(cfg.BaseURL)
	e.timeout = timeout
	if proxy != e.proxyURL || timeoutChanged(e.client, timeout) {
		e.proxyURL = proxy
		e.client = netutil.NewHTTPClientWithFallback(proxy, timeout)
	}
}

func timeoutChanged(c *http.Client, timeout time.Duration) bool {
	return c == nil || c.Timeout != timeout
}

func normalizeBaseURL(raw string) string {
	b := strings.TrimRight(strings.TrimSpace(raw), "/")
	if b == "" {
		b = DefaultBaseURL
	}
	return b
}

func normalizeLevel(level int) int {
	if level < 1 {
		return 1
	}
	if level > 5 {
		return 5
	}
	return level
}

func timeoutFromMS(ms int) time.Duration {
	if ms <= 0 {
		ms = defaultTimeoutMS
	}
	d := time.Duration(ms) * time.Millisecond
	if d < 3*time.Second {
		d = 3 * time.Second
	}
	if d > 40*time.Second {
		d = 40 * time.Second
	}
	return d
}

// CacheKey returns the local cache key for a query.
func CacheKey(query string) string {
	return cacheKeyPrefix + strings.ToLower(strings.TrimSpace(query))
}

// Status returns a snapshot of engine runtime state.
func (e *Engine) Status() Status {
	e.mu.RLock()
	st := Status{
		ID:             SourceID,
		Name:           SourceName,
		Type:           Type,
		Tier:           e.level,
		Enabled:        e.enabled,
		BaseURL:        e.baseURL,
		State:          "ready",
		LastErr:        e.rt.lastErr,
		LatencyMS:      e.rt.lastLatency,
		LastOKAt:       e.rt.lastOKAt,
		CachedQueries:  len(e.memCache),
		TimeoutSeconds: math.Round(e.timeout.Seconds()*10) / 10,
	}
	open := time.Now().Before(e.rt.openUntil)
	if open {
		st.State = "degraded"
		st.OpenUntil = e.rt.openUntil.Format(time.RFC3339)
	}
	if !e.enabled {
		st.State = "disabled"
	}
	e.mu.RUnlock()

	if e.limiter != nil {
		minRemain, hourRemain, penalty := e.limiter.snapshot(time.Now())
		st.MinuteRemain = minRemain
		st.HourRemain = hourRemain
		if penalty.After(time.Now()) {
			st.CooldownUntil = penalty.Format(time.RFC3339)
			if st.State == "ready" {
				st.State = "degraded"
			}
		}
	}
	return st
}

// SearchAll implements the 99pan source entry used by the aggregator.
// It always returns at most one SourceResult (empty slice for empty/short queries).
func (e *Engine) SearchAll(ctx context.Context, req model.SearchRequest) []model.SourceResult {
	q := strings.TrimSpace(req.Query)
	if q == "" {
		return nil
	}
	e.mu.RLock()
	enabled := e.enabled
	e.mu.RUnlock()
	if !enabled {
		return nil
	}
	if len(req.Sources) > 0 {
		allowed := false
		for _, id := range req.Sources {
			if strings.EqualFold(strings.TrimSpace(id), SourceID) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil
		}
	}
	minLen := utf8.RuneCountInString(q)
	if minLen < minQueryRunes {
		// 99pan requires at least 2 characters; skip instead of provoking HTTP 400.
		return nil
	}
	if minLen > maxQueryRunes {
		q = string([]rune(q)[:maxQueryRunes])
	}
	return []model.SourceResult{e.searchOne(ctx, q)}
}

func (e *Engine) searchOne(ctx context.Context, query string) model.SourceResult {
	start := time.Now()
	e.mu.RLock()
	level := normalizeLevel(e.level)
	e.mu.RUnlock()
	res := model.SourceResult{
		SourceID:   SourceID,
		SourceName: SourceName,
		SourceType: Type,
		Tier:       level,
	}
	cacheKey := CacheKey(query)

	// 1) Fresh cache (memory -> SQLite persisted query_cache).
	if cr, ok := e.getCache(cacheKey); ok {
		cr.CacheHit = true
		cr.LatencyMS = time.Since(start).Milliseconds()
		return cr
	}
	staleRes, hasStale := e.getStaleCache(cacheKey)
	fallback := func(msg string) model.SourceResult {
		if hasStale {
			staleRes.CacheHit = true
			staleRes.LatencyMS = time.Since(start).Milliseconds()
			staleRes.Error = ""
			staleRes.Degraded = false
			return staleRes
		}
		res.Degraded = true
		res.Error = msg
		res.LatencyMS = time.Since(start).Milliseconds()
		return res
	}

	// 2) Circuit breaker (same policy as the PanSou plugins: 3 failures -> 90s open).
	e.mu.RLock()
	open := time.Now().Before(e.rt.openUntil)
	lastErr := e.rt.lastErr
	baseURL := e.baseURL
	e.mu.RUnlock()
	if open {
		return fallback(fmt.Sprintf("熔断冷却中: %s", lastErr))
	}

	// 3) Singleflight: concurrent identical queries share one upstream call.
	call, wait, leader := e.beginCall(cacheKey)
	if wait {
		select {
		case <-call.done:
			out := call.res
			if out.Error == "" {
				out.CacheHit = true
			}
			out.LatencyMS = time.Since(start).Milliseconds()
			return out
		case <-ctx.Done():
			return fallback("等待 99盘 搜索超时")
		}
	}
	if leader {
		out := e.doSearch(ctx, cacheKey, query, baseURL, start, fallback)
		e.finishCall(cacheKey, call, out)
		return out
	}
	return fallback("并发请求已取消")
}

func (e *Engine) doSearch(ctx context.Context, cacheKey, query, baseURL string, start time.Time, fallback func(string) model.SourceResult) model.SourceResult {
	// Client-side rate limiting: never exceed 99pan quotas (5/s burst 10, 30/min, 100/hour).
	if ok := e.limiter.take(time.Now()); !ok {
		_, waitSec := e.limiter.nextAvailable(time.Now())
		if waitSec < 1 {
			waitSec = 1
		}
		return fallback(fmt.Sprintf("99盘搜索今日调用次数已达上限，约 %d 秒后恢复", int(math.Ceil(waitSec))))
	}

	raw, status, err := e.fetch(ctx, baseURL, query)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		switch {
		case status == http.StatusTooManyRequests:
			e.limiter.penalize(time.Now().Add(60 * time.Second))
			return fallback("99盘接口限流 (HTTP 429)，已暂停调用 60 秒")
		case status == http.StatusBadRequest:
			return fallback("搜索词不符合 99盘接口要求")
		case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
			return fallback("99盘搜索超时")
		default:
			e.recordFailure(err.Error(), latency)
			return fallback(err.Error())
		}
	}

	items, popular, parseErr := parseSearchResponse(raw)
	if parseErr != nil {
		e.recordFailure(parseErr.Error(), latency)
		return fallback(parseErr.Error())
	}
	e.recordSuccess(latency)

	ttl := cacheTTL
	if popular {
		ttl = popularCacheTTL
	}
	out := model.SourceResult{
		SourceID:   SourceID,
		SourceName: SourceName,
		SourceType: Type,
		Items:      items,
		Total:      len(items),
		LatencyMS:  latency,
	}
	e.putCache(cacheKey, out, ttl)
	return out
}

func (e *Engine) fetch(ctx context.Context, baseURL, query string) (body []byte, status int, err error) {
	e.mu.RLock()
	client := e.client
	timeout := e.timeout
	e.mu.RUnlock()

	q := url.Values{}
	q.Set("q", query)
	q.Set("kind", "all")
	q.Set("limit", fmt.Sprintf("%d", maxResultsPerReq))
	q.Set("page", "1")
	target := strings.TrimRight(baseURL, "/") + "/v1/search?" + q.Encode()

	var lastErr error
	var lastStatus int
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, lastStatus, ctx.Err()
			case <-time.After(retryDelay):
			}
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, rerr := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
		if rerr != nil {
			cancel()
			return nil, 0, rerr
		}
		req.Header.Set("User-Agent", netutil.DefaultUserAgent)
		req.Header.Set("Accept", "application/json")
		resp, derr := client.Do(req)
		if derr != nil {
			cancel()
			return nil, 0, derr
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		resp.Body.Close()
		cancel()
		lastStatus = resp.StatusCode
		if resp.StatusCode == http.StatusOK {
			if readErr != nil {
				return nil, lastStatus, readErr
			}
			return b, lastStatus, nil
		}
		lastErr = statusError(resp.StatusCode)
		if resp.StatusCode >= 500 && attempt < maxRetries {
			continue // 500 服务临时异常：间隔 1 秒重试，最多 2 次
		}
		return b, lastStatus, lastErr
	}
	return nil, lastStatus, lastErr
}

func statusError(code int) error {
	switch code {
	case http.StatusBadRequest:
		return fmt.Errorf("搜索词不符合接口要求 (HTTP 400)")
	case http.StatusNotFound:
		return fmt.Errorf("99盘搜索接口不存在 (HTTP 404)")
	case http.StatusMethodNotAllowed:
		return fmt.Errorf("99盘搜索接口方法不被允许 (HTTP 405)")
	case http.StatusTooManyRequests:
		return fmt.Errorf("99盘接口请求过于频繁 (HTTP 429)")
	default:
		return fmt.Errorf("99盘接口异常 (HTTP %d)", code)
	}
}

func (e *Engine) recordFailure(msg string, latency int64) {
	e.mu.Lock()
	e.rt.failCount++
	e.rt.lastErr = msg
	e.rt.lastLatency = latency
	if e.rt.failCount >= 3 {
		e.rt.openUntil = time.Now().Add(90 * time.Second)
	}
	e.mu.Unlock()
}

func (e *Engine) recordSuccess(latency int64) {
	e.mu.Lock()
	e.rt.failCount = 0
	e.rt.lastErr = ""
	e.rt.openUntil = time.Time{}
	e.rt.lastLatency = latency
	e.rt.lastOKAt = time.Now().Format(time.RFC3339)
	e.mu.Unlock()
}

func (e *Engine) beginCall(key string) (call *inflightCall, wait bool, leader bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.inflight == nil {
		e.inflight = make(map[string]*inflightCall)
	}
	if existing, ok := e.inflight[key]; ok {
		return existing, true, false
	}
	call = &inflightCall{done: make(chan struct{})}
	e.inflight[key] = call
	return call, false, true
}

func (e *Engine) finishCall(key string, call *inflightCall, res model.SourceResult) {
	e.mu.Lock()
	call.res = res
	if cur, ok := e.inflight[key]; ok && cur == call {
		delete(e.inflight, key)
	}
	e.mu.Unlock()
	close(call.done)
}

func (e *Engine) getCache(key string) (model.SourceResult, bool) {
	e.mu.RLock()
	cr, ok := e.memCache[key]
	e.mu.RUnlock()
	if ok && time.Now().Before(cr.expires) {
		return cr.res, true
	}
	if e.store != nil {
		if raw, ok := e.store.GetQueryCache(key); ok {
			var sr model.SourceResult
			if json.Unmarshal([]byte(raw), &sr) == nil {
				e.mu.Lock()
				if len(e.memCache) > 500 {
					e.memCache = make(map[string]cachedResult)
				}
				e.memCache[key] = cachedResult{res: sr, expires: time.Now().Add(2 * time.Minute)}
				e.mu.Unlock()
				return sr, true
			}
		}
	}
	return model.SourceResult{}, false
}

// putCache stores a successful result in memory and in SQLite query_cache (TTL <= 1 hour per API guidance).
func (e *Engine) putCache(key string, res model.SourceResult, ttl time.Duration) {
	e.mu.Lock()
	if len(e.memCache) > 500 {
		e.memCache = make(map[string]cachedResult)
	}
	e.memCache[key] = cachedResult{res: res, expires: time.Now().Add(ttl)}
	e.mu.Unlock()
	if e.store != nil {
		if b, err := json.Marshal(res); err == nil {
			_ = e.store.PutQueryCache(key, string(b), ttl)
		}
	}
}

// getStaleCache returns an expired in-memory result (within staleGrace) as a
// fallback when the upstream API fails or the local rate limit is exhausted.
func (e *Engine) getStaleCache(key string) (model.SourceResult, bool) {
	e.mu.RLock()
	cr, ok := e.memCache[key]
	e.mu.RUnlock()
	if !ok || cr.res.Error != "" || len(cr.res.Items) == 0 {
		return model.SourceResult{}, false
	}
	if time.Since(cr.expires) > staleGrace {
		return model.SourceResult{}, false
	}
	return cr.res, true
}

// --- response parsing ---

type apiResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Query   string      `json:"query"`
		Kind    string      `json:"kind"`
		Match   string      `json:"match"`
		Total   int         `json:"total"`
		Page    int         `json:"page"`
		Limit   int         `json:"limit"`
		HasMore bool        `json:"has_more"`
		Results []apiResult `json:"results"`
	} `json:"data"`
}

type apiResult struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	Category  string    `json:"category"`
	Tags      []string  `json:"tags"`
	Platforms []string  `json:"platforms"`
	Updated   string    `json:"updated"`
	Size      string    `json:"size"`
	Summary   string    `json:"summary"`
	DetailURL string    `json:"detail_url"`
	Links     []apiLink `json:"links"`
}

type apiLink struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	URL          string `json:"url"`
	Code         string `json:"code"`
	JumpURL      string `json:"jump_url"`
}

// parseSearchResponse converts the 99pan JSON payload into unified resources.
// popular=true means the API had no real match and only returned hot recommendations.
func parseSearchResponse(raw []byte) (items []model.UnifiedResource, popular bool, err error) {
	var p apiResponse
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, false, fmt.Errorf("99盘响应解析失败: %w", err)
	}
	if p.Code != http.StatusOK {
		msg := strings.TrimSpace(p.Msg)
		if msg == "" {
			msg = fmt.Sprintf("错误码 %d", p.Code)
		}
		return nil, false, fmt.Errorf("99盘接口返回错误: %s", msg)
	}
	if strings.EqualFold(strings.TrimSpace(p.Data.Match), "popular") {
		return []model.UnifiedResource{}, true, nil
	}
	out := make([]model.UnifiedResource, 0, len(p.Data.Results))
	for _, r := range p.Data.Results {
		title := strings.TrimSpace(r.Title)
		if title == "" {
			continue
		}
		var links []model.ResourceLink
		seen := make(map[string]struct{})
		platOrder := make([]string, 0, 2)
		for _, l := range r.Links {
			rawURL := strings.TrimSpace(l.URL)
			if rawURL == "" {
				rawURL = strings.TrimSpace(l.JumpURL)
			}
			if rawURL == "" {
				continue
			}
			if netutil.IsMagnetURL(rawURL) || netutil.IsMagnetLabel(l.Provider) || netutil.IsMagnetLabel(l.ProviderName) {
				continue
			}
			parsed := netutil.ParseShareURL(rawURL)
			plat := parsed.Platform
			if plat == model.PlatformOther || plat == model.PlatformDirect {
				if np := netutil.NormalizePlatform(l.Provider); np != model.PlatformOther {
					plat = np
				}
			}
			shareID := parsed.ShareID
			if shareID == "" {
				shareID = netutil.HashID(rawURL)
			}
			key := plat + ":" + shareID
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			pwd := strings.TrimSpace(l.Code)
			if pwd == "" {
				pwd = parsed.Pwd
			}
			extra := map[string]string{}
			if ju := strings.TrimSpace(l.JumpURL); ju != "" {
				extra["jump_url"] = ju
			}
			if pn := strings.TrimSpace(l.ProviderName); pn != "" {
				extra["provider_name"] = pn
			}
			if len(extra) == 0 {
				extra = nil
			}
			linkURL := parsed.URL
			if linkURL == "" {
				linkURL = rawURL
			}
			links = append(links, model.ResourceLink{
				ID:       netutil.HashID(plat, shareID),
				Platform: plat,
				URL:      linkURL,
				ShareID:  shareID,
				Pwd:      pwd,
				Status:   model.StatusUnchecked,
				Sources:  []string{SourceID},
				Extra:    extra,
			})
			platOrder = append(platOrder, plat)
		}
		if len(links) == 0 {
			// 付费资源 links 为空，直接跳过。
			continue
		}
		id := strings.TrimSpace(r.ID)
		if id == "" {
			id = netutil.HashID(title, links[0].URL)
		}
		out = append(out, model.UnifiedResource{
			ID:         netutil.HashID(SourceID, id),
			Title:      title,
			Category:   strings.TrimSpace(r.Category),
			Tags:       r.Tags,
			Size:       strings.TrimSpace(r.Size),
			UpdatedAt:  strings.TrimSpace(r.Updated),
			RawScore:   80,
			BestStatus: model.StatusUnchecked,
			From99Pan:  true,
			Platforms:  uniqueSorted(platOrder),
			Sources:    []string{SourceID},
			Links:      links,
		})
	}
	return out, false, nil
}

func uniqueSorted(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	// insertion order is deterministic enough for platform badges; sort for stability
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// --- rate limiter ---

type bucket struct {
	tokens   float64
	capacity float64
	perSec   float64
	last     time.Time
}

func newBucket(capacity, perSec float64, now time.Time) *bucket {
	return &bucket{tokens: capacity, capacity: capacity, perSec: perSec, last: now}
}

func (b *bucket) refill(now time.Time) {
	elapsed := now.Sub(b.last).Seconds()
	if elapsed <= 0 {
		return
	}
	b.tokens = math.Min(b.capacity, b.tokens+elapsed*b.perSec)
	b.last = now
}

// secondsUntilNext returns how long until the bucket has at least one token.
func (b *bucket) secondsUntilNext(now time.Time) float64 {
	b.refill(now)
	if b.tokens >= 1 {
		return 0
	}
	if b.perSec <= 0 {
		return math.Inf(1)
	}
	return (1 - b.tokens) / b.perSec
}

const (
	quotaPerSecondBurst = 10
	quotaPerSecondRate  = 5
	quotaPerMinute      = 30
	quotaPerHour        = 100
)

// rateLimiter enforces 99pan quotas: 5/s with short burst 10 (token bucket),
// 30 per rolling minute and 100 per rolling hour (sliding window log).
type rateLimiter struct {
	mu           sync.Mutex
	second       *bucket
	calls        []time.Time // accepted call timestamps within the last hour
	penaltyUntil time.Time
}

func newRateLimiter(now time.Time) *rateLimiter {
	return &rateLimiter{
		second: newBucket(quotaPerSecondBurst, quotaPerSecondRate, now),
	}
}

func (r *rateLimiter) pruneLocked(now time.Time) {
	cutoff := now.Add(-time.Hour)
	i := 0
	for i < len(r.calls) && r.calls[i].Before(cutoff) {
		i++
	}
	if i > 0 {
		r.calls = append(r.calls[:0], r.calls[i:]...)
	}
}

func (r *rateLimiter) countSinceLocked(now time.Time, window time.Duration) int {
	cutoff := now.Add(-window)
	n := 0
	for _, t := range r.calls {
		if !t.Before(cutoff) {
			n++
		}
	}
	return n
}

func (r *rateLimiter) take(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Before(r.penaltyUntil) {
		return false
	}
	r.pruneLocked(now)
	if r.countSinceLocked(now, time.Minute) >= quotaPerMinute {
		return false
	}
	if r.countSinceLocked(now, time.Hour) >= quotaPerHour {
		return false
	}
	r.second.refill(now)
	if r.second.tokens < 1 {
		return false
	}
	r.second.tokens--
	r.calls = append(r.calls, now)
	return true
}

func (r *rateLimiter) nextAvailable(now time.Time) (ok bool, waitSec float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wait := 0.0
	if now.Before(r.penaltyUntil) {
		wait = r.penaltyUntil.Sub(now).Seconds()
	}
	r.pruneLocked(now)
	if w := r.second.secondsUntilNext(now); w > wait {
		wait = w
	}
	if cnt := r.countSinceLocked(now, time.Minute); cnt >= quotaPerMinute {
		// 等到最早的一次调用滑出滚动一分钟窗口。
		oldest := r.calls[len(r.calls)-cnt]
		if w := oldest.Add(time.Minute).Sub(now).Seconds(); w > wait {
			wait = w
		}
	}
	if cnt := r.countSinceLocked(now, time.Hour); cnt >= quotaPerHour {
		oldest := r.calls[len(r.calls)-cnt]
		if w := oldest.Add(time.Hour).Sub(now).Seconds(); w > wait {
			wait = w
		}
	}
	return false, wait
}

func (r *rateLimiter) penalize(until time.Time) {
	r.mu.Lock()
	if until.After(r.penaltyUntil) {
		r.penaltyUntil = until
	}
	r.mu.Unlock()
}

func (r *rateLimiter) snapshot(now time.Time) (minuteRemain, hourRemain int, penalty time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked(now)
	minuteRemain = quotaPerMinute - r.countSinceLocked(now, time.Minute)
	hourRemain = quotaPerHour - r.countSinceLocked(now, time.Hour)
	if minuteRemain < 0 {
		minuteRemain = 0
	}
	if hourRemain < 0 {
		hourRemain = 0
	}
	return minuteRemain, hourRemain, r.penaltyUntil
}
