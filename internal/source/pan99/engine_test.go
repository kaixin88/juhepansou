package pan99

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaixin88/qidianpansou/internal/model"
)

const sampleSearchJSON = `{
  "code": 200,
  "msg": "ok",
  "data": {
    "query": "office",
    "kind": "all",
    "match": "exact",
    "total": 24,
    "page": 1,
    "limit": 2,
    "has_more": true,
    "results": [
      {
        "id": "sf106061",
        "title": "WPS Office 国际版 最新版下载",
        "kind": "soft",
        "category": "安卓软件",
        "tags": ["WPS", "Office"],
        "platforms": ["quark"],
        "updated": "2026-12-22",
        "size": "",
        "detail_url": "https://www.99pan.cn/soft/sf106061",
        "own": true,
        "links": [
          {"provider": "quark", "provider_name": "夸克网盘", "own": true, "transfer": "own", "url": "https://pan.quark.cn/s/2f3ea6d74dab", "code": ""}
        ]
      },
      {
        "id": "086328e9061a5893",
        "title": "WPS Office 国际版 26.10.0 ☁️ 解锁会员，最强办公软件",
        "kind": "soft",
        "category": "安卓软件",
        "tags": ["安卓软件", "Office"],
        "platforms": ["quark"],
        "updated": "2026-10-19",
        "size": "176MB",
        "detail_url": "https://www.99pan.cn/soft/086328e9061a5893",
        "own": false,
        "links": [
          {"provider": "quark", "provider_name": "夸克网盘", "own": false, "transfer": "failed", "url": "https://pan.quark.cn/s/d0f5a222c088", "code": "", "jump_url": "https://pan.quark.cn/s/d0f5a222c088"}
        ]
      },
      {
        "id": "paid-only",
        "title": "付费资源没有链接",
        "kind": "movie",
        "category": "影视",
        "updated": "2026-12-01",
        "links": []
      }
    ]
  }
}`

const samplePopularJSON = `{
  "code": 200,
  "msg": "ok",
  "data": {"query": "abcdef", "kind": "all", "match": "popular", "total": 0, "page": 1, "limit": 20, "has_more": false, "results": []}
}`

