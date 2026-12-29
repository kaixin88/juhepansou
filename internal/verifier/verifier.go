package verifier

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
	"github.com/kaixin88/qidianpansou/internal/source/pansou"
	"github.com/kaixin88/qidianpansou/internal/store"
)

const (
	ttlValid   = 24 * time.Hour
	ttlPwd     = 12 * time.Hour
	ttlInvalid = 6 * time.Hour
)

type platLimiter struct {
	sem     chan struct{}
	mu      sync.Mutex
	lastReq time.Time
	minGap  time.Duration
	fails   int
	coolEnd time.Time
}

// ContentInfo is a lightweight fingerprint of the share content observed
// during a fresh verification. Bookmark patrols compare snapshots to tell the
// user when a saved share got new files (or lost them).
type ContentInfo struct {
	Sig       string
	Summary   string
	UpdatedAt string
	updatedMS int64
}

type contentInfoKey struct{}

func withContentInfo(ctx context.Context) (context.Context, *ContentInfo) {
	if info, ok := ctx.Value(contentInfoKey{}).(*ContentInfo); ok {
		return ctx, info
	}
	info := &ContentInfo{}
	return context.WithValue(ctx, contentInfoKey{}, info), info
}

func recordContent(ctx context.Context, sig, summary string) {
	if strings.TrimSpace(sig) == "" {
		return
	}
	if info, ok := ctx.Value(contentInfoKey{}).(*ContentInfo); ok && info.Sig == "" {
		info.Sig = sig
		info.Summary = summary
	}
}

// recordContentUpdatedAt stores the latest file/content timestamp observed from
// a share listing. Cloud-drive list APIs mostly return Unix timestamps in
// milliseconds, while Baidu returns seconds; accept both and normalize to a
// Beijing-time string matching the rest of the search results.
func recordContentUpdatedAt(ctx context.Context, raw int64) {
	if raw <= 0 {
		return
	}
	ms := raw
	if raw < 1_000_000_000_000 {
		ms = raw * 1000
	}
	info, ok := ctx.Value(contentInfoKey{}).(*ContentInfo)
	if !ok || ms <= info.updatedMS {
		return
	}
	info.updatedMS = ms
	t := time.UnixMilli(ms).In(time.FixedZone("CST", 8*3600))
	if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 {
		info.UpdatedAt = t.Format("2006-01-02")
		return
	}
	info.UpdatedAt = t.Format("2006-01-02 15:04:05")
}

func latestListTimestamp(list []any, keys ...string) int64 {
	var latest int64
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, k := range keys {
			v := int64(firstFloatField(m, k))
			if v <= 0 {
				continue
			}
			if v < 1_000_000_000_000 {
				v *= 1000
			}
			if v > latest {
				latest = v
			}
		}
	}
	return latest
}

// VerifyLinkWithContent verifies a link and also returns a content snapshot
// fingerprint when the platform exposes a file list. Callers that need fresh
// snapshots should pass force=true so cached statuses don't skip the probe.
func (e *Engine) VerifyLinkWithContent(ctx context.Context, link model.ResourceLink, force bool) (model.ResourceLink, ContentInfo) {
	ctx, info := withContentInfo(ctx)
	res := e.VerifyLink(ctx, link, force)
	return res, *info
}

// IsEnabled reports whether link verification is globally enabled.
func (e *Engine) IsEnabled() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.enabled
}

func hashSnapshotParts(parts []string) string {
	sort.Strings(parts)
	sum := md5.Sum([]byte(strings.Join(parts, "\n")))
	return fmt.Sprintf("%x", sum)
}

func formatContentSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n)
	i := -1
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i < 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func firstStringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func firstFloatField(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return v
		case int64:
			return float64(v)
		case int:
			return float64(v)
		case json.Number:
			if f, err := v.Float64(); err == nil {
				return f
			}
		}
	}
	return 0
}

// quarkListFingerprint builds a stable signature + human summary from a Quark
// or UC share detail list.
func quarkListFingerprint(list []any, total int) (string, string) {
	parts := make([]string, 0, len(list))
	var sum int64
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := firstStringField(m, "file_name", "name")
		size := int64(firstFloatField(m, "size"))
		ftype := int(firstFloatField(m, "file_type"))
		updated := int64(firstFloatField(m, "updated_at", "last_update_at"))
		sum += size
		parts = append(parts, fmt.Sprintf("%s|%d|%d|%d", name, size, ftype, updated))
	}
	if len(parts) == 0 {
		return "", ""
	}
	count := total
	if count < len(parts) {
		count = len(parts)
	}
	summary := fmt.Sprintf("%d 个文件", count)
	if sum > 0 {
		summary += " · " + formatContentSize(sum)
	}
	return hashSnapshotParts(parts) + fmt.Sprintf(":n=%d", count), summary
}

// baiduListFingerprint builds a stable signature + human summary from a Baidu
// /share/list response.
func baiduListFingerprint(list []any) (string, string) {
	parts := make([]string, 0, len(list))
	var sum int64
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := firstStringField(m, "server_filename", "filename", "path")
		size := int64(firstFloatField(m, "size"))
		isdir := int(firstFloatField(m, "isdir"))
		mtime := int64(firstFloatField(m, "server_mtime", "modifytime"))
		sum += size
		parts = append(parts, fmt.Sprintf("%s|%d|%d|%d", name, size, isdir, mtime))
	}
	if len(parts) == 0 {
		return "", ""
	}
	summary := fmt.Sprintf("%d 个文件", len(parts))
	if sum > 0 {
		summary += " · " + formatContentSize(sum)
	}
	return hashSnapshotParts(parts) + fmt.Sprintf(":n=%d", len(parts)), summary
}

// Engine executes strictly anonymous, zero-cookie link liveness checks across all cloud drives.
type Engine struct {
	mu         sync.RWMutex
	store      *store.Store
	client     *http.Client
	enabled    bool
	limiters   map[string]*platLimiter
	inflightMu sync.Mutex
	inflight   map[string]*verifyCall
}

type verifyCall struct {
	done   chan struct{}
	result model.ResourceLink
}

// NewEngine creates an anonymous link verification engine supporting T0 & T1 platforms.
func NewEngine(st *store.Store, proxyURL string, enabled bool) *Engine {
	e := &Engine{
		store:    st,
		client:   netutil.NewProbeClientWithFallback(proxyURL, 7*time.Second),
		enabled:  enabled,
		limiters: make(map[string]*platLimiter),
		inflight: make(map[string]*verifyCall),
	}
	for _, p := range model.AllPlatforms {
		gap := 350 * time.Millisecond
		conc := 2
		switch p {
		case model.PlatformQuark, model.PlatformUC, model.Platform139, model.Platform123:
			gap = 250 * time.Millisecond
			conc = 3
		case model.PlatformBaidu, model.Platform115:
			gap = 600 * time.Millisecond
			conc = 2
		case model.PlatformDirect:
			gap = 150 * time.Millisecond
			conc = 4
		}
		e.limiters[p] = &platLimiter{sem: make(chan struct{}, conc), minGap: gap}
	}
	return e
}

// UpdateConfig refreshes proxy & enabled toggle.
func (e *Engine) UpdateConfig(proxyURL string, enabled bool) {
	e.mu.Lock()
	e.enabled = enabled
	e.client = netutil.NewProbeClientWithFallback(proxyURL, 7*time.Second)
	e.mu.Unlock()
}

// EnrichFromCache applies non-expired cached verification statuses to links without hitting the network.
func (e *Engine) EnrichFromCache(links []model.ResourceLink) {
	if e.store == nil {
		return
	}
	for i := range links {
		normalizeLinkIdentity(&links[i])
		key := linkCacheKey(links[i])
		if cached, ok := e.store.GetVerifyCache(key); ok {
			links[i].Status = cached.Status
			links[i].StatusMsg = cached.StatusMsg
			links[i].CheckedAt = cached.CheckedAt.Format(time.RFC3339)
			if cached.UpdatedAt != "" {
				links[i].UpdatedAt = cached.UpdatedAt
			}
		}
	}
}

