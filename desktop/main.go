//go:build desktop

// Command desktop is the Windows/macOS desktop edition of 起点聚合网盘搜索.
// It runs the full Go backend in-process, exposes the HTTP API (REST + MCP) on
// the loopback-only address 127.0.0.1 (port 8520 by default, random fallback)
// for native fetch/SSE streaming and local AI assistants, and renders the
// embedded Vue 3 UI in a native Wails WebView window.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kaixin88/qidianpansou/internal/appcore"
	"github.com/kaixin88/qidianpansou/internal/config"
	"github.com/kaixin88/qidianpansou/internal/version"
	"github.com/kaixin88/qidianpansou/internal/webui"
)

// appVersion is kept in sync with desktop/wails.json info.productVersion,
// desktop/build/windows/info.json and release tags via internal/version.
var appVersion = version.Version

// appEdition reports "fixed" for the offline fixed build and "standard"
// otherwise. Both editions share the same version number.
func appEdition() string {
	if fixedEdition {
		return "fixed"
	}
	return "standard"
}

func windowTitle() string {
	if fixedEdition {
		return "起点聚合网盘搜索 v" + appVersion + " fixed"
	}
	return "起点聚合网盘搜索"
}

// defaultDesktopPort is a stable loopback port so an AI assistant's MCP
// configuration survives app restarts. If it is already occupied on this
// machine the app falls back to an ephemeral loopback port.
const defaultDesktopPort = "8520"

type desktopInfo struct {
	APIBase string `json:"apiBase"`
	Version string `json:"version"`
	DataDir string `json:"dataDir"`
	Edition string `json:"edition,omitempty"`
}

type DesktopApp struct {
	ctx context.Context

	mu      sync.RWMutex
	core    *appcore.App
	apiSrv  *http.Server
	apiLn   net.Listener
	apiBase string
	dataDir string
	logFile *os.File
	closed  bool
	initErr error
}

func (a *DesktopApp) startup(ctx context.Context) {
	a.ctx = ctx
	if a.initErr != nil {
		log.Printf("[起点聚合网盘搜索] 桌面端启动失败: %v", a.initErr)
		go func() {
			_, _ = wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
				Type:    wailsruntime.ErrorDialog,
				Title:   "起点聚合网盘搜索启动失败",
				Message: a.initErr.Error(),
			})
			wailsruntime.Quit(ctx)
		}()
	}
}

func (a *DesktopApp) initialize() error {
	cfg, dataDir, err := desktopConfig()
	if err != nil {
		return fmt.Errorf("初始化数据目录失败: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录失败: %w", err)
	}
	logPath := filepath.Join(dataDir, "desktop.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("打开日志文件失败: %w", err)
	}
	a.logFile = logFile
	log.SetOutput(logFile)
	log.Printf("[起点聚合网盘搜索] 桌面版 %s 启动中... 数据目录=%s", appVersion, dataDir)

	core, err := appcore.Open(cfg, appcore.Options{DesktopAuth: true, Edition: runtime.GOOS, FixedEdition: fixedEdition})
	if err != nil {
		return err
	}

	// The desktop HTTP API listens on loopback only, on the stable 127.0.0.1:8520
	// port (random fallback if busy). It never binds a LAN/WAN interface, so the
	// desktop edition cannot be reached from other devices. The Wails WebView
	// calls this loopback API directly, which preserves SSE streaming (Wails'
	// in-process asset server buffers responses on Windows); local AI assistants
	// can also connect to it over MCP/REST with an API Key.
	ln, err := listenDesktopAPI()
	if err != nil {
		core.Close()
		return fmt.Errorf("启动本地服务失败: %w", err)
	}
	apiSrv := &http.Server{
		Handler:           core.Server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		if err := apiSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Printf("[起点聚合网盘搜索] 桌面本地服务异常退出: %v", err)
		}
	}()

	a.mu.Lock()
	a.core = core
	a.apiSrv = apiSrv
	a.apiLn = ln
	a.apiBase = "http://" + ln.Addr().String()
	a.dataDir = dataDir
	a.mu.Unlock()
	if core.Updater != nil {
		core.Updater.SetRestartFunc(func() {
			go func() {
				time.Sleep(400 * time.Millisecond)
				if a.ctx != nil {
					wailsruntime.Quit(a.ctx)
				} else {
					os.Exit(0)
				}
			}()
		})
	}

	log.Printf("[起点聚合网盘搜索] 桌面本地服务已启动: %s；控制台默认无需管理密码；AI 调用（MCP）默认关闭；默认 API Key: %s", a.apiBase, core.DefaultKey)
	return nil
}

