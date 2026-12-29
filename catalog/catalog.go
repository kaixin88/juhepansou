// Package catalog holds the cloud-published search-source catalog and
// GitHub mirror configuration that ship as built-in defaults in every binary.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

//go:embed sources.json
var defaultSourcesJSON []byte

//go:embed mirrors.json
var defaultMirrorsJSON []byte

const (
	SchemaVersion = 1
	MaxLevel      = 5
)

// SourceSpec is one search source in catalog/sources.json.
type SourceSpec struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // pan99_api | web | external_api
	Level     int    `json:"level"`
	Enabled   bool   `json:"enabled"`
	BaseURL   string `json:"base_url"`
	Priority  int    `json:"priority,omitempty"`
	NeedProxy bool   `json:"need_proxy,omitempty"`
	Note      string `json:"note,omitempty"`
}

// SourcesFile is the schema of catalog/sources.json.
type SourcesFile struct {
	Schema      int          `json:"schema"`
	Version     int          `json:"version"`
	UpdatedAt   string       `json:"updated_at,omitempty"`
	Description string       `json:"description,omitempty"`
	Sources     []SourceSpec `json:"sources"`
}

// MirrorsFile is the schema of catalog/mirrors.json.
type MirrorsFile struct {
	Schema         int      `json:"schema"`
	UpdatedAt      string   `json:"updated_at,omitempty"`
	RawBaseURL     string   `json:"raw_base_url"`
	ReleaseAPIURL  string   `json:"release_api_url"`
	GitHubProxies  []string `json:"github_proxies"`
	JsdelivrBases  []string `json:"jsdelivr_bases,omitempty"`
	TimeoutMS      int      `json:"timeout_ms,omitempty"`
}

// DefaultSourcesJSON returns a copy of the embedded sources.json.
func DefaultSourcesJSON() []byte { return append([]byte(nil), defaultSourcesJSON...) }

// DefaultMirrorsJSON returns a copy of the embedded mirrors.json.
func DefaultMirrorsJSON() []byte { return append([]byte(nil), defaultMirrorsJSON...) }

// DefaultSources parses and validates the embedded default catalog.
func DefaultSources() SourcesFile {
	src, err := ParseSources(defaultSourcesJSON)
	if err != nil {
		panic("invalid embedded catalog/sources.json: " + err.Error())
	}
	return src
}

// DefaultMirrors parses and validates the embedded mirror configuration.
func DefaultMirrors() MirrorsFile {
	m, err := ParseMirrors(defaultMirrorsJSON)
	if err != nil {
		panic("invalid embedded catalog/mirrors.json: " + err.Error())
	}
	return m
}

// ParseSources parses and validates a sources JSON document.
func ParseSources(raw []byte) (SourcesFile, error) {
	var f SourcesFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("搜索源配置不是有效 JSON: %w", err)
	}
	if err := ValidateSources(f); err != nil {
		return f, err
	}
	return f, nil
}

// ValidateSources checks schema, IDs, levels and URLs.
func ValidateSources(f SourcesFile) error {
	if f.Schema != 0 && f.Schema != SchemaVersion {
		return fmt.Errorf("不支持的搜索源配置 schema: %d", f.Schema)
	}
	if len(f.Sources) == 0 {
		return fmt.Errorf("搜索源配置为空")
	}
	seen := make(map[string]struct{}, len(f.Sources))
	pan99Count := 0
	for i, s := range f.Sources {
		s.ID = strings.TrimSpace(s.ID)
		if s.ID == "" {
			return fmt.Errorf("第 %d 个搜索源缺少 id", i+1)
		}
		if _, ok := seen[s.ID]; ok {
			return fmt.Errorf("搜索源 id 重复: %s", s.ID)
		}
		seen[s.ID] = struct{}{}
		if s.Level < 1 || s.Level > MaxLevel {
			return fmt.Errorf("搜索源 %s 的等级 level=%d 超出范围 1-%d", s.ID, s.Level, MaxLevel)
		}
		if err := validateHTTPURL(s.BaseURL); err != nil {
			return fmt.Errorf("搜索源 %s 的 base_url 无效: %w", s.ID, err)
		}
		if strings.TrimSpace(s.Name) == "" {
			return fmt.Errorf("搜索源 %s 缺少名称", s.ID)
		}
		if s.Kind == "pan99_api" {
			pan99Count++
			if s.ID != "99pan" {
				return fmt.Errorf("pan99_api 类型的搜索源 id 必须为 99pan")
			}
		}
	}
	if pan99Count != 1 {
		return fmt.Errorf("搜索源配置必须包含唯一一个 99pan（pan99_api）")
	}
	return nil
}

