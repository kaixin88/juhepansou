package pansou

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
)

// --- shared helpers for built-in public PanSou-style plugins ---

type extraRawLink struct {
	URL      string
	Password string
	Hint     string
}

func unifiedFromRawLinks(sourceID, uid, rawTitle, updatedAt, fallbackTitle string, score float64, raws []extraRawLink) (model.UnifiedResource, bool) {
	seen := make(map[string]struct{}, len(raws))
	var links []model.ResourceLink
	var platforms []string
	platSeen := make(map[string]struct{})
	for _, raw := range raws {
		u := strings.TrimSpace(raw.URL)
		if u == "" || netutil.IsMagnetURL(u) || strings.HasPrefix(strings.ToLower(u), "ed2k:") {
			continue
		}
		parsed := netutil.ParseShareURL(u)
		if parsed.ShareID == "" {
			continue
		}
		plat := parsed.Platform
		if (plat == model.PlatformOther || plat == model.PlatformDirect) && raw.Hint != "" {
			if np := netutil.NormalizePlatform(raw.Hint); np != model.PlatformOther {
				plat = np
			}
		}
		key := plat + ":" + parsed.ShareID
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		pwd := strings.TrimSpace(raw.Password)
		if pwd == "" {
			pwd = parsed.Pwd
		}
		links = append(links, model.ResourceLink{
			ID:       netutil.HashID(plat, parsed.ShareID),
			Platform: plat,
			URL:      parsed.URL,
			ShareID:  parsed.ShareID,
			Pwd:      pwd,
			Status:   model.StatusUnchecked,
			Sources:  []string{sourceID},
		})
		if _, ok := platSeen[plat]; !ok {
			platSeen[plat] = struct{}{}
			platforms = append(platforms, plat)
		}
	}
	sort.Strings(platforms)
	if len(links) == 0 {
		return model.UnifiedResource{}, false
	}
	title := pluginCleanText(rawTitle)
	if title == "" {
		title = fallbackTitle
	}
	if uid == "" {
		uid = links[0].ShareID
	}
	return model.UnifiedResource{
		ID:         netutil.HashID(sourceID, uid),
		Title:      title,
		Size:       extractSizeHint(title),
		UpdatedAt:  updatedAt,
		RawScore:   score,
		BestStatus: model.StatusUnchecked,
		From99Pan:  false,
		Platforms:  platforms,
		Sources:    []string{sourceID},
		Links:      links,
	}, true
}

func pluginCleanText(value string) string {
	s := strings.Join(strings.Fields(html.UnescapeString(strings.TrimSpace(value))), " ")
	rs := []rune(s)
	if len(rs) > 120 {
		s = string(rs[:120])
	}
	return s
}

func doExtraGet(ctx context.Context, client *http.Client, targetURL string, headers map[string]string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", netutil.DefaultUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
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
	b, err := io.ReadAll(io.LimitReader(resp.Body, 3*1024*1024))
	if err != nil {
		return "", err
	}
	body := string(b)
	if LooksLikeCaptcha(body) {
		return "", fmt.Errorf("上游触发人机验证，已跳过")
	}
	return body, nil
}

// --- meitizy: https://apis.451024.xyz/api/media/search ---

type meitizyPlugin struct{}

func (p *meitizyPlugin) ID() string { return "meitizy" }

func (p *meitizyPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string) ([]model.UnifiedResource, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://apis.451024.xyz"
	}
	reqBody, _ := json.Marshal(map[string]any{"title": query, "page": 1, "size": 10})
	headers := map[string]string{
		"Origin":     "https://video.451024.xyz",
		"Referer":    "https://video.451024.xyz/",
		"User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36",
	}
	var raw []byte
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		raw, err = doJSONRequest(ctx, client, http.MethodPost, base+"/api/media/search", reqBody, headers)
		if err == nil || !strings.Contains(err.Error(), "429") {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 500 * time.Millisecond):
		}
	}
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID        int    `json:"id"`
			Title     string `json:"title"`
			Content   string `json:"content"`
			Link      string `json:"link"`
			LinkType  string `json:"link_type"`
			CreatedAt string `json:"created_at"`
			UpdatedAt string `json:"updated_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	out := make([]model.UnifiedResource, 0, len(payload.Data))
	for _, it := range payload.Data {
		updated := strings.TrimSpace(it.CreatedAt)
		if updated == "" {
			updated = strings.TrimSpace(it.UpdatedAt)
		}
		item, ok := unifiedFromRawLinks("meitizy", it.Title, it.Title, updated, query, 62, []extraRawLink{{
			URL:      it.Link,
			Password: passwordFromShareURL(it.Link),
			Hint:     it.LinkType,
		}})
		if ok {
			item.Note = pluginCleanText(it.Content)
			out = append(out, item)
		}
	}
	return out, nil
}

func passwordFromShareURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	for _, key := range []string{"pwd", "password", "passcode", "code"} {
		if v := strings.TrimSpace(u.Query().Get(key)); v != "" {
			return v
		}
	}
	return ""
}

// --- xiaoyu: https://xykmovie.com/s/{page}/{keyword} ---

type xiaoyuPlugin struct{}

func (p *xiaoyuPlugin) ID() string { return "xiaoyu" }

const xiaoyuMaxPages = 5

var xiaoyuURLRegex = regexp.MustCompile(`https?://[^\s"'<>]+`)