// listenDesktopAPI tries the stable loopback port first and falls back to an
// ephemeral loopback port when 8520 is already in use on the device.
func listenDesktopAPI() (net.Listener, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:"+defaultDesktopPort)
	if err == nil {
		return ln, nil
	}
	fallback, fallbackErr := net.Listen("tcp4", "127.0.0.1:0")
	if fallbackErr != nil {
		return nil, fmt.Errorf("默认端口 127.0.0.1:%s 不可用(%v)，随机回环端口也启动失败: %w", defaultDesktopPort, err, fallbackErr)
	}
	log.Printf("[起点聚合网盘搜索] 默认回环端口 127.0.0.1:%s 被占用，本次改用随机端口 %s（AI 调用配置需使用当前地址）", defaultDesktopPort, fallback.Addr().String())
	return fallback, nil
}

func (a *DesktopApp) shutdown(_ context.Context) {
	a.cleanup()
}

func (a *DesktopApp) cleanup() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	apiSrv := a.apiSrv
	core := a.core
	logFile := a.logFile
	a.mu.Unlock()

	if apiSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = apiSrv.Shutdown(ctx)
		cancel()
	}
	if core != nil {
		core.Close()
	}
	if logFile != nil {
		_ = logFile.Close()
	}
}

// GetVersion returns the desktop app version.
func (a *DesktopApp) GetVersion() string {
	return appVersion
}

// OpenDataDir opens the desktop data directory in the system file manager.
func (a *DesktopApp) OpenDataDir() error {
	a.mu.RLock()
	dir := a.dataDir
	a.mu.RUnlock()
	if dir == "" {
		return errors.New("数据目录尚未初始化")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		return errors.New("当前平台不支持打开目录")
	}
	return cmd.Start()
}

// OpenExternalURL opens an http(s) external link in the system browser.
// It is exposed to the desktop frontend so target="_blank" links leave the
// WebView instead of opening a blank embedded window.
func (a *DesktopApp) OpenExternalURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("链接为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("链接格式无效")
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme == "http" || scheme == "https") && u.Host != "" {
		wailsruntime.BrowserOpenURL(a.ctx, raw)
		return nil
	}
	return errors.New("不支持的链接类型")
}

// assetHandler serves the embedded SPA shell with a small desktop bootstrap
// script injected into index.html; all other requests go to the shared server.
func (a *DesktopApp) assetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		core := a.core
		base := a.apiBase
		dataDir := a.dataDir
		initErr := a.initErr
		a.mu.RUnlock()
		if initErr != nil {
			http.Error(w, "起点聚合网盘搜索启动失败："+initErr.Error(), http.StatusInternalServerError)
			return
		}
		if core == nil || base == "" {
			http.Error(w, "服务正在启动，请稍候...", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/index.html") {
			assets, err := webui.Assets()
			if err != nil {
				http.Error(w, "前端资源不可用", http.StatusInternalServerError)
				return
			}
			raw, err := fs.ReadFile(assets, "index.html")
			if err != nil {
				http.Error(w, "首页资源不可用", http.StatusInternalServerError)
				return
			}
			infoJSON, _ := json.Marshal(desktopInfo{APIBase: base, Version: appVersion, DataDir: dataDir, Edition: appEdition()})
			bootstrap := "<script>window.__QIDIAN_DESKTOP__=" + string(infoJSON) + ";</script>"
			html := strings.Replace(string(raw), "</head>", bootstrap+"</head>", 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = io.WriteString(w, html)
			return
		}
		core.Server.Handler().ServeHTTP(w, r)
	})
}

