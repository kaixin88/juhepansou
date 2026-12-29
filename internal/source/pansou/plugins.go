package pansou

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"

	"juhe-pan-search/internal/model"
	"juhe-pan-search/internal/netutil"
)

// Plugin represents a built-in PanSou-style search adapter.
type Plugin interface {
	ID() string
	Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string, tgChannels string) ([]model.UnifiedResource, error)
}

func defaultPluginRegistry() map[string]Plugin {
	return map[string]Plugin{
		"ikantv":         &ikantvPlugin{},
		"melost":         &melostPlugin{},
		"quarkres":       &quarkResPlugin{},
		"pansou_public":  &pansouPublicPlugin{},
		"pan666_web":     &genericWebSearchPlugin{id: "pan666_web", searchPath: "/search?q=%s"},
		"panyq_web":      &genericWebSearchPlugin{id: "panyq_web", searchPath: "/search?keyword=%s"},
		"tg_public_web":  &tgPublicWebPlugin{},
		"ext_pansou_api": &externalPanSouAPIPlugin{},
	}
}

func doGetString(ctx context.Context, client *http.Client, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Accept", "application/json,text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return "", fmt.Errorf("上游限流/拦截 HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", err
	}
	s := string(b)
	if LooksLikeCaptcha(s) {
		return "", fmt.Errorf("上游触发人机验证，已跳过")
	}
	return s, nil
}

// --- 2. Generic public web search HTML extractor plugin ---

type genericWebSearchPlugin struct {
	id         string
	searchPath string
}

func (p *genericWebSearchPlugin) ID() string { return p.id }

func (p *genericWebSearchPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string, _ string) ([]model.UnifiedResource, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("未配置站点地址")
	}
	target := base + fmt.Sprintf(p.searchPath, url.QueryEscape(query))
	body, err := doGetString(ctx, client, target)
	if err != nil {
		return nil, err
	}
	return parseResourcesFromHTML(body, cfg.ID, query), nil
}

// --- 3. Telegram public channel web mirror (https://t.me/s/<channel>?q=<kw>) ---

type tgPublicWebPlugin struct{}

func (p *tgPublicWebPlugin) ID() string { return "tg_public_web" }

var reTGBlock = regexp.MustCompile(`(?s)<div class="tgme_widget_message_text[^"]*"[^>]*>(.*?)</div>`)

func (p *tgPublicWebPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string, tgChannels string) ([]model.UnifiedResource, error) {
	channels := splitCSV(tgChannels)
	if len(channels) == 0 {
		return nil, fmt.Errorf("未配置公开 Telegram 频道")
	}
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://t.me/s"
	}
	var all []model.UnifiedResource
	var lastErr error
	for _, ch := range channels {
		ch = strings.TrimPrefix(strings.TrimSpace(ch), "@")
		if ch == "" {
			continue
		}
		target := fmt.Sprintf("%s/%s?q=%s", base, url.PathEscape(ch), url.QueryEscape(query))
		body, err := doGetString(ctx, client, target)
		if err != nil {
			lastErr = err
			continue
		}
		blocks := reTGBlock.FindAllStringSubmatch(body, 25)
		for _, m := range blocks {
			links := ExtractLinksFromText(m[1], cfg.ID)
			if len(links) == 0 {
				continue
			}
			plain := StripHTML(m[1])
			title := extractFirstMeaningfulLine(plain, query)
			platSet := make(map[string]struct{})
			for _, l := range links {
				platSet[l.Platform] = struct{}{}
			}
			all = append(all, model.UnifiedResource{
				ID:         netutil.HashID(cfg.ID, ch, links[0].ID),
				Title:      title,
				RawScore:   60,
				BestStatus: model.StatusUnchecked,
				From99Pan:  false,
				Platforms:  mapKeysSorted(platSet),
				Sources:    []string{cfg.ID},
				Links:      links,
				Note:       "TG @" + ch,
			})
		}
	}
	if len(all) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return all, nil
}

// --- 4. Optional external PanSou-compatible HTTP API ---

type externalPanSouAPIPlugin struct{}

func (p *externalPanSouAPIPlugin) ID() string { return "ext_pansou_api" }