type xiaoyuPage struct {
	items      []model.UnifiedResource
	totalPages int
}

func (p *xiaoyuPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string) ([]model.UnifiedResource, error) {
	keyword := pluginCleanText(query)
	if keyword == "" {
		return nil, nil
	}
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://xykmovie.com"
	}
	first, err := fetchXiaoyuPage(ctx, client, base, keyword, 1)
	if err != nil {
		return nil, err
	}
	total := first.totalPages
	if total < 1 {
		total = 1
	}
	if total > xiaoyuMaxPages {
		total = xiaoyuMaxPages
	}
	pages := make([][]model.UnifiedResource, total)
	pages[0] = first.items
	if total > 1 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 3)
		for page := 2; page <= total; page++ {
			wg.Add(1)
			go func(page int) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()
				if parsed, pageErr := fetchXiaoyuPage(ctx, client, base, keyword, page); pageErr == nil {
					pages[page-1] = parsed.items
				}
			}(page)
		}
		wg.Wait()
	}
	seen := make(map[string]struct{})
	var out []model.UnifiedResource
	for _, page := range pages {
		for _, item := range page {
			if len(item.Links) == 0 {
				continue
			}
			key := item.Links[0].URL + "\x00" + item.Links[0].Pwd
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, item)
			if len(out) >= 30 {
				return out, nil
			}
		}
	}
	return out, nil
}

func fetchXiaoyuPage(ctx context.Context, client *http.Client, base, keyword string, page int) (xiaoyuPage, error) {
	target := fmt.Sprintf("%s/s/%d/%s", base, page, url.PathEscape(keyword))
	body, err := doExtraGet(ctx, client, target, map[string]string{"Referer": base + "/"})
	if err != nil {
		return xiaoyuPage{}, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return xiaoyuPage{}, err
	}
	res := xiaoyuPage{totalPages: parseXiaoyuTotalPages(doc)}
	doc.Find(".search-list .item").Each(func(_ int, item *goquery.Selection) {
		if parsed, ok := parseXiaoyuItem(item); ok {
			res.items = append(res.items, parsed)
		}
	})
	return res, nil
}

func parseXiaoyuTotalPages(doc *goquery.Document) int {
	pageText := pluginCleanText(doc.Find(".count strong").Eq(1).Text())
	parts := strings.Split(pageText, "/")
	if len(parts) != 2 {
		return 1
	}
	total, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || total < 1 {
		return 1
	}
	return total
}

func parseXiaoyuItem(item *goquery.Selection) (model.UnifiedResource, bool) {
	openLink := item.Find(".name a.open").First()
	title := pluginCleanText(openLink.Text())
	if title == "" {
		return model.UnifiedResource{}, false
	}
	rawURL := decodeXiaoyuDataURL(openLink.AttrOr("data-url", ""))
	copyText := html.UnescapeString(item.Find("a.copy[data-code]").First().AttrOr("data-code", ""))
	if rawURL == "" {
		rawURL = xiaoyuURLRegex.FindString(copyText)
	}
	password := cleanSharePassword(openLink.AttrOr("data-code", ""))
	if password == "" {
		password = extractSharePassword(rawURL, copyText)
	}
	id := strings.TrimSpace(openLink.AttrOr("data-id", ""))
	if id == "" {
		sum := sha256.Sum256([]byte(title + "\x00" + rawURL))
		id = hex.EncodeToString(sum[:8])
	}
	updated := ""
	if value := pluginCleanText(item.Find(".atips").First().Text()); value != "" {
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", value, time.Local); err == nil {
			updated = parsed.Format("2006-01-02 15:04:05")
		} else {
			updated = value
		}
	}
	content := pluginCleanText(strings.TrimPrefix(pluginCleanText(item.Find(".atips").Eq(1).Text()), "【内容】："))
	result, ok := unifiedFromRawLinks("xiaoyu", id, title, updated, title, 60, []extraRawLink{{
		URL:      rawURL,
		Password: password,
	}})
	if ok {
		result.Note = content
	}
	return result, ok
}

func decodeXiaoyuDataURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(value)
		if err != nil {
			return ""
		}
	}
	result := strings.TrimSpace(string(decoded))
	if result != "" && !strings.Contains(result, "://") {
		result = "https://" + strings.TrimLeft(result, "/")
	}
	return result
}