func desktopConfig() (config.Config, string, error) {
	cfg := config.Load()
	// Desktop editions must not silently inherit HTTP_PROXY/HTTPS_PROXY from the
	// user's shell or developer tooling: those variables commonly point at a
	// proxy that only handles foreign sites and breaks domestic cloud-drive
	// verification. Only explicit app settings, PROXY_URL or SOCKS5_PROXY are used.
	explicitProxy := strings.TrimSpace(os.Getenv("PROXY_URL"))
	if explicitProxy == "" {
		explicitProxy = strings.TrimSpace(os.Getenv("SOCKS5_PROXY"))
	}
	cfg.HTTPProxy = explicitProxy
	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return cfg, "", err
		}
		dataDir = filepath.Join(base, "QidianPanSearch")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return cfg, "", err
	}
	cfg.DataDir = abs
	if strings.TrimSpace(os.Getenv("DB_PATH")) == "" {
		cfg.DBPath = filepath.Join(abs, "qidian.db")
	}
	if strings.TrimSpace(os.Getenv("CACHE_DIR")) == "" {
		cfg.CacheDir = filepath.Join(abs, "cache")
	}
	return cfg, abs, nil
}

func main() {
	app := &DesktopApp{}
	defer app.cleanup()

	// Initialise the backend synchronously BEFORE starting the WebView. Wails
	// fires OnDomReady independently of the OnStartup callback, so deferring
	// initialisation to OnStartup can race the first index.html/API request.
	if err := app.initialize(); err != nil {
		app.initErr = err
		log.Printf("[起点聚合网盘搜索] 桌面端启动失败: %v", err)
	}

	about := &mac.AboutInfo{
		Title:   windowTitle(),
		Message: "起点聚合网盘搜索（Qidian PanSearch）\n版本 " + appVersion + "\nMIT License · kaixin88",
	}
	if fixedEdition {
		about.Message = "起点聚合网盘搜索 v" + appVersion + " fixed\nMIT License · kaixin88"
	}
	err := wails.Run(&options.App{
		Title:     windowTitle(),
		Width:     1360,
		Height:    860,
		MinWidth:  1080,
		MinHeight: 700,
		AssetServer: &assetserver.Options{
			Handler: app.assetHandler(),
		},
		BackgroundColour: &options.RGBA{R: 246, G: 247, B: 251, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			Theme:            windows.SystemDefault,
			BackdropType:     windows.None,
			DisablePinchZoom: true,
			Messages: &windows.Messages{
				InstallationRequired: "起点聚合网盘搜索桌面版需要 Microsoft Edge WebView2 运行库，按“确定”开始下载并安装。",
				UpdateRequired:       "Microsoft Edge WebView2 运行库需要更新，按“确定”开始下载并安装。",
				MissingRequirements:  "缺少运行环境",
				Webview2NotInstalled: "未安装 Microsoft Edge WebView2 运行库",
				Error:                "运行错误",
				FailedToInstall:      "WebView2 运行库安装失败，请重试。",
				DownloadPage:         "起点聚合网盘搜索需要 Microsoft Edge WebView2 运行库，按“确定”打开下载页面。",
				PressOKToInstall:     "按“确定”开始安装。",
				ContactAdmin:         "起点聚合网盘搜索需要 Microsoft Edge WebView2 运行库，请联系系统管理员。",
				InvalidFixedWebview2: "指定的 WebView2 运行库无效，请检查安装路径。",
				WebView2ProcessCrash: "WebView2 进程异常退出，请重新启动应用。",
			},
		},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarDefault(),
			Appearance: mac.DefaultAppearance,
			About:      about,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "cn.kaixin88.qidianpansou.desktop",
		},
	})
	if err != nil {
		log.Printf("[起点聚合网盘搜索] 桌面端退出异常: %v", err)
		fmt.Fprintln(os.Stderr, "Error:", err)
	}
}
