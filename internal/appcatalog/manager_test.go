package appcatalog

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kaixin88/qidianpansou/catalog"
	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/store"
)

func newTestManager(t *testing.T, now *time.Time, fetch func(context.Context, []string, func([]byte) error, time.Duration) ([]byte, string, error)) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := New(st, Options{
		Now:   func() time.Time { return *now },
		Fetch: fetch,
	})
	return m, st
}

func TestSyncFailureFallsBackToDefaults(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.Local)
	m, st := newTestManager(t, &now, func(context.Context, []string, func([]byte) error, time.Duration) ([]byte, string, error) {
		return nil, "", errors.New("network down")
	})
	stt, err := m.Sync(context.Background(), false)
	if err == nil {
		t.Fatal("expected error on fetch failure")
	}
	if stt.Source != "default" || stt.EnabledCount != 10 || stt.Error == "" {
		t.Fatalf("unexpected fallback status: %+v", stt)
	}
	settings, _ := st.GetSettings()
	if settings.Pan99Level != 1 || settings.Pan99Enabled != true {
		t.Fatalf("99pan should stay enabled level 1: %+v", settings)
	}
	plugins, _ := st.ListPlugins()
	for _, p := range plugins {
		if p.Level != 2 {
			t.Fatalf("plugin %s should default to level 2, got %d", p.ID, p.Level)
		}
	}
	if st.GetRawSetting(keySourcesJSON) != "" {
		t.Fatal("failed sync must not keep stale remote sources JSON")
	}
}

func TestDailyGate(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.Local)
	calls := 0
	m, _ := newTestManager(t, &now, func(ctx context.Context, candidates []string, validate func([]byte) error, timeout time.Duration) ([]byte, string, error) {
		calls++
		if len(candidates) > 0 && strings.Contains(candidates[0], "mirrors.json") {
			return catalog.DefaultMirrorsJSON(), candidates[0], nil
		}
		return catalog.DefaultSourcesJSON(), candidates[0], nil
	})
	if _, err := m.Sync(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("first sync should fetch mirrors + sources once, calls=%d", calls)
	}
	// Same day: no network call.
	if _, err := m.Sync(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("same-day sync must be skipped, calls=%d", calls)
	}
	// Manual force bypasses daily gate.
	if _, err := m.Sync(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("force sync should fetch again, calls=%d", calls)
	}
	// Next day: automatic sync runs again.
	now = now.AddDate(0, 0, 1)
	if _, err := m.Sync(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if calls != 6 {
		t.Fatalf("next-day sync should fetch again, calls=%d", calls)
	}
}

func TestCloudCatalogApplyAndOverrides(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.Local)
	cloudJSON := []byte(`{
	  "schema": 1, "version": 7, "updated_at": "2026-12-30",
	  "sources": [
	    {"id":"99pan","name":"99盘搜索","kind":"pan99_api","level":1,"enabled":true,"base_url":"https://api.99pan.cn"},
	    {"id":"pansou_public","name":"PanSou 公共聚合源","kind":"external_api","level":1,"enabled":true,"base_url":"https://pan.example.com","priority":70},
	    {"id":"unknown_cloud_source","name":"未知源","kind":"web","level":2,"enabled":true,"base_url":"https://unknown.example.com"}
	  ]
	}`)
	m, st := newTestManager(t, &now, func(ctx context.Context, candidates []string, validate func([]byte) error, timeout time.Duration) ([]byte, string, error) {
		if strings.Contains(candidates[0], "mirrors.json") {
			return catalog.DefaultMirrorsJSON(), candidates[0], nil
		}
		if err := validate(cloudJSON); err != nil {
			return nil, "", err
		}
		return cloudJSON, candidates[0], nil
	})
	stt, err := m.Sync(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if stt.Source != "cloud" || stt.Version != 7 {
		t.Fatalf("expected cloud catalog version 7, got %+v", stt)
	}
	plugins, _ := st.ListPlugins()
	var ps modelPlugin
	for _, p := range plugins {
		if p.ID == "pansou_public" {
			ps.Level = p.Level
			ps.BaseURL = p.BaseURL
			ps.Enabled = p.Enabled
		}
		if p.ID == "unknown_cloud_source" {
			t.Fatal("unknown cloud source must be ignored")
		}
	}
	if ps.Level != 1 || ps.BaseURL != "https://pan.example.com" || !ps.Enabled {
		t.Fatalf("cloud catalog changes not applied: %+v", ps)
	}
	// User dropdown override to level 2 must survive the next cloud sync.
	lv := 2
	if _, err := m.UpdateSources([]SourceUpdate{{ID: "pansou_public", Level: &lv}}); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 1)
	if _, err := m.Sync(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	for _, p := range mustPlugins(t, st) {
		if p.ID == "pansou_public" && p.Level != 2 {
			t.Fatalf("manual override lost after cloud sync: level=%d", p.Level)
		}
	}
	// Reset restores cloud defaults.
	if _, err := m.ResetOverrides(); err != nil {
		t.Fatal(err)
	}
	for _, p := range mustPlugins(t, st) {
		if p.ID == "pansou_public" && p.Level != 1 {
			t.Fatalf("reset should restore cloud level 1, got %d", p.Level)
		}
	}
}