func cleanSharePassword(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	for _, sep := range []string{"提取码", "访问码", "密码", ":", "：", " "} {
		if idx := strings.Index(value, sep); idx >= 0 && sep != " " && sep != ":" && sep != "：" {
			value = strings.TrimSpace(value[idx+len(sep):])
		}
	}
	value = strings.TrimLeft(value, ":： ")
	if fields := strings.Fields(value); len(fields) > 0 {
		value = fields[0]
	}
	if len(value) > 12 {
		return ""
	}
	return value
}

func extractSharePassword(linkURL, nearbyText string) string {
	if pwd := passwordFromShareURL(linkURL); pwd != "" {
		return pwd
	}
	for _, marker := range []string{"提取码:", "提取码：", "访问码:", "访问码：", "密码:", "密码："} {
		if index := strings.Index(nearbyText, marker); index >= 0 {
			value := nearbyText[index+len(marker):]
			if fields := strings.Fields(value); len(fields) > 0 {
				return cleanSharePassword(fields[0])
			}
		}
	}
	return ""
}

// --- haitunsou: https://www.haitunsou.com/s/{keyword}.html ---

type haitunsouPlugin struct{}

func (p *haitunsouPlugin) ID() string { return "haitunsou" }

var haitunsouListMarkers = [][]byte{
	[]byte("const list = JSON.parse('"),
	[]byte("let listItems = JSON.parse('"),
}

type haitunsouItem struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	IsType   int    `json:"is_type"`
	Code     string `json:"code"`
	URL      string `json:"url"`
	Name     string `json:"name"`
	Times    string `json:"times"`
	Category any    `json:"category"`
}

func (p *haitunsouPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string) ([]model.UnifiedResource, error) {
	keyword := pluginCleanText(query)
	if keyword == "" {
		return nil, nil
	}
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://www.haitunsou.com"
	}
	target := base + "/s/" + url.PathEscape(keyword) + ".html"
	body, err := doExtraGet(ctx, client, target, map[string]string{"Referer": base + "/"})
	if err != nil {
		return nil, err
	}
	items, err := parseHaitunsouEmbedded([]byte(body))
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]model.UnifiedResource, 0, len(items))
	for _, item := range items {
		rawTitle := pluginCleanText(item.Title)
		if rawTitle == "" {
			rawTitle = pluginCleanText(item.Name)
		}
		title, description := splitHaitunsouTitle(rawTitle)
		uid := ""
		if item.ID > 0 {
			uid = strconv.FormatInt(item.ID, 10)
		}
		itemRes, ok := unifiedFromRawLinks("haitunsou", uid, title, strings.TrimSpace(item.Times), title, 59, []extraRawLink{{
			URL:      item.URL,
			Password: item.Code,
		}})
		if !ok {
			continue
		}
		key := itemRes.Links[0].URL + "\x00" + itemRes.Links[0].Pwd
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		note := pluginCleanText(item.Name)
		if note == "" {
			note = description
		}
		itemRes.Note = note
		out = append(out, itemRes)
	}
	return out, nil
}

