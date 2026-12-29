package netutil

import (
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"github.com/kaixin88/qidianpansou/internal/model"
)

const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// NewHTTPClient builds an HTTP client with optional HTTP/HTTPS/SOCKS5 proxy.
func NewHTTPClient(proxyURL string, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          120,
		MaxIdleConnsPerHost:   24,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: timeout,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}

	if p := strings.TrimSpace(proxyURL); p != "" {
		if u, err := url.Parse(p); err == nil {
			switch strings.ToLower(u.Scheme) {
			case "socks5", "socks5h":
				var auth *proxy.Auth
				if u.User != nil {
					pwd, _ := u.User.Password()
					auth = &proxy.Auth{User: u.User.Username(), Password: pwd}
				}
				if dialer, err := proxy.SOCKS5("tcp", u.Host, auth, proxy.Direct); err == nil {
					transport.Dial = dialer.Dial
					transport.DialContext = nil
				}
			case "http", "https":
				transport.Proxy = http.ProxyURL(u)
			}
		}
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

// NewHTTPClientWithFallback builds a direct-first HTTP client that transparently
// retries with proxyURL when the direct attempt fails at the transport layer.
// Domestic cloud-drive probes work best direct while a configured proxy stays
// available as a fallback for networks that cannot reach them directly.
func NewHTTPClientWithFallback(proxyURL string, timeout time.Duration) *http.Client {
	direct := NewHTTPClient("", timeout)
	if strings.TrimSpace(proxyURL) == "" {
		return direct
	}
	via := NewHTTPClient(proxyURL, timeout)
	return withFallbackClient(direct, via)
}

func withFallbackClient(primary, fallback *http.Client) *http.Client {
	return &http.Client{
		Transport: &fallbackTransport{
			primary:  primary.Transport,
			fallback: fallback.Transport,
		},
		CheckRedirect: primary.CheckRedirect,
		Jar:           primary.Jar,
		Timeout:       primary.Timeout,
	}
}

type fallbackTransport struct {
	primary  http.RoundTripper
	fallback http.RoundTripper
}

func (t *fallbackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.primary.RoundTrip(req)
	if err == nil || t.fallback == nil || req.Context().Err() != nil {
		return resp, err
	}
	retry := req.Clone(req.Context())
	if req.Body != nil {
		if req.GetBody == nil {
			return nil, err
		}
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			return nil, err
		}
		retry.Body = body
	}
	resp2, err2 := t.fallback.RoundTrip(retry)
	if err2 != nil {
		return nil, err
	}
	return resp2, nil
}

// NewProbeClient builds an HTTP client for probing user-supplied links. It
// refuses to connect to loopback, private, link-local and other non-public
// addresses so a crafted link cannot make the server reach its own LAN.
// When a proxy is configured the proxy performs the dialing and the check
// cannot apply; proxies are operator-configured and therefore trusted.
func NewProbeClient(proxyURL string, timeout time.Duration) *http.Client {
	return newProbeHTTPClient(proxyURL, timeout)
}

// NewProbeClientWithFallback is NewProbeClient with direct-first, proxy-fallback
// transport behaviour. Both legs enforce the same public-address probe guard.
func NewProbeClientWithFallback(proxyURL string, timeout time.Duration) *http.Client {
	direct := newProbeHTTPClient("", timeout)
	if strings.TrimSpace(proxyURL) == "" {
		return direct
	}
	via := newProbeHTTPClient(proxyURL, timeout)
	return withFallbackClient(direct, via)
}

func newProbeHTTPClient(proxyURL string, timeout time.Duration) *http.Client {
	c := NewHTTPClient(proxyURL, timeout)
	if tr, ok := c.Transport.(*http.Transport); ok && tr.DialContext != nil {
		base := tr.DialContext
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, _, err := net.SplitHostPort(addr); err == nil && !IsPublicHost(host) {
				return nil, fmt.Errorf("probe target %q is not a public address", host)
			}
			return base(ctx, network, addr)
		}
	}
	return c
}