func TestInvalidCloudJSONFallsBack(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.Local)
	m, _ := newTestManager(t, &now, func(ctx context.Context, candidates []string, validate func([]byte) error, timeout time.Duration) ([]byte, string, error) {
		if strings.Contains(candidates[0], "mirrors.json") {
			return catalog.DefaultMirrorsJSON(), candidates[0], nil
		}
		bad := []byte(`{"schema":1,"sources":[]}`)
		return nil, "", errors.New("invalid catalog: " + validate(bad).Error())
	})
	st, err := m.Sync(context.Background(), true)
	if err == nil {
		t.Fatal("expected error for invalid catalog")
	}
	if st.Source != "default" || st.SourceCount < 10 {
		t.Fatalf("invalid catalog should fall back to defaults: %+v", st)
	}
}

type modelPlugin struct {
	Level   int
	BaseURL string
	Enabled bool
}

func mustPlugins(t *testing.T, st *store.Store) []model.PluginConfig {
	t.Helper()
	ps, err := st.ListPlugins()
	if err != nil {
		t.Fatal(err)
	}
	return ps
}
func TestFixedManagerUsesEmbeddedDefaultsWithoutNetwork(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.Local)
	calls := 0
	fetch := func(context.Context, []string, func([]byte) error, time.Duration) ([]byte, string, error) {
		calls++
		return nil, "", errors.New("network must not be used by fixed edition")
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "fixed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// Simulate a user override and cached cloud data left by another edition.
	level := 4
	if err := st.SetRawSetting(keyOverrides, `{"99pan":{"level":4},"pansou_public":{"enabled":false}}`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRawSetting(keySourcesJSON, `{"schema":1,"version":99,"sources":[{"id":"99pan","name":"99盘搜索","kind":"pan99_api","level":1,"enabled":true,"base_url":"https://cloud.example.com"}]}`); err != nil {
		t.Fatal(err)
	}
	settings, _ := st.GetSettings()
	settings.Pan99Level = level
	settings.Pan99BaseURL = "https://cloud.example.com"
	settings.Pan99Enabled = false
	if err := st.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertPlugin(model.PluginConfig{ID: "pansou_public", Name: "x", Kind: "external_api", Enabled: false, Priority: 70, Level: 5, BaseURL: "https://cloud.example.com"}); err != nil {
		t.Fatal(err)
	}
	m := New(st, Options{Fixed: true, Now: func() time.Time { return *&now }, Fetch: fetch})
	m.Start()
	m.Sync(context.Background(), true)
	if calls != 0 {
		t.Fatalf("fixed manager must not call network fetch, calls=%d", calls)
	}
	stt := m.Status()
	if stt.Source != "default" || stt.SourceCount != 14 || stt.EnabledCount != 10 || stt.Error != "" {
		t.Fatalf("unexpected fixed status: %+v", stt)
	}
	settings, _ = st.GetSettings()
	if settings.Pan99Level != 1 || !settings.Pan99Enabled || settings.Pan99BaseURL != "https://api.99pan.cn" {
		t.Fatalf("fixed edition must reset 99pan to embedded defaults: %+v", settings)
	}
	plugins, _ := st.ListPlugins()
	for _, p := range plugins {
		if p.BaseURL == "https://cloud.example.com" || p.Level != 2 && p.ID != "99pan" {
			t.Fatalf("fixed edition must reset plugin %s to embedded defaults: %+v", p.ID, p)
		}
	}
	if _, err := m.UpdateSources([]SourceUpdate{{ID: "99pan", Level: &level}}); err == nil {
		t.Fatal("fixed edition must reject source modification")
	}
}
