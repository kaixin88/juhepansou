package config

import (
	"path/filepath"
	"testing"
)

func TestLoadUsesUGOSWritableDirs(t *testing.T) {
	t.Setenv("DATA_DIR", "")
	t.Setenv("CACHE_DIR", "")
	t.Setenv("UGAPP_DATA_DIR", "/volume1/@appdata/com.qidian.pansou")
	t.Setenv("UGAPP_CACHE_DIR", "/volume1/@appcache/com.qidian.pansou")

	cfg := Load()
	if cfg.DataDir != "/volume1/@appdata/com.qidian.pansou" {
		t.Fatalf("DataDir = %q", cfg.DataDir)
	}
	if cfg.CacheDir != "/volume1/@appcache/com.qidian.pansou" {
		t.Fatalf("CacheDir = %q", cfg.CacheDir)
	}
	if cfg.DBPath != filepath.Join("/volume1/@appdata/com.qidian.pansou", "qidian.db") {
		t.Fatalf("DBPath = %q", cfg.DBPath)
	}
}

func TestLoadExplicitDirsWinOverUGOSDefaults(t *testing.T) {
	t.Setenv("UGAPP_DATA_DIR", "/volume1/@appdata/ugos")
	t.Setenv("UGAPP_CACHE_DIR", "/volume1/@appcache/ugos")
	t.Setenv("DATA_DIR", "/srv/qidian/data")
	t.Setenv("CACHE_DIR", "")

	cfg := Load()
	if cfg.DataDir != "/srv/qidian/data" {
		t.Fatalf("DataDir = %q", cfg.DataDir)
	}
	if cfg.CacheDir != filepath.Join("/srv/qidian/data", "cache") {
		t.Fatalf("CacheDir = %q", cfg.CacheDir)
	}
}
