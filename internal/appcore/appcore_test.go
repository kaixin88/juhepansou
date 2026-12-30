package appcore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kaixin88/qidianpansou/internal/config"
	"github.com/kaixin88/qidianpansou/internal/store"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return config.Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "qidian.db"),
		CacheDir:    filepath.Join(dir, "cache"),
		CORSOrigins: "*",
	}
}

func TestOpenPasswordPolicyByPlatform(t *testing.T) {
	// Fresh non-fnOS install: no password is generated and no initial file exists.
	cfg := testConfig(t)
	app, err := Open(cfg, Options{})
	if err != nil {
		t.Fatalf("open passwordless app: %v", err)
	}
	if app.Store.HasAdminPassword() || app.Server.ConsolePasswordEnabled() {
		t.Fatal("non-fnOS install must start without an admin password")
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, store.InitialPasswordFile)); !os.IsNotExist(err) {
		t.Fatalf("non-fnOS install must not create initial_password.txt, stat err=%v", err)
	}
	app.Close()

	// Upgrading from 1.0.x: an untouched auto-generated initial password is
	// removed; a user-changed password (no initial_password.txt) is preserved.
	upgradeCfg := testConfig(t)
	st, err := store.Open(upgradeCfg.DBPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, _, err := st.EnsureAdminPassword(upgradeCfg.DataDir); err != nil {
		t.Fatalf("seed auto password: %v", err)
	}
	st.Close()
	app, err = Open(upgradeCfg, Options{})
	if err != nil {
		t.Fatalf("open upgraded app: %v", err)
	}
	if app.Store.HasAdminPassword() {
		t.Fatal("auto-generated initial password should be removed on non-fnOS upgrade")
	}
	if _, err := os.Stat(filepath.Join(upgradeCfg.DataDir, store.InitialPasswordFile)); !os.IsNotExist(err) {
		t.Fatalf("initial password file should be removed on non-fnOS upgrade, err=%v", err)
	}
	app.Close()

	customCfg := testConfig(t)
	st, err = store.Open(customCfg.DBPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.SetAdminPassword("my-own-password"); err != nil {
		t.Fatalf("seed custom password: %v", err)
	}
	st.Close()
	app, err = Open(customCfg, Options{})
	if err != nil {
		t.Fatalf("open custom password app: %v", err)
	}
	if !app.Store.HasAdminPassword() || !app.Server.ConsolePasswordEnabled() {
		t.Fatal("explicitly set password must be preserved on non-fnOS")
	}
	app.Close()

	// fnOS edition: always generates an initial password and forces protection.
	fnosCfg := testConfig(t)
	app, err = Open(fnosCfg, Options{RequireAdminPassword: true})
	if err != nil {
		t.Fatalf("open fnOS app: %v", err)
	}
	if !app.Store.HasAdminPassword() || !app.Server.ConsolePasswordEnabled() || !app.PwdCreated || app.InitialPwd != "123456" {
		t.Fatalf("fnOS must install and enforce the default initial password: created=%v initial=%q", app.PwdCreated, app.InitialPwd)
	}
	if _, err := os.Stat(filepath.Join(fnosCfg.DataDir, store.InitialPasswordFile)); err != nil {
		t.Fatalf("fnOS initial password file missing: %v", err)
	}
	app.Close()
}
func TestFnOSFreshInstallSeedsDefaultPasswordWithProtectionOff(t *testing.T) {
	cfg := testConfig(t)
	app, err := Open(cfg, Options{Edition: "fnos", DisableUpdater: true})
	if err != nil {
		t.Fatalf("open fnOS app: %v", err)
	}
	if !app.Store.HasAdminPassword() {
		t.Fatal("fnOS fresh install must seed the default admin password")
	}
	if !app.Store.VerifyAdminPassword("123456") {
		t.Fatal("fnOS fresh install must accept the default password 123456")
	}
	if app.Store.AdminPasswordEnabled() || app.Server.ConsolePasswordEnabled() {
		t.Fatal("fnOS fresh install must start with management password protection OFF")
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, store.InitialPasswordFile)); !os.IsNotExist(err) {
		t.Fatalf("fnOS fresh install must not create initial_password.txt, stat err=%v", err)
	}
	if err := app.Store.SetAdminPasswordEnabled(true); err != nil {
		t.Fatalf("enable protection: %v", err)
	}
	if !app.Server.ConsolePasswordEnabled() {
		t.Fatal("console protection must turn on after enabling")
	}
	app.Close()

	// Reopening must keep the owner's enabled state.
	app, err = Open(cfg, Options{Edition: "fnos", DisableUpdater: true})
	if err != nil {
		t.Fatalf("reopen fnOS app: %v", err)
	}
	defer app.Close()
	if !app.Store.AdminPasswordEnabled() || !app.Server.ConsolePasswordEnabled() {
		t.Fatal("enabled management password must persist across restarts")
	}
	if !app.Store.VerifyAdminPassword("123456") {
		t.Fatal("default password must remain until the owner changes it")
	}
}

func TestFixedEditionHasNoUpdaterAndUsesEmbeddedSources(t *testing.T) {
	cfg := testConfig(t)
	app, err := Open(cfg, Options{FixedEdition: true})
	if err != nil {
		t.Fatalf("open fixed edition: %v", err)
	}
	defer app.Close()
	if app.Updater != nil {
		t.Fatal("fixed edition must not create an updater service")
	}
	if app.Catalog == nil || app.Catalog.Status().Source != "default" || app.Catalog.Status().EnabledCount != 10 {
		t.Fatalf("fixed edition must apply embedded default catalog: %+v", app.Catalog)
	}
}