// IsPublicHost reports whether host is safe to probe from the server. Literal
// IPs are classified directly; names are resolved and every answer must be
// public. Unresolvable names are rejected (the dial would fail anyway).
func IsPublicHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		return isPublicIP(ip)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(context.Background(), h)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !isPublicIP(ip.IP) {
			return false
		}
	}
	return true
}

func isPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	// Carrier-grade NAT (100.64.0.0/10) and benchmark range are not public either.
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1]&0xc0 == 64 {
			return false
		}
		if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) {
			return false
		}
	}
	return true
}

// HashID returns a deterministic 16-char hex ID from input parts.
func HashID(parts ...string) string {
	h := sha1.New()
	for i, p := range parts {
		if i > 0 {
			h.Write([]byte{'|'})
		}
		h.Write([]byte(strings.TrimSpace(p)))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// ParsedShare captures normalized platform, share ID, URL, and optional extraction code.
type ParsedShare struct {
	Platform string
	ShareID  string
	URL      string
	Pwd      string
}

var (
	reQuark    = regexp.MustCompile(`https?://pan\.quark\.cn/s/([a-zA-Z0-9]+)`)
	reUC       = regexp.MustCompile(`https?://drive\.uc\.cn/s/([a-zA-Z0-9]+)`)
	reBaidu    = regexp.MustCompile(`https?://pan\.baidu\.com/(?:s/1?([a-zA-Z0-9_-]+)|share/init\?surl=([a-zA-Z0-9_-]+))`)
	re139      = regexp.MustCompile(`https?://(?:yun\.139\.com|caiyun\.139\.com)/(?:shareweb/#/w/i/|m/i\?|link/w/i/)([a-zA-Z0-9]+)`)
	reAliyun   = regexp.MustCompile(`https?://(?:www\.)?(?:aliyundrive\.com|alipan\.com)/s/([a-zA-Z0-9]+)`)
	re115      = regexp.MustCompile(`https?://(?:115\.com|115cdn\.com|anxia\.com)/s/([a-zA-Z0-9]+)`)
	re123      = regexp.MustCompile(`https?://(?:www\.)?(?:123pan\.com|123pan\.cn|123684\.com|123865\.com|123912\.com|123592\.com)/s/([a-zA-Z0-9-]+)`)
	reTianyi   = regexp.MustCompile(`https?://cloud\.189\.cn/(?:t/|web/share\?code=)([a-zA-Z0-9]+)`)
	reXunlei   = regexp.MustCompile(`https?://pan\.xunlei\.com/s/([a-zA-Z0-9_-]+)`)
	rePikPak   = regexp.MustCompile(`https?://mypikpak\.com/s/([a-zA-Z0-9_-]+)`)
	rePwdParam = regexp.MustCompile(`(?:[?&](?:pwd|password|code)=)([a-zA-Z0-9]{3,8})`)
)

// IsMagnetURL reports whether raw is a magnet link. Magnet links are not
// supported as search results or bookmarks.
func IsMagnetURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "magnet:")
}

// IsMagnetLabel reports whether an upstream platform/type label describes a
// magnet (BT) resource rather than a cloud drive.
func IsMagnetLabel(label string) bool {
	s := strings.ToLower(strings.TrimSpace(label))
	return s == "magnet" || s == "bt" || strings.Contains(s, "磁力") || strings.Contains(s, "btih")
}