func TestParseSearchResponseMapsResources(t *testing.T) {
	items, popular, err := parseSearchResponse([]byte(sampleSearchJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if popular {
		t.Fatalf("exact match must not be flagged popular")
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items (paid-only without links skipped), got %d: %+v", len(items), items)
	}
	first := items[0]
	if !first.From99Pan || first.Title != "WPS Office 国际版 最新版下载" {
		t.Fatalf("unexpected first item: %+v", first)
	}
	if first.UpdatedAt != "2026-12-22" || first.Category != "安卓软件" {
		t.Fatalf("metadata not mapped: %+v", first)
	}
	if len(first.Links) != 1 || first.Links[0].Platform != model.PlatformQuark || first.Links[0].ShareID != "2f3ea6d74dab" {
		t.Fatalf("link not mapped: %+v", first.Links)
	}
	if len(first.Links[0].Sources) != 1 || first.Links[0].Sources[0] != SourceID {
		t.Fatalf("link sources should be [99pan], got %+v", first.Links[0].Sources)
	}
	second := items[1]
	if second.Size != "176MB" {
		t.Fatalf("size not mapped: %+v", second)
	}
	if second.Links[0].Extra["jump_url"] != "https://pan.quark.cn/s/d0f5a222c088" {
		t.Fatalf("jump_url should be kept in extra, got %+v", second.Links[0].Extra)
	}
}

func TestParseSearchResponsePopularIsEmpty(t *testing.T) {
	items, popular, err := parseSearchResponse([]byte(samplePopularJSON))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !popular || len(items) != 0 {
		t.Fatalf("popular payload must produce zero items, popular=%v items=%d", popular, len(items))
	}
}

func TestParseSearchResponseCodeError(t *testing.T) {
	if _, _, err := parseSearchResponse([]byte(`{"code":500,"msg":"服务临时异常"}`)); err == nil {
		t.Fatalf("expected error for non-200 code")
	}
	if _, _, err := parseSearchResponse([]byte(`not json`)); err == nil {
		t.Fatalf("expected error for invalid json")
	}
}

func TestSearchAllCachesRepeatedQuery(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Path != "/v1/search" || r.URL.Query().Get("q") != "office" || r.URL.Query().Get("kind") != "all" {
			t.Errorf("unexpected request: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sampleSearchJSON))
	}))
	defer srv.Close()

	eng := NewEngine(nil, Config{Enabled: true, BaseURL: srv.URL, TimeoutMS: 3000})
	req := model.SearchRequest{Query: "office"}

	res := eng.SearchAll(context.Background(), req)
	if len(res) != 1 || len(res[0].Items) != 2 || res[0].Error != "" {
		t.Fatalf("unexpected first result: %+v", res)
	}
	res2 := eng.SearchAll(context.Background(), req)
	if len(res2) != 1 || !res2[0].CacheHit || len(res2[0].Items) != 2 {
		t.Fatalf("second query should hit cache: %+v", res2)
	}
	// 大小写不同也命中同一缓存键。
	res3 := eng.SearchAll(context.Background(), model.SearchRequest{Query: "OFFICE"})
	if len(res3) != 1 || !res3[0].CacheHit {
		t.Fatalf("case-insensitive cache should hit: %+v", res3)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("expected exactly 1 upstream call for cached query, got %d", got)
	}
}

func TestSearchAllSkipsShortQueryAndDisabled(t *testing.T) {
	eng := NewEngine(nil, Config{Enabled: true, BaseURL: "http://127.0.0.1:1", TimeoutMS: 3000})
	if got := eng.SearchAll(context.Background(), model.SearchRequest{Query: "a"}); len(got) != 0 {
		t.Fatalf("1-char query should be skipped, got %+v", got)
	}
	eng.UpdateConfig(Config{Enabled: false, BaseURL: "http://127.0.0.1:1", TimeoutMS: 3000})
	if got := eng.SearchAll(context.Background(), model.SearchRequest{Query: "office"}); len(got) != 0 {
		t.Fatalf("disabled engine must return nil, got %+v", got)
	}
}

func TestSearchAllRetriesOn500(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":500,"msg":"temporary"}`))
			return
		}
		_, _ = w.Write([]byte(sampleSearchJSON))
	}))
	defer srv.Close()

	eng := NewEngine(nil, Config{Enabled: true, BaseURL: srv.URL, TimeoutMS: 3000})
	res := eng.SearchAll(context.Background(), model.SearchRequest{Query: "office"})
	if len(res) != 1 || res[0].Error != "" || len(res[0].Items) != 2 {
		t.Fatalf("expected success after one retry, got %+v", res)
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("expected 2 upstream attempts, got %d", got)
	}
}

func TestSearchAllDegradesOn500WithoutCircuitTripOnFirstFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	eng := NewEngine(nil, Config{Enabled: true, BaseURL: srv.URL, TimeoutMS: 3000})
	res := eng.SearchAll(context.Background(), model.SearchRequest{Query: "office"})
	if len(res) != 1 || !res[0].Degraded || res[0].Error == "" {
		t.Fatalf("expected degraded result on persistent 502, got %+v", res)
	}
	// 3 次失败后熔断 90 秒，下一次直接降级且不再请求上游。
	_ = eng.SearchAll(context.Background(), model.SearchRequest{Query: "office2"})
	_ = eng.SearchAll(context.Background(), model.SearchRequest{Query: "office3"})
	st := eng.Status()
	if st.State != "degraded" || st.OpenUntil == "" {
		t.Fatalf("expected open circuit after 3 failures, got %+v", st)
	}
}