// VerifyLink checks one link anonymously (respects cache unless force=true).
func (e *Engine) VerifyLink(ctx context.Context, link model.ResourceLink, force bool) model.ResourceLink {
	ctx, info := withContentInfo(ctx)
	normalizeLinkIdentity(&link)
	key := linkCacheKey(link)

	if !force && e.store != nil {
		if cached, ok := e.store.GetVerifyCache(key); ok {
			// "unknown" is a transient network/risk-control outcome, not a link
			// verdict. Never reuse it: a single bad proxy or network blip would
			// otherwise hide every valid link for this query on later searches.
			if cached.Status != model.StatusUnknown && !(cached.UpdatedAt == "" && supportsContentUpdatedAt(link.Platform)) {
				link.Status = cached.Status
				link.StatusMsg = cached.StatusMsg
				link.CheckedAt = cached.CheckedAt.Format(time.RFC3339)
				link.UpdatedAt = cached.UpdatedAt
				return link
			}
		}
	}

	e.mu.RLock()
	enabled := e.enabled
	client := e.client
	e.mu.RUnlock()
	if !enabled && !force {
		if link.Status == "" {
			link.Status = model.StatusUnchecked
		}
		if link.CheckedAt == "" {
			link.CheckedAt = model.NowISO()
		}
		return link
	}

	var call *verifyCall
	if !force {
		var wait bool
		call, wait = e.acquireVerifyCall(key)
		if wait {
			select {
			case <-call.done:
				return call.result
			case <-ctx.Done():
				link.Status = model.StatusUnknown
				link.StatusMsg = "检测超时"
				link.CheckedAt = model.NowISO()
				return link
			}
		}
		defer func() {
			e.finishVerifyCall(key, call, link)
		}()
	}

	status, msg := e.probeWithoutLimiter(ctx, client, link)
	now := time.Now()
	link.Status = status
	link.StatusMsg = msg
	link.CheckedAt = now.Format(time.RFC3339)
	if info.UpdatedAt != "" {
		link.UpdatedAt = info.UpdatedAt
	}

	ttl := time.Duration(0)
	switch status {
	case model.StatusValid:
		ttl = ttlValid
	case model.StatusPwdRequired:
		ttl = ttlPwd
	case model.StatusInvalid:
		ttl = ttlInvalid
	}
	if e.store != nil && ttl > 0 {
		_ = e.store.PutVerifyCache(store.VerifyCacheEntry{
			LinkKey:   key,
			Platform:  link.Platform,
			URL:       link.URL,
			Status:    status,
			StatusMsg: msg,
			UpdatedAt: link.UpdatedAt,
			CheckedAt: now,
			ExpiresAt: now.Add(ttl),
		})
	}
	return link
}

func supportsContentUpdatedAt(platform string) bool {
	switch platform {
	case model.PlatformQuark, model.PlatformBaidu:
		return true
	default:
		return false
	}
}

// normalizeLinkIdentity fills in the fields needed for a stable cache key and
// platform probe. Search results can arrive with an empty ShareID/Pwd when a
// source only supplies the URL, so doing this here keeps cached checks from
// fragmenting or accidentally reusing the wrong entry.
func normalizeLinkIdentity(link *model.ResourceLink) {
	if link == nil || strings.TrimSpace(link.URL) == "" {
		return
	}
	parsed := netutil.ParseShareURL(link.URL)
	if link.Platform == "" {
		link.Platform = parsed.Platform
	}
	if link.ShareID == "" {
		link.ShareID = parsed.ShareID
	}
	if link.Pwd == "" {
		link.Pwd = parsed.Pwd
	}
}

// probeWithoutLimiter verifies a single resource link anonymously.
func (e *Engine) probeWithoutLimiter(ctx context.Context, client *http.Client, link model.ResourceLink) (string, string) {
	// Magnet links are not supported by the product at all.
	if netutil.IsMagnetURL(link.URL) || strings.EqualFold(strings.TrimSpace(link.Platform), "magnet") {
		return model.StatusInvalid, "不支持磁力链接"
	}
	if strings.TrimSpace(link.ShareID) == "" && strings.TrimSpace(link.URL) == "" {
		return model.StatusInvalid, "链接为空"
	}

	lim := e.getLimiter(link.Platform)
	lim.mu.Lock()
	cooling := time.Now().Before(lim.coolEnd)
	lim.mu.Unlock()
	if cooling {
		return model.StatusUnknown, "该网盘触发限频冷却，稍后再检"
	}

	select {
	case lim.sem <- struct{}{}:
		defer func() { <-lim.sem }()
	case <-ctx.Done():
		return model.StatusUnknown, "检测超时"
	}

	// Gentle per-platform spacing to avoid aggressive traffic.
	lim.mu.Lock()
	wait := lim.minGap - time.Since(lim.lastReq)
	if wait > 0 {
		lim.mu.Unlock()
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return model.StatusUnknown, "检测超时"
		}
		lim.mu.Lock()
	}
	lim.lastReq = time.Now()
	lim.mu.Unlock()

	// Quark's token -> detail chain can take longer than 6s on a cold
	// NAS/proxy connection. A too-short deadline used to turn a perfectly
	// dead link into "unknown", which looks like the verifier is broken.
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	status, msg := e.probePlatform(pctx, client, link)
	if pctx.Err() != nil && status == model.StatusUnknown {
		msg = "检测超时，暂待确认"
	}

	// Track consecutive anti-bot/unknown failures for circuit breaker.
	lim.mu.Lock()
	msgLower := strings.ToLower(msg)
	riskLimited := strings.Contains(msgLower, "风控") ||
		strings.Contains(msgLower, "限流") ||
		strings.Contains(msgLower, "频繁") ||
		strings.Contains(msgLower, "繁忙") ||
		strings.Contains(msgLower, "验证码") ||
		strings.Contains(msgLower, "安全验证")
	if status == model.StatusUnknown && riskLimited {
		lim.fails++
		if lim.fails >= 4 {
			lim.coolEnd = time.Now().Add(90 * time.Second)
			lim.fails = 0
		}
	} else if status == model.StatusValid || status == model.StatusInvalid || status == model.StatusPwdRequired {
		lim.fails = 0
	}
	lim.mu.Unlock()
	return status, msg
}

func (e *Engine) acquireVerifyCall(key string) (*verifyCall, bool) {
	e.inflightMu.Lock()
	defer e.inflightMu.Unlock()
	if call, ok := e.inflight[key]; ok {
		return call, true
	}
	call := &verifyCall{done: make(chan struct{})}
	e.inflight[key] = call
	return call, false
}

func (e *Engine) finishVerifyCall(key string, call *verifyCall, result model.ResourceLink) {
	e.inflightMu.Lock()
	if call != nil {
		call.result = result
	}
	delete(e.inflight, key)
	if call != nil {
		close(call.done)
	}
	e.inflightMu.Unlock()
}

// VerifyBatch verifies up to maxCount links concurrently.
func (e *Engine) VerifyBatch(ctx context.Context, links []model.ResourceLink, force bool, maxCount int) []model.ResourceLink {
	if maxCount <= 0 || maxCount > len(links) {
		maxCount = len(links)
	}
	out := make([]model.ResourceLink, len(links))
	copy(out, links)
	var wg sync.WaitGroup
	for i := 0; i < maxCount; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out[idx] = e.VerifyLink(ctx, out[idx], force)
		}(i)
	}
	wg.Wait()
	return out
}

