package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/robfig/cron/v3"

	"juhe-pan-search/internal/aggregator"
	"juhe-pan-search/internal/api"
	"juhe-pan-search/internal/config"
	"juhe-pan-search/internal/source/pan99"
	"juhe-pan-search/internal/source/pansou"
	"juhe-pan-search/internal/store"
	"juhe-pan-search/internal/subscription"
	"juhe-pan-search/internal/verifier"
)

// ipv6Manager starts and stops the optional IPv6 listener at runtime. The
// service binds IPv4 only by default so it is never reachable over a router's
// public IPv6 prefix unless the owner explicitly enables it in the settings.
type ipv6Manager struct {
	mu   sync.Mutex
	srv  *http.Server
	addr string
	ln   net.Listener
}

func (m *ipv6Manager) Set(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !enabled {
		if m.ln != nil {
			_ = m.ln.Close()
			m.ln = nil
		}
		return nil
	}
	if m.ln != nil {
		return nil
	}
	ln, err := net.Listen("tcp6", m.addr)
	if err != nil {
		return err
	}
	m.ln = ln
	go func(l net.Listener) {
		if err := m.srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Printf("[聚合网盘搜索] IPv6 监听异常退出: %v", err)
		}
	}(ln)
	return nil
}

func (m *ipv6Manager) Close() {
	_ = m.Set(false)
}

func main() {
	cfg := config.Load()
	log.Printf("[聚合网盘搜索] 启动中... 数据目录=%s", cfg.DataDir)

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("初始化 SQLite 失败: %v", err)
	}
	defer st.Close()

	// The console is protected by an admin password at all times. On a fresh
	// install or when upgrading from the old passwordless version, generate a
	// random initial password and leave it for the NAS owner in a 0600 file.
	initialPwd, pwdCreated, err := st.EnsureAdminPassword(cfg.DataDir)
	if err != nil {
		log.Fatalf("初始化管理密码失败: %v", err)
	}
	if pwdCreated {
		log.Printf("[聚合网盘搜索] 已默认启用控制台访问保护，初始管理密码: %s（已写入 %s）；首次登录后请在「系统设置」中修改，修改成功后该文件会自动删除",
			initialPwd, filepath.Join(cfg.DataDir, store.InitialPasswordFile))
	} else {
		log.Printf("[聚合网盘搜索] 控制台访问保护已启用（管理密码）")
	}

	defaultKey, err := st.EnsureDefaultAPIKey(cfg.APIKeyOverride)
	if err != nil {
		log.Fatalf("初始化 API Key 失败: %v", err)
	}

	settings, err := st.GetSettings()
	if err != nil {
		log.Fatalf("读取设置失败: %v", err)
	}
	proxyURL := settings.ProxyURL
	if proxyURL == "" {
		proxyURL = cfg.HTTPProxy
	}

	// 1. 99pan aggregate search API engine (replaces the retired static shard engine)
	pan99Eng := pan99.NewEngine(st, pan99.Config{
		Enabled:   settings.Pan99Enabled,
		BaseURL:   settings.Pan99BaseURL,
		TimeoutMS: settings.Pan99TimeoutMS,
		ProxyURL:  proxyURL,
	})

	// 2. Embedded PanSou-style concurrent plugin engine (runs in parallel with 99pan)
	pansouEng := pansou.NewEngine(st, proxyURL, settings.TGChannels, settings.MaxPanSouConcurrency)
	plugins, err := st.ListPlugins()
	if err != nil {
		log.Fatalf("读取内置插件配置失败: %v", err)
	}
	pansouEng.SyncConfigs(plugins, proxyURL, settings.TGChannels, settings.MaxPanSouConcurrency)

	// 3. All-platform anonymous verifier (zero cookie, anti-bot safe)
	verEng := verifier.NewEngine(st, proxyURL, settings.VerifyEnabled)

	// 4. Aggregator & Ranker (99pan API + PanSou online, same priority tier, 99pan preferred on ties)
	agg := aggregator.New(pan99Eng, pansouEng, verEng, settings.VerifyTopN)

	// 5. Dual subscriptions manager
	subMgr := subscription.NewManager(st, agg, verEng)

	// Background scheduler for saved share-link anonymous patrol (status + content updates).
	scheduler := cron.New()
	_, _ = scheduler.AddFunc("*/15 * * * *", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		subMgr.RunScheduledPatrol(ctx)
	})
	scheduler.Start()
	defer scheduler.Stop()

	// Run one patrol shortly after startup so bookmarks saved before an upgrade
	// get checked (and can surface "有更新") without waiting for the first cron tick.
	go func() {
		time.Sleep(15 * time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		subMgr.RunScheduledPatrol(ctx)
	}()

	srv, err := api.NewServer(cfg, st, pan99Eng, pansouEng, verEng, agg, subMgr)
	if err != nil {
		log.Fatalf("初始化 HTTP 服务失败: %v", err)
	}

	host := cfg.Host
	if host == "" || host == "::" || host == "[::]" {
		host = "0.0.0.0"
	}
	addr := net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	// No WriteTimeout: SSE search streams legitimately stay open for over a
	// minute while links are verified. Read/Idle bounds still stop slow
	// clients from pinning connections.
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Expired query/verify cache rows are swept hourly (and once at startup).
	_, _ = scheduler.AddFunc("15 * * * *", func() {
		if err := st.PruneExpiredCache(); err != nil {
			log.Printf("[聚合网盘搜索] 清理过期缓存失败: %v", err)
		}
	})
	go func() {
		if err := st.PruneExpiredCache(); err != nil {
			log.Printf("[聚合网盘搜索] 清理过期缓存失败: %v", err)
		}
	}()

	// Bind IPv4 explicitly (tcp4). IPv6 stays off unless listen_ipv6 is enabled.
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", addr, err)
	}
	v6 := &ipv6Manager{srv: httpSrv, addr: net.JoinHostPort("::", strconv.Itoa(cfg.Port))}
	srv.SetIPv6Controller(v6.Set)

	log.Printf("[聚合网盘搜索] 已监听 http://%s (IPv4；IPv6 访问默认关闭，可在 Web UI「系统设置」中开启)", addr)
	if settings.ListenIPv6 {
		if err := v6.Set(true); err != nil {
			log.Printf("[聚合网盘搜索] 已保存的设置要求开启 IPv6 监听，但绑定失败: %v", err)
		} else {
			log.Printf("[聚合网盘搜索] 已按设置开启 IPv6 监听 [::]:%d（风险提示：局域网及公网 IPv6 设备可能直接访问本服务，请确保已修改管理密码）", cfg.Port)
		}
	}
	log.Printf("[聚合网盘搜索] 控制台已启用管理密码保护；对外 API / MCP 默认已启用 API Key 保护，当前默认密钥: %s", defaultKey.KeyMasked)
	log.Printf("[聚合网盘搜索] 完整密钥与调用示例请在登录控制台后打开 Web UI →「API 与密钥」页面查看")

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	log.Println("[聚合网盘搜索] 正在优雅退出...")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v6.Close()
	_ = httpSrv.Shutdown(ctx)
}
