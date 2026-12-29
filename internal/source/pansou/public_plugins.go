package pansou

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"juhe-pan-search/internal/model"
	"juhe-pan-search/internal/netutil"
)

// --- Public PanSou-style JSON plugins (no auth, public endpoints) ---
// These bring the embedded engine close to PanSou's multi-plugin coverage
// without requiring any external PanSou server or account.

func doJSONRequest(ctx context.Context, client *http.Client, method, target string, body []byte, headers map[string]string) ([]byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("上游限流/拦截 HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if LooksLikeCaptcha(string(b)) {
		return nil, fmt.Errorf("上游触发人机验证，已跳过")
	}
	return b, nil
}

// Convert short-form link arrays ({type,url,password}) into UnifiedResource slice.
func convertShortLinks(short []struct {
	Type     string `json:"type"`
	URL      string `json:"url"`
	Password string `json:"password"`
}, sourceID string) []model.ResourceLink {
	var out []model.ResourceLink
	seen := make(map[string]struct{})
	for _, l := range short {
		if netutil.IsMagnetURL(l.URL) || netutil.IsMagnetLabel(l.Type) {
			continue
		}
		parsed := netutil.ParseShareURL(l.URL)
		if parsed.ShareID == "" {
			continue
		}
		plat := parsed.Platform
		if plat == model.PlatformOther || plat == model.PlatformDirect {
			if np := netutil.NormalizePlatform(l.Type); np != model.PlatformOther {
				plat = np
			}
		}
		key := plat + ":" + parsed.ShareID
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		pwd := l.Password
		if pwd == "" {
			pwd = parsed.Pwd
		}
		out = append(out, model.ResourceLink{
			ID:       netutil.HashID(plat, parsed.ShareID),
			Platform: plat,
			URL:      parsed.URL,
			ShareID:  parsed.ShareID,
			Pwd:      pwd,
			Status:   model.StatusUnchecked,
			Sources:  []string{sourceID},
		})
	}
	return out
}

// --- ikantv: https://api.naspt.vip/api/open/pansou/search?kw=... ---

type ikantvPlugin struct{}

func (p *ikantvPlugin) ID() string { return "ikantv" }

