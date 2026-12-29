// Package appcatalog synchronises the cloud-published search-source catalog
// (catalog/sources.json) and GitHub mirror list (catalog/mirrors.json).
//
// Behaviour contract:
//   - On the first open of each local day, both JSON files are raced across
//     the built-in GitHub raw/CDN/mirror nodes; the fastest valid reply wins.
//   - The result is cached in SQLite and re-checked only on the first open of
//     the next day (manual refresh bypasses the daily gate).
//   - Any network error, missing JSON or invalid schema falls back to the
//     built-in defaults compiled into the binary, so search never breaks.
//   - User dropdown overrides (enabled / level) are kept unless explicitly reset.
package appcatalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kaixin88/qidianpansou/catalog"
	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/source/pansou"
	"github.com/kaixin88/qidianpansou/internal/store"
)

const (
	keySourcesJSON = "catalog_sources_json"
	keyMirrorsJSON = "catalog_mirrors_json"
	keyStatusJSON  = "catalog_status_json"
	keyOverrides   = "catalog_user_overrides"
	keyCheckDate   = "catalog_last_check_date"
)

// SourceOverride is a user's manual dropdown choice for one source.
type SourceOverride struct {
	Level   *int  `json:"level,omitempty"`
	Enabled *bool `json:"enabled,omitempty"`
}

// Status describes the effective cloud catalog (cloud or built-in default).
type Status struct {
	Source           string   `json:"source"` // cloud | default
	Version          int      `json:"version"`
	UpdatedAt        string   `json:"updated_at,omitempty"`
	CheckedAt        string   `json:"checked_at,omitempty"`
	LastCheckDate    string   `json:"last_check_date,omitempty"`
	CatalogURL       string   `json:"catalog_url,omitempty"`
	Error            string   `json:"error,omitempty"`
	MirrorsUpdatedAt string   `json:"mirrors_updated_at,omitempty"`
	MirrorsSource    string   `json:"mirrors_source,omitempty"`
	MirrorsError     string   `json:"mirrors_error,omitempty"`
	MirrorNodes      []string `json:"mirror_nodes,omitempty"`
	SourceCount      int      `json:"source_count"`
	EnabledCount     int      `json:"enabled_count"`
}

// SourceView is one row for the settings/source dropdown UI.
type SourceView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Level      int    `json:"level"`
	Enabled    bool   `json:"enabled"`
	BaseURL    string `json:"base_url"`
	Priority   int    `json:"priority"`
	Note       string `json:"note,omitempty"`
	Overridden bool   `json:"overridden,omitempty"`
}

// ConfigView is returned by the console catalog API.
type ConfigView struct {
	Status  Status       `json:"status"`
	Sources []SourceView `json:"sources"`
	Levels  []int        `json:"level_options"`
}