func (e *Engine) getLimiter(platform string) *platLimiter {
	e.mu.RLock()
	lim, ok := e.limiters[platform]
	e.mu.RUnlock()
	if ok {
		return lim
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	lim = &platLimiter{sem: make(chan struct{}, 2), minGap: 400 * time.Millisecond}
	e.limiters[platform] = lim
	return lim
}

func linkCacheKey(l model.ResourceLink) string {
	sid := l.ShareID
	if sid == "" {
		sid = netutil.HashID(l.URL)
	}
	// 提取码会改变链接的真实状态，不能把“缺码”和“带正确码”的
	// 检测结果放进同一个缓存桶。
	return l.Platform + ":" + sid + ":pwd=" + strings.TrimSpace(l.Pwd)
}

// probePlatform dispatches anonymous checks for all T0 & T1 cloud drives.
func (e *Engine) probePlatform(ctx context.Context, client *http.Client, link model.ResourceLink) (string, string) {
	switch link.Platform {
	// --- T0: Core priority drives ---
	// Quark / UC / Baidu implementations ported from PanSou's check_service.go
	// (github.com/fish2018/pansou), which is battle-tested against real share states.
	case model.PlatformQuark:
		return probeQuarkFamily(ctx, client, "https://drive-h.quark.cn/1/clouddrive/share/sharepage/token", "https://pan.quark.cn/", link.ShareID, link.Pwd, "夸克")
	case model.PlatformUC:
		return probeUC(ctx, client, link)
	case model.PlatformBaidu:
		return probeBaidu(ctx, client, link.URL, link.ShareID, link.Pwd)
	case model.Platform139:
		return probe139(ctx, client, link.URL, link.ShareID, link.Pwd)

	// --- T1: All remaining drives included in Phase 1 ---
	case model.PlatformAliyun:
		return probeAliyun(ctx, client, link.ShareID, link.Pwd)
	case model.Platform115:
		return probe115(ctx, client, link.URL, link.ShareID, link.Pwd)
	case model.Platform123:
		return probe123(ctx, client, link.ShareID, link.Pwd)
	case model.PlatformTianyi:
		return probeTianyi(ctx, client, link.URL, link.ShareID, link.Pwd)
	case model.PlatformXunlei:
		return probeXunlei(ctx, client, link.ShareID, link.Pwd)
	case model.PlatformPikPak:
		return probeHTMLShare(ctx, client, link.URL,
			[]string{"share not found", "has been deleted", "expired", "不存在", "已失效"},
			[]string{"passcode", "password", "提取码"},
			[]string{"pikpak"},
			link.Pwd != "",
		)
	case model.PlatformDirect:
		return probeDirectHTTP(ctx, client, link.URL)
	default:
		return probeDirectHTTP(ctx, client, link.URL)
	}
}

// probeQuarkFamily ports PanSou's checkQuark (github.com/fish2018/pansou
// service/check_service.go): token -> detail, using share.status + list to
// decide validity. Quark keeps returning code=0 on the token endpoint for
// cancelled shares, so the detail call is mandatory.
func probeQuarkFamily(ctx context.Context, client *http.Client, tokenEndpoint, referer, shareID, pwd, label string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	payload := map[string]any{
		"pwd_id":                            shareID,
		"passcode":                          pwd,
		"support_visit_limit_private_share": true,
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint+"?pr=ucpro&fr=pc&uc_param_str=", bytes.NewReader(b))
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", strings.TrimRight(referer, "/"))

	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "网络不可达或超时"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		return model.StatusUnknown, label + "限流/风控，暂待确认"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var res struct {
		Status  int    `json:"status"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Stoken string `json:"stoken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return model.StatusUnknown, label + "响应格式异常"
	}
	msg := strings.TrimSpace(res.Message)
	low := strings.ToLower(msg)
	switch res.Code {
	case 0:
		// continue to detail check
	case 41008, 41009:
		return model.StatusPwdRequired, "分享存在，需要提取码"
	case 41004, 41010, 41011:
		return model.StatusInvalid, firstNonEmpty(msg, label+"分享已失效")
	default:
		switch {
		case containsAnyStr(low, "不存在", "失效", "违规", "过期", "取消", "not found"):
			return model.StatusInvalid, firstNonEmpty(msg, label+"分享已失效")
		case containsAnyStr(low, "提取码", "密码", "passcode"):
			return model.StatusPwdRequired, "分享存在，需要提取码"
		default:
			return model.StatusUnknown, firstNonEmpty(msg, fmt.Sprintf("%s返回码 %d", label, res.Code))
		}
	}
	if res.Status != 0 && res.Status != http.StatusOK {
		return model.StatusInvalid, firstNonEmpty(msg, "分享链接失效或不存在")
	}
	if res.Data.Stoken == "" {
		return model.StatusUnknown, "访问令牌缺失"
	}

	// PanSou uses drive-pc for the detail call.
	q := url.Values{}
	q.Set("pwd_id", shareID)
	q.Set("stoken", res.Data.Stoken)
	q.Set("ver", "2")
	q.Set("pr", "ucpro")
	q.Set("fr", "pc")
	q.Set("uc_param_str", "")
	q.Set("pdir_fid", "0")
	q.Set("force", "0")
	q.Set("_page", "1")
	q.Set("_size", "50")
	q.Set("_fetch_banner", "0")
	q.Set("_fetch_share", "1")
	q.Set("fetch_relate_conversation", "0")
	q.Set("_fetch_total", "1")
	q.Set("_sort", "file_type:asc,file_name:asc")
	dreq, derr := http.NewRequestWithContext(ctx, http.MethodGet, "https://drive-pc.quark.cn/1/clouddrive/share/sharepage/detail?"+q.Encode(), nil)
	if derr != nil {
		return model.StatusUnknown, "详情请求构造失败"
	}
	dreq.Header.Set("Accept", "application/json, text/plain, */*")
	dreq.Header.Set("User-Agent", netutil.DefaultUserAgent)
	dreq.Header.Set("Referer", referer)
	dreq.Header.Set("Origin", strings.TrimRight(referer, "/"))
	dreq.Header.Set("Cache-Control", "no-cache")
	dresp, derr := client.Do(dreq)
	if derr != nil {
		return model.StatusUnknown, "详情请求失败"
	}
	defer dresp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(dresp.Body, 1024*1024))
	var dres struct {
		Status  int    `json:"status"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			List  []any `json:"list"`
			Total int   `json:"total"`
			Share struct {
				Status           int   `json:"status"`
				PartialViolation bool  `json:"partial_violation"`
				ExpiredAt        int64 `json:"expired_at"`
			} `json:"share"`
			IsExpire bool `json:"is_expire"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &dres) != nil {
		return model.StatusUnknown, label + "详情响应异常"
	}
	// Quark/UC return HTTP 404 together with code 41004 for a cancelled
	// share. The body is still authoritative; inspect code before looking at
	// the HTTP status so a known-dead share is not downgraded to "unknown".
	if dres.Code != 0 {
		m := strings.TrimSpace(dres.Message)
		ml := strings.ToLower(m)
		switch {
		case containsAnyStr(ml, "提取码", "密码", "passcode"):
			return model.StatusPwdRequired, firstNonEmpty(m, "需要提取码")
		case containsAnyStr(ml, "不存在", "失效", "违规", "过期", "取消"):
			return model.StatusInvalid, firstNonEmpty(m, label+"分享已失效")
		default:
			return model.StatusUnknown, firstNonEmpty(m, "无法确认链接状态")
		}
	}
	share := dres.Data.Share
	if len(dres.Data.List) == 0 {
		switch {
		case share.Status > 1 && share.PartialViolation:
			return model.StatusInvalid, fmt.Sprintf("分享部分违规已失效(share_status=%d)", share.Status)
		case share.Status > 1:
			return model.StatusInvalid, fmt.Sprintf("分享已失效(share_status=%d)", share.Status)
		case dres.Data.IsExpire:
			return model.StatusInvalid, "分享已过期"
		default:
			return model.StatusInvalid, "分享无效：文件列表为空"
		}
	}
	// Capture a content snapshot so bookmark patrols can detect new episodes or
	// replaced files. When the share root contains a single folder, peek inside
	// it so "same folder, new files" still changes the signature.
	latestUpdated := latestListTimestamp(dres.Data.List, "updated_at", "last_update_at")
	if sig, summary := quarkListFingerprint(dres.Data.List, dres.Data.Total); sig != "" {
		if len(dres.Data.List) == 1 {
			if m, ok := dres.Data.List[0].(map[string]any); ok {
				if fid := firstStringField(m, "fid"); fid != "" {
					if child, childTotal, ok := fetchQuarkSubList(ctx, client, referer, shareID, res.Data.Stoken, fid); ok && len(child) > 0 {
						if cl := latestListTimestamp(child, "updated_at", "last_update_at"); cl > latestUpdated {
							latestUpdated = cl
						}
						if csig, csum := quarkListFingerprint(child, childTotal); csig != "" {
							sig, summary = csig, csum
						}
					}
				}
			}
		}
		recordContent(ctx, sig, summary)
	}
	recordContentUpdatedAt(ctx, latestUpdated)
	if share.ExpiredAt > 0 && time.Now().UnixMilli() > share.ExpiredAt {
		return model.StatusInvalid, "分享已过期"
	}
	switch {
	case share.Status == 1 && share.PartialViolation:
		return model.StatusValid, label + "链接有效（部分文件违规）"
	case share.Status == 1:
		return model.StatusValid, label + "分享有效"
	case share.Status == 3 && share.PartialViolation:
		return model.StatusInvalid, "分享因违规已失效"
	case share.Status == 3:
		return model.StatusValid, label + "分享有效"
	case share.Status > 1:
		return model.StatusInvalid, fmt.Sprintf("分享已失效(share_status=%d)", share.Status)
	case share.PartialViolation:
		return model.StatusValid, label + "链接有效（部分文件违规）"
	default:
		return model.StatusValid, label + "分享有效"
	}
}