func parseHaitunsouEmbedded(body []byte) ([]haitunsouItem, error) {
	start := -1
	for _, marker := range haitunsouListMarkers {
		if index := bytes.Index(body, marker); index >= 0 {
			start = index + len(marker)
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("未找到页面内嵌结果")
	}
	encoded, err := scanSingleQuotedJS(body, start)
	if err != nil {
		return nil, err
	}
	decoded, err := decodeJSSingleQuotedJS(encoded)
	if err != nil {
		return nil, err
	}
	var items []haitunsouItem
	if err := json.Unmarshal(decoded, &items); err != nil {
		return nil, fmt.Errorf("解析结果 JSON 失败: %w", err)
	}
	return items, nil
}

func scanSingleQuotedJS(body []byte, start int) ([]byte, error) {
	escaped := false
	for index := start; index < len(body); index++ {
		if escaped {
			escaped = false
			continue
		}
		switch body[index] {
		case '\\':
			escaped = true
		case '\'':
			return body[start:index], nil
		}
	}
	return nil, fmt.Errorf("内嵌结果字符串未闭合")
}

func decodeJSSingleQuotedJS(encoded []byte) ([]byte, error) {
	decoded := make([]byte, 0, len(encoded))
	for index := 0; index < len(encoded); index++ {
		if encoded[index] != '\\' {
			decoded = append(decoded, encoded[index])
			continue
		}
		index++
		if index >= len(encoded) {
			return nil, fmt.Errorf("字符串以转义符结尾")
		}
		switch encoded[index] {
		case '\\', '\'', '"', '/':
			decoded = append(decoded, encoded[index])
		case 'b':
			decoded = append(decoded, '\b')
		case 'f':
			decoded = append(decoded, '\f')
		case 'n':
			decoded = append(decoded, '\n')
		case 'r':
			decoded = append(decoded, '\r')
		case 't':
			decoded = append(decoded, '\t')
		case 'v':
			decoded = append(decoded, '\v')
		case '0':
			decoded = append(decoded, 0)
		case '\n':
		case '\r':
			if index+1 < len(encoded) && encoded[index+1] == '\n' {
				index++
			}
		case 'x':
			value, next, err := decodeJSHex(encoded, index+1, 2)
			if err != nil {
				return nil, err
			}
			decoded = utf8.AppendRune(decoded, rune(value))
			index = next - 1
		case 'u':
			value, next, err := decodeJSHex(encoded, index+1, 4)
			if err != nil {
				return nil, err
			}
			r := rune(value)
			index = next - 1
			if r >= 0xD800 && r <= 0xDBFF && next+6 <= len(encoded) && encoded[next] == '\\' && encoded[next+1] == 'u' {
				low, lowNext, lowErr := decodeJSHex(encoded, next+2, 4)
				if lowErr == nil && low >= 0xDC00 && low <= 0xDFFF {
					r = utf16.DecodeRune(r, rune(low))
					index = lowNext - 1
				}
			}
			decoded = utf8.AppendRune(decoded, r)
		default:
			decoded = append(decoded, encoded[index])
		}
	}
	return decoded, nil
}

func decodeJSHex(data []byte, start, length int) (uint64, int, error) {
	end := start + length
	if start < 0 || end > len(data) {
		return 0, start, fmt.Errorf("转义序列不完整")
	}
	value, err := strconv.ParseUint(string(data[start:end]), 16, 16)
	if err != nil {
		return 0, start, fmt.Errorf("无效十六进制转义: %w", err)
	}
	return value, end, nil
}

func splitHaitunsouTitle(value string) (string, string) {
	value = strings.TrimSpace(value)
	for _, prefix := range []string{"资源标题：", "资源标题:"} {
		value = strings.TrimSpace(strings.TrimPrefix(value, prefix))
	}
	for _, marker := range []string{"资源描述：", "资源描述:"} {
		if index := strings.Index(value, marker); index >= 0 {
			return strings.TrimSpace(value[:index]), strings.TrimSpace(value[index+len(marker):])
		}
	}
	return value, ""
}

// --- huban: HTML search across public nodes + detail download list ---

type hubanPlugin struct{}

func (p *hubanPlugin) ID() string { return "huban" }

var hubanDefaultSources = []string{
	"http://121.205.88.174:16969",
	"http://38.76.197.172:16969",
	"http://xhban.xyz:20720",
}

var hubanDetailIDRegex = regexp.MustCompile(`/id/(\d+)`)

type hubanSearchItem struct {
	id    string
	title string
}

func (p *hubanPlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string) ([]model.UnifiedResource, error) {
	keyword := pluginCleanText(query)
	if keyword == "" {
		return nil, nil
	}
	bases := make([]string, 0, len(hubanDefaultSources)+1)
	if base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"); base != "" {
		bases = append(bases, base)
	}
	for _, b := range hubanDefaultSources {
		if !containsString(bases, b) {
			bases = append(bases, b)
		}
	}
	type nodeResult struct {
		base  string
		items []hubanSearchItem
		err   error
	}
	ch := make(chan nodeResult, len(bases))
	for _, base := range bases {
		go func(base string) {
			items, err := fetchHubanSearch(ctx, client, base, keyword)
			ch <- nodeResult{base: base, items: items, err: err}
		}(base)
	}
	var selectedBase string
	var items []hubanSearchItem
	var lastErr error
	successCount := 0
	for range bases {
		res := <-ch
		if res.err != nil {
			lastErr = res.err
			continue
		}
		successCount++
		if len(res.items) > 0 {
			selectedBase = res.base
			items = res.items
			break
		}
	}
	if selectedBase == "" {
		if successCount == 0 && lastErr != nil {
			return nil, lastErr
		}
		return nil, nil
	}
	if len(items) > 12 {
		items = items[:12]
	}
	results := make([]model.UnifiedResource, len(items))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, it := range items {
		wg.Add(1)
		go func(i int, it hubanSearchItem) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			raws := fetchHubanDetail(ctx, client, selectedBase, it.id)
			if res, ok := unifiedFromRawLinks("huban", it.id, it.title, "", it.title, 56, raws); ok {
				results[i] = res
			}
		}(i, it)
	}
	wg.Wait()
	out := make([]model.UnifiedResource, 0, len(results))
	for _, r := range results {
		if r.ID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func fetchHubanSearch(ctx context.Context, client *http.Client, base, keyword string) ([]hubanSearchItem, error) {
	target := fmt.Sprintf("%s/index.php/vod/search/wd/%s.html", base, url.QueryEscape(keyword))
	body, err := doExtraGet(ctx, client, target, map[string]string{"Referer": base + "/"})
	if err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	var items []hubanSearchItem
	seen := make(map[string]struct{})
	doc.Find(".module-search-item").Each(func(_ int, s *goquery.Selection) {
		link := s.Find(".video-info-header h3 a").First()
		title := pluginCleanText(link.Text())
		href := link.AttrOr("href", "")
		m := hubanDetailIDRegex.FindStringSubmatch(href)
		if title == "" || len(m) < 2 {
			return
		}
		if _, dup := seen[m[1]]; dup {
			return
		}
		seen[m[1]] = struct{}{}
		items = append(items, hubanSearchItem{id: m[1], title: title})
	})
	return items, nil
}

func fetchHubanDetail(ctx context.Context, client *http.Client, base, id string) []extraRawLink {
	target := fmt.Sprintf("%s/index.php/vod/detail/id/%s.html", base, id)
	body, err := doExtraGet(ctx, client, target, map[string]string{"Referer": base + "/"})
	if err != nil {
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var raws []extraRawLink
	doc.Find("#download-list .module-row-one").Each(func(_ int, s *goquery.Selection) {
		linkURL := strings.TrimSpace(s.Find("[data-clipboard-text]").First().AttrOr("data-clipboard-text", ""))
		if linkURL == "" {
			return
		}
		raws = append(raws, extraRawLink{URL: linkURL, Password: extractSharePassword(linkURL, "")})
	})
	return raws
}

// --- jutoushe: https://1.star2.cn/search/?keyword= ---

type jutoushePlugin struct{}

func (p *jutoushePlugin) ID() string { return "jutoushe" }

type jutousheItem struct {
	id       string
	title    string
	detail   string
	pubDate  string
	category string
}

var jutousheIDRegex = regexp.MustCompile(`/([^/]+)/(\d+)\.html`)

func (p *jutoushePlugin) Search(ctx context.Context, client *http.Client, cfg model.PluginConfig, query string) ([]model.UnifiedResource, error) {
	keyword := pluginCleanText(query)
	if keyword == "" {
		return nil, nil
	}
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://1.star2.cn"
	}
	target := base + "/search/?keyword=" + url.QueryEscape(keyword)
	body, err := doExtraGet(ctx, client, target, map[string]string{"Referer": base + "/"})
	if err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	var items []jutousheItem
	doc.Find("ul.erx-list li.item").Each(func(_ int, s *goquery.Selection) {
		link := s.Find(".a a.main").First()
		title := pluginCleanText(link.Text())
		href := strings.TrimSpace(link.AttrOr("href", ""))
		if title == "" || href == "" {
			return
		}
		id := href
		if m := jutousheIDRegex.FindStringSubmatch(href); len(m) > 2 {
			id = m[2]
		}
		detail := href
		if strings.HasPrefix(href, "/") {
			detail = base + href
		}
		items = append(items, jutousheItem{
			id:      id,
			title:   title,
			detail:  detail,
			pubDate: pluginCleanText(s.Find(".i span.time").Text()),
		})
	})
	if len(items) > 12 {
		items = items[:12]
	}
	results := make([]model.UnifiedResource, len(items))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, it := range items {
		wg.Add(1)
		go func(i int, it jutousheItem) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			raws := fetchJutousheDetail(ctx, client, base, it.detail)
			if res, ok := unifiedFromRawLinks("jutoushe", it.id, it.title, it.pubDate, it.title, 54, raws); ok {
				results[i] = res
			}
		}(i, it)
	}
	wg.Wait()
	out := make([]model.UnifiedResource, 0, len(results))
	for _, r := range results {
		if r.ID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

func fetchJutousheDetail(ctx context.Context, client *http.Client, base, detailURL string) []extraRawLink {
	body, err := doExtraGet(ctx, client, detailURL, map[string]string{"Referer": base + "/"})
	if err != nil {
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var raws []extraRawLink
	doc.Find(".dlipp-cont-bd a.dlipp-dl-btn").Each(func(_ int, s *goquery.Selection) {
		href := strings.TrimSpace(s.AttrOr("href", ""))
		if href == "" {
			return
		}
		raws = append(raws, extraRawLink{URL: href, Password: extractSharePassword(href, "")})
	})
	return raws
}

// --- miosou: https://miosou.cc (Anubis challenge + SSE search stream) ---

type miosouPlugin struct {
	jarMu sync.Mutex
	jar   http.CookieJar

	gateMu    sync.Mutex
	gateReady bool
}

func (p *miosouPlugin) ID() string { return "miosou" }

const (
	miosouBaseURL        = "https://miosou.cc"
	miosouAPIBaseURL     = miosouBaseURL + "/miov1"
	miosouAnubisPassPath = "/.within.website/x/cmd/anubis/api/pass-challenge"
	miosouBrowserUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
	miosouMaxShareRefs   = 40
	miosouMaxDetailWork  = 4
)

var (
	miosouAnubisPattern = regexp.MustCompile(`(?s)<script id="anubis_challenge" type="application/json">\s*(.*?)\s*</script>`)
	miosouPasswordRes   = []*regexp.Regexp{
		regexp.MustCompile(`(?i)[?&](?:pwd|password|code|passcode)=([^&#\s]+)`),
		regexp.MustCompile(`(?i)(?:提取码|密码|访问码|取件码)\s*[:：]?\s*([0-9a-zA-Z]{2,12})`),
	}
)

func (p *miosouPlugin) clientFor(base *http.Client) *http.Client {
	p.jarMu.Lock()
	if p.jar == nil {
		p.jar, _ = cookiejar.New(nil)
	}
	jar := p.jar
	p.jarMu.Unlock()
	clone := *base
	clone.Jar = jar
	return &clone
}

func (p *miosouPlugin) Search(ctx context.Context, client *http.Client, _ model.PluginConfig, query string) ([]model.UnifiedResource, error) {
	keyword := strings.TrimSpace(query)
	if keyword == "" {
		return nil, nil
	}
	mclient := p.clientFor(client)
	if err := p.ensureMiosouGate(ctx, mclient); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		target := miosouAPIBaseURL + "/search?keyword=" + url.QueryEscape(keyword)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		setMiosouHeaders(req, "text/event-stream")
		resp, err := mclient.Do(req)
		if err != nil {
			return nil, err
		}
		if isMiosouAnubisGate(resp) {
			resp.Body.Close()
			p.invalidateMiosouGate()
			if err := p.ensureMiosouGate(ctx, mclient); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("搜索接口返回状态码: %d", resp.StatusCode)
		}
		groups, err := parseMiosouStream(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("解析搜索流失败: %w", err)
		}
		return p.convertMiosouGroups(ctx, mclient, groups, keyword), nil
	}
	return nil, fmt.Errorf("人机验证会话失效")
}

func (p *miosouPlugin) ensureMiosouGate(ctx context.Context, client *http.Client) error {
	p.gateMu.Lock()
	defer p.gateMu.Unlock()
	if p.gateReady {
		return nil
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := p.completeMiosouAnubis(ctx, client); err != nil {
			lastErr = err
			continue
		}
		p.gateReady = true
		return nil
	}
	return fmt.Errorf("人机验证未通过: %w", lastErr)
}

func (p *miosouPlugin) invalidateMiosouGate() {
	p.gateMu.Lock()
	p.gateReady = false
	p.gateMu.Unlock()
}

func (p *miosouPlugin) completeMiosouAnubis(ctx context.Context, client *http.Client) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, miosouBaseURL+"/", nil)
	if err != nil {
		return err
	}
	setMiosouPageHeaders(req)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if readErr != nil {
		return readErr
	}
	challenge, found, err := parseMiosouAnubisChallenge(body)
	if err != nil {
		return err
	}
	if !found {
		if resp.StatusCode == http.StatusOK && !isMiosouAnubisGate(resp) {
			return nil
		}
		return fmt.Errorf("Anubis 验证页返回状态码 %d", resp.StatusCode)
	}
	startedAt := time.Now()
	hash, nonce, err := solveMiosouAnubis(ctx, challenge.Challenge.RandomData, challenge.Rules.Difficulty)
	if err != nil {
		return err
	}
	elapsed := time.Since(startedAt).Milliseconds()
	if elapsed < 1 {
		elapsed = 1
	}
	query := url.Values{
		"id":          []string{challenge.Challenge.ID},
		"response":    []string{hash},
		"nonce":       []string{strconv.FormatUint(nonce, 10)},
		"redir":       []string{miosouBaseURL + "/"},
		"elapsedTime": []string{strconv.FormatInt(elapsed, 10)},
	}
	passReq, err := http.NewRequestWithContext(ctx, http.MethodGet, miosouBaseURL+miosouAnubisPassPath+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	setMiosouPageHeaders(passReq)
	passReq.Header.Set("Referer", resp.Request.URL.String())
	passResp, err := client.Do(passReq)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(passResp.Body, 1<<20))
	passResp.Body.Close()
	if passResp.StatusCode != http.StatusOK || isMiosouAnubisGate(passResp) {
		return fmt.Errorf("Anubis 验证结果返回状态码 %d", passResp.StatusCode)
	}
	return nil
}

