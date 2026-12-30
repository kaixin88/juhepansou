// Package appcore wires the shared backend services used by both the
// standalone HTTP server and the Windows/macOS desktop applications.
package appcore

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/kaixin88/qidianpansou/internal/aggregator"
	"github.com/kaixin88/qidianpansou/internal/api"
	"github.com/kaixin88/qidianpansou/internal/appcatalog"
	"github.com/kaixin88/qidianpansou/internal/config"
	"github.com/kaixin88/qidianpansou/internal/source/pan99"
	"github.com/kaixin88/qidianpansou/internal/source/pansou"
	"github.com/kaixin88/qidianpansou/internal/store"
	"github.com/kaixin88/qidianpansou/internal/subscription"
	"github.com/kaixin88/qidianpansou/internal/updater"
	"github.com/kaixin88/qidianpansou/internal/verifier"
	"github.com/kaixin88/qidianpansou/internal/version"
)

// Options controls optional runtime behaviour shared by both entry points.
type Options struct {
	// DesktopAuth enables the desktop-only session header transport and CORS
	// policy. It must only be set by the in-process desktop application.
	DesktopAuth bool
	// RequireAdminPassword enables the fnOS default password policy: the
	// documented default initial password (123456) is installed on first start
	// and the console can never be accessed without logging in. Only the fnOS
	// FPK build sets this; desktop, Linux and Docker editions are passwordless
	// unless the owner enables one.
	RequireAdminPassword bool
	// Edition identifies the runtime packaging for the updater: windows, macos,
	// linux or docker. Empty falls back to runtime.GOOS.
	Edition string
	// StagedUpdate means the launcher prefers <DataDir>/bin/qidianpansou
	// (Docker entrypoint and updated systemd wrapper set this).
	StagedUpdate bool
	// DisableUpdater turns off update checks entirely (fnOS uses the app center).
	DisableUpdater bool
	// FixedEdition builds the offline fixed variant: no cloud search-source
	// catalog sync and no in-app update service.
	FixedEdition bool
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
	Catalog       *appcatalog.Manager
	Updater       *updater.Service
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

	// Admin password policy:
	// - Fresh fnOS installs receive the default password (123456) in storage,
	//   but console protection stays OFF so the first visit is passwordless.
	//   The owner can enable it from Settings and then change the password.
	// - Other platforms stay passwordless by default; when the owner enables
	//   protection without setting a new password, the same default is used.
	// - Existing explicit passwords are preserved and remain enabled.
	var initialPwd string
	var pwdCreated bool
	if opts.RequireAdminPassword {
		initialPwd, pwdCreated, err = st.EnsureAdminPassword(cfg.DataDir)
		if err != nil {
			return nil, fmt.Errorf("初始化管理密码失败: %w", err)
		}
		if err := st.SetAdminPasswordEnabled(true); err != nil {
			return nil, fmt.Errorf("启用管理密码保护失败: %w", err)
		}
		if pwdCreated {
			log.Printf("[起点聚合网盘搜索] 已启用控制台管理密码保护（飞牛端默认），初始管理密码: %s（已写入 %s）；首次登录后请在「系统设置」中修改，修改成功后该文件会自动删除",
				initialPwd, filepath.Join(cfg.DataDir, store.InitialPasswordFile))
		} else {
			log.Printf("[起点聚合网盘搜索] 控制台管理密码保护已启用（飞牛端默认）")
		}
	} else if st.GetRawSetting("admin_password_enabled") == "" {
		initFile := filepath.Join(cfg.DataDir, store.InitialPasswordFile)
		_, statErr := os.Stat(initFile)
		hasInitialFile := statErr == nil
		switch {
		case st.HasAdminPassword() && hasInitialFile:
			// Upgrading from a build that auto-generated an initial password.
			if opts.Edition == "fnos" {
				if err := st.SetAdminPasswordEnabled(false); err != nil {
					return nil, fmt.Errorf("初始化管理密码状态失败: %w", err)
				}
				store.ClearInitialPasswordFile(cfg.DataDir)
				log.Printf("[起点聚合网盘搜索] 管理密码保护默认关闭；默认密码已保留，可在「系统设置」中开启并修改")
			} else {
				if err := st.ClearAdminPassword(); err != nil {
					return nil, fmt.Errorf("清理旧版初始管理密码失败: %w", err)
				}
				store.ClearInitialPasswordFile(cfg.DataDir)
				log.Printf("[起点聚合网盘搜索] 当前平台默认无需管理密码，已移除旧版自动生成的初始密码")
			}
		case st.HasAdminPassword():
			if err := st.SetAdminPasswordEnabled(true); err != nil {
				return nil, fmt.Errorf("初始化管理密码状态失败: %w", err)
			}
			log.Printf("[起点聚合网盘搜索] 控制台已启用自定义管理密码")
		default:
			if opts.Edition == "fnos" {
				if err := st.SetAdminPassword(store.DefaultInitialAdminPassword); err != nil {
					return nil, fmt.Errorf("写入默认管理密码失败: %w", err)
				}
			}
			if err := st.SetAdminPasswordEnabled(false); err != nil {
				return nil, fmt.Errorf("初始化管理密码状态失败: %w", err)
			}
			store.ClearInitialPasswordFile(cfg.DataDir)
			if opts.Edition == "fnos" {
				log.Printf("[起点聚合网盘搜索] 已写入默认管理密码，管理密码保护默认关闭；可在「系统设置」中开启并修改")
			} else {
				log.Printf("[起点聚合网盘搜索] 当前平台默认无需管理密码，控制台可直接访问")
			}
		}
	} else if st.AdminPasswordEnabled() && !st.HasAdminPassword() {
		// Corrupted or manually cleared hash while the switch is on: restore the
		// default so the console does not end up in a locked, unreachable state.
		if err := st.SetAdminPassword(store.DefaultInitialAdminPassword); err != nil {
			return nil, fmt.Errorf("恢复默认管理密码失败: %w", err)
		}
		store.ClearInitialPasswordFile(cfg.DataDir)
		log.Printf("[起点聚合网盘搜索] 管理密码哈希缺失，已恢复默认管理密码，请登录后在「系统设置」中修改")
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
		Level:     settings.Pan99Level,
		TimeoutMS: settings.Pan99TimeoutMS,
		ProxyURL:  proxyURL,
	})

	// 2. Embedded PanSou-style concurrent plugin engine
	pansouEng := pansou.NewEngine(st, proxyURL, settings.MaxPanSouConcurrency)
	plugins, err := st.ListPlugins()
	if err != nil {
		return nil, fmt.Errorf("读取内置插件配置失败: %w", err)
	}
	pansouEng.SyncConfigs(plugins, proxyURL, settings.MaxPanSouConcurrency)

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
	srv.SetRequireAdminPassword(opts.RequireAdminPassword)
	if opts.DesktopAuth {
		srv.EnableDesktopAuth()
	}
	// Cloud-published search-source catalog and GitHub mirror configuration.
	// The fixed edition is offline: it applies only the embedded defaults and
	// never contacts the cloud catalog or creates an updater service.
	var catalogMgr *appcatalog.Manager
	var updSvc *updater.Service
	if opts.FixedEdition {
		catalogMgr = appcatalog.New(st, appcatalog.Options{Fixed: true})
		srv.SetFixedEdition(true)
		srv.SetCatalogManager(catalogMgr)
	} else {
		catalogMgr = appcatalog.New(st, appcatalog.Options{})
		updSvc = updater.New(updater.Options{
			Store:          st,
			DataDir:        cfg.DataDir,
			Edition:        opts.Edition,
			CurrentVersion: version.Version,
			Disabled:       opts.RequireAdminPassword || opts.DisableUpdater,
			StagedUpdate:   opts.StagedUpdate,
			Mirrors:        catalogMgr.Mirrors,
		})
		srv.SetCatalogManager(catalogMgr)
		srv.SetUpdateService(updSvc)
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
			log.Printf("[起点聚合网盘搜索] 清理过期缓存失败: %v", err)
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
			log.Printf("[起点聚合网盘搜索] 清理过期缓存失败: %v", err)
		}
	}()

	ok = true
	app := &App{
		Cfg:           cfg,
		Store:         st,
		Server:        srv,
		Pan99:         pan99Eng,
		PanSou:        pansouEng,
		Verifier:      verEng,
		Aggregator:    agg,
		Subscriptions: subMgr,
		Catalog:       catalogMgr,
		Updater:       updSvc,
		DefaultKey:    defaultKey.KeyMasked,
		InitialPwd:    initialPwd,
		PwdCreated:    pwdCreated,
		cron:          scheduler,
		stopCh:        stopCh,
	}
	catalogMgr.SetOnReload(func() { app.ReloadRuntime() })
	if opts.FixedEdition {
		// Re-read the embedded fixed catalog that appcatalog.New just applied
		// so the already-created engines use the same source URLs and levels.
		app.ReloadRuntime()
	} else {
		catalogMgr.Start()
		if updSvc != nil {
			updSvc.StartDaily(stopCh)
		}
	}
	return app, nil
}