// SourceUpdate is one dropdown change submitted by the UI.
type SourceUpdate struct {
	ID      string `json:"id"`
	Level   *int   `json:"level,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// Options injects test hooks; zero values use production defaults.
type Options struct {
	Now   func() time.Time
	Fetch func(ctx context.Context, candidates []string, validate func([]byte) error, timeout time.Duration) ([]byte, string, error)
	// Fixed builds the offline fixed edition: only the embedded 10 enabled
	// sources are applied, no cloud cache is loaded and no network check runs.
	Fixed bool
}

// Manager owns the effective catalog and its persistence.
type Manager struct {
	st       *store.Store
	now      func() time.Time
	fetch    func(ctx context.Context, candidates []string, validate func([]byte) error, timeout time.Duration) ([]byte, string, error)
	onReload func()
	fixed    bool

	mu      sync.RWMutex
	sources catalog.SourcesFile
	mirrors catalog.MirrorsFile
	status  Status

	startOnce sync.Once
	cancel    context.CancelFunc
	doneCh    chan struct{}
}

// New loads cached cloud config from SQLite; invalid/missing caches fall back
// to the embedded defaults immediately without any network wait.
func New(st *store.Store, opts Options) *Manager {
	m := &Manager{
		st:     st,
		now:    opts.Now,
		fetch:  opts.Fetch,
		fixed:  opts.Fixed,
		doneCh: make(chan struct{}),
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.fetch == nil {
		m.fetch = fetchFastest
	}
	m.sources = catalog.DefaultSources()
	m.mirrors = catalog.DefaultMirrors()
	if m.fixed {
		m.status = m.defaultStatus()
		m.refreshStatusCountsLocked()
		if err := m.applyCatalog(m.sources); err != nil {
			log.Printf("[起点聚合网盘搜索] 应用内置搜索源配置失败: %v", err)
		}
		return m
	}
	if raw := st.GetRawSetting(keySourcesJSON); strings.TrimSpace(raw) != "" {
		if f, err := catalog.ParseSources([]byte(raw)); err == nil {
			m.sources = f
		}
	}
	m.mirrors = catalog.DefaultMirrors()
	if raw := st.GetRawSetting(keyMirrorsJSON); strings.TrimSpace(raw) != "" {
		if f, err := catalog.ParseMirrors([]byte(raw)); err == nil {
			m.mirrors = f
		}
	}
	if raw := st.GetRawSetting(keyStatusJSON); strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &m.status)
	}
	if m.status.Source == "" {
		m.status = m.defaultStatus()
	}
	m.refreshStatusCountsLocked()
	return m
}

// SetOnReload registers the runtime engine reload hook invoked after catalog
// changes are applied to SQLite.
func (m *Manager) SetOnReload(fn func()) {
	m.mu.Lock()
	m.onReload = fn
	m.mu.Unlock()
}

// Start kicks off the daily first-open sync in the background.
func (m *Manager) Start() {
	if m.fixed {
		return
	}
	m.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		m.cancel = cancel
		go func() {
			defer close(m.doneCh)
			sctx, scancel := context.WithTimeout(ctx, 25*time.Second)
			defer scancel()
			st, err := m.Sync(sctx, false)
			if err != nil {
				log.Printf("[起点聚合网盘搜索] 云端搜索源配置检测失败，已使用内置默认配置: %v", err)
				return
			}
			if st.CheckedAt != "" {
				log.Printf("[起点聚合网盘搜索] 搜索源配置已就绪（来源=%s，源数量=%d，启用=%d）", st.Source, st.SourceCount, st.EnabledCount)
			}
		}()
	})
}

// Stop cancels any in-flight daily sync; safe to call after Close.
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
}

// Status returns a snapshot of the effective catalog status.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.status
	st.MirrorNodes = append([]string(nil), st.MirrorNodes...)
	return st
}

// Mirrors returns the effectively active mirror configuration.
func (m *Manager) Mirrors() catalog.MirrorsFile {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mirrors
}

func today(now time.Time) string { return now.Format("2006-01-02") }

func (m *Manager) defaultStatus() Status {
	def := m.sources
	m.mu.RLock()
	mir := m.mirrors
	m.mu.RUnlock()
	st := Status{
		Source:           "default",
		Version:          def.Version,
		UpdatedAt:        def.UpdatedAt,
		MirrorsUpdatedAt: mir.UpdatedAt,
		MirrorsSource:    "default",
		MirrorNodes:      append([]string(nil), mir.GitHubProxies...),
		SourceCount:      len(def.Sources),
	}
	for _, s := range def.Sources {
		if s.Enabled {
			st.EnabledCount++
		}
	}
	return st
}

func (m *Manager) refreshStatusCountsLocked() {
	m.status.SourceCount = len(m.sources.Sources)
	m.status.EnabledCount = 0
	for _, s := range m.sources.Sources {
		if s.Enabled {
			m.status.EnabledCount++
		}
	}
	if len(m.status.MirrorNodes) == 0 {
		m.status.MirrorNodes = append([]string(nil), m.mirrors.GitHubProxies...)
	}
}

// Sync performs the remote check. When force=false it is skipped if the
// catalog was already checked today. Failures still return a valid fallback
// Status plus a non-nil error for logging/UI.
func (m *Manager) Sync(ctx context.Context, force bool) (Status, error) {
	if m.fixed {
		return m.Status(), fmt.Errorf("fixed 版本不联网同步搜索源配置")
	}
	now := m.now()
	todayStr := today(now)
	m.mu.RLock()
	lastDate := m.status.LastCheckDate
	baseMirrors := m.mirrors
	m.mu.RUnlock()
	if !force && lastDate == todayStr {
		return m.Status(), nil
	}

	// 1) Refresh mirror list using the embedded bootstrap nodes. Failure here is
	// non-fatal: source fetch still proceeds with the embedded/default mirrors.
	defaultMirrors := catalog.DefaultMirrors()
	bootCandidates := catalog.RawFileCandidates(defaultMirrors, "catalog/mirrors.json")
	newMirrors := baseMirrors
	mirrorsSource := "cloud"
	mirrorsErrMsg := ""
	mirrorsUpdatedAt := ""
	mirrorsRaw, _, mirrorsErr := m.fetch(ctx, bootCandidates, func(b []byte) error {
		_, err := catalog.ParseMirrors(b)
		return err
	}, requestTimeout(defaultMirrors))
	if mirrorsErr == nil {
		if parsed, err := catalog.ParseMirrors(mirrorsRaw); err == nil {
			newMirrors = parsed
			mirrorsUpdatedAt = parsed.UpdatedAt
		} else {
			mirrorsSource = "default"
			mirrorsErrMsg = err.Error()
			newMirrors = defaultMirrors
		}
	} else {
		mirrorsSource = "default"
		mirrorsErrMsg = mirrorsErr.Error()
		newMirrors = defaultMirrors
	}

	// 2) Refresh source catalog through the effective mirror node race.
	catCandidates := catalog.RawFileCandidates(newMirrors, "catalog/sources.json")
	catRaw, catURL, catErr := m.fetch(ctx, catCandidates, func(b []byte) error {
		_, err := catalog.ParseSources(b)
		return err
	}, requestTimeout(newMirrors))

	var newSources catalog.SourcesFile
	catSource := "cloud"
	catErrMsg := ""
	if catErr == nil {
		parsed, err := catalog.ParseSources(catRaw)
		if err == nil {
			newSources = parsed
		} else {
			catErr = err
		}
	}
	if catErr != nil {
		// Any failure (offline, timeout, missing/invalid JSON) must leave the
		// app on embedded defaults instead of a broken or stale configuration.
		newSources = catalog.DefaultSources()
		catSource = "default"
		catErrMsg = catErr.Error()
		catURL = ""
	}

	// 3) Persist & swap atomically under lock.
	m.mu.Lock()
	m.mirrors = newMirrors
	m.sources = newSources
	checkedAt := now.Format(time.RFC3339)
	status := Status{
		Source:           catSource,
		Version:          newSources.Version,
		UpdatedAt:        newSources.UpdatedAt,
		CheckedAt:        checkedAt,
		LastCheckDate:    todayStr,
		CatalogURL:       catURL,
		Error:            catErrMsg,
		MirrorsUpdatedAt: mirrorsUpdatedAt,
		MirrorsSource:    mirrorsSource,
		MirrorsError:     mirrorsErrMsg,
		MirrorNodes:      append([]string(nil), newMirrors.GitHubProxies...),
		SourceCount:      len(newSources.Sources),
	}
	for _, s := range newSources.Sources {
		if s.Enabled {
			status.EnabledCount++
		}
	}
	m.status = status
	m.mu.Unlock()

	if mirrorsErr == nil {
		_ = m.st.SetRawSetting(keyMirrorsJSON, string(mirrorsRaw))
	} else {
		_ = m.st.SetRawSetting(keyMirrorsJSON, "")
	}
	_ = m.st.SetRawSetting(keyCheckDate, todayStr)
	if catSource == "cloud" {
		_ = m.st.SetRawSetting(keySourcesJSON, string(catRaw))
	} else {
		_ = m.st.SetRawSetting(keySourcesJSON, "")
	}
	if b, err := json.Marshal(status); err == nil {
		_ = m.st.SetRawSetting(keyStatusJSON, string(b))
	}

	// Apply to DB. Even on failure we apply built-in defaults (user overrides
	// remain untouched) so no stale remote source URL survives.
	if err := m.applyCatalog(newSources); err != nil {
		log.Printf("[起点聚合网盘搜索] 应用云端搜索源配置失败: %v", err)
	}
	m.reload()

	if catErr != nil {
		if mirrorsErr != nil {
			return m.Status(), fmt.Errorf("搜索源配置与镜像配置均获取失败: 搜索源=%v；镜像=%v", catErr, mirrorsErr)
		}
		return m.Status(), fmt.Errorf("搜索源配置获取失败，已回退内置默认: %w", catErr)
	}
	return m.Status(), nil
}

func requestTimeout(m catalog.MirrorsFile) time.Duration {
	ms := m.TimeoutMS
	if ms <= 0 {
		ms = 7000
	}
	return time.Duration(ms) * time.Millisecond
}

func (m *Manager) reload() {
	m.mu.RLock()
	fn := m.onReload
	m.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) overrides() map[string]SourceOverride {
	out := map[string]SourceOverride{}
	raw := m.st.GetRawSetting(keyOverrides)
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		out = map[string]SourceOverride{}
	}
	return out
}

func (m *Manager) saveOverrides(ov map[string]SourceOverride) error {
	if len(ov) == 0 {
		return m.st.SetRawSetting(keyOverrides, "")
	}
	b, err := json.Marshal(ov)
	if err != nil {
		return err
	}
	return m.st.SetRawSetting(keyOverrides, string(b))
}

// applyCatalog writes catalog defaults to SQLite while honouring manual user
// overrides for level/enabled. Called on cloud sync success, fallback, and reset.
func (m *Manager) applyCatalog(cat catalog.SourcesFile) error {
	ov := map[string]SourceOverride{}
	if !m.fixed {
		ov = m.overrides()
	}
	settings, err := m.st.GetSettings()
	if err != nil {
		return err
	}
	plugins, err := m.st.ListPlugins()
	if err != nil {
		return err
	}
	pmap := make(map[string]model.PluginConfig, len(plugins))
	for _, p := range plugins {
		pmap[p.ID] = p
	}
	for _, spec := range cat.Sources {
		enabled := spec.Enabled
		level := spec.Level
		if o, ok := ov[spec.ID]; ok {
			if o.Enabled != nil {
				enabled = *o.Enabled
			}
			if o.Level != nil && *o.Level >= 1 && *o.Level <= catalog.MaxLevel {
				level = *o.Level
			}
		}
		if spec.Kind == "pan99_api" {
			settings.Pan99BaseURL = spec.BaseURL
			settings.Pan99Enabled = enabled
			settings.Pan99Level = level
			continue
		}
		if !pansou.IsKnownPluginID(spec.ID) {
			log.Printf("[起点聚合网盘搜索] 忽略当前版本不支持的云端搜索源: %s", spec.ID)
			continue
		}
		p := pmap[spec.ID]
		p.ID = spec.ID
		p.Name = spec.Name
		p.Kind = spec.Kind
		p.BaseURL = spec.BaseURL
		if spec.Priority > 0 {
			p.Priority = spec.Priority
		} else if p.Priority == 0 {
			p.Priority = 50
		}
		p.Note = spec.Note
		p.NeedProxy = spec.NeedProxy
		p.Enabled = enabled
		p.Level = level
		if err := m.st.UpsertPlugin(p); err != nil {
			return err
		}
	}
	if err := m.st.SaveSettings(settings); err != nil {
		return err
	}
	return nil
}

// Views returns the combined 99pan + PanSou plugin rows ordered by level.
func (m *Manager) Views() ConfigView {
	ov := m.overrides()
	settings, _ := m.st.GetSettings()
	plugins, _ := m.st.ListPlugins()
	sources := make([]SourceView, 0, len(plugins)+1)
	panLevel := settings.Pan99Level
	if panLevel < 1 {
		panLevel = 1
	}
	_, panOverridden := ov["99pan"]
	sources = append(sources, SourceView{
		ID:         "99pan",
		Name:       "99盘搜索",
		Kind:       "pan99_api",
		Level:      panLevel,
		Enabled:    settings.Pan99Enabled,
		BaseURL:    settings.Pan99BaseURL,
		Priority:   100,
		Note:       "一级搜索源（99pan.cn），默认最高优先级",
		Overridden: panOverridden,
	})
	for _, p := range plugins {
		if p.Kind == "pan99_api" {
			continue
		}
		_, overridden := ov[p.ID]
		sources = append(sources, SourceView{
			ID:         p.ID,
			Name:       p.Name,
			Kind:       p.Kind,
			Level:      p.Level,
			Enabled:    p.Enabled,
			BaseURL:    p.BaseURL,
			Priority:   p.Priority,
			Note:       p.Note,
			Overridden: overridden,
		})
	}
	sort.SliceStable(sources, func(i, j int) bool {
		if sources[i].Level != sources[j].Level {
			return sources[i].Level < sources[j].Level
		}
		if sources[i].ID == "99pan" || sources[j].ID == "99pan" {
			return sources[i].ID == "99pan"
		}
		if sources[i].Priority != sources[j].Priority {
			return sources[i].Priority > sources[j].Priority
		}
		return sources[i].ID < sources[j].ID
	})
	return ConfigView{
		Status:  m.Status(),
		Sources: sources,
		Levels:  []int{1, 2, 3, 4, 5},
	}
}

// UpdateSources applies one or more dropdown changes immediately and remembers
// them as user overrides so later cloud syncs will not revert them.
func (m *Manager) UpdateSources(updates []SourceUpdate) (ConfigView, error) {
	if m.fixed {
		return m.Views(), fmt.Errorf("fixed 版本不支持修改搜索源配置")
	}
	if len(updates) == 0 {
		return m.Views(), fmt.Errorf("没有需要保存的搜索源配置")
	}
	ov := m.overrides()
	settings, err := m.st.GetSettings()
	if err != nil {
		return m.Views(), err
	}
	plugins, err := m.st.ListPlugins()
	if err != nil {
		return m.Views(), err
	}
	pmap := make(map[string]model.PluginConfig, len(plugins))
	for _, p := range plugins {
		pmap[p.ID] = p
	}
	for _, u := range updates {
		if u.ID == "" {
			return m.Views(), fmt.Errorf("搜索源 id 不能为空")
		}
		if u.Level != nil && (*u.Level < 1 || *u.Level > catalog.MaxLevel) {
			return m.Views(), fmt.Errorf("搜索源 %s 的等级需在 1-%d 之间", u.ID, catalog.MaxLevel)
		}
		cur := ov[u.ID]
		if u.Level != nil {
			lv := *u.Level
			cur.Level = &lv
		}
		if u.Enabled != nil {
			en := *u.Enabled
			cur.Enabled = &en
		}
		ov[u.ID] = cur
		if u.ID == "99pan" {
			if u.Level != nil {
				settings.Pan99Level = *u.Level
			}
			if u.Enabled != nil {
				settings.Pan99Enabled = *u.Enabled
			}
			continue
		}
		p, ok := pmap[u.ID]
		if !ok {
			return m.Views(), fmt.Errorf("未知搜索源: %s", u.ID)
		}
		if u.Level != nil {
			p.Level = *u.Level
		}
		if u.Enabled != nil {
			p.Enabled = *u.Enabled
		}
		pmap[u.ID] = p
	}
	if err := m.st.SaveSettings(settings); err != nil {
		return m.Views(), err
	}
	for _, u := range updates {
		if u.ID == "99pan" {
			continue
		}
		if p, ok := pmap[u.ID]; ok {
			if err := m.st.UpsertPlugin(p); err != nil {
				return m.Views(), err
			}
		}
	}
	if err := m.saveOverrides(ov); err != nil {
		return m.Views(), err
	}
	m.reload()
	return m.Views(), nil
}

// ResetOverrides clears all manual dropdown overrides and re-applies the
// effective (cloud or built-in default) catalog.
func (m *Manager) ResetOverrides() (ConfigView, error) {
	if m.fixed {
		return m.Views(), fmt.Errorf("fixed 版本不支持修改搜索源配置")
	}
	if err := m.st.SetRawSetting(keyOverrides, ""); err != nil {
		return m.Views(), err
	}
	m.mu.RLock()
	cat := m.sources
	m.mu.RUnlock()
	if err := m.applyCatalog(cat); err != nil {
		return m.Views(), err
	}
	m.reload()
	return m.Views(), nil
}

type fetchResult struct {
	body []byte
	url  string
	err  error
}

// fetchFastest races all candidate URLs concurrently and returns the first
// response that parses/validates successfully; slow or failing nodes are
// discarded. Whichever node replies first with valid JSON is effectively the
// fastest usable mirror for this check.
func fetchFastest(ctx context.Context, candidates []string, validate func([]byte) error, timeout time.Duration) ([]byte, string, error) {
	if len(candidates) == 0 {
		return nil, "", fmt.Errorf("没有可用的候选地址")
	}
	if timeout <= 0 {
		timeout = 7 * time.Second
	}
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan fetchResult, len(candidates))
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:               nil, // domestic mirrors/direct are fastest without env proxy
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 4 * time.Second,
		},
	}
	for _, u := range candidates {
		go func(target string) {
			req, err := http.NewRequestWithContext(rctx, http.MethodGet, target, nil)
			if err != nil {
				ch <- fetchResult{url: target, err: err}
				return
			}
			req.Header.Set("User-Agent", "qidianpansou-catalog/1.0")
			req.Header.Set("Accept", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				ch <- fetchResult{url: target, err: err}
				return
			}
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			_ = resp.Body.Close()
			if readErr != nil {
				ch <- fetchResult{url: target, err: readErr}
				return
			}
			if resp.StatusCode != http.StatusOK {
				ch <- fetchResult{url: target, err: fmt.Errorf("HTTP %d", resp.StatusCode)}
				return
			}
			if err := validate(body); err != nil {
				ch <- fetchResult{url: target, err: err}
				return
			}
			ch <- fetchResult{body: body, url: target}
		}(u)
	}
	var errs []string
	for i := 0; i < len(candidates); i++ {
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case r := <-ch:
			if r.err == nil {
				return r.body, r.url, nil
			}
			if len(errs) < 3 {
				errs = append(errs, fmt.Sprintf("%s: %v", r.url, r.err))
			}
		}
	}
	return nil, "", fmt.Errorf("全部 %d 个节点均失败（%s）", len(candidates), strings.Join(errs, "；"))
}
