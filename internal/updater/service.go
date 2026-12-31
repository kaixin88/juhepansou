package updater

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/kaixin88/qidianpansou/catalog"
	"github.com/kaixin88/qidianpansou/internal/store"
)

const (
	keyStatusJSON  = "update_status_json"
	keyReleaseJSON = "update_release_json"
	repoSlug       = "kaixin88/qidianpansou"
)

// Release mirrors the GitHub Releases API response fields we need.
type Release struct {
	TagName     string  `json:"tag_name"`
	Name        string  `json:"name"`
	HTMLURL     string  `json:"html_url"`
	Body        string  `json:"body"`
	PublishedAt string  `json:"published_at"`
	Assets      []Asset `json:"assets"`
}

// Asset is one downloadable file attached to a GitHub Release.
type Asset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Status is the cached update-check state and the response of the update API.
type Status struct {
	Supported      bool         `json:"supported"`
	Edition        string       `json:"edition"`
	CurrentVersion string       `json:"current_version"`
	LatestVersion  string       `json:"latest_version,omitempty"`
	HasUpdate      bool         `json:"has_update"`
	ReleaseURL     string       `json:"release_url,omitempty"`
	ReleaseName    string       `json:"release_name,omitempty"`
	PublishedAt    string       `json:"published_at,omitempty"`
	Notes          string       `json:"notes,omitempty"`
	AssetName      string       `json:"asset_name,omitempty"`
	AssetSize      int64        `json:"asset_size,omitempty"`
	AutoUpdate     bool         `json:"auto_update"`
	UpgradeHint    string       `json:"upgrade_hint,omitempty"`
	CheckedAt      string       `json:"checked_at,omitempty"`
	CheckedDate    string       `json:"checked_date,omitempty"`
	Error          string       `json:"error,omitempty"`
	LastApply      *ApplyResult `json:"last_apply,omitempty"`
}

// ApplyResult describes a completed download/install step.
type ApplyResult struct {
	Applied    bool   `json:"applied"`
	Restarting bool   `json:"restarting"`
	Version    string `json:"version"`
	Asset      string `json:"asset"`
	Mirror     string `json:"mirror,omitempty"`
	Message    string `json:"message,omitempty"`
}

// Options configures a Service. Zero values pick sensible production defaults.
type Options struct {
	Store          *store.Store
	DataDir        string
	Edition        string // windows | macos | linux | docker | fnos (empty = runtime.GOOS)
	CurrentVersion string
	Disabled       bool // fnOS: update/upgrade is managed by the fnOS app center
	StagedUpdate   bool // Docker or systemd wrapper can launch <DataDir>/bin binary
	Mirrors        func() catalog.MirrorsFile
	Now            func() time.Time
	RestartDelay   time.Duration
	Restart        func()
}

// Service checks GitHub Releases via mirror racing and applies updates.
type Service struct {
	st             *store.Store
	dataDir        string
	edition        string
	currentVersion string
	disabled       bool
	stagedUpdate   bool
	mirrorsFn      func() catalog.MirrorsFile
	now            func() time.Time
	restartDelay   time.Duration

	mu        sync.RWMutex
	status    Status
	release   Release
	hasRel    bool
	restartFn func()

	checkMu sync.Mutex
	applyMu sync.Mutex
}