// ReloadRuntime re-reads source settings from SQLite into the live engines
// after a cloud catalog sync or a settings dropdown change.
func (a *App) ReloadRuntime() {
	if a == nil || a.Store == nil {
		return
	}
	settings, err := a.Store.GetSettings()
	if err != nil {
		log.Printf("[起点聚合网盘搜索] 重新加载设置失败: %v", err)
		return
	}
	proxyURL := settings.ProxyURL
	if proxyURL == "" {
		proxyURL = a.Cfg.HTTPProxy
	}
	if a.Pan99 != nil {
		a.Pan99.UpdateConfig(pan99.Config{
			Enabled:   settings.Pan99Enabled,
			BaseURL:   settings.Pan99BaseURL,
			Level:     settings.Pan99Level,
			TimeoutMS: settings.Pan99TimeoutMS,
			ProxyURL:  proxyURL,
		})
	}
	if a.PanSou != nil {
		if plugins, err := a.Store.ListPlugins(); err == nil {
			a.PanSou.SyncConfigs(plugins, proxyURL, settings.MaxPanSouConcurrency)
		}
	}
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
		if a.Catalog != nil {
			a.Catalog.Stop()
		}
		if a.cron != nil {
			a.cron.Stop()
		}
		if a.Store != nil {
			_ = a.Store.Close()
		}
	})
}