// ParseShareURL detects cloud drive platform, canonical share ID, and inline pwd.
func ParseShareURL(rawURL string) ParsedShare {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ParsedShare{Platform: model.PlatformOther, URL: u}
	}
	if IsMagnetURL(u) {
		return ParsedShare{}
	}
	pwd := ""
	if m := rePwdParam.FindStringSubmatch(u); len(m) >= 2 {
		pwd = m[1]
	}

	switch {
	case reQuark.MatchString(u):
		m := reQuark.FindStringSubmatch(u)
		clean := "https://pan.quark.cn/s/" + m[1]
		return ParsedShare{Platform: model.PlatformQuark, ShareID: m[1], URL: clean, Pwd: pwd}
	case reUC.MatchString(u):
		m := reUC.FindStringSubmatch(u)
		clean := "https://drive.uc.cn/s/" + m[1]
		return ParsedShare{Platform: model.PlatformUC, ShareID: m[1], URL: clean, Pwd: pwd}
	case reBaidu.MatchString(u):
		m := reBaidu.FindStringSubmatch(u)
		id := m[1]
		if id == "" {
			id = m[2]
		}
		clean := u
		if m[1] != "" {
			clean = "https://pan.baidu.com/s/1" + m[1]
		} else if m[2] != "" {
			clean = "https://pan.baidu.com/s/1" + m[2]
		}
		if pwd != "" && !strings.Contains(clean, "pwd=") {
			clean = fmt.Sprintf("%s?pwd=%s", clean, pwd)
		}
		return ParsedShare{Platform: model.PlatformBaidu, ShareID: id, URL: clean, Pwd: pwd}
	case re139.MatchString(u):
		m := re139.FindStringSubmatch(u)
		return ParsedShare{Platform: model.Platform139, ShareID: m[1], URL: u, Pwd: pwd}
	case reAliyun.MatchString(u):
		m := reAliyun.FindStringSubmatch(u)
		clean := "https://www.alipan.com/s/" + m[1]
		return ParsedShare{Platform: model.PlatformAliyun, ShareID: m[1], URL: clean, Pwd: pwd}
	case re115.MatchString(u):
		m := re115.FindStringSubmatch(u)
		clean := "https://115.com/s/" + m[1]
		return ParsedShare{Platform: model.Platform115, ShareID: m[1], URL: clean, Pwd: pwd}
	case re123.MatchString(u):
		m := re123.FindStringSubmatch(u)
		clean := "https://www.123pan.com/s/" + m[1]
		return ParsedShare{Platform: model.Platform123, ShareID: m[1], URL: clean, Pwd: pwd}
	case reTianyi.MatchString(u):
		m := reTianyi.FindStringSubmatch(u)
		clean := "https://cloud.189.cn/t/" + m[1]
		// 天翼 web/share?code=<分享码> 里的 code 是分享码本身，不是提取码。
		if strings.Contains(u, "/web/share?code=") && pwd == m[1] {
			pwd = ""
		}
		return ParsedShare{Platform: model.PlatformTianyi, ShareID: m[1], URL: clean, Pwd: pwd}
	case reXunlei.MatchString(u):
		m := reXunlei.FindStringSubmatch(u)
		clean := "https://pan.xunlei.com/s/" + m[1]
		return ParsedShare{Platform: model.PlatformXunlei, ShareID: m[1], URL: clean, Pwd: pwd}
	case rePikPak.MatchString(u):
		m := rePikPak.FindStringSubmatch(u)
		clean := "https://mypikpak.com/s/" + m[1]
		return ParsedShare{Platform: model.PlatformPikPak, ShareID: m[1], URL: clean, Pwd: pwd}
	case strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(strings.ToLower(u), "https://"):
		return ParsedShare{Platform: model.PlatformDirect, ShareID: HashID(u), URL: u, Pwd: pwd}
	default:
		return ParsedShare{Platform: model.PlatformOther, ShareID: HashID(u), URL: u, Pwd: pwd}
	}
}

// NormalizePlatform maps upstream alias names to canonical platform keys.
func NormalizePlatform(p string) string {
	s := strings.ToLower(strings.TrimSpace(p))
	switch s {
	case "quark", "夸克", "夸克网盘":
		return model.PlatformQuark
	case "baidu", "bd", "百度", "百度网盘":
		return model.PlatformBaidu
	case "uc", "uc网盘":
		return model.PlatformUC
	case "139", "mobile", "caiyun", "移动", "移动云盘", "中国移动云盘", "和彩云":
		return model.Platform139
	case "aliyun", "alipan", "ali", "阿里", "阿里云盘":
		return model.PlatformAliyun
	case "115", "115网盘":
		return model.Platform115
	case "123", "123pan", "123云盘":
		return model.Platform123
	case "tianyi", "189", "cloud189", "天翼", "天翼云盘":
		return model.PlatformTianyi
	case "xunlei", "xl", "迅雷", "迅雷云盘":
		return model.PlatformXunlei
	case "pikpak":
		return model.PlatformPikPak
	case "direct", "直链":
		return model.PlatformDirect
	default:
		return model.PlatformOther
	}
}