// New constructs the update service and loads any cached check result.
func New(opts Options) *Service {
	s := &Service{
		st:             opts.Store,
		dataDir:        opts.DataDir,
		edition:        normalizeEdition(opts.Edition),
		currentVersion: strings.TrimPrefix(strings.TrimSpace(opts.CurrentVersion), "v"),
		disabled:       opts.Disabled,
		stagedUpdate:   opts.StagedUpdate,
		mirrorsFn:      opts.Mirrors,
		now:            opts.Now,
		restartDelay:   opts.RestartDelay,
		restartFn:      opts.Restart,
	}
	if s.edition == "" {
		s.edition = normalizeEdition(runtime.GOOS)
	}
	if opts.Disabled && s.edition != "ugos" {
		s.edition = "fnos"
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.restartDelay <= 0 {
		s.restartDelay = 1200 * time.Millisecond
	}
	if s.mirrorsFn == nil {
		def := catalog.DefaultMirrors()
		s.mirrorsFn = func() catalog.MirrorsFile { return def }
	}
	if s.currentVersion == "" {
		s.currentVersion = "0.0.0"
	}
	if s.st != nil {
		if raw := s.st.GetRawSetting(keyStatusJSON); strings.TrimSpace(raw) != "" {
			_ = json.Unmarshal([]byte(raw), &s.status)
		}
		if raw := s.st.GetRawSetting(keyReleaseJSON); strings.TrimSpace(raw) != "" {
			if err := json.Unmarshal([]byte(raw), &s.release); err == nil && s.release.TagName != "" {
				s.hasRel = true
			}
		}
	}
	s.applyRuntimeFields()
	return s
}

func normalizeEdition(e string) string {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "windows", "win":
		return "windows"
	case "macos", "darwin", "mac":
		return "macos"
	case "linux":
		return "linux"
	case "docker":
		return "docker"
	case "fnos", "fnos-arm64":
		return "fnos"
	case "ugos", "ugos-arm64":
		return "ugos"
	default:
		return strings.ToLower(strings.TrimSpace(e))
	}
}

func (s *Service) supported() bool {
	return !s.disabled && s.edition != "fnos"
}

func (s *Service) canAutoUpdate() bool {
	if !s.supported() {
		return false
	}
	switch s.edition {
	case "windows", "macos":
		return true
	case "linux", "docker":
		return s.stagedUpdate
	default:
		return false
	}
}

func (s *Service) upgradeHint() string {
	if !s.supported() {
		if s.edition == "ugos" {
			return "UGOS 应用由应用中心统一更新，当前版本不支持应用内升级检测。"
		}
		return "飞牛端由应用中心统一更新，当前版本不支持应用内升级检测。"
	}
	if s.canAutoUpdate() {
		return ""
	}
	switch s.edition {
	case "docker":
		return "当前容器为旧版启动方式：请先在 NAS 的 Docker/项目中重新拉取镜像并重建容器（或执行 docker compose pull && docker compose up -d）升级到 v1.2.0 及以上；之后即可在应用内一键升级。"
	case "linux":
		return "请重新运行一键安装脚本（sudo bash install.sh）更新 systemd 启动脚本；升级到 v1.2.0 及以上后即可在应用内一键升级。"
	default:
		return "当前平台不支持应用内自动升级，请前往 GitHub Releases 手动下载安装包。"
	}
}

func (s *Service) applyRuntimeFields() {
	s.status.Supported = s.supported()
	s.status.Edition = s.edition
	s.status.CurrentVersion = s.currentVersion
	s.status.AutoUpdate = s.canAutoUpdate()
	s.status.UpgradeHint = s.upgradeHint()
	if s.status.CheckedAt == "" && s.status.LatestVersion == "" {
		s.status.HasUpdate = false
	} else if s.status.LatestVersion != "" {
		s.status.HasUpdate = CompareVersions(s.status.LatestVersion, s.currentVersion) > 0
	}
}

// Status returns the cached check state (no network).
func (s *Service) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.status
	if st.LastApply != nil {
		cp := *st.LastApply
		st.LastApply = &cp
	}
	return st
}

// SetRestartFunc registers the process restart/quit hook used after applying an
// update. It may be called after NewServer wiring is complete.
func (s *Service) SetRestartFunc(fn func()) {
	s.mu.Lock()
	s.restartFn = fn
	s.mu.Unlock()
}

func (s *Service) persistLocked() {
	if s.st == nil {
		return
	}
	if b, err := json.Marshal(s.status); err == nil {
		_ = s.st.SetRawSetting(keyStatusJSON, string(b))
	}
}