func setMiosouHeaders(req *http.Request, accept string) {
	req.Header.Set("User-Agent", miosouBrowserUA)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Referer", miosouBaseURL+"/")
	req.Header.Set("Origin", miosouBaseURL)
}

func setMiosouPageHeaders(req *http.Request) {
	req.Header.Set("User-Agent", miosouBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
}

func isMiosouAnubisGate(resp *http.Response) bool {
	if resp == nil {
		return false
	}
	return resp.StatusCode == http.StatusUnauthorized || (resp.Request != nil && resp.Request.URL != nil && strings.HasPrefix(resp.Request.URL.Path, "/.within.website/"))
}

type miosouAnubisDoc struct {
	Rules struct {
		Algorithm  string `json:"algorithm"`
		Difficulty int    `json:"difficulty"`
	} `json:"rules"`
	Challenge struct {
		ID         string `json:"id"`
		RandomData string `json:"randomData"`
	} `json:"challenge"`
}

func parseMiosouAnubisChallenge(body []byte) (miosouAnubisDoc, bool, error) {
	match := miosouAnubisPattern.FindSubmatch(body)
	if len(match) != 2 {
		return miosouAnubisDoc{}, false, nil
	}
	var challenge miosouAnubisDoc
	if err := json.Unmarshal([]byte(html.UnescapeString(string(match[1]))), &challenge); err != nil {
		return miosouAnubisDoc{}, true, fmt.Errorf("解析 Anubis 验证题目失败: %w", err)
	}
	if challenge.Challenge.ID == "" || challenge.Challenge.RandomData == "" || challenge.Rules.Difficulty < 1 || challenge.Rules.Difficulty > 7 {
		return miosouAnubisDoc{}, true, fmt.Errorf("Anubis 验证题目无效")
	}
	if challenge.Rules.Algorithm != "fast" && challenge.Rules.Algorithm != "slow" {
		return miosouAnubisDoc{}, true, fmt.Errorf("不支持的 Anubis 验证算法: %s", challenge.Rules.Algorithm)
	}
	return challenge, true, nil
}

func solveMiosouAnubis(ctx context.Context, randomData string, difficulty int) (string, uint64, error) {
	prefix := []byte(randomData)
	buffer := make([]byte, len(prefix), len(prefix)+20)
	copy(buffer, prefix)
	for nonce := uint64(0); ; nonce++ {
		if nonce&4095 == 0 {
			select {
			case <-ctx.Done():
				return "", 0, fmt.Errorf("计算 Anubis 工作量证明失败: %w", ctx.Err())
			default:
			}
		}
		candidate := strconv.AppendUint(buffer[:len(prefix)], nonce, 10)
		hash := sha256.Sum256(candidate)
		if hasLeadingZeroNibbles(hash[:], difficulty) {
			return hex.EncodeToString(hash[:]), nonce, nil
		}
	}
}

func hasLeadingZeroNibbles(hash []byte, difficulty int) bool {
	for i := 0; i < difficulty/2; i++ {
		if hash[i] != 0 {
			return false
		}
	}
	return difficulty%2 == 0 || hash[difficulty/2]>>4 == 0
}

type miosouSearchItem struct {
	URL       string `json:"url"`
	ShareRef  string `json:"share_ref"`
	Password  string `json:"password"`
	Note      string `json:"note"`
	Datetime  string `json:"datetime"`
	Source    string `json:"source"`
	Keyword   string `json:"keyword"`
	StreamKey string `json:"stream_key"`
}

type miosouSnapshot struct {
	MergedByType map[string][]miosouSearchItem `json:"merged_by_type"`
}

func parseMiosouStream(r io.Reader) (map[string][]miosouSearchItem, error) {
	groups := make(map[string][]miosouSearchItem)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	var event string
	var data strings.Builder
	var streamErr error
	flush := func() {
		if data.Len() == 0 {
			return
		}
		if event == "snapshot" || event == "" {
			var snapshot miosouSnapshot
			if json.Unmarshal([]byte(data.String()), &snapshot) == nil {
				for cloud, items := range snapshot.MergedByType {
					groups[cloud] = mergeMiosouItems(groups[cloud], items)
				}
			}
		} else if event == "error" {
			var payload struct {
				Message string `json:"message"`
			}
			if json.Unmarshal([]byte(data.String()), &payload) == nil && payload.Message != "" {
				streamErr = fmt.Errorf("%s", payload.Message)
			} else {
				streamErr = fmt.Errorf("%s", strings.TrimSpace(data.String()))
			}
		}
		event = ""
		data.Reset()
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if streamErr != nil {
		return nil, streamErr
	}
	return groups, nil
}

func mergeMiosouItems(existing, incoming []miosouSearchItem) []miosouSearchItem {
	index := make(map[string]int, len(existing)+len(incoming))
	key := func(item miosouSearchItem) string {
		if item.StreamKey != "" {
			return "stream:" + item.StreamKey
		}
		if item.ShareRef != "" {
			return "ref:" + item.ShareRef
		}
		return "url:" + item.URL
	}
	for i, item := range existing {
		index[key(item)] = i
	}
	for _, item := range incoming {
		if item.StreamKey == "" && item.ShareRef == "" && item.URL == "" {
			continue
		}
		if i, ok := index[key(item)]; ok {
			previous := existing[i]
			if item.URL == "" {
				item.URL = previous.URL
			}
			if item.ShareRef == "" {
				item.ShareRef = previous.ShareRef
			}
			if item.Password == "" {
				item.Password = previous.Password
			}
			if item.Note == "" {
				item.Note = previous.Note
			}
			if item.Keyword == "" {
				item.Keyword = previous.Keyword
			}
			if item.Datetime == "" {
				item.Datetime = previous.Datetime
			}
			if item.Source == "" {
				item.Source = previous.Source
			}
			existing[i] = item
		} else {
			index[key(item)] = len(existing)
			existing = append(existing, item)
		}
	}
	return existing
}

func (p *miosouPlugin) convertMiosouGroups(parent context.Context, client *http.Client, groups map[string][]miosouSearchItem, keyword string) []model.UnifiedResource {
	var directItems, refItems []miosouSearchItem
	clouds := make([]string, 0, len(groups))
	for cloud := range groups {
		clouds = append(clouds, cloud)
	}
	sort.Strings(clouds)
	for _, cloud := range clouds {
		for _, item := range groups[cloud] {
			if strings.TrimSpace(item.URL) != "" {
				directItems = append(directItems, item)
			} else {
				refItems = append(refItems, item)
			}
		}
	}
	items := append([]miosouSearchItem{}, directItems...)
	if len(items) < miosouMaxShareRefs {
		remaining := miosouMaxShareRefs - len(items)
		if remaining > len(refItems) {
			remaining = len(refItems)
		}
		items = append(items, refItems[:remaining]...)
	}
	if len(items) > miosouMaxShareRefs {
		items = items[:miosouMaxShareRefs]
	}
	results := make([]model.UnifiedResource, len(items))
	var wg sync.WaitGroup
	sem := make(chan struct{}, miosouMaxDetailWork)
	for i, item := range items {
		wg.Add(1)
		go func(i int, item miosouSearchItem) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-parent.Done():
				return
			}
			defer func() { <-sem }()
			if res, ok := p.convertMiosouItem(parent, client, item, keyword); ok {
				results[i] = res
			}
		}(i, item)
	}
	wg.Wait()
	out := make([]model.UnifiedResource, 0, len(results))
	for _, r := range results {
		if r.ID != "" {
			out = append(out, r)
		}
	}
	return out
}

