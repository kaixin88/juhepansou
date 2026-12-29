package catalog

import (
	"strings"
	"testing"
)

func TestDefaultCatalogPolicy(t *testing.T) {
	f := DefaultSources()
	if len(f.Sources) < 10 {
		t.Fatalf("expected at least 10 sources, got %d", len(f.Sources))
	}
	enabled := 0
	for _, s := range f.Sources {
		if s.ID == "99pan" {
			if s.Level != 1 {
				t.Fatalf("99pan must be level 1, got %d", s.Level)
			}
			if !strings.Contains(s.BaseURL, "99pan.cn") {
				t.Fatalf("unexpected 99pan base url: %s", s.BaseURL)
			}
		} else if s.Level != 2 {
			t.Fatalf("source %s must default to level 2, got %d", s.ID, s.Level)
		}
		if s.Enabled {
			enabled++
		}
	}
	if enabled != 10 {
		t.Fatalf("expected 10 default enabled sources (99pan + 9 plugins), got %d", enabled)
	}
	m := DefaultMirrors()
	if len(m.GitHubProxies) < 2 {
		t.Fatalf("expected multiple mirror nodes, got %v", m.GitHubProxies)
	}
	if len(RawFileCandidates(m, "catalog/sources.json")) < 4 {
		t.Fatalf("expected raw candidates from direct + mirrors + jsdelivr")
	}
}

func TestValidateRejectsBadConfig(t *testing.T) {
	if _, err := ParseSources([]byte(`{"schema":1,"sources":[{"id":"x","name":"X","kind":"web","level":1,"base_url":"https://example.com"}]}`)); err == nil {
		t.Fatal("catalog without 99pan must be rejected")
	}
	if _, err := ParseSources([]byte(`{"schema":1,"sources":[{"id":"99pan","name":"99","kind":"pan99_api","level":0,"base_url":"https://api.99pan.cn"}]}`)); err == nil {
		t.Fatal("invalid level must be rejected")
	}
	if _, err := ParseMirrors([]byte(`{"schema":1,"raw_base_url":"ftp://x","release_api_url":"https://api.github.com/x","github_proxies":["https://a/"]}`)); err == nil {
		t.Fatal("invalid raw URL must be rejected")
	}
}