func (s *Service) snapshotMirrors() catalog.MirrorsFile {
	m := s.mirrorsFn()
	if len(m.GitHubProxies) == 0 && strings.TrimSpace(m.ReleaseAPIURL) == "" {
		m = catalog.DefaultMirrors()
	}
	return catalog.NormalizeMirrors(m)
}

func today(now time.Time) string { return now.Format("2006-01-02") }

// CheckIfDue performs the network check only once per local calendar day.
// It is called on application open for all editions except fnOS.
func (s *Service) CheckIfDue(ctx context.Context) (Status, error) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	if !s.supported() {
		return s.Status(), nil
	}
	s.mu.RLock()
	checkedDate := s.status.CheckedDate
	s.mu.RUnlock()
	if checkedDate == today(s.now()) && checkedDate != "" {
		return s.Status(), nil
	}
	return s.checkLocked(ctx)
}

// Check always performs a fresh GitHub Release check through the mirror race
// (used by the "检查更新" button).
func (s *Service) Check(ctx context.Context) (Status, error) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	if !s.supported() {
		return s.Status(), fmt.Errorf("当前端不支持应用内升级")
	}
	return s.checkLocked(ctx)
}

func (s *Service) checkLocked(ctx context.Context) (Status, error) {
	mirrors := s.snapshotMirrors()
	rel, raw, _, err := fetchFastestRelease(ctx, mirrors)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.CheckedAt = now.Format(time.RFC3339)
	s.status.CheckedDate = today(now)
	if err != nil {
		s.status.Error = truncateRunes("检查更新失败："+err.Error(), 300)
		s.persistLocked()
		return s.status, err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	asset := selectAsset(rel, s.edition, runtime.GOARCH)
	s.status.LatestVersion = latest
	s.status.ReleaseURL = rel.HTMLURL
	s.status.ReleaseName = rel.Name
	s.status.PublishedAt = rel.PublishedAt
	s.status.Notes = truncateRunes(rel.Body, 4000)
	s.status.HasUpdate = CompareVersions(latest, s.currentVersion) > 0
	if asset != nil {
		s.status.AssetName = asset.Name
		s.status.AssetSize = asset.Size
		s.status.Error = ""
	} else if s.status.HasUpdate {
		s.status.AssetName = ""
		s.status.AssetSize = 0
		s.status.Error = "未找到适用于当前平台的安装包，请前往 GitHub Releases 手动下载"
	} else {
		s.status.Error = ""
	}
	s.release = rel
	s.hasRel = true
	if s.st != nil && len(raw) > 0 {
		_ = s.st.SetRawSetting(keyReleaseJSON, string(raw))
	}
	s.persistLocked()
	return s.status, nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// StartDaily triggers the daily update check in the background and cancels
// any in-flight request when stop is closed (used by appcore.Close).
func (s *Service) StartDaily(stop <-chan struct{}) {
	if !s.supported() {
		return
	}
	go func() {
		select {
		case <-stop:
			return
		default:
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-stop:
				cancel()
			case <-ctx.Done():
			}
		}()
		if _, err := s.CheckIfDue(ctx); err != nil {
			log.Printf("[起点聚合网盘搜索] 每日更新检测失败: %v", err)
		}
	}()
}

// Apply downloads the latest release asset, verifies its size/SHA256, installs
// it for the current edition and schedules the restart. Concurrent calls are
// serialized.
func (s *Service) Apply(ctx context.Context) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	if !s.supported() {
		return ApplyResult{}, errors.New(s.upgradeHint())
	}
	if !s.canAutoUpdate() {
		return ApplyResult{}, errors.New(s.upgradeHint())
	}
	s.mu.RLock()
	needCheck := !s.status.HasUpdate || s.status.LatestVersion == "" || !s.hasRel
	restartOK := s.restartFn != nil
	s.mu.RUnlock()
	if !restartOK {
		return ApplyResult{}, errors.New("当前运行方式不支持自动重启，请手动重启应用完成升级")
	}
	if needCheck {
		st, err := s.Check(ctx)
		if err != nil {
			return ApplyResult{}, err
		}
		if !st.HasUpdate {
			return ApplyResult{}, errors.New("当前已是最新版本")
		}
	}

	s.mu.RLock()
	rel := s.release
	latest := s.status.LatestVersion
	mirrors := s.snapshotMirrors()
	s.mu.RUnlock()
	if strings.TrimPrefix(rel.TagName, "v") != latest {
		st, err := s.Check(ctx)
		if err != nil {
			return ApplyResult{}, err
		}
		if !st.HasUpdate {
			return ApplyResult{}, errors.New("当前已是最新版本")
		}
		s.mu.RLock()
		rel = s.release
		latest = s.status.LatestVersion
		s.mu.RUnlock()
	}
	asset := selectAsset(rel, s.edition, runtime.GOARCH)
	if asset == nil {
		return ApplyResult{}, fmt.Errorf("发布版本 %s 中没有适用于当前平台的安装包", latest)
	}
	updatesDir := filepath.Join(s.dataDir, "updates")
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		return ApplyResult{}, err
	}

	var result ApplyResult
	var err error
	switch s.edition {
	case "windows":
		result, err = s.applyWindows(ctx, *asset, updatesDir, latest)
	case "macos":
		result, err = s.applyMacOS(ctx, *asset, mirrors, updatesDir, latest)
	case "linux", "docker":
		result, err = s.applyStagedBinary(ctx, *asset, mirrors, updatesDir, latest)
	default:
		err = errors.New("当前平台不支持自动升级")
	}
	if err != nil {
		return ApplyResult{}, err
	}
	s.mu.Lock()
	resCopy := result
	s.status.LastApply = &resCopy
	// The new version becomes visible to the next process after restart; keep
	// cached latest fields until then (UI will poll /api/v1/health).
	s.persistLocked()
	s.mu.Unlock()
	s.triggerRestart()
	return result, nil
}

