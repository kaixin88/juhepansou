package pansou

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
	"github.com/kaixin88/qidianpansou/internal/store"
)

type pluginRuntime struct {
	failCount   int
	openUntil   time.Time
	lastErr     string
	lastLatency int64
}

// Engine runs built-in PanSou-style plugins concurrently with worker pool, 2-tier cache & circuit breaker.
type Engine struct {
	mu             sync.RWMutex
	store          *store.Store
	registry       map[string]Plugin
	plugins        []model.PluginConfig
	runtime        map[string]*pluginRuntime
	memCache       map[string]cachedResult
	proxyURL       string
	maxConcurrency int
	directClient   *http.Client
	proxyClient    *http.Client
}

type cachedResult struct {
	res     model.SourceResult
	expires time.Time
}

// NewEngine creates an embedded PanSou-style concurrent plugin engine.
func NewEngine(st *store.Store, proxyURL string, maxConcurrency int) *Engine {
	if maxConcurrency <= 0 {
		maxConcurrency = 6
	}
	return &Engine{
		store:          st,
		registry:       defaultPluginRegistry(),
		runtime:        make(map[string]*pluginRuntime),
		memCache:       make(map[string]cachedResult),
		proxyURL:       proxyURL,
		maxConcurrency: maxConcurrency,
		directClient:   netutil.NewHTTPClient("", 11*time.Second),
		proxyClient:    netutil.NewHTTPClient(proxyURL, 6*time.Second),
	}
}

// SyncConfigs refreshes plugin configs and proxy settings.
// PrimarySourceCount returns how many enabled plugins are at tier 1 for req.
// It is used to gate lower-tier streaming results until tier-1 sources finish.
func (e *Engine) PrimarySourceCount(req model.SearchRequest) int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	want := make(map[string]bool, len(req.Sources))
	for _, s := range req.Sources {
		want[strings.ToLower(strings.TrimSpace(s))] = true
	}
	count := 0
	for _, p := range e.plugins {
		if !p.Enabled || p.Kind == "tg" || p.Kind == "pan99_api" {
			continue
		}
		if len(want) > 0 && !want[strings.ToLower(p.ID)] {
			continue
		}
		if p.Level == 1 {
			count++
		}
	}
	return count
}

func (e *Engine) SyncConfigs(cfgs []model.PluginConfig, proxyURL string, maxConcurrency int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	normalized := make([]model.PluginConfig, len(cfgs))
	for i, p := range cfgs {
		if p.Level < 1 {
			p.Level = 2
		}
		if p.Level > 5 {
			p.Level = 5
		}
		normalized[i] = p
	}
	e.plugins = normalized
	if maxConcurrency > 0 {
		e.maxConcurrency = maxConcurrency
	}
	if proxyURL != e.proxyURL {
		e.proxyURL = proxyURL
		e.proxyClient = netutil.NewHTTPClient(proxyURL, 6*time.Second)
	}
}

// ListStatuses returns plugin configs enriched with live circuit breaker / latency status.
func (e *Engine) ListStatuses() []model.PluginConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.PluginConfig, len(e.plugins))
	for i, p := range e.plugins {
		cp := p
		if !cp.Enabled {
			cp.State = "disabled"
		} else if rt := e.runtime[cp.ID]; rt != nil {
			cp.LastErr = rt.lastErr
			cp.LatencyMS = rt.lastLatency
			if time.Now().Before(rt.openUntil) {
				cp.State = "degraded"
			} else {
				cp.State = "ready"
			}
		} else {
			cp.State = "ready"
		}
		out[i] = cp
	}
	return out
}

func (e *Engine) activePlugins(req model.SearchRequest) ([]model.PluginConfig, int, *http.Client, *http.Client) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	filter := make(map[string]struct{}, len(req.Sources))
	for _, id := range req.Sources {
		filter[id] = struct{}{}
	}
	active := make([]model.PluginConfig, 0, len(e.plugins))
	for _, p := range e.plugins {
		if !p.Enabled {
			continue
		}
		if len(filter) > 0 {
			if _, ok := filter[p.ID]; !ok {
				continue
			}
		}
		active = append(active, p)
	}
	return active, e.maxConcurrency, e.directClient, e.proxyClient
}

// SearchAll concurrently executes enabled PanSou-style plugins using a bounded worker pool.
func (e *Engine) SearchAll(ctx context.Context, req model.SearchRequest) []model.SourceResult {
	var out []model.SourceResult
	e.SearchAllStream(ctx, req, func(res model.SourceResult) {
		out = append(out, res)
	})
	return out
}