// ParseMirrors parses and validates a mirrors JSON document.
func ParseMirrors(raw []byte) (MirrorsFile, error) {
	var m MirrorsFile
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("镜像配置不是有效 JSON: %w", err)
	}
	if err := ValidateMirrors(m); err != nil {
		return m, err
	}
	return NormalizeMirrors(m), nil
}

// ValidateMirrors checks schema, bootstrap URLs and mirror node URLs.
func ValidateMirrors(m MirrorsFile) error {
	if m.Schema != 0 && m.Schema != SchemaVersion {
		return fmt.Errorf("不支持的镜像配置 schema: %d", m.Schema)
	}
	if err := validateHTTPURL(m.RawBaseURL); err != nil {
		return fmt.Errorf("raw_base_url 无效: %w", err)
	}
	if err := validateHTTPURL(m.ReleaseAPIURL); err != nil {
		return fmt.Errorf("release_api_url 无效: %w", err)
	}
	if len(m.GitHubProxies) == 0 {
		return fmt.Errorf("github_proxies 不能为空")
	}
	for _, p := range m.GitHubProxies {
		if err := validateHTTPURL(p); err != nil {
			return fmt.Errorf("github_proxies 节点 %q 无效: %w", p, err)
		}
	}
	for _, p := range m.JsdelivrBases {
		if err := validateHTTPURL(p); err != nil {
			return fmt.Errorf("jsdelivr_bases 节点 %q 无效: %w", p, err)
		}
	}
	if m.TimeoutMS != 0 && (m.TimeoutMS < 1500 || m.TimeoutMS > 30000) {
		return fmt.Errorf("timeout_ms 需在 1500-30000 之间")
	}
	return nil
}

// NormalizeMirrors trims/normalizes mirror URL prefixes and fills defaults.
func NormalizeMirrors(m MirrorsFile) MirrorsFile {
	clean := func(in []string) []string {
		out := make([]string, 0, len(in))
		seen := make(map[string]struct{}, len(in))
		for _, v := range in {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if !strings.HasSuffix(v, "/") {
				v += "/"
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			out = append(out, v)
		}
		return out
	}
	m.RawBaseURL = strings.TrimSpace(m.RawBaseURL)
	if !strings.HasSuffix(m.RawBaseURL, "/") {
		m.RawBaseURL += "/"
	}
	m.ReleaseAPIURL = strings.TrimSpace(m.ReleaseAPIURL)
	m.GitHubProxies = clean(m.GitHubProxies)
	m.JsdelivrBases = clean(m.JsdelivrBases)
	if m.TimeoutMS == 0 {
		m.TimeoutMS = 7000
	}
	return m
}

// RawFileCandidates returns all candidate URLs for a file below RawBaseURL,
// including GitHub proxies and jsDelivr nodes.
func RawFileCandidates(m MirrorsFile, relPath string) []string {
	m = NormalizeMirrors(m)
	rel := strings.TrimLeft(strings.TrimSpace(relPath), "/")
	if rel == "" {
		return nil
	}
	rawURL := m.RawBaseURL + rel
	seen := make(map[string]struct{})
	var out []string
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	add(rawURL)
	for _, proxy := range m.GitHubProxies {
		add(proxy + rawURL)
	}
	for _, base := range m.JsdelivrBases {
		add(base + rel)
	}
	return out
}

// ReleaseAPICandidates returns the direct GitHub API URL plus proxy mirrors.
func ReleaseAPICandidates(m MirrorsFile) []string {
	m = NormalizeMirrors(m)
	return ReleaseCandidates(m, m.ReleaseAPIURL)
}

// ReleaseCandidates returns download/check candidate URLs for an absolute URL.
func ReleaseCandidates(m MirrorsFile, target string) []string {
	m = NormalizeMirrors(m)
	seen := make(map[string]struct{})
	var out []string
	add := func(u string) {
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	add(target)
	for _, proxy := range m.GitHubProxies {
		add(proxy + target)
	}
	return out
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("需要 http(s) 地址")
	}
	return nil
}