func (s *Service) triggerRestart() {
	s.mu.RLock()
	fn := s.restartFn
	delay := s.restartDelay
	s.mu.RUnlock()
	if fn == nil {
		return
	}
	go func() {
		time.Sleep(delay)
		fn()
	}()
}

func (s *Service) applyStagedBinary(ctx context.Context, asset Asset, mirrors catalog.MirrorsFile, updatesDir, version string) (ApplyResult, error) {
	path, mirror, err := downloadAsset(ctx, asset, mirrors, updatesDir)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return ApplyResult{}, err
	}
	binDir := filepath.Join(s.dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return ApplyResult{}, err
	}
	target := filepath.Join(binDir, "qidianpansou")
	if err := os.Rename(path, target); err != nil {
		return ApplyResult{}, err
	}
	if err := writeAtomic(filepath.Join(binDir, "VERSION"), []byte(version+"\n"), 0o644); err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{
		Applied: true, Restarting: true, Version: version,
		Asset: asset.Name, Mirror: mirror,
		Message: "新版本已下载并校验，正在重启应用完成升级。",
	}, nil
}

func (s *Service) applyWindows(ctx context.Context, asset Asset, updatesDir, version string) (ApplyResult, error) {
	path, mirror, err := downloadAsset(ctx, asset, s.snapshotMirrors(), updatesDir)
	if err != nil {
		return ApplyResult{}, err
	}
	target, err := os.Executable()
	if err != nil {
		return ApplyResult{}, err
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	// Normalise all four paths for the batch script.
	target = filepath.Clean(target)
	path = filepath.Clean(path)
	old := target + ".old"
	scriptPath := filepath.Join(updatesDir, "apply_update.bat")
	script := strings.NewReplacer(
		"{{TARGET}}", batchPath(target),
		"{{NEW}}", batchPath(path),
		"{{OLD}}", batchPath(old),
	).Replace(`@echo off
ping -n 4 127.0.0.1 >nul
if exist "{{OLD}}" del /f /q "{{OLD}}" >nul 2>nul
set /a tries=0
:trymove
move /y "{{TARGET}}" "{{OLD}}" >nul 2>nul
if not errorlevel 1 goto moved
set /a tries+=1
if %tries% GEQ 12 goto quit
ping -n 2 127.0.0.1 >nul
goto trymove
:moved
move /y "{{NEW}}" "{{TARGET}}" >nul 2>nul
if errorlevel 1 goto quit
start "" "{{TARGET}}"
:quit
del /f /q "%~f0" >nul 2>nul
`)
	if err := os.WriteFile(scriptPath, []byte(strings.ReplaceAll(script, "\n", "\r\n")), 0o644); err != nil {
		return ApplyResult{}, err
	}
	cmd := exec.Command("cmd.exe", "/C", scriptPath)
	if err := startDetached(cmd); err != nil {
		return ApplyResult{}, fmt.Errorf("启动更新脚本失败: %w", err)
	}
	return ApplyResult{
		Applied: true, Restarting: true, Version: version,
		Asset: asset.Name, Mirror: mirror,
		Message: "更新已下载并校验，应用将自动退出并重新启动。",
	}, nil
}

func batchPath(p string) string {
	return strings.ReplaceAll(p, "%", "%%")
}

func (s *Service) applyMacOS(ctx context.Context, asset Asset, mirrors catalog.MirrorsFile, updatesDir, version string) (ApplyResult, error) {
	zipPath, mirror, err := downloadAsset(ctx, asset, mirrors, updatesDir)
	if err != nil {
		return ApplyResult{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return ApplyResult{}, err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	currentApp := appBundlePath(exe)
	if currentApp == "" {
		return ApplyResult{}, errors.New("当前未在 .app 应用包内运行，请手动下载 dmg 安装新版本")
	}
	extractDir := filepath.Join(updatesDir, fmt.Sprintf("extract-%d", time.Now().Unix()))
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return ApplyResult{}, err
	}
	if err := unzipSafe(zipPath, extractDir); err != nil {
		return ApplyResult{}, fmt.Errorf("解压更新包失败: %w", err)
	}
	newApp := findFirstApp(extractDir)
	if newApp == "" {
		return ApplyResult{}, errors.New("更新包中未找到 .app 应用")
	}
	scriptPath := filepath.Join(updatesDir, "apply_update.sh")
	script := fmt.Sprintf(`#!/bin/sh
sleep 3
rm -rf %s
cp -R %s %s
xattr -cr %s 2>/dev/null || true
open %s
rm -rf %s
rm -f %s
`, shQuote(currentApp), shQuote(newApp), shQuote(currentApp), shQuote(currentApp), shQuote(currentApp), shQuote(extractDir), shQuote(scriptPath))
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		return ApplyResult{}, err
	}
	if err := startDetached(exec.Command("/bin/sh", scriptPath)); err != nil {
		return ApplyResult{}, fmt.Errorf("启动更新脚本失败: %w", err)
	}
	return ApplyResult{
		Applied: true, Restarting: true, Version: version,
		Asset: asset.Name, Mirror: mirror,
		Message: "更新已下载并校验，应用将自动退出、替换并重新打开。",
	}, nil
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// appBundlePath walks up from an executable inside Foo.app/Contents/MacOS/foo
// and returns the outermost .app bundle path.
func appBundlePath(exe string) string {
	cur := filepath.Clean(exe)
	var found string
	for {
		base := filepath.Base(cur)
		if strings.HasSuffix(base, ".app") {
			found = cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return found
}

func findFirstApp(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
			return filepath.Join(root, e.Name())
		}
	}
	// Sometimes zip wraps everything in one extra folder.
	for _, e := range entries {
		if e.IsDir() {
			if sub := findFirstApp(filepath.Join(root, e.Name())); sub != "" {
				return sub
			}
		}
	}
	return ""
}

func unzipSafe(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	prefix := filepath.Clean(dest) + string(filepath.Separator)
	for _, f := range zr.File {
		clean := filepath.Clean(f.Name)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("压缩包包含非法路径: %s", f.Name)
		}
		target := filepath.Join(dest, clean)
		if !strings.HasPrefix(filepath.Clean(target)+string(filepath.Separator), prefix) && filepath.Clean(target) != filepath.Clean(dest) {
			return fmt.Errorf("压缩包包含越界路径: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		_ = out.Close()
		if copyErr != nil {
			return copyErr
		}
		if err := os.Chmod(target, mode); err != nil {
			return err
		}
	}
	return nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + fmt.Sprintf(".tmp-%d", time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func selectAsset(rel Release, edition, arch string) *Asset {
	var want string
	switch edition {
	case "windows":
		if arch == "" {
			arch = runtime.GOARCH
		}
		if arch == "386" {
			want = "qidianpansou-386.exe"
		} else {
			want = "qidianpansou.exe"
		}
	case "macos":
		want = "qidianpansou-desktop-macos-universal.zip"
	case "linux", "docker":
		if arch == "" {
			arch = runtime.GOARCH
		}
		want = "qidianpansou-linux-" + arch
	default:
		return nil
	}
	for i := range rel.Assets {
		if rel.Assets[i].Name == want {
			return &rel.Assets[i]
		}
	}
	return nil
}

// fetchFastestRelease races the direct GitHub API and every configured proxy,
// returning the first valid release JSON.
func fetchFastestRelease(ctx context.Context, mirrors catalog.MirrorsFile) (Release, []byte, string, error) {
	candidates := catalog.ReleaseAPICandidates(mirrors)
	if len(candidates) == 0 {
		return Release{}, nil, "", errors.New("没有可用的更新地址")
	}
	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	type res struct {
		rel  Release
		raw  []byte
		url  string
		err  error
	}
	ch := make(chan res, len(candidates))
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 4 * time.Second,
		},
	}
	for _, u := range candidates {
		go func(target string) {
			req, err := http.NewRequestWithContext(rctx, http.MethodGet, target, nil)
			if err != nil {
				ch <- res{url: target, err: err}
				return
			}
			req.Header.Set("User-Agent", "qidianpansou-updater/1.0")
			req.Header.Set("Accept", "application/vnd.github+json")
			resp, err := client.Do(req)
			if err != nil {
				ch <- res{url: target, err: err}
				return
			}
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			_ = resp.Body.Close()
			if readErr != nil {
				ch <- res{url: target, err: readErr}
				return
			}
			if resp.StatusCode != http.StatusOK {
				ch <- res{url: target, err: fmt.Errorf("HTTP %d", resp.StatusCode)}
				return
			}
			var rel Release
			if err := json.Unmarshal(body, &rel); err != nil || strings.TrimSpace(rel.TagName) == "" {
				ch <- res{url: target, err: errors.New("返回内容不是有效 Release JSON")}
				return
			}
			ch <- res{rel: rel, raw: body, url: target}
		}(u)
	}
	var errs []string
	for i := 0; i < len(candidates); i++ {
		select {
		case <-rctx.Done():
			return Release{}, nil, "", rctx.Err()
		case r := <-ch:
			if r.err == nil {
				return r.rel, r.raw, r.url, nil
			}
			if len(errs) < 3 {
				errs = append(errs, fmt.Sprintf("%s: %v", r.url, r.err))
			}
		}
	}
	return Release{}, nil, "", fmt.Errorf("全部 %d 个更新节点均失败（%s）", len(candidates), strings.Join(errs, "；"))
}