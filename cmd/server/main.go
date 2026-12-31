package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/kaixin88/qidianpansou/internal/appcore"
	"github.com/kaixin88/qidianpansou/internal/config"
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
			log.Printf("[起点聚合网盘搜索] IPv6 监听异常退出: %v", err)
		}
	}(ln)
	return nil
}

func (m *ipv6Manager) Close() {
	_ = m.Set(false)
}

func main() {
	portFlag := flag.Int("port", 0, "HTTP listen port (overrides PORT)")
	flag.Parse()

	cfg := config.Load()
	if *portFlag > 0 {
		cfg.Port = *portFlag
	}
	log.Printf("[起点聚合网盘搜索] 启动中... 数据目录=%s", cfg.DataDir)

	edition := os.Getenv("QIDIAN_EDITION")
	if edition == "" {
		// UGOS Pro sets UGAPP_DATA_DIR for every native app process.
		if os.Getenv("UGAPP_DATA_DIR") != "" {
			edition = "ugos"
		} else {
			edition = "linux"
		}
	}
	isFnOS := edition == "fnos"
	isManagedStore := isFnOS || edition == "ugos"
	core, err := appcore.Open(cfg, appcore.Options{
		RequireAdminPassword: isFnOS,
		Edition:              edition,
		StagedUpdate:         os.Getenv("QIDIAN_STAGED_UPDATE") == "1",
		DisableUpdater:       isManagedStore,
	})
	if err != nil {
		log.Fatalf("%v", err)
	}
	defer core.Close()

	settings, err := core.Store.GetSettings()
	if err != nil {
		log.Fatalf("读取设置失败: %v", err)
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
		Handler:           core.Server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Bind IPv4 explicitly (tcp4). IPv6 stays off unless listen_ipv6 is enabled.
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", addr, err)
	}
	v6 := &ipv6Manager{srv: httpSrv, addr: net.JoinHostPort("::", strconv.Itoa(cfg.Port))}
	core.Server.SetIPv6Controller(v6.Set)
	if core.Updater != nil && !isManagedStore {
		core.Updater.SetRestartFunc(func() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				v6.Close()
				_ = httpSrv.Shutdown(ctx)
				core.Close()
				os.Exit(0)
			}()
		})
	}

	log.Printf("[起点聚合网盘搜索] 已监听 http://%s (IPv4；IPv6 访问默认关闭，可在 Web UI「系统设置」中开启)", addr)
	if settings.ListenIPv6 {
		if err := v6.Set(true); err != nil {
			log.Printf("[起点聚合网盘搜索] 已保存的设置要求开启 IPv6 监听，但绑定失败: %v", err)
		} else {
			log.Printf("[起点聚合网盘搜索] 已按设置开启 IPv6 监听 [::]:%d（风险提示：局域网及公网 IPv6 设备可能直接访问本服务，请确保已设置管理密码或仅在可信局域网使用）", cfg.Port)
		}
	}
	if core.Server.ConsolePasswordEnabled() {
		log.Printf("[起点聚合网盘搜索] 控制台已启用管理密码保护；对外 API 默认已启用 API Key 保护，当前默认密钥: %s", core.DefaultKey)
		log.Printf("[起点聚合网盘搜索] 完整密钥与调用示例请在登录控制台后打开 Web UI →「API 与密钥」页面查看；AI 调用默认关闭，可在「AI 调用」中开启")
	} else {
		log.Printf("[起点聚合网盘搜索] 控制台当前无需管理密码（仅飞牛端默认启用，可在「设置」中手动开启）；对外 API 默认已启用 API Key 保护，当前默认密钥: %s", core.DefaultKey)
		log.Printf("[起点聚合网盘搜索] 完整密钥与调用示例请打开 Web UI →「API 与密钥」页面查看；AI 调用默认关闭，可在「AI 调用」中开启")
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	log.Println("[起点聚合网盘搜索] 正在优雅退出...")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v6.Close()
	_ = httpSrv.Shutdown(ctx)
}
