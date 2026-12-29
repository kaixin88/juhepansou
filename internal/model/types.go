package model

import "time"

// Link verification states.
const (
	StatusValid       = "valid"
	StatusPwdRequired = "pwd_required"
	StatusInvalid     = "invalid"
	StatusUnknown     = "unknown"
	StatusUnchecked   = "unchecked"
)

// Supported cloud drive platform identifiers.
const (
	PlatformQuark  = "quark"
	PlatformBaidu  = "baidu"
	PlatformUC     = "uc"
	Platform139    = "139"
	PlatformAliyun = "aliyun"
	Platform115    = "115"
	Platform123    = "123"
	PlatformTianyi = "tianyi"
	PlatformXunlei = "xunlei"
	PlatformPikPak = "pikpak"
	PlatformDirect = "direct"
	PlatformOther  = "other"
)

// AllPlatforms lists supported drive platforms in display order.
var AllPlatforms = []string{
	PlatformQuark,
	PlatformBaidu,
	PlatformUC,
	Platform139,
	PlatformAliyun,
	Platform115,
	Platform123,
	PlatformTianyi,
	PlatformXunlei,
	PlatformPikPak,
	PlatformDirect,
	PlatformOther,
}

// Source types.
const (
	SourceTypePan99  = "pan99_api"
	SourceTypePanSou = "pansou_builtin"
	// SourceTypeExternalAPI is kept for backward compatibility with stored records.
	SourceTypeExternalAPI = "external_api"
)

// ResourceLink represents a single deduplicated share link.
type ResourceLink struct {
	ID        string            `json:"id"`
	Platform  string            `json:"platform"`
	URL       string            `json:"url"`
	ShareID   string            `json:"share_id"`
	Pwd       string            `json:"pwd,omitempty"`
	Status    string            `json:"status"`
	StatusMsg string            `json:"status_msg,omitempty"`
	CheckedAt string            `json:"checked_at,omitempty"`
	UpdatedAt string            `json:"updated_at,omitempty"` // content update time observed during verification
	Sources   []string          `json:"sources,omitempty"`
	Extra     map[string]string `json:"extra,omitempty"`
}

// UnifiedResource represents an aggregated search result card.
type UnifiedResource struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Category   string   `json:"category,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Year       int      `json:"year,omitempty"`
	Size       string   `json:"size,omitempty"`
	Cover      string   `json:"cover,omitempty"`
	UpdatedAt  string   `json:"updated_at,omitempty"`
	Score      float64  `json:"score"`
	RawScore   float64  `json:"-"`
	BestStatus string   `json:"best_status"`
	// From99Pan marks cards backed by the 99pan aggregate search API. 99pan and
	// PanSou plugins share the same priority tier; on equal scores the 99pan
	// card is ordered first and its metadata wins when cards merge.
	From99Pan bool           `json:"from_99pan"`
	// Tier is the search-source priority level (1 = highest). Cards from a
	// lower-numbered tier are always ranked before higher-numbered tiers.
	Tier      int            `json:"tier,omitempty"`
	Platforms []string       `json:"platforms"`
	Sources   []string       `json:"sources"`
	Links     []ResourceLink `json:"links"`
	Note      string         `json:"note,omitempty"`
}

// SourceResult is returned by each search adapter.
type SourceResult struct {
	SourceID   string            `json:"source_id"`
	SourceName string            `json:"source_name"`
	SourceType string            `json:"source_type"`
	Priority   int               `json:"priority"`
	Tier       int               `json:"tier,omitempty"`
	Items      []UnifiedResource `json:"items"`
	Total      int               `json:"total"`
	LatencyMS  int64             `json:"latency_ms"`
	Degraded   bool              `json:"degraded,omitempty"`
	CacheHit   bool              `json:"cache_hit,omitempty"`
	Error      string            `json:"error,omitempty"`
	Version    string            `json:"version,omitempty"`
}

// SearchRequest holds unified search parameters.
type SearchRequest struct {
	Query      string   `json:"q"`
	Page       int      `json:"page"`
	PageSize   int      `json:"page_size"`
	Category   string   `json:"category,omitempty"`
	Platform   string   `json:"platform,omitempty"`
	Sort       string   `json:"sort,omitempty"` // relevance | updated
	OnlyValid  bool     `json:"only_valid,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	VerifyMode string   `json:"verify,omitempty"` // cache | lazy | none
	Format     string   `json:"format,omitempty"` // json | text
	ForceCheck bool     `json:"force_check,omitempty"`
}

