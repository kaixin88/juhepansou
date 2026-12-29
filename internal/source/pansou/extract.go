package pansou

import (
	"regexp"
	"strings"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
)

var (
	reAnyShareLink = regexp.MustCompile(`(?i)https?://(?:pan\.quark\.cn/s/[a-zA-Z0-9]+|drive\.uc\.cn/s/[a-zA-Z0-9]+|pan\.baidu\.com/(?:s/1?[a-zA-Z0-9_-]+|share/init\?surl=[a-zA-Z0-9_-]+)(?:\?pwd=[a-zA-Z0-9]{3,8})?|(?:yun|caiyun)\.139\.com/(?:shareweb/#/w/i/|m/i\?|link/w/i/)[a-zA-Z0-9]+|(?:www\.)?(?:aliyundrive\.com|alipan\.com)/s/[a-zA-Z0-9]+|(?:115\.com|115cdn\.com|anxia\.com)/s/[a-zA-Z0-9]+|(?:www\.)?(?:123pan\.com|123pan\.cn|123684\.com|123865\.com|123912\.com|123592\.com)/s/[a-zA-Z0-9-]+|cloud\.189\.cn/(?:t/|web/share\?code=)[a-zA-Z0-9]+|pan\.xunlei\.com/s/[a-zA-Z0-9_-]+|mypikpak\.com/s/[a-zA-Z0-9_-]+)`)
	rePwdNearby    = regexp.MustCompile(`(?i)(?:提取码|访问码|密码|口令|pwd|code)\s*[:：=]?\s*([a-zA-Z0-9]{4,8})`)
	reHTMLTags     = regexp.MustCompile(`<[^>]+>`)
	reSpaces       = regexp.MustCompile(`\s+`)
)

// ExtractLinksFromText finds deduplicated cloud drive share links and nearby extraction codes.
func ExtractLinksFromText(raw string, sourceID string) []model.ResourceLink {
	if raw == "" {
		return nil
	}
	matches := reAnyShareLink.FindAllStringIndex(raw, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	var out []model.ResourceLink
	for _, loc := range matches {
		urlStr := strings.TrimSpace(raw[loc[0]:loc[1]])
		if netutil.IsMagnetURL(urlStr) {
			continue
		}
		parsed := netutil.ParseShareURL(urlStr)
		if parsed.ShareID == "" {
			continue
		}
		key := parsed.Platform + ":" + parsed.ShareID
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		pwd := parsed.Pwd
		if pwd == "" {
			end := loc[1] + 64
			if end > len(raw) {
				end = len(raw)
			}
			window := StripHTML(raw[loc[1]:end])
			if m := rePwdNearby.FindStringSubmatch(window); len(m) >= 2 {
				pwd = m[1]
			}
		}
		out = append(out, model.ResourceLink{
			ID:       netutil.HashID(parsed.Platform, parsed.ShareID),
			Platform: parsed.Platform,
			URL:      parsed.URL,
			ShareID:  parsed.ShareID,
			Pwd:      pwd,
			Status:   model.StatusUnchecked,
			Sources:  []string{sourceID},
		})
	}
	return out
}

// StripHTML removes HTML tags and collapses whitespace.
func StripHTML(s string) string {
	// Remove tags without inserting spaces so <em>两</em><em>京</em> stays "两京" instead of "两 京".
	clean := reHTMLTags.ReplaceAllString(s, "")
	clean = strings.ReplaceAll(clean, "&amp;", "&")
	clean = strings.ReplaceAll(clean, "&lt;", "<")
	clean = strings.ReplaceAll(clean, "&gt;", ">")
	clean = strings.ReplaceAll(clean, "&quot;", `"`)
	clean = strings.ReplaceAll(clean, "&#39;", "'")
	clean = strings.ReplaceAll(clean, "&nbsp;", " ")
	return strings.TrimSpace(reSpaces.ReplaceAllString(clean, " "))
}

// LooksLikeCaptcha detects anti-bot/CAPTCHA HTML so plugins fail cleanly without trying to bypass.
func LooksLikeCaptcha(body string) bool {
	l := strings.ToLower(body)
	return strings.Contains(l, "cf-turnstile") ||
		strings.Contains(l, "g-recaptcha") ||
		strings.Contains(l, "hcaptcha") ||
		strings.Contains(l, "just a moment...") ||
		strings.Contains(l, "verify you are human") ||
		strings.Contains(l, "请完成安全验证") ||
		strings.Contains(l, "人机验证")
}