func TestRateLimiterEnforcesQuotas(t *testing.T) {
	now := time.Now()
	rl := newRateLimiter(now)
	// 突发 10 次允许，随后被每秒 5 次限住。
	for i := 0; i < 10; i++ {
		if !rl.take(now) {
			t.Fatalf("burst call %d should be allowed", i)
		}
	}
	if rl.take(now) {
		t.Fatalf("11th call within same second should be rate limited")
	}
	if rl.take(now.Add(2 * time.Second)) != true {
		t.Fatalf("call after 2s should be allowed again")
	}
	// 每分钟上限 30：首分钟每秒尝试一次，最多放行 30 次。
	rl2 := newRateLimiter(now)
	allowed := 0
	for i := 0; i < 60; i++ {
		if rl2.take(now.Add(time.Duration(i) * time.Second)) {
			allowed++
		}
	}
	if allowed != 30 {
		t.Fatalf("minute quota should allow exactly 30 calls in the first minute, got %d", allowed)
	}
	// 每小时上限 100：每 10 秒尝试一次，持续 40 分钟，最多放行 100 次。
	rlHour := newRateLimiter(now)
	allowedHour := 0
	for i := 0; i < 240; i++ {
		if rlHour.take(now.Add(time.Duration(i) * 10 * time.Second)) {
			allowedHour++
		}
	}
	if allowedHour != 100 {
		t.Fatalf("hour quota should cap calls at 100, got %d", allowedHour)
	}
	// 惩罚期：429 后 60 秒内一律拒绝。
	rl3 := newRateLimiter(now)
	rl3.penalize(now.Add(60 * time.Second))
	if rl3.take(now.Add(30 * time.Second)) {
		t.Fatalf("call during penalty window must be rejected")
	}
	if !rl3.take(now.Add(61 * time.Second)) {
		t.Fatalf("call after penalty window should be allowed")
	}
}

func TestStatusReportsQuotaSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sampleSearchJSON))
	}))
	defer srv.Close()
	eng := NewEngine(nil, Config{Enabled: true, BaseURL: srv.URL, TimeoutMS: 3000})
	_ = eng.SearchAll(context.Background(), model.SearchRequest{Query: "office"})
	st := eng.Status()
	if st.ID != SourceID || st.Type != model.SourceTypePan99 || !st.Enabled || st.State != "ready" {
		t.Fatalf("unexpected status: %+v", st)
	}
	if st.HourRemain != 99 || st.MinuteRemain != 29 {
		t.Fatalf("expected quota snapshot 99/hour 29/min after one call, got %d/%d", st.HourRemain, st.MinuteRemain)
	}
	if st.LastOKAt == "" || st.CachedQueries != 1 {
		t.Fatalf("expected last_ok_at and cached_queries=1, got %+v", st)
	}
}

func TestRateLimitFallbackUsesStaleCache(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(sampleSearchJSON))
	}))
	defer srv.Close()
	eng := NewEngine(nil, Config{Enabled: true, BaseURL: srv.URL, TimeoutMS: 3000})
	_ = eng.SearchAll(context.Background(), model.SearchRequest{Query: "office"})
	// 让内存缓存条目过期，但仍在 staleGrace 内。
	eng.mu.Lock()
	for k, v := range eng.memCache {
		v.expires = time.Now().Add(-time.Hour)
		eng.memCache[k] = v
	}
	eng.mu.Unlock()
	// 耗尽小时配额，模拟再次调用被限流。
	eng.limiter.mu.Lock()
	for i := 0; i < quotaPerHour; i++ {
		eng.limiter.calls = append(eng.limiter.calls, time.Now())
	}
	eng.limiter.mu.Unlock()

	res := eng.SearchAll(context.Background(), model.SearchRequest{Query: "office"})
	if len(res) != 1 || len(res[0].Items) != 2 || !res[0].CacheHit {
		t.Fatalf("expected stale cache fallback, got %+v", res)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("rate-limited call must not hit upstream again, got %d hits", got)
	}
}