func (p *ikantvPlugin) Search(ctx context.Context, client *http.Client, _ model.PluginConfig, query string, _ string) ([]model.UnifiedResource, error) {
	u := fmt.Sprintf("https://api.naspt.vip/api/open/pansou/search?kw=%s&limit=50", url.QueryEscape(query))
	raw, err := doJSONRequest(ctx, client, http.MethodGet, u, nil, map[string]string{
		"Referer": "https://api.naspt.vip/",
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int `json:"code"`
		Data []struct {
			UniqueID string `json:"unique_id"`
			Message  string `json:"message_id"`
			Datetime string `json:"datetime"`
			Title    string `json:"title"`
			Content  string `json:"content"`
			Links    []struct {
				Type     string `json:"type"`
				URL      string `json:"url"`
				Password string `json:"password"`
			} `json:"links"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Code != 0 {
		return nil, fmt.Errorf("API 返回错误码 %d", payload.Code)
	}
	out := make([]model.UnifiedResource, 0, len(payload.Data))
	for _, it := range payload.Data {
		links := convertShortLinks(it.Links, "ikantv")
		if len(links) == 0 {
			continue
		}
		uid := it.UniqueID
		if uid == "" {
			uid = it.Message
		}
		plats := make([]string, 0, len(links))
		seen := make(map[string]struct{})
		for _, l := range links {
			if _, ok := seen[l.Platform]; !ok {
				seen[l.Platform] = struct{}{}
				plats = append(plats, l.Platform)
			}
		}
		out = append(out, model.UnifiedResource{
			ID:         netutil.HashID("ikantv", uid),
			Title:      strings.TrimSpace(it.Title),
			UpdatedAt:  it.Datetime,
			RawScore:   58,
			BestStatus: model.StatusUnchecked,
			Platforms:  plats,
			Sources:    []string{"ikantv"},
			Links:      links,
		})
	}
	return out, nil
}

// --- quarkres: https://squark.cc.cd/api/search?kw=... ---

type quarkResPlugin struct{}

func (p *quarkResPlugin) ID() string { return "quarkres" }

func (p *quarkResPlugin) Search(ctx context.Context, client *http.Client, _ model.PluginConfig, query string, _ string) ([]model.UnifiedResource, error) {
	u := "https://squark.cc.cd/api/search?kw=" + url.QueryEscape(query)
	raw, err := doJSONRequest(ctx, client, http.MethodGet, u, nil, map[string]string{
		"Referer": "https://squark.cc.cd/",
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int `json:"code"`
		Data []struct {
			UniqueID string `json:"unique_id"`
			Title    string `json:"title"`
			Content  string `json:"content"`
			Datetime string `json:"datetime"`
			Links    []struct {
				Type     string `json:"type"`
				URL      string `json:"url"`
				Password string `json:"password"`
			} `json:"links"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Code != 200 && payload.Code != 0 {
		return nil, fmt.Errorf("API 返回错误码 %d", payload.Code)
	}
	out := make([]model.UnifiedResource, 0, len(payload.Data))
	for _, it := range payload.Data {
		links := convertShortLinks(it.Links, "quarkres")
		if len(links) == 0 {
			continue
		}
		plats := make([]string, 0, len(links))
		seen := make(map[string]struct{})
		for _, l := range links {
			if _, ok := seen[l.Platform]; !ok {
				seen[l.Platform] = struct{}{}
				plats = append(plats, l.Platform)
			}
		}
		out = append(out, model.UnifiedResource{
			ID:         netutil.HashID("quarkres", it.UniqueID),
			Title:      strings.TrimSpace(it.Title),
			UpdatedAt:  it.Datetime,
			RawScore:   56,
			BestStatus: model.StatusUnchecked,
			Platforms:  plats,
			Sources:    []string{"quarkres"},
			Links:      links,
		})
	}
	return out, nil
}

// --- melost: https://www.melost.cn/v1/search/disk ---

type melostPlugin struct{}

func (p *melostPlugin) ID() string { return "melost" }

func (p *melostPlugin) Search(ctx context.Context, client *http.Client, _ model.PluginConfig, query string, _ string) ([]model.UnifiedResource, error) {
	reqBody := map[string]any{
		"page":          1,
		"q":             query,
		"user":          "",
		"exact":         false,
		"user_distinct": false,
		"format":        []string{},
		"share_time":    "",
		"share_year":    "",
		"size":          30,
		"order":         "",
		"type":          "",
		"search_ticket": "",
		"exclude_user":  []string{},
		"adv_params": map[string]any{
			"wechat_pwd":  "",
			"search_code": "",
			"platform":    "pc",
			"fp_data":     "",
			"automated":   "0",
		},
	}
	body, _ := json.Marshal(reqBody)
	raw, err := doJSONRequest(ctx, client, http.MethodPost, "https://www.melost.cn/v1/search/disk", body, map[string]string{
		"Origin":  "https://www.melost.cn",
		"Referer": "https://www.melost.cn/search",
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			List []struct {
				DiskID     string `json:"disk_id"`
				DiskName   string `json:"disk_name"`
				DiskPass   string `json:"disk_pass"`
				DiskType   string `json:"disk_type"`
				Files      string `json:"files"`
				SharedTime string `json:"shared_time"`
				Link       string `json:"link"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Code != 200 {
		return nil, fmt.Errorf("API 返回错误码 %d: %s", payload.Code, payload.Msg)
	}
	out := make([]model.UnifiedResource, 0, len(payload.Data.List))
	for _, it := range payload.Data.List {
		if strings.TrimSpace(it.Link) == "" {
			continue
		}
		if netutil.IsMagnetURL(it.Link) || netutil.IsMagnetLabel(it.DiskType) {
			continue
		}
		parsed := netutil.ParseShareURL(it.Link)
		if parsed.ShareID == "" {
			continue
		}
		plat := parsed.Platform
		if plat == model.PlatformOther || plat == model.PlatformDirect {
			if np := netutil.NormalizePlatform(it.DiskType); np != model.PlatformOther {
				plat = np
			}
		}
		pwd := strings.TrimSpace(it.DiskPass)
		if pwd == "" {
			pwd = parsed.Pwd
		}
		title := StripHTML(it.DiskName)
		if title == "" {
			title = query
		}
		link := model.ResourceLink{
			ID:       netutil.HashID(plat, parsed.ShareID),
			Platform: plat,
			URL:      parsed.URL,
			ShareID:  parsed.ShareID,
			Pwd:      pwd,
			Status:   model.StatusUnchecked,
			Sources:  []string{"melost"},
		}
		out = append(out, model.UnifiedResource{
			ID:         netutil.HashID("melost", it.DiskID),
			Title:      title,
			Size:       extractSizeHint(it.DiskName),
			UpdatedAt:  it.SharedTime,
			RawScore:   54,
			BestStatus: model.StatusUnchecked,
			Platforms:  []string{plat},
			Sources:    []string{"melost"},
			Links:      []model.ResourceLink{link},
		})
	}
	return out, nil
}

func extractSizeHint(title string) string {
	// Best-effort: pick "xxxGB" / "xxxMB" if present in title.
	upper := strings.ToUpper(title)
	for i := 0; i < len(upper); i++ {
		if (upper[i] == 'G' || upper[i] == 'M') && i+1 < len(upper) && upper[i+1] == 'B' {
			start := i - 1
			for start >= 0 && (upper[start] == '.' || (upper[start] >= '0' && upper[start] <= '9')) {
				start--
			}
			if start+1 < i {
				return title[start+1 : i+2]
			}
		}
	}
	return ""
}

// --- pansou_public: public PanSou aggregator (Telegram channels + plugins) ---
// Endpoint: https://so.252035.xyz/api/search?kw=...&res=merge&src=all
// Returns rich multi-platform results (quark/baidu/xunlei/aliyun/uc/115/123...).

type pansouPublicPlugin struct{}

func (p *pansouPublicPlugin) ID() string { return "pansou_public" }

func (p *pansouPublicPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string, _ string) ([]model.UnifiedResource, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://so.252035.xyz"
	}
	var out []model.UnifiedResource
	var lastErr error
	seen := make(map[string]struct{})
	for _, src := range []string{"all", "tg"} {
		if ctx.Err() != nil {
			break
		}
		target := base + "/api/search?" + url.Values{
			"kw":  []string{query},
			"res": []string{"merge"},
			"src": []string{src},
		}.Encode()
		raw, err := doJSONRequest(ctx, client, http.MethodGet, target, nil, map[string]string{
			"Referer": base + "/",
		})
		if err != nil {
			lastErr = err
			continue
		}
		var payload struct {
			Data struct {
				MergedByType map[string][]struct {
					URL      string `json:"url"`
					Note     string `json:"note"`
					Password string `json:"password"`
					Datetime string `json:"datetime"`
					Source   string `json:"source"`
				} `json:"merged_by_type"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			lastErr = err
			continue
		}
		out = out[:0]
		seen = make(map[string]struct{})
		for platKey, list := range payload.Data.MergedByType {
			for _, entry := range list {
				uStr := strings.TrimSpace(entry.URL)
				if uStr == "" {
					continue
				}
				if netutil.IsMagnetURL(uStr) || netutil.IsMagnetLabel(platKey) {
					continue
				}
				parsed := netutil.ParseShareURL(uStr)
				if parsed.ShareID == "" {
					continue
				}
				plat := parsed.Platform
				if plat == model.PlatformOther || plat == model.PlatformDirect {
					if np := netutil.NormalizePlatform(platKey); np != model.PlatformOther {
						plat = np
					}
				}
				key := plat + ":" + parsed.ShareID
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				pwd := strings.TrimSpace(entry.Password)
				if pwd == "" {
					pwd = parsed.Pwd
				}
				title := cleanPublicTitle(entry.Note)
				if pwd == "" {
					if m := rePwdNearby.FindStringSubmatch(entry.Note); len(m) > 1 {
						pwd = m[1]
					}
				}
				if title == "" {
					title = query
				}
				out = append(out, model.UnifiedResource{
					ID:         netutil.HashID(cfg.ID, key),
					Title:      title,
					Size:       extractSizeHint(title),
					UpdatedAt:  strings.TrimSpace(entry.Datetime),
					RawScore:   68,
					BestStatus: model.StatusUnchecked,
					From99Pan:  false,
					Platforms:  []string{plat},
					Sources:    []string{cfg.ID},
					Links: []model.ResourceLink{{
						ID:       netutil.HashID(plat, parsed.ShareID),
						Platform: plat,
						URL:      parsed.URL,
						ShareID:  parsed.ShareID,
						Pwd:      pwd,
						Status:   model.StatusUnchecked,
						Sources:  []string{cfg.ID},
					}},
				})
				if len(out) >= 200 {
					break
				}
			}
			if len(out) >= 200 {
				break
			}
		}
		if len(out) > 0 {
			lastErr = nil
			break
		}
	}
	if len(out) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return out, nil
}

// cleanPublicTitle trims decorative leading emoji/symbols and removes pasted
// description tails from upstream titles while preserving the meaningful title.
func cleanPublicTitle(raw string) string {
	s := strings.TrimSpace(raw)
	rs := []rune(s)
	i := 0
	for i < len(rs) && !unicode.IsLetter(rs[i]) && !unicode.IsNumber(rs[i]) {
		i++
	}
	s = strings.TrimSpace(string(rs[i:]))
	for _, prefix := range []string{"标题】：", "标题：", "标题:", "【标题】", "【标题】：", "标题】"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
			break
		}
	}
	// Cut off long pasted synopsis / description tails at the first marker.
	cut := -1
	for _, marker := range []string{"描述：", "描述:", "简介：", "简介:", "【描述】", "【简介】", "剧情简介"} {
		if idx := strings.Index(s, marker); idx > 0 && (cut < 0 || idx < cut) {
			cut = idx
		}
	}
	if cut > 0 {
		s = strings.TrimSpace(strings.TrimRight(s[:cut], " .。-_—|/·"))
	}
	if len([]rune(s)) > 120 {
		s = string([]rune(s)[:120])
	}
	return s
}

var _ = time.Second