// SourceStatusSummary summarizes one source's contribution in a search response.
type SourceStatusSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Tier      int    `json:"tier,omitempty"`
	Count     int    `json:"count"`
	LatencyMS int64  `json:"latency_ms"`
	Status    string `json:"status"` // ok | degraded | error | timeout | skipped
	Error     string `json:"error,omitempty"`
	Version   string `json:"version,omitempty"`
	CacheHit  bool   `json:"cache_hit,omitempty"`
}

// SearchResponse is returned by /api/v1/search.
type SearchResponse struct {
	OK            bool                  `json:"ok"`
	Query         string                `json:"query"`
	Total         int                   `json:"total"`
	Page          int                   `json:"page"`
	PageSize      int                   `json:"page_size"`
	TookMS        int64                 `json:"took_ms"`
	Mode          string                `json:"mode"` // search | latest
	Items         []UnifiedResource     `json:"items"`
	Sources       []SourceStatusSummary `json:"sources"`
	Degraded      bool                  `json:"degraded,omitempty"`
	VerifiedCount int                   `json:"verified_count,omitempty"` // links probed in stream-verify mode
	FilteredCount int                   `json:"filtered_count,omitempty"` // dead/undetermined links hidden from results
	OmittedCount  int                   `json:"omitted_count,omitempty"`  // verified usable links beyond the display quota
}

// StreamLinkPayload is the payload of an SSE "link" event: one freshly verified
// usable link that can be rendered immediately by the UI.
type StreamLinkPayload struct {
	Item    UnifiedResource `json:"item"`
	Link    ResourceLink    `json:"link"`
	Rank    int             `json:"rank"`    // candidate order (ascending = higher priority)
	Index   int             `json:"index"`   // 1-based emit order
	Pending int             `json:"pending"` // candidate links still waiting to be checked
	Checked int             `json:"checked"` // links already checked
	Usable  int             `json:"usable"`  // usable links emitted so far
	Hidden  int             `json:"hidden"`  // dead/undetermined links hidden so far
	Target  int             `json:"target"`  // target usable rows for this request
	TookMS  int64           `json:"took_ms"`
}

// StreamProgress is the payload of SSE "progress" events while candidates are
// still being verified (no usable row yet or a candidate was filtered).
type StreamProgress struct {
	Checked   int   `json:"checked"`
	Usable    int   `json:"usable"`
	Hidden    int   `json:"hidden"`
	Pending   int   `json:"pending"`
	Held      int   `json:"held,omitempty"` // verified PanSou rows parked until 99pan rows are out
	Target    int   `json:"target"`
	Searching bool  `json:"searching,omitempty"`
	Done      bool  `json:"done,omitempty"`
	TookMS    int64 `json:"took_ms"`
}

// PluginConfig stores configuration for one built-in PanSou-style plugin.
type PluginConfig struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // web | external_api | pan99_api
	Enabled   bool   `json:"enabled"`
	Priority  int    `json:"priority"`
	// Level is the search-source tier (1 = highest priority). Defaults to 2.
	Level     int    `json:"level"`
	BaseURL   string `json:"base_url,omitempty"`
	NeedProxy bool   `json:"need_proxy"`
	Note      string `json:"note,omitempty"`
	LastErr   string `json:"last_err,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	State     string `json:"state,omitempty"` // ready | degraded | disabled
}

// APIKeyRecord stores metadata for an API key (secret returned when created or explicitly viewed in local console).
type APIKeyRecord struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	KeyMasked  string `json:"key_masked"`
	KeyValue   string `json:"key,omitempty"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at,omitempty"`
}

