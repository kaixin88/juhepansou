// Package appcore wires the shared backend services used by both the
// standalone HTTP server and the Windows/macOS desktop applications.
package appcore

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"sync"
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

// Options controls optional runtime behaviour shared by both entry points.
type Options struct {
	// DesktopAuth enables the desktop-only session header transport and CORS
	// policy. It must only be set by the in-process desktop application.
	DesktopAuth bool
}

// App owns the initialised backend components and background scheduler.
type App struct {
	Cfg           config.Config
	Store         *store.Store
	Server        *api.Server
	Pan99         *pan99.Engine
	PanSou        *pansou.Engine
	Verifier      *verifier.Engine
	Aggregator    *aggregator.Aggregator
	Subscriptions *subscription.Manager
	DefaultKey    string
	InitialPwd    string
	PwdCreated    bool

	cron      *cron.Cron
	stopCh    chan struct{}
	closeOnce sync.Once
}

// Open initialises storage, authentication, search engines, subscriptions and
// the background scheduler. It does not bind any network listener; the caller
// decides whether to expose the HTTP handler on 0.0.0.0, 127.0.0.1 or in-process.
func Open(cfg config.Config, opts Options) (*App, error) {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("初始化 SQLite 失败: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = st.Close()
		}
	}()

	// The console is protected by an admin password at all times. On a fresh
	// install or when upgrading from the old passwordless version, generate a
	// random initial password and leave it for the owner in a 0600 file.
	initialPwd, pwdCreated, err := st.EnsureAdminPassword(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("初始化管理密码失败: %w", err)
	}
	if pwdCreated {
		log.Printf("[聚合网盘搜索] 已默认启用控制台访问保护，初始管理密码: %s（已写入 %s）；首次登录后请在「系统设置」中修改，修改成功后该文件会自动删除",
			initialPwd, filepath.Join(cfg.DataDir, store.InitialPasswordFile))
	} else {
		log.Printf("[聚合网盘搜索] 控制台访问保护已启用（管理密码）")
	}

	defaultKey, err := st.EnsureDefaultAPIKey(cfg.APIKeyOverride)
	if err != nil {
		return nil, fmt.Errorf("初始化 API Key 失败: %w", err)
	}

	settings, err := st.GetSettings()
	if err != nil {
		return nil, fmt.Errorf("读取设置失败: %w", err)
	}
	proxyURL := settings.ProxyURL
	if proxyURL == "" {
		proxyURL = cfg.HTTPProxy
	}

	// 1. 99pan aggregate search API engine
	pan99Eng := pan99.NewEngine(st, pan99.Config{
		Enabled:   settings.Pan99Enabled,
		BaseURL:   settings.Pan99BaseURL,
		TimeoutMS: settings.Pan99TimeoutMS,
		ProxyURL:  proxyURL,
	})

	// 2. Embedded PanSou-style concurrent plugin engine
	pansouEng := pansou.NewEngine(st, proxyURL, settings.TGChannels, settings.MaxPanSouConcurrency)
	plugins, err := st.ListPlugins()
	if err != nil {
		return nil, fmt.Errorf("读取内置插件配置失败: %w", err)
	}
	pansouEng.SyncConfigs(plugins, proxyURL, settings.TGChannels, settings.MaxPanSouConcurrency)

	// 3. All-platform anonymous verifier (zero cookie, anti-bot safe)
	verEng := verifier.NewEngine(st, proxyURL, settings.VerifyEnabled)

	// 4. Aggregator & Ranker (99pan API + PanSou online, 99pan preferred on ties)
	agg := aggregator.New(pan99Eng, pansouEng, verEng, settings.VerifyTopN)

	// 5. Dual subscriptions manager
	subMgr := subscription.NewManager(st, agg, verEng)

	srv, err := api.NewServer(cfg, st, pan99Eng, pansouEng, verEng, agg, subMgr)
	if err != nil {
		return nil, fmt.Errorf("初始化 HTTP 服务失败: %w", err)
	}
	if opts.DesktopAuth {
		srv.EnableDesktopAuth()
	}

	// Background scheduler for saved share-link anonymous patrol and cache pruning.
	scheduler := cron.New()
	_, _ = scheduler.AddFunc("*/15 * * * *", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		subMgr.RunScheduledPatrol(ctx)
	})
	_, _ = scheduler.AddFunc("15 * * * *", func() {
		if err := st.PruneExpiredCache(); err != nil {
			log.Printf("[聚合网盘搜索] 清理过期缓存失败: %v", err)
		}
	})
	scheduler.Start()

	stopCh := make(chan struct{})
	// Run one patrol shortly after startup so bookmarks saved before an upgrade
	// get checked (and can surface "有更新") without waiting for the first cron tick.
	go func() {
		select {
		case <-time.After(15 * time.Second):
		case <-stopCh:
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		subMgr.RunScheduledPatrol(ctx)
	}()
	// Sweep expired cache rows once at startup.
	go func() {
		if err := st.PruneExpiredCache(); err != nil {
			log.Printf("[聚合网盘搜索] 清理过期缓存失败: %v", err)
		}
	}()

	ok = true
	return &App{
		Cfg:           cfg,
		Store:         st,
		Server:        srv,
		Pan99:         pan99Eng,
		PanSou:        pansouEng,
		Verifier:      verEng,
		Aggregator:    agg,
		Subscriptions: subMgr,
		DefaultKey:    defaultKey.KeyMasked,
		InitialPwd:    initialPwd,
		PwdCreated:    pwdCreated,
		cron:          scheduler,
		stopCh:        stopCh,
	}, nil
}

// Close stops background jobs and closes the SQLite store. Safe to call twice.
func (a *App) Close() {
	if a == nil {
		return
	}
	a.closeOnce.Do(func() {
		if a.stopCh != nil {
			close(a.stopCh)
		}
		if a.cron != nil {
			a.cron.Stop()
		}
		if a.Store != nil {
			_ = a.Store.Close()
		}
	})
}