func (p *externalPanSouAPIPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string, _ string) ([]model.UnifiedResource, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("未配置外部 API 地址")
	}
	target := fmt.Sprintf("%s/api/search?kw=%s", base, url.QueryEscape(query))
	raw, err := doGetString(ctx, client, target)
	if err != nil {
		return nil, err
	}
	// Support both PanSou standard merged_by_type shape and generic {items:[...]} shape.
	var generic map[string]any
	if err := json.Unmarshal([]byte(raw), &generic); err != nil {
		return nil, err
	}
	var out []model.UnifiedResource
	// PanSou format: data.merged_by_type.<platform>[] { url, note, password, datetime }
	if dataObj, ok := generic["data"].(map[string]any); ok {
		if mbt, ok := dataObj["merged_by_type"].(map[string]any); ok {
			for platKey, listAny := range mbt {
				list, ok := listAny.([]any)
				if !ok {
					continue
				}
				for _, entryAny := range list {
					entry, ok := entryAny.(map[string]any)
					if !ok {
						continue
					}
					uStr, _ := entry["url"].(string)
					note, _ := entry["note"].(string)
					pwd, _ := entry["password"].(string)
					dt, _ := entry["datetime"].(string)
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
					if pwd == "" {
						pwd = parsed.Pwd
					}
					title := strings.TrimSpace(note)
					if title == "" {
						title = query
					}
					out = append(out, model.UnifiedResource{
						ID:         netutil.HashID(cfg.ID, plat, parsed.ShareID),
						Title:      title,
						UpdatedAt:  dt,
						RawScore:   55,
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
				}
			}
		}
	}
	// Fallback: regex extract any cloud links inside JSON payload
	if len(out) == 0 {
		for _, l := range ExtractLinksFromText(raw, cfg.ID) {
			out = append(out, model.UnifiedResource{
				ID:         netutil.HashID(cfg.ID, l.ID),
				Title:      query,
				RawScore:   45,
				BestStatus: model.StatusUnchecked,
				From99Pan:  false,
				Platforms:  []string{l.Platform},
				Sources:    []string{cfg.ID},
				Links:      []model.ResourceLink{l},
			})
		}
	}
	return out, nil
}

// --- HTML parsing helper ---

func parseResourcesFromHTML(body, sourceID, query string) []model.UnifiedResource {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		// Fallback to regex extraction from raw HTML.
		var out []model.UnifiedResource
		for _, l := range ExtractLinksFromText(body, sourceID) {
			out = append(out, model.UnifiedResource{
				ID:         netutil.HashID(sourceID, l.ID),
				Title:      query,
				RawScore:   45,
				BestStatus: model.StatusUnchecked,
				Platforms:  []string{l.Platform},
				Sources:    []string{sourceID},
				Links:      []model.ResourceLink{l},
			})
		}
		return out
	}

	var out []model.UnifiedResource
	seen := make(map[string]struct{})
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "li" || n.Data == "article" || n.Data == "div") {
			// Limit inspection to moderately sized item containers.
			var sb strings.Builder
			collectTextAndLinks(n, &sb)
			text := sb.String()
			if len(text) > 0 && len(text) < 2000 {
				links := ExtractLinksFromText(text, sourceID)
				if len(links) > 0 && len(links) <= 4 {
					key := links[0].Platform + ":" + links[0].ShareID
					if _, ok := seen[key]; !ok {
						seen[key] = struct{}{}
						title := extractFirstMeaningfulLine(StripHTML(text), query)
						platSet := make(map[string]struct{})
						for _, l := range links {
							platSet[l.Platform] = struct{}{}
						}
						out = append(out, model.UnifiedResource{
							ID:         netutil.HashID(sourceID, key),
							Title:      title,
							RawScore:   50,
							BestStatus: model.StatusUnchecked,
							Platforms:  mapKeysSorted(platSet),
							Sources:    []string{sourceID},
							Links:      links,
						})
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(out) > 25 {
		out = out[:25]
	}
	return out
}

func collectTextAndLinks(n *html.Node, sb *strings.Builder) {
	if n.Type == html.TextNode {
		sb.WriteString(n.Data)
		sb.WriteByte(' ')
		return
	}
	if n.Type == html.ElementNode {
		if n.Data == "script" || n.Data == "style" {
			return
		}
		if n.Data == "a" {
			for _, a := range n.Attr {
				if a.Key == "href" && strings.HasPrefix(a.Val, "http") {
					sb.WriteString(a.Val)
					sb.WriteByte(' ')
				}
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectTextAndLinks(c, sb)
	}
}

func extractFirstMeaningfulLine(text, fallback string) string {
	t := strings.TrimSpace(text)
	// Cut off before first URL if present.
	if idx := strings.Index(t, "http"); idx > 4 {
		t = strings.TrimSpace(t[:idx])
	}
	if len([]rune(t)) > 80 {
		t = string([]rune(t)[:80])
	}
	if t == "" {
		return fallback
	}
	return t
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' || r == '\n' || r == ' ' }) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func mapKeysSorted(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Keep unused time import out if unnecessary.
var _ = time.Second