type miosouDetailResponse struct {
	DisplayURL string `json:"display_url"`
	Share      struct {
		Title string `json:"title"`
	} `json:"share"`
}

func (p *miosouPlugin) convertMiosouItem(parent context.Context, client *http.Client, item miosouSearchItem, keyword string) (model.UnifiedResource, bool) {
	rawURL := strings.TrimSpace(item.URL)
	title := pluginCleanText(item.Note)
	if rawURL == "" && item.ShareRef != "" {
		query := url.Values{"share_ref": []string{item.ShareRef}}
		req, err := http.NewRequestWithContext(parent, http.MethodGet, miosouAPIBaseURL+"/share/detail?"+query.Encode(), nil)
		if err != nil {
			return model.UnifiedResource{}, false
		}
		setMiosouHeaders(req, "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return model.UnifiedResource{}, false
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			return model.UnifiedResource{}, false
		}
		var detail miosouDetailResponse
		if json.Unmarshal(body, &detail) != nil {
			return model.UnifiedResource{}, false
		}
		rawURL = strings.TrimSpace(detail.DisplayURL)
		if title == "" {
			title = pluginCleanText(detail.Share.Title)
		}
	}
	if rawURL == "" {
		return model.UnifiedResource{}, false
	}
	password := strings.TrimSpace(item.Password)
	if password == "" {
		password = miosouExtractPassword(rawURL)
	}
	if password == "" {
		password = miosouExtractPassword(item.Note)
	}
	sum := sha256.Sum256([]byte(rawURL + "\x00" + password))
	uid := hex.EncodeToString(sum[:8])
	res, ok := unifiedFromRawLinks("miosou", uid, title, strings.TrimSpace(item.Datetime), keyword, 58, []extraRawLink{{
		URL:      rawURL,
		Password: password,
	}})
	if !ok {
		return model.UnifiedResource{}, false
	}
	var contentParts []string
	if src := pluginCleanText(item.Source); src != "" {
		contentParts = append(contentParts, "来源: "+src)
	}
	if kw := pluginCleanText(item.Keyword); kw != "" {
		contentParts = append(contentParts, "关键词: "+kw)
	}
	res.Note = strings.Join(contentParts, " | ")
	return res, true
}

func miosouExtractPassword(raw string) string {
	for _, pattern := range miosouPasswordRes {
		matches := pattern.FindStringSubmatch(raw)
		if len(matches) > 1 {
			if decoded, err := url.QueryUnescape(matches[1]); err == nil {
				return strings.TrimSpace(decoded)
			}
			return strings.TrimSpace(matches[1])
		}
	}
	return ""
}
