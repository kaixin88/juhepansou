package pansou

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/store"
)

func TestUnifiedFromRawLinksSkipsMagnet(t *testing.T) {
	res, ok := unifiedFromRawLinks("test", "id-1", "两京十五日", "", "两京十五日", 50, []extraRawLink{
		{URL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"},
		{URL: "https://pan.quark.cn/s/abcdef123456", Password: "8888"},
	})
	if !ok {
		t.Fatal("expected valid cloud link")
	}
	if len(res.Links) != 1 || res.Links[0].Platform != "quark" || res.Links[0].Pwd != "8888" {
		t.Fatalf("unexpected links: %+v", res.Links)
	}
}

func TestDecodeJSSingleQuotedString(t *testing.T) {
	decoded, err := decodeJSSingleQuotedJS([]byte(`\u4e24\u4eac\u5341\u4e94\u65e5`))
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != "两京十五日" {
		t.Fatalf("got %q", string(decoded))
	}
}

func TestParseMiosouStreamMergesSnapshots(t *testing.T) {
	stream := "event: snapshot\ndata: {\"merged_by_type\":{\"quark\":[{\"url\":\"https://pan.quark.cn/s/aaa\",\"note\":\"资源A\",\"stream_key\":\"k1\"}]}}\n\n" +
		"event: snapshot\ndata: {\"merged_by_type\":{\"quark\":[{\"url\":\"https://pan.quark.cn/s/aaa\",\"note\":\"资源A更新\",\"stream_key\":\"k1\"}]}}\n\n"
	groups, err := parseMiosouStream(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	items := groups["quark"]
	if len(items) != 1 || items[0].Note != "资源A更新" {
		t.Fatalf("unexpected merged items: %+v", items)
	}
}

func TestStoreSeedsSixNewSourcesAndRemovesTelegramKind(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plugins, err := st.ListPlugins()
	if err != nil {
		t.Fatal(err)
	}
	enabled := 0
	seen := make(map[string]bool)
	for _, p := range plugins {
		if p.Kind == "tg" {
			t.Fatalf("unexpected legacy channel plugin: %+v", p)
		}
		seen[p.ID] = true
		if p.Enabled {
			enabled++
		}
	}
	if enabled != 9 {
		t.Fatalf("expected 9 enabled embedded plugins (plus 99pan = 10 total), got %d", enabled)
	}
	for _, id := range []string{"meitizy", "xiaoyu", "haitunsou", "miosou", "huban", "jutoushe"} {
		if !seen[id] {
			t.Fatalf("missing new source %s", id)
		}
	}
	settings, err := st.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(settings)
	if strings.Contains(string(raw), "tg_channels") {
		t.Fatalf("settings still exposes tg_channels: %s", raw)
	}

	// Simulate upgrading an old database that still has the retired mirror row.
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.UpsertPlugin(model.PluginConfig{ID: "tg_legacy", Name: "旧镜像源", Kind: "tg", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	_ = legacy.Close()
	upgraded, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	list, err := upgraded.ListPlugins()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Kind == "tg" {
			t.Fatalf("legacy plugin was not removed: %+v", p)
		}
	}
}
