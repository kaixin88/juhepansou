package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaixin88/qidianpansou/catalog"
	"github.com/kaixin88/qidianpansou/internal/store"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.2.0", "1.1.0", 1},
		{"1.2.0", "1.2.0", 0},
		{"1.2.0.0", "1.2.0", 0},
		{"1.2.1", "1.2.0", 1},
		{"1.10.0", "1.9.9", 1},
		{"1.2.0-beta.1", "1.2.0", -1},
		{"1.2.0-beta.2", "1.2.0-beta.1", 1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Fatalf("CompareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSelectAssetByEdition(t *testing.T) {
	rel := Release{Assets: []Asset{
		{Name: "qidianpansou.exe"},
		{Name: "qidianpansou-386.exe"},
		{Name: "qidianpansou-desktop-macos-universal.zip"},
		{Name: "qidianpansou-linux-amd64"},
		{Name: "qidianpansou-linux-arm64"},
	}}
	if a := selectAsset(rel, "windows", "amd64"); a == nil || a.Name != "qidianpansou.exe" {
		t.Fatalf("windows asset mismatch: %+v", a)
	}
	if a := selectAsset(rel, "windows", "386"); a == nil || a.Name != "qidianpansou-386.exe" {
		t.Fatalf("windows 386 asset mismatch: %+v", a)
	}
	if a := selectAsset(rel, "macos", "arm64"); a == nil || a.Name != "qidianpansou-desktop-macos-universal.zip" {
		t.Fatalf("macos asset mismatch: %+v", a)
	}
	if a := selectAsset(rel, "docker", "arm64"); a == nil || a.Name != "qidianpansou-linux-arm64" {
		t.Fatalf("docker arm64 asset mismatch: %+v", a)
	}
	if a := selectAsset(rel, "linux", "amd64"); a == nil || a.Name != "qidianpansou-linux-amd64" {
		t.Fatalf("linux amd64 asset mismatch: %+v", a)
	}
	if a := selectAsset(rel, "fnos", "arm64"); a != nil {
		t.Fatalf("fnos should not select an asset: %+v", a)
	}
}

func TestFnosEditionDisablesUpdater(t *testing.T) {
	svc := New(Options{Edition: "fnos", Disabled: true, CurrentVersion: "1.1.0", StagedUpdate: true})
	st := svc.Status()
	if st.Supported || st.AutoUpdate {
		t.Fatalf("fnos should not support in-app updates: %+v", st)
	}
	if st.UpgradeHint == "" {
		t.Fatal("fnos should expose an upgrade hint")
	}
	if _, err := svc.Check(context.Background()); err == nil {
		t.Fatal("Check should fail on fnos")
	}
	if _, err := svc.Apply(context.Background()); err == nil {
		t.Fatal("Apply should fail on fnos")
	}
}

func TestUGOSEditionUsesStoreUpdates(t *testing.T) {
	svc := New(Options{Edition: "ugos", Disabled: true, CurrentVersion: "1.3.2", StagedUpdate: true})
	st := svc.Status()
	if st.Edition != "ugos" {
		t.Fatalf("Edition = %q, want ugos", st.Edition)
	}
	if st.Supported || st.AutoUpdate {
		t.Fatalf("ugos should not support in-app updates: %+v", st)
	}
	if _, err := svc.Check(context.Background()); err == nil {
		t.Fatal("Check should fail on ugos")
	}
}

func TestOldDockerWithoutStagedUpdateNeedsManualHint(t *testing.T) {
	svc := New(Options{Edition: "docker", CurrentVersion: "1.1.0", StagedUpdate: false})
	st := svc.Status()
	if !st.Supported || st.AutoUpdate {
		t.Fatalf("old docker should support check but not auto update: %+v", st)
	}
	if !strings.Contains(st.UpgradeHint, "docker compose pull") {
		t.Fatalf("missing docker upgrade hint: %q", st.UpgradeHint)
	}
	svc2 := New(Options{Edition: "docker", CurrentVersion: "1.1.0", StagedUpdate: true})
	if !svc2.Status().AutoUpdate {
		t.Fatal("new docker with staged update should support auto update")
	}
}

type fakeReleaseServer struct {
	srv      *httptest.Server
	calls    atomic.Int32
	fail     atomic.Bool
	release  map[string]any
}

func newFakeReleaseServer(t *testing.T) *fakeReleaseServer {
	t.Helper()
	f := &fakeReleaseServer{release: map[string]any{
		"tag_name": "v1.2.0",
		"name":     "v1.2.0",
		"html_url": "https://github.com/kaixin88/qidianpansou/releases/tag/v1.2.0",
		"body":     "test release",
		"assets": []map[string]any{
			{"name": "qidianpansou.exe", "size": 10, "digest": "", "browser_download_url": "https://example.invalid/qidianpansou.exe"},
		},
	}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if f.fail.Load() {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f.release)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeReleaseServer) mirrors() catalog.MirrorsFile {
	return catalog.MirrorsFile{
		RawBaseURL:    f.srv.URL + "/raw/",
		ReleaseAPIURL: f.srv.URL + "/releases/latest",
		GitHubProxies: []string{f.srv.URL + "/proxy/"},
	}
}

func TestCheckIfDueDailyGate(t *testing.T) {
	f := newFakeReleaseServer(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.Local)
	svc := New(Options{
		Store:          st,
		DataDir:        t.TempDir(),
		Edition:        "windows",
		CurrentVersion: "1.1.0",
		Mirrors:        f.mirrors,
		Now:            func() time.Time { return now },
	})
	got, err := svc.CheckIfDue(context.Background())
	if err != nil {
		t.Fatalf("first CheckIfDue failed: %v", err)
	}
	if !got.HasUpdate || got.LatestVersion != "1.2.0" || !got.AutoUpdate {
		t.Fatalf("unexpected status after check: %+v", got)
	}
	firstCalls := f.calls.Load()
	if firstCalls == 0 {
		t.Fatal("expected network call on first check")
	}
	// Same calendar day: must not hit the network again.
	now = now.Add(2 * time.Hour)
	if _, err := svc.CheckIfDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != firstCalls {
		t.Fatalf("CheckIfDue should be gated within the same day, calls=%d want %d", f.calls.Load(), firstCalls)
	}
	// Next day: runs one fresh check.
	now = now.Add(24 * time.Hour)
	if _, err := svc.CheckIfDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() <= firstCalls {
		t.Fatal("CheckIfDue should run on a new calendar day")
	}
	// Manual Check bypasses the daily gate.
	before := f.calls.Load()
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() <= before {
		t.Fatal("manual Check should bypass the daily gate")
	}
}

func TestCheckFailureKeepsStatusAndRecordsError(t *testing.T) {
	f := newFakeReleaseServer(t)
	f.fail.Store(true)
	svc := New(Options{
		DataDir:        t.TempDir(),
		Edition:        "linux",
		StagedUpdate:   true,
		CurrentVersion: "1.1.0",
		Mirrors:        f.mirrors,
	})
	if _, err := svc.Check(context.Background()); err == nil {
		t.Fatal("expected error when all mirrors fail")
	}
	st := svc.Status()
	if st.Error == "" {
		t.Fatal("expected error persisted in status")
	}
	if st.HasUpdate {
		t.Fatal("failed check must not report an update")
	}
}

func TestDownloadAssetVerifiesSHA256AndUsesMirror(t *testing.T) {
	payload := []byte("fake-binary-payload-0123456789")
	sum := sha256.Sum256(payload)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	var hitDirect atomic.Int32
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The proxy URL path is /proxy/<original absolute URL>; serve the asset for any path.
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer fast.Close()
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitDirect.Add(1)
		http.Error(w, "should not be used", http.StatusBadGateway)
	}))
	defer dead.Close()

	asset := Asset{Name: "qidianpansou-linux-amd64", Size: int64(len(payload)), Digest: digest, BrowserDownloadURL: dead.URL + "/download"}
	mirrors := catalog.MirrorsFile{GitHubProxies: []string{fast.URL + "/proxy/"}}
	destDir := t.TempDir()
	path, mirror, err := downloadAsset(context.Background(), asset, mirrors, destDir)
	if err != nil {
		t.Fatalf("downloadAsset failed: %v", err)
	}
	if !strings.HasPrefix(mirror, fast.URL+"/proxy/") {
		t.Fatalf("expected fast proxy mirror, got %q", mirror)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded content mismatch: %v", err)
	}

	// Both direct and proxy serve payload; a tampered digest must fail verification.
	directAsset := Asset{Name: "qidianpansou-linux-amd64", Size: int64(len(payload)), Digest: "sha256:" + strings.Repeat("0", 64), BrowserDownloadURL: fast.URL + "/download"}
	directMirrors := catalog.MirrorsFile{GitHubProxies: []string{fast.URL + "/proxy/"}}
	if _, _, err := downloadAsset(context.Background(), directAsset, directMirrors, t.TempDir()); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("expected SHA256 failure, got %v", err)
	}
	// Wrong size must fail.
	badSize := directAsset
	badSize.Digest = digest
	badSize.Size = int64(len(payload) + 3)
	if _, _, err := downloadAsset(context.Background(), badSize, directMirrors, t.TempDir()); err == nil {
		t.Fatal("expected size mismatch error")
	}
}