// LinkSubscription stores a user-saved share link bookmark with optional anonymous health checks.
type LinkSubscription struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	URL            string `json:"url"`
	Platform       string `json:"platform"`
	ShareID        string `json:"share_id"`
	Pwd            string `json:"pwd,omitempty"`
	GroupName      string `json:"group_name,omitempty"`
	Note           string `json:"note,omitempty"`
	AutoCheck      bool   `json:"auto_check"`
	Status         string `json:"status"`
	StatusMsg      string `json:"status_msg,omitempty"`
	LastCheckedAt  string `json:"last_checked_at,omitempty"`
	HasUpdate      bool   `json:"has_update"`
	UpdateNote     string `json:"update_note,omitempty"`
	UpdateAt       string `json:"update_at,omitempty"`
	ContentSig     string `json:"content_sig,omitempty"`
	ContentSummary string `json:"content_summary,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// KeywordSubscription stores a media keyword watch rule.
type KeywordSubscription struct {
	ID                 string   `json:"id"`
	Keyword            string   `json:"keyword"`
	Aliases            []string `json:"aliases,omitempty"`
	Category           string   `json:"category,omitempty"` // 剧集 | 综艺 | 电影 | 动漫 | 其他
	PreferredPlatforms []string `json:"preferred_platforms,omitempty"`
	IncludeTerms       []string `json:"include_terms,omitempty"`
	ExcludeTerms       []string `json:"exclude_terms,omitempty"`
	AutoSearch         bool     `json:"auto_search"`
	IntervalHours      int      `json:"interval_hours"`
	UnreadCount        int      `json:"unread_count"`
	LastRunAt          string   `json:"last_run_at,omitempty"`
	LastSummary        string   `json:"last_summary,omitempty"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
}

// SubscriptionUpdate stores a recommended new resource discovered for a keyword subscription.
type SubscriptionUpdate struct {
	ID             string  `json:"id"`
	SubscriptionID string  `json:"subscription_id"`
	Keyword        string  `json:"keyword,omitempty"`
	Title          string  `json:"title"`
	Platform       string  `json:"platform"`
	URL            string  `json:"url"`
	ShareID        string  `json:"share_id"`
	Pwd            string  `json:"pwd,omitempty"`
	Source         string  `json:"source"`
	From99Pan      bool    `json:"from_99pan"`
	Status         string  `json:"status"` // link alive status
	Score          float64 `json:"score"`
	State          string  `json:"state"` // unread | saved | seen | ignored
	ResourceSize   string  `json:"resource_size,omitempty"`
	DiscoveredAt   string  `json:"discovered_at"`
}

// AppSettings holds runtime user-configurable settings.
type AppSettings struct {
	VerifyEnabled        bool   `json:"verify_enabled"`
	VerifyTopN           int    `json:"verify_top_n"`
	HideInvalidByDefault bool   `json:"hide_invalid_by_default"`
	ProxyURL             string `json:"proxy_url"`
	AutoSubCheckEnabled  bool   `json:"auto_sub_check_enabled"`
	// ListenIPv6 controls whether the HTTP server also binds an IPv6 listener.
	// Off by default so the service is not exposed on public IPv6 addresses.
	ListenIPv6           bool `json:"listen_ipv6"`
	AdminPasswordEnabled bool `json:"admin_password_enabled"`
	MaxPanSouConcurrency int  `json:"max_pansou_concurrency"`
	// 99pan aggregate search API (replaces the retired static shard source).
	Pan99Enabled   bool   `json:"pan99_enabled"`
	Pan99BaseURL   string `json:"pan99_base_url"`
	Pan99Level     int    `json:"pan99_level"`
	Pan99TimeoutMS int    `json:"pan99_timeout_ms"`
	// AIEnabled controls the MCP endpoint used by AI assistants. Off by default.
	AIEnabled bool `json:"ai_enabled"`
}

// DefaultSettings returns opinionated defaults matching PRD v1.0.
func DefaultSettings() AppSettings {
	return AppSettings{
		VerifyEnabled:        true,
		VerifyTopN:           5,
		HideInvalidByDefault: false,
		ProxyURL:             "",
		AutoSubCheckEnabled:  true,
		ListenIPv6:           false,
		AdminPasswordEnabled: false,
		MaxPanSouConcurrency: 6,
		Pan99Enabled:         true,
		Pan99BaseURL:         "https://api.99pan.cn",
		Pan99Level:           1,
		Pan99TimeoutMS:       18000,
		AIEnabled:            false,
	}
}

// NowISO returns current RFC3339 timestamp in UTC+8 friendly ISO format.
func NowISO() string {
	return time.Now().Format(time.RFC3339)
}