// fetchQuarkSubList lists the children of one shared folder (anonymous, same
// sharepage/detail endpoint with pdir_fid). Used only for content snapshots.
func fetchQuarkSubList(ctx context.Context, client *http.Client, referer, shareID, stoken, pdirFid string) ([]any, int, bool) {
	q := url.Values{}
	q.Set("pwd_id", shareID)
	q.Set("stoken", stoken)
	q.Set("ver", "2")
	q.Set("pr", "ucpro")
	q.Set("fr", "pc")
	q.Set("pdir_fid", pdirFid)
	q.Set("force", "0")
	q.Set("_page", "1")
	q.Set("_size", "100")
	q.Set("_fetch_banner", "0")
	q.Set("_fetch_share", "0")
	q.Set("_fetch_total", "1")
	q.Set("_sort", "file_type:asc,file_name:asc")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://drive-pc.quark.cn/1/clouddrive/share/sharepage/detail?"+q.Encode(), nil)
	if err != nil {
		return nil, 0, false
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", strings.TrimRight(referer, "/"))
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	var out struct {
		Code int `json:"code"`
		Data struct {
			List  []any `json:"list"`
			Total int   `json:"total"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Code != 0 {
		return nil, 0, false
	}
	return out.Data.List, out.Data.Total, true
}

// probeUC ports PanSou's checkUC: UC's public share page is reliable enough
// for anonymous probing, and it avoids treating a missing token as "dead".
func probeUC(ctx context.Context, client *http.Client, link model.ResourceLink) (string, string) {
	if link.ShareID == "" || link.URL == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.URL, nil)
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	// PanSou's UC path uses the mobile user agent for a public page probe.
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 10; Mobile) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "网络超时或不可达"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return model.StatusInvalid, "链接失效"
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		return model.StatusUnknown, "UC 限流/风控，暂待确认"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	text := strings.ToLower(string(body))
	if pansou.LooksLikeCaptcha(string(body)) {
		return model.StatusUnknown, "触发人机验证，暂待确认"
	}
	switch {
	case containsAnyStr(text, "失效", "不存在", "违规", "删除", "已过期", "被取消"):
		return model.StatusInvalid, "UC 分享已失效"
	case containsAnyStr(text, "提取码", "访问码", "请输入密码"):
		return model.StatusPwdRequired, "UC 分享存在，需要提取码"
	case containsAnyStr(text, "drive.uc.cn", "分享的文件", "文件列表"):
		return model.StatusValid, "UC 分享有效"
	default:
		return model.StatusUnknown, "无法确认 UC 链接状态"
	}
}

func containsAnyStr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// probeBaidu uses the same anonymous visitor flow as PanSou/快影:
// first resolve the public share page (acquiring a real visitor BAIDUID),
// then use /share/verify and /share/list with that visitor session. It never
// reads or sends a logged-in user's cookies.
func probeBaidu(ctx context.Context, client *http.Client, shareURL, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	pageSurl, verifySurl := baiduSurls(shareID)
	if pageSurl == "" || verifySurl == "" {
		return model.StatusUnknown, "无法解析百度分享短链"
	}

	anon := newBaiduVisitorClient(client)
	rawDraft := chain{
		headers: map[string]string{
			"User-Agent":                baiduEdgeUA,
			"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
			"Accept-Language":           "zh-CN,zh;q=0.9,en;q=0.8",
			"Upgrade-Insecure-Requests": "1",
		},
		follow: true,
	}
	shareURL = "https://pan.baidu.com/s/" + pageSurl
	if pwd != "" {
		shareURL += "?pwd=" + url.QueryEscape(pwd)
	}

	resp, body, finalURL, err := anon.do(ctx, http.MethodGet, shareURL, nil, rawDraft)
	if err != nil {
		return model.StatusUnknown, "百度页面请求失败"
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		return model.StatusUnknown, "百度限流/风控，暂待确认"
	}
	if baiduDeadPage(finalURL, body) {
		return model.StatusInvalid, "百度分享已失效"
	}

	if strings.Contains(finalURL, "/share/init") {
		if pwd == "" {
			return model.StatusPwdRequired, "百度分享存在，需要提取码"
		}
		// The first share page redirects to /share/init when a passcode is
		// required. Post it to the public /share/verify endpoint, keeping the
		// visitor cookie jar from the initial response.
		vparams := url.Values{}
		vparams.Set("surl", verifySurl)
		vparams.Set("t", fmt.Sprintf("%d", time.Now().UnixMilli()))
		vparams.Set("bioc", "1")
		form := url.Values{}
		form.Set("pwd", pwd)
		form.Set("vcode", "")
		form.Set("vcode_str", "")
		vhead := map[string]string{
			"User-Agent":       baiduEdgeUA,
			"Accept":           "application/json, text/javascript, */*; q=0.01",
			"Content-Type":     "application/x-www-form-urlencoded; charset=UTF-8",
			"Origin":           "https://pan.baidu.com",
			"Referer":          finalURL,
			"X-Requested-With": "XMLHttpRequest",
		}
		_, vbody, _, verr := anon.do(ctx, http.MethodPost, "https://pan.baidu.com/share/verify?"+vparams.Encode(), []byte(form.Encode()), chain{headers: vhead, follow: false})
		if verr != nil {
			return model.StatusUnknown, "百度提取码验证请求失败"
		}
		var vr struct {
			Errno  int    `json:"errno"`
			Errmsg string `json:"errmsg"`
			Randsk string `json:"randsk"`
		}
		if json.Unmarshal([]byte(vbody), &vr) == nil {
			if vr.Errno == 0 && vr.Randsk != "" {
				anon.setCookie("BDCLND", vr.Randsk)
			} else if vr.Errno == -9 || vr.Errno == -12 {
				return model.StatusPwdRequired, "提取码错误或缺失"
			} else if vr.Errno != 0 {
				return model.StatusUnknown, firstNonEmpty(vr.Errmsg, "百度提取码验证未通过")
			}
		} else if strings.Contains(vbody, "vcode") || strings.Contains(vbody, "验证码") {
			return model.StatusUnknown, "百度触发验证码，暂待确认"
		}
		resp, body, finalURL, err = anon.do(ctx, http.MethodGet, shareURL, nil, chain{
			headers: map[string]string{
				"User-Agent":      baiduEdgeUA,
				"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
				"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
				"Referer":         finalURL,
			},
			follow: true,
		})
		if err != nil {
			return model.StatusUnknown, "百度分享页请求失败"
		}
		if baiduDeadPage(finalURL, body) {
			return model.StatusInvalid, "百度分享已失效"
		}
	}

	if strings.Contains(finalURL, "/share/init") || strings.Contains(body, "请输入提取码") {
		if pwd == "" {
			return model.StatusPwdRequired, "百度分享存在，需要提取码"
		}
	}

	meta := parseBaiduShareHTML(body)
	bdclnd := anon.cookie("BDCLND")
	if meta.ShareID == "" || meta.ShareUK == "" {
		// Some share pages render the context from JS after the first response.
		// Keep the visitor session and retry the list endpoint without claiming
		// the share is dead.
		if pwd != "" && bdclnd != "" {
			// Fall through to the list endpoint; it can still confirm the share.
		} else {
			if containsAnyStr(strings.ToLower(body), "提取码", "访问码", "密码") {
				return model.StatusPwdRequired, "百度分享存在，需要提取码"
			}
			// Older public share pages (the same ones PanSou/快影 still
			// encounter) expose the directory through the legacy
			// /share/list?shorturl=... endpoint without embedding shareid/uk.
			if status, msg := probeBaiduFallback(ctx, anon.base, shareURL, verifySurl, pwd); status != model.StatusUnknown {
				return status, msg
			}
			return model.StatusUnknown, "百度分享页面缺少公开目录信息"
		}
	}

	listParams := url.Values{}
	listParams.Set("web", "1")
	listParams.Set("page", "1")
	listParams.Set("num", "20")
	listParams.Set("order", "time")
	listParams.Set("desc", "1")
	listParams.Set("showempty", "0")
	listParams.Set("view_mode", "1")
	listParams.Set("root", "1")
	listParams.Set("shorturl", verifySurl)
	listParams.Set("clienttype", "0")
	if meta.ShareID != "" {
		listParams.Set("shareid", meta.ShareID)
	}
	if meta.ShareUK != "" {
		listParams.Set("uk", meta.ShareUK)
	}
	if bdclnd != "" {
		listParams.Set("sekey", bdclnd)
		listParams.Set("is_from_web", "true")
	}
	// Use a visitor BAIDUID only when the server issued one. Never fabricate it.
	if bid := anon.cookie("BAIDUID"); bid != "" {
		listParams.Set("logid", base64.StdEncoding.EncodeToString([]byte(bid)))
	}
	listHeaders := map[string]string{
		"User-Agent":       baiduEdgeUA,
		"Accept":           "application/json, text/javascript, */*; q=0.01",
		"Accept-Language":  "zh-CN,zh;q=0.9,en;q=0.8",
		"Origin":           "https://pan.baidu.com",
		"Referer":          shareURL,
		"X-Requested-With": "XMLHttpRequest",
	}
	_, lbody, _, lerr := anon.do(ctx, http.MethodGet, "https://pan.baidu.com/share/list?"+listParams.Encode(), nil, chain{headers: listHeaders, follow: false})
	if lerr != nil {
		return model.StatusUnknown, "百度目录请求失败"
	}
	var lr struct {
		Errno  int    `json:"errno"`
		Errmsg string `json:"errmsg"`
		List   []any  `json:"list"`
	}
	if json.Unmarshal([]byte(lbody), &lr) != nil {
		return model.StatusUnknown, "百度目录响应异常"
	}
	if isBaiduRiskCode(lr.Errno) || containsAnyStr(strings.ToLower(lr.Errmsg), "验证码", "安全验证", "频繁", "风控") {
		return model.StatusUnknown, "百度触发安全验证，暂待确认"
	}
	if lr.Errno == 0 && len(lr.List) > 0 {
		// Snapshot the directory content for bookmark update detection; if the
		// share is a single folder, peek one level deep so new episodes count.
		latestUpdated := latestListTimestamp(lr.List, "server_mtime", "modifytime")
		if sig, summary := baiduListFingerprint(lr.List); sig != "" {
			if len(lr.List) == 1 {
				if m, ok := lr.List[0].(map[string]any); ok {
					name := firstStringField(m, "server_filename", "filename", "path")
					if name != "" && int(firstFloatField(m, "isdir")) == 1 {
						if child, ok := fetchBaiduSubList(ctx, anon, shareURL, verifySurl, meta, bdclnd, name); ok && len(child) > 0 {
							if cl := latestListTimestamp(child, "server_mtime", "modifytime"); cl > latestUpdated {
								latestUpdated = cl
							}
							if csig, csum := baiduListFingerprint(child); csig != "" {
								sig, summary = csig, csum
							}
						}
					}
				}
			}
			recordContent(ctx, sig, summary)
		}
		recordContentUpdatedAt(ctx, latestUpdated)
	}
	switch lr.Errno {
	case 0:
		if len(lr.List) > 0 {
			return model.StatusValid, "百度网盘分享有效"
		}
		return model.StatusInvalid, "百度分享内容为空"
	case -9, -12:
		return model.StatusPwdRequired, "需要提取码"
	case -7, 105, 115, 117, 145, -70:
		return model.StatusInvalid, "百度分享已失效"
	default:
		return model.StatusUnknown, firstNonEmpty(lr.Errmsg, "无法确认百度链接状态")
	}
}

func isBaiduRiskCode(code int) bool {
	switch code {
	case -62, -19, -63, -64, -65, 8046, 9100, 9200, 9300, 9400, 9500:
		return true
	default:
		return false
	}
}

// fetchBaiduSubList lists the children of one shared folder for content
// snapshotting. Failure simply means no deeper snapshot is available.
func fetchBaiduSubList(ctx context.Context, anon *baiduVisitor, shareURL, verifySurl string, meta baiduShareMeta, bdclnd, dirName string) ([]any, bool) {
	listParams := url.Values{}
	listParams.Set("web", "1")
	listParams.Set("page", "1")
	listParams.Set("num", "100")
	listParams.Set("order", "time")
	listParams.Set("desc", "1")
	listParams.Set("showempty", "0")
	listParams.Set("view_mode", "1")
	listParams.Set("root", "0")
	listParams.Set("shorturl", verifySurl)
	listParams.Set("clienttype", "0")
	listParams.Set("dir", "/"+strings.TrimPrefix(dirName, "/"))
	if meta.ShareID != "" {
		listParams.Set("shareid", meta.ShareID)
	}
	if meta.ShareUK != "" {
		listParams.Set("uk", meta.ShareUK)
	}
	if bdclnd != "" {
		listParams.Set("sekey", bdclnd)
		listParams.Set("is_from_web", "true")
	}
	if bid := anon.cookie("BAIDUID"); bid != "" {
		listParams.Set("logid", base64.StdEncoding.EncodeToString([]byte(bid)))
	}
	headers := map[string]string{
		"User-Agent":       baiduEdgeUA,
		"Accept":           "application/json, text/javascript, */*; q=0.01",
		"Accept-Language":  "zh-CN,zh;q=0.9,en;q=0.8",
		"Origin":           "https://pan.baidu.com",
		"Referer":          shareURL,
		"X-Requested-With": "XMLHttpRequest",
	}
	_, lbody, _, err := anon.do(ctx, http.MethodGet, "https://pan.baidu.com/share/list?"+listParams.Encode(), nil, chain{headers: headers, follow: false})
	if err != nil {
		return nil, false
	}
	var lr struct {
		Errno int   `json:"errno"`
		List  []any `json:"list"`
	}
	if json.Unmarshal([]byte(lbody), &lr) != nil || lr.Errno != 0 || len(lr.List) == 0 {
		return nil, false
	}
	return lr.List, true
}

const baiduEdgeUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36 Edg/159.0.0.0"

type chain struct {
	headers map[string]string
	follow  bool
}

type baiduVisitor struct {
	base *http.Client
	jar  http.CookieJar
}

func newBaiduVisitorClient(base *http.Client) *baiduVisitor {
	jar, _ := cookiejar.New(nil)
	cl := *base
	cl.Jar = jar
	cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 8 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &baiduVisitor{base: &cl, jar: jar}
}

func (b *baiduVisitor) setCookie(name, value string) {
	u, _ := url.Parse("https://pan.baidu.com")
	b.jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: "/", Domain: ".pan.baidu.com"}})
}

func (b *baiduVisitor) cookie(name string) string {
	u, _ := url.Parse("https://pan.baidu.com")
	for _, c := range b.jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func (b *baiduVisitor) do(ctx context.Context, method, target string, body []byte, c chain) (*http.Response, string, string, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rdr)
	if err != nil {
		return nil, "", "", err
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	cl := *b.base
	if !c.follow {
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	finalURL := target
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return resp, string(raw), finalURL, nil
}

func baiduSurls(raw string) (page, verify string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	page = raw
	verify = raw
	if len(raw) >= 16 && (raw[0] == '1' || raw[0] == '5') {
		verify = raw[1:]
	} else {
		page = "1" + raw
	}
	return page, verify
}

type baiduShareMeta struct {
	ShareID string
	ShareUK string
}

var (
	reBaiduShareID = regexp.MustCompile(`(?i)["']?shareid["']?\s*[:=]\s*["']?(\d+)`)
	reBaiduShareUK = regexp.MustCompile(`(?i)["']?share_uk["']?\s*[:=]\s*["']?(\d+)`)
)

func parseBaiduShareHTML(body string) baiduShareMeta {
	var out baiduShareMeta
	if m := reBaiduShareID.FindStringSubmatch(body); len(m) == 2 {
		out.ShareID = m[1]
	}
	if m := reBaiduShareUK.FindStringSubmatch(body); len(m) == 2 {
		out.ShareUK = m[1]
	}
	return out
}

func baiduDeadPage(finalURL, body string) bool {
	lowURL := strings.ToLower(finalURL)
	if strings.Contains(lowURL, "/error") || strings.Contains(lowURL, "share_nofound") {
		return true
	}
	// Baidu's "link not found" page is a normal HTML 200 response with the
	// exact title below. Check the title before generic share context regexes.
	lowerBody := strings.ToLower(body)
	if strings.Contains(lowerBody, "<title>百度网盘-链接不存在</title>") ||
		strings.Contains(lowerBody, "百度网盘-链接不存在") {
		return true
	}
	head := body
	if len(head) > 30000 {
		head = head[:30000]
	}
	lowHead := strings.ToLower(head)
	// A dead Baidu page often still embeds generic shareid/share_uk in an
	// unrelated script. Title/phrase checks are therefore authoritative for
	// the public share page, while a valid page will not contain these
	// explicit failure phrases.
	return containsAnyStr(lowHead, "分享已失效", "分享不存在", "取消分享了", "该分享已删除", "页面不存在", "涉及侵权", "含违规内容", "文件已被取消", "链接已失效", "share_nofound", "百度网盘-链接不存在")
}

func probeBaiduFallback(ctx context.Context, client *http.Client, shareURL, shareID, pwd string) (string, string) {
	bdclnd := ""
	if pwd != "" {
		form := url.Values{}
		form.Set("pwd", pwd)
		form.Set("vcode", "")
		form.Set("vcode_str", "")
		verifyURL := fmt.Sprintf("https://pan.baidu.com/share/verify?surl=%s&pwd=%s", url.QueryEscape(shareID), url.QueryEscape(pwd))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
		if err != nil {
			return model.StatusUnknown, "请求构造失败"
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", shareURL)
		req.Header.Set("User-Agent", netutil.DefaultUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			return model.StatusUnknown, "验证请求失败"
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		var vr struct {
			Errno  int    `json:"errno"`
			Errmsg string `json:"errmsg"`
			Randsk string `json:"randsk"`
		}
		_ = json.Unmarshal(raw, &vr)
		switch vr.Errno {
		case 0:
			bdclnd = vr.Randsk
		case -9, -12:
			return model.StatusPwdRequired, "提取码错误或缺失"
		default:
			return model.StatusUnknown, firstNonEmpty(vr.Errmsg, "提取码验证失败")
		}
	}

	listURL := fmt.Sprintf("https://pan.baidu.com/share/list?web=1&page=1&num=20&order=time&desc=1&showempty=0&shorturl=%s&root=1&clienttype=0", url.QueryEscape(shareID))
	lreq, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	lreq.Header.Set("Accept", "application/json, text/plain, */*")
	lreq.Header.Set("Referer", shareURL)
	lreq.Header.Set("User-Agent", netutil.DefaultUserAgent)
	if bdclnd != "" {
		lreq.Header.Set("Cookie", "BDCLND="+bdclnd)
	}
	lresp, err := client.Do(lreq)
	if err != nil {
		return model.StatusUnknown, "列表请求失败"
	}
	defer lresp.Body.Close()
	lraw, _ := io.ReadAll(io.LimitReader(lresp.Body, 512*1024))
	var lr struct {
		Errno  int    `json:"errno"`
		Errmsg string `json:"errmsg"`
		List   []any  `json:"list"`
	}
	_ = json.Unmarshal(lraw, &lr)
	switch lr.Errno {
	case 0:
		if len(lr.List) > 0 {
			if sig, summary := baiduListFingerprint(lr.List); sig != "" {
				recordContent(ctx, sig, summary)
			}
			recordContentUpdatedAt(ctx, latestListTimestamp(lr.List, "server_mtime", "modifytime"))
			return model.StatusValid, "百度网盘分享有效"
		}
		return model.StatusInvalid, "分享内容为空"
	case -9, -12:
		return model.StatusPwdRequired, "需要提取码"
	case -7, 105, 115, 117, 145:
		return model.StatusInvalid, "分享已失效"
	default:
		if containsAnyStr(strings.ToLower(lr.Errmsg), "不存在", "失效", "取消", "删除", "违规", "过期") {
			return model.StatusInvalid, firstNonEmpty(lr.Errmsg, "分享已失效")
		}
		return model.StatusUnknown, firstNonEmpty(lr.Errmsg, "无法确认链接状态")
	}
}

func probeAliyun(ctx context.Context, client *http.Client, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	b, _ := json.Marshal(map[string]string{"share_id": shareID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.aliyundrive.com/adrive/v3/share_link/get_share_by_anonymous", bytes.NewReader(b))
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Referer", "https://www.alipan.com/")
	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "网络超时"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return model.StatusUnknown, "阿里云盘限流"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var res struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		ShareName string `json:"share_name"`
		HasPwd    bool   `json:"has_pwd"`
	}
	if json.Unmarshal(body, &res) != nil {
		return model.StatusUnknown, "响应异常"
	}
	if res.ShareName != "" && res.Code == "" {
		if res.HasPwd && pwd == "" {
			return model.StatusPwdRequired, "阿里云盘分享存在，需提取码"
		}
		return model.StatusValid, "阿里云盘分享有效"
	}
	low := strings.ToLower(res.Code + " " + res.Message)
	if strings.Contains(low, "notfound") || strings.Contains(low, "cancel") || strings.Contains(low, "expired") || strings.Contains(res.Message, "失效") || strings.Contains(res.Message, "取消") {
		return model.StatusInvalid, firstNonEmpty(res.Message, "阿里云盘分享已失效")
	}
	return model.StatusUnknown, firstNonEmpty(res.Message, "暂无法确认")
}

func probe123(ctx context.Context, client *http.Client, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	u := fmt.Sprintf("https://www.123pan.com/api/share/info?shareKey=%s", url.QueryEscape(shareID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "网络超时"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return model.StatusValid, "123云盘分享有效"
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return model.StatusUnknown, "123 云盘限流，暂待确认"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			HasPwd bool `json:"HasPwd"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &res) != nil {
		return model.StatusUnknown, "响应异常"
	}
	switch {
	case res.Code == 0:
		if res.Data.HasPwd && pwd == "" {
			return model.StatusPwdRequired, "123 分享存在，需提取码"
		}
		return model.StatusValid, "123云盘分享有效"
	case res.Data.HasPwd:
		return model.StatusPwdRequired, "123 分享存在，需提取码"
	case strings.Contains(strings.ToLower(res.Message), "提取码") || strings.Contains(res.Message, "密码"):
		return model.StatusPwdRequired, "123 分享存在，需提取码"
	case res.Message != "":
		if containsAnyStr(strings.ToLower(res.Message), "过期", "取消", "不存在", "失效", "违规", "删除") {
			return model.StatusInvalid, res.Message
		}
		return model.StatusUnknown, res.Message
	default:
		return model.StatusInvalid, "123 分享已失效"
	}
}

func probe139(ctx context.Context, client *http.Client, shareURL, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	// First check anonymous public info endpoint; fallback to HTML page probe.
	b, _ := json.Marshal(map[string]any{
		"getOutLinkInfoReq": map[string]any{
			"linkID": shareID,
			"passwd": pwd,
			"caSrt":  1,
			"coSrt":  1,
			"bNum":   1,
			"eNum":   1,
			"pCaID":  "root",
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://share-kd-njs.yun.139.com/yun-share/richlifeApp/devapp/IOutLink/getOutLinkInfoV6", bytes.NewReader(b))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", netutil.DefaultUserAgent)
		req.Header.Set("Referer", "https://yun.139.com/")
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			var res struct {
				ResultCode string `json:"resultCode"`
				Desc       string `json:"desc"`
			}
			if json.Unmarshal(body, &res) == nil && res.ResultCode != "" {
				if res.ResultCode == "0" {
					return model.StatusValid, "移动云盘分享有效"
				}
				if strings.Contains(res.Desc, "提取码") || strings.Contains(res.Desc, "密码") {
					return model.StatusPwdRequired, "分享存在，需提取码"
				}
				if strings.Contains(res.Desc, "失效") || strings.Contains(res.Desc, "取消") || strings.Contains(res.Desc, "过期") || strings.Contains(res.Desc, "不存在") {
					return model.StatusInvalid, res.Desc
				}
			}
		}
	}
	return probeHTMLShare(ctx, client, shareURL,
		[]string{"链接已失效", "分享已取消", "链接不存在", "已过期", "违反"},
		[]string{"提取码", "访问码"},
		[]string{"移动云盘", "yun.139.com"},
		pwd != "",
	)
}

func probe115(ctx context.Context, client *http.Client, shareURL, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	if strings.TrimSpace(pwd) == "" {
		// 115's public snap endpoint does not reliably distinguish a
		// cancelled share from a valid one when receive_code is absent.
		// PanSou explicitly reports it as locked rather than guessing dead.
		return model.StatusPwdRequired, "115 分享需要访问码"
	}
	apiURL := fmt.Sprintf("https://115cdn.com/webapi/share/snap?share_code=%s&offset=0&limit=20&receive_code=%s&cid=", url.QueryEscape(shareID), url.QueryEscape(pwd))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Referer", fmt.Sprintf("https://115cdn.com/s/%s?password=%s&", shareID, pwd))
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "网络超时"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		return model.StatusUnknown, "115 限流/风控，暂待确认"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var res struct {
		State bool   `json:"state"`
		Error string `json:"error"`
		Errno int    `json:"errno"`
		Data  struct {
			List       []any `json:"list"`
			Count      int   `json:"count"`
			ShareState int   `json:"share_state"`
			ShareInfo  struct {
				SnapID       string `json:"snap_id"`
				ShareTitle   string `json:"share_title"`
				ShareState   int    `json:"share_state"`
				ForbidReason string `json:"forbid_reason"`
			} `json:"shareinfo"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &res) != nil {
		return model.StatusUnknown, "115 响应异常"
	}
	if res.State && res.Errno == 0 {
		state := res.Data.ShareState
		if state == 0 {
			state = res.Data.ShareInfo.ShareState
		}
		reason := strings.TrimSpace(res.Data.ShareInfo.ForbidReason)
		if reason == "" && (state == 0 || state == 1) &&
			(state == 1 || len(res.Data.List) > 0 || res.Data.Count > 0 || res.Data.ShareInfo.SnapID != "" || res.Data.ShareInfo.ShareTitle != "") {
			return model.StatusValid, "115 分享有效"
		}
		if strings.Contains(reason, "密码") || strings.Contains(reason, "提取码") || strings.Contains(reason, "访问码") {
			return model.StatusPwdRequired, "115 分享需要访问码"
		}
		if reason != "" {
			return model.StatusInvalid, reason
		}
		return model.StatusUnknown, fmt.Sprintf("115 分享状态异常(%d)", state)
	}
	if containsAnyStr(strings.ToLower(res.Error), "密码", "提取码", "访问码", "receive_code") {
		return model.StatusPwdRequired, "115 分享存在，需访问码"
	}
	if containsAnyStr(strings.ToLower(res.Error), "参数错误", "不存在", "失效", "share_code", "forbid", "违规", "删除", "取消") {
		return model.StatusInvalid, firstNonEmpty(res.Error, "115 分享已失效")
	}
	return model.StatusUnknown, firstNonEmpty(res.Error, "无法确认 115 链接状态")
}

func probeXunlei(ctx context.Context, client *http.Client, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	deviceID := "5505bd0cab8c9469b98e5891d9fb3e0d"
	clientID := "ZUBzD9J_XPXfn7f7"
	clientVersion := "1.10.0.2633"
	packageName := "com.xunlei.browser"
	timestamp, signature := xunleiSignature(clientID, clientVersion, packageName, deviceID)

	captchaBody := map[string]any{
		"action":        "get:/drive/v1/share",
		"captcha_token": "",
		"client_id":     clientID,
		"device_id":     deviceID,
		"meta": map[string]any{
			"timestamp":      timestamp,
			"captcha_sign":   signature,
			"client_version": clientVersion,
			"package_name":   packageName,
		},
		"redirect_uri": "xlaccsdk01://xunlei.com/callback?state=harbor",
	}
	raw, _ := json.Marshal(captchaBody)
	creq, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://xluser-ssl.xunlei.com/v1/shield/captcha/init", bytes.NewReader(raw))
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	creq.Header.Set("Accept", "application/json;charset=UTF-8")
	creq.Header.Set("Content-Type", "application/json")
	creq.Header.Set("User-Agent", netutil.DefaultUserAgent)
	creq.Header.Set("X-Device-Id", deviceID)
	creq.Header.Set("X-Client-Id", clientID)
	creq.Header.Set("X-Client-Version", clientVersion)
	cresp, err := client.Do(creq)
	if err != nil {
		return model.StatusUnknown, "迅雷风控初始化失败"
	}
	defer cresp.Body.Close()
	cbody, _ := io.ReadAll(io.LimitReader(cresp.Body, 256*1024))
	var captcha struct {
		Token string `json:"captcha_token"`
		URL   string `json:"url"`
	}
	_ = json.Unmarshal(cbody, &captcha)
	if captcha.URL != "" {
		return model.StatusUnknown, "迅雷触发验证码，暂待确认"
	}

	apiURL := fmt.Sprintf("https://api-pan.xunlei.com/drive/v1/share?share_id=%s&pass_code=%s&limit=100&pass_code_token=&page_token=&thumbnail_size=SIZE_SMALL", url.QueryEscape(shareID), url.QueryEscape(pwd))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://pan.xunlei.com")
	req.Header.Set("Referer", "https://pan.xunlei.com/")
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("X-Client-Id", clientID)
	req.Header.Set("X-Device-Id", deviceID)
	if captcha.Token != "" {
		req.Header.Set("X-Captcha-Token", captcha.Token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "迅雷网络超时"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		return model.StatusInvalid, "迅雷分享已失效"
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return model.StatusUnknown, "迅雷限流，暂待确认"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var result struct {
		ErrorCode       int    `json:"error_code"`
		Error           string `json:"error"`
		ErrorMsg        string `json:"error_description"`
		ShareID         string `json:"share_id"`
		FileCount       int    `json:"file_count"`
		ShareName       string `json:"share_name"`
		ShareStatus     string `json:"share_status"`
		ShareStatusText string `json:"share_status_text"`
	}
	if json.Unmarshal(body, &result) != nil {
		return model.StatusUnknown, "迅雷响应异常"
	}
	summary := strings.ToLower(result.ShareStatus + " " + result.ShareStatusText + " " + result.ErrorMsg + " " + result.Error)
	switch {
	case result.ShareStatus == "OK" || result.ShareID != "" || result.ShareName != "" || result.FileCount > 0:
		// Xunlei exposes file_count/share_name only; enough to notice when the
		// uploader adds or removes files from the same share.
		var sig, summary string
		if result.FileCount > 0 || result.ShareName != "" {
			sig = hashSnapshotParts([]string{result.ShareID, result.ShareName, fmt.Sprint(result.FileCount)})
			if result.FileCount > 0 {
				summary = fmt.Sprintf("%d 个文件", result.FileCount)
			}
		}
		recordContent(ctx, sig, summary)
		return model.StatusValid, "迅雷云盘分享有效"
	case containsAnyStr(summary, "pass_code", "提取码", "密码"):
		return model.StatusPwdRequired, "迅雷分享存在，需要提取码"
	case containsAnyStr(summary, "不存在", "失效", "过期", "not found", "deleted", "参数错误", "share_status"):
		return model.StatusInvalid, firstNonEmpty(firstNonEmpty(result.ShareStatusText, result.ErrorMsg), "迅雷分享已失效")
	case result.ShareStatus != "":
		return model.StatusInvalid, firstNonEmpty(result.ShareStatusText, "迅雷分享已失效")
	default:
		return model.StatusUnknown, firstNonEmpty(firstNonEmpty(result.ErrorMsg, result.Error), "无法确认迅雷链接状态")
	}
}

func xunleiSignature(clientID, clientVersion, packageName, deviceID string) (string, string) {
	timestamp := fmt.Sprint(time.Now().UnixMilli())
	content := fmt.Sprint(clientID, clientVersion, packageName, deviceID, timestamp)
	parts := []string{
		"uWRwO7gPfdPB/0NfPtfQO+71",
		"F93x+qPluYy6jdgNpq+lwdH1ap6WOM+nfz8/V",
		"0HbpxvpXFsBK5CoTKam",
		"dQhzbhzFRcawnsZqRETT9AuPAJ+wTQso82mRv",
		"SAH98AmLZLRa6DB2u68sGhyiDh15guJpXhBzI",
		"unqfo7Z64Rie9RNHMOB",
		"7yxUdFADp3DOBvXdz0DPuKNVT35wqa5z0DEyEvf",
		"RBG",
		"ThTWPG5eC0UBqlbQ+04nZAptqGCdpv9o55A",
	}
	for _, part := range parts {
		sum := md5.Sum([]byte(content + part))
		content = fmt.Sprintf("%x", sum)
	}
	return timestamp, "1." + content
}

func probeTianyi(ctx context.Context, client *http.Client, shareURL, shareID, pwd string) (string, string) {
	if shareID == "" {
		return model.StatusInvalid, "无法解析分享 ID"
	}
	u := fmt.Sprintf("https://cloud.189.cn/api/open/share/getShareInfoByCodeV2.action?shareCode=%s", shareID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err == nil {
		req.Header.Set("User-Agent", netutil.DefaultUserAgent)
		req.Header.Set("Accept", "application/json;charset=UTF-8")
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			var res struct {
				ResCode    int    `json:"res_code"`
				ResMessage string `json:"res_message"`
				AccessCode string `json:"accessCode"`
				NeedAccess bool   `json:"needAccessCode"`
			}
			// 只要响应是接口 JSON（含 res_code 字段）就按接口结果判定：
			// 有效分享可能返回 res_code=0 且 res_message 为空，不能因此漏判。
			if json.Unmarshal(body, &res) == nil && bytes.Contains(body, []byte(`"res_code"`)) {
				if res.ResCode == 0 {
					if res.NeedAccess && pwd == "" {
						return model.StatusPwdRequired, "天翼云盘需访问码"
					}
					return model.StatusValid, "天翼云盘分享有效"
				}
				if strings.Contains(res.ResMessage, "取消") || strings.Contains(res.ResMessage, "过期") || strings.Contains(res.ResMessage, "不存在") || strings.Contains(res.ResMessage, "失效") {
					return model.StatusInvalid, res.ResMessage
				}
			}
		}
	}
	return probeHTMLShare(ctx, client, shareURL,
		[]string{"分享已取消", "链接已失效", "不存在", "已过期"},
		[]string{"访问码"},
		[]string{"天翼云盘"},
		pwd != "",
	)
}

func probeHTMLShare(ctx context.Context, client *http.Client, targetURL string, invalidHints, pwdHints, validHints []string, hasPwd bool) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return model.StatusUnknown, "请求构造失败"
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	resp, err := client.Do(req)
	if err != nil {
		return model.StatusUnknown, "网络超时或不可达"
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return model.StatusInvalid, fmt.Sprintf("页面不存在 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
		return model.StatusUnknown, fmt.Sprintf("风控/限流 (HTTP %d)", resp.StatusCode)
	}
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	body := string(bodyBytes)
	if pansou.LooksLikeCaptcha(body) {
		return model.StatusUnknown, "触发人机验证，暂待确认"
	}
	low := strings.ToLower(body)
	for _, h := range invalidHints {
		if strings.Contains(low, strings.ToLower(h)) {
			return model.StatusInvalid, h
		}
	}
	for _, h := range pwdHints {
		if strings.Contains(low, strings.ToLower(h)) {
			if hasPwd {
				return model.StatusPwdRequired, "需提取码（已附带）"
			}
			return model.StatusPwdRequired, "需要提取码"
		}
	}
	for _, h := range validHints {
		if strings.Contains(low, strings.ToLower(h)) {
			return model.StatusValid, "页面可访问"
		}
	}
	return model.StatusUnknown, "未能明确判定"
}

func probeDirectHTTP(ctx context.Context, client *http.Client, targetURL string) (string, string) {
	// Never probe addresses inside the server's own network through a
	// user-supplied link; the probe client also enforces this at dial time.
	if u, err := url.Parse(targetURL); err != nil || !netutil.IsPublicHost(u.Hostname()) {
		return model.StatusUnknown, "直链地址不允许检测"
	}
	status, err := directProbeStatus(ctx, client, http.MethodHead, targetURL)
	if err != nil {
		return model.StatusUnknown, "网络不可达"
	}
	// Some static file hosts reject HEAD; retry with a one-byte ranged GET.
	if status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented {
		status, err = directProbeStatus(ctx, client, http.MethodGet, targetURL)
		if err != nil {
			return model.StatusUnknown, "网络不可达"
		}
	}
	if status >= 200 && status < 400 {
		return model.StatusValid, fmt.Sprintf("直链可达 (HTTP %d)", status)
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		return model.StatusInvalid, fmt.Sprintf("直链失效 (HTTP %d)", status)
	}
	return model.StatusUnknown, fmt.Sprintf("HTTP %d", status)
}

func directProbeStatus(ctx context.Context, client *http.Client, method, targetURL string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-0")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