// SearchAllStream runs all enabled plugins concurrently and invokes onResult
// as soon as each plugin finishes, so a slow source never delays fast ones.
func (e *Engine) SearchAllStream(ctx context.Context, req model.SearchRequest, onResult func(model.SourceResult)) {
	q := strings.TrimSpace(req.Query)
	if q == "" {
		return
	}
	active, maxConc, directClient, proxyClient := e.activePlugins(req)
	if len(active) == 0 {
		return
	}
	if maxConc <= 0 {
		maxConc = 6
	}

	resCh := make(chan model.SourceResult, len(active))
	sem := make(chan struct{}, maxConc)
	var wg sync.WaitGroup
	for _, pcfg := range active {
		wg.Add(1)
		go func(cfg model.PluginConfig) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			resCh <- e.runOne(ctx, cfg, q, directClient, proxyClient)
		}(pcfg)
	}
	go func() {
		wg.Wait()
		close(resCh)
	}()
	for res := range resCh {
		onResult(res)
	}
}

func (e *Engine) runOne(ctx context.Context, cfg model.PluginConfig, query string, directClient, proxyClient *http.Client) model.SourceResult {
	start := time.Now()
	tier := cfg.Level
	if tier < 1 {
		tier = 2
	}
	res := model.SourceResult{
		SourceID:   cfg.ID,
		SourceName: cfg.Name,
		SourceType: model.SourceTypePanSou,
		Priority:   cfg.Priority,
		Tier:       tier,
	}

	// Fresh cache should be served before the circuit breaker: a source that is
	// cooling down due to recent failures can still answer repeated queries
	// from a recently successful result.
	cacheKey := "ps:" + cfg.ID + ":" + strings.ToLower(query)
	if cr, ok := e.getCache(cacheKey); ok {
		cr.CacheHit = true
		cr.LatencyMS = time.Since(start).Milliseconds()
		return cr
	}
	staleRes, hasStale := e.getStaleCache(cacheKey)

	// Check circuit breaker.
	e.mu.RLock()
	rt := e.runtime[cfg.ID]
	open := rt != nil && time.Now().Before(rt.openUntil)
	lastErr := ""
	if rt != nil {
		lastErr = rt.lastErr
	}
	e.mu.RUnlock()
	if open {
		if hasStale {
			staleRes.CacheHit = true
			staleRes.LatencyMS = time.Since(start).Milliseconds()
			staleRes.Error = ""
			return staleRes
		}
		res.Degraded = true
		res.Error = fmt.Sprintf("熔断冷却中: %s", lastErr)
		return res
	}

	plugin, ok := e.registry[cfg.ID]
	if !ok {
		res.Error = "插件未注册"
		return res
	}

	client := directClient
	if cfg.NeedProxy && proxyClient != nil {
		client = proxyClient
	}
	pctx, cancel := context.WithTimeout(ctx, pluginTimeout(cfg))
	defer cancel()

	items, err := plugin.Search(pctx, client, cfg, query)
	latency := time.Since(start).Milliseconds()
	res.LatencyMS = latency

	e.mu.Lock()
	rstate := e.runtime[cfg.ID]
	if rstate == nil {
		rstate = &pluginRuntime{}
		e.runtime[cfg.ID] = rstate
	}
	rstate.lastLatency = latency
	if err != nil {
		rstate.failCount++
		rstate.lastErr = err.Error()
		if rstate.failCount >= 3 {
			rstate.openUntil = time.Now().Add(90 * time.Second)
		}
		e.mu.Unlock()
		if hasStale {
			// Upstream is temporarily slow/unavailable: keep serving the last
			// successful result for a short grace window instead of dropping
			// every multi-platform result for this keyword.
			staleRes.CacheHit = true
			staleRes.LatencyMS = latency
			staleRes.Error = ""
			return staleRes
		}
		res.Error = err.Error()
		return res
	}
	rstate.failCount = 0
	rstate.lastErr = ""
	rstate.openUntil = time.Time{}
	e.mu.Unlock()

	res.Items = items
	res.Total = len(items)
	e.putCache(cacheKey, res, 15*time.Minute)
	return res
}

func pluginTimeout(cfg model.PluginConfig) time.Duration {
	switch cfg.ID {
	case "pansou_public", "ext_pansou_api":
		return 10 * time.Second
	case "meitizy", "haitunsou":
		return 8 * time.Second
	case "xiaoyu", "huban", "jutoushe":
		return 12 * time.Second
	case "miosou":
		return 22 * time.Second
	default:
		return 4500 * time.Millisecond
	}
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
				e.memCache[key] = cachedResult{res: sr, expires: time.Now().Add(2 * time.Minute)}
				e.mu.Unlock()
				return sr, true
			}
		}
	}
	return model.SourceResult{}, false
}

func (e *Engine) putCache(key string, res model.SourceResult, ttl time.Duration) {
	e.mu.Lock()
	if len(e.memCache) > 300 {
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

// getStaleCache returns a recently expired in-memory result as a grace fallback
// (up to 15 minutes past expiry) when the upstream source fails.
func (e *Engine) getStaleCache(key string) (model.SourceResult, bool) {
	e.mu.RLock()
	cr, ok := e.memCache[key]
	e.mu.RUnlock()
	if !ok || cr.res.Error != "" || len(cr.res.Items) == 0 {
		return model.SourceResult{}, false
	}
	if time.Since(cr.expires) > 15*time.Minute {
		return model.SourceResult{}, false
	}
	return cr.res, true
}
