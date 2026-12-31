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
}

func TestFnOSInitialPasswordPolicy(t *testing.T) {
	for _, opts := range []Options{
		{RequireAdminPassword: true, Edition: "fnos", DisableUpdater: true},
		{Edition: "fnos", DisableUpdater: true},
	} {
		cfg := testConfig(t)
		app, err := Open(cfg, opts)
		if err != nil {
			t.Fatalf("open fnOS app: %v", err)
		}
		// Console protection is on (fail-closed) with the documented initial
		// password available without any hidden file or log secret.
		if !app.Server.ConsolePasswordEnabled() || !app.Store.AdminPasswordEnabled() {
			t.Fatal("fnOS must keep management-password protection enabled")
		}
		if !app.Store.HasAdminPassword() || !app.Store.VerifyAdminPassword(store.DefaultInitialAdminPassword) {
			t.Fatal("fnOS fresh install must seed the documented initial password 123456")
		}
		if _, err := os.Stat(filepath.Join(cfg.DataDir, store.InitialPasswordFile)); !os.IsNotExist(err) {
			t.Fatalf("fnOS fresh install must not create initial_password.txt: stat err=%v", err)
		}
		if err := app.Store.SetAdminPassword("StrongPass123"); err != nil {
			t.Fatalf("set owner password: %v", err)
		}
		app.Close()

		// Reopening preserves the owner-set password and still creates no file.
		app, err = Open(cfg, Options{Edition: "fnos", DisableUpdater: true})
		if err != nil {
			t.Fatalf("reopen fnOS app: %v", err)
		}
		if !app.Store.HasAdminPassword() || !app.Store.VerifyAdminPassword("StrongPass123") || !app.Store.AdminPasswordEnabled() {
			t.Fatal("owner-set fnOS password must persist across restarts")
		}
		if _, err := os.Stat(filepath.Join(cfg.DataDir, store.InitialPasswordFile)); !os.IsNotExist(err) {
			t.Fatalf("reopening with a custom password must not leave initial_password.txt, stat err=%v", err)
		}
		app.Close()
	}
}

func TestFnOSLegacyPasswordMigration(t *testing.T) {
	// Upgrading from the old fixed default password keeps the known initial
	// password and protection on (no hidden replacement password).
	legacyCfg := testConfig(t)
	st, err := store.Open(legacyCfg.DBPath)
	if err != nil {
		t.Fatalf("open legacy store: %v", err)
	}
	if err := st.SetAdminPassword(store.DefaultInitialAdminPassword); err != nil {
		t.Fatalf("seed legacy password: %v", err)
	}
	if err := st.SetAdminPasswordEnabled(true); err != nil {
		t.Fatalf("seed legacy enabled: %v", err)
	}
	st.Close()
	legacyApp, err := Open(legacyCfg, Options{Edition: "fnos", DisableUpdater: true})
	if err != nil {
		t.Fatalf("open legacy fnOS app: %v", err)
	}
	defer legacyApp.Close()
	if !legacyApp.Store.HasAdminPassword() || !legacyApp.Store.VerifyAdminPassword(store.DefaultInitialAdminPassword) {
		t.Fatal("legacy default password 123456 must remain the initial password on fnOS")
	}
	if !legacyApp.Server.ConsolePasswordEnabled() {
		t.Fatal("legacy fnOS upgrade must keep protection enabled")
	}
	if _, err := os.Stat(filepath.Join(legacyCfg.DataDir, store.InitialPasswordFile)); !os.IsNotExist(err) {
		t.Fatalf("legacy fnOS upgrade must not write an initial password file, stat err=%v", err)
	}

	// Upgrading from the random-initial-password build replaces the untouched
	// random initial password (with initial_password.txt) by the known default.
	initialCfg := testConfig(t)
	st, err = store.Open(initialCfg.DBPath)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	if err := st.SetAdminPassword("RandomInit1234"); err != nil {
		t.Fatalf("seed random initial password: %v", err)
	}
	if err := st.SetAdminPasswordEnabled(true); err != nil {
		t.Fatalf("seed initial enabled: %v", err)
	}
	st.Close()
	initFile := filepath.Join(initialCfg.DataDir, store.InitialPasswordFile)
	if err := os.WriteFile(initFile, []byte("初始管理密码：RandomInit1234\n"), 0o600); err != nil {
		t.Fatalf("write legacy initial file: %v", err)
	}
	initApp, err := Open(initialCfg, Options{Edition: "fnos", DisableUpdater: true})
	if err != nil {
		t.Fatalf("open initial-password fnOS app: %v", err)
	}
	defer initApp.Close()
	if initApp.Store.VerifyAdminPassword("RandomInit1234") {
		t.Fatal("untouched random initial password must be replaced on fnOS upgrade")
	}
	if !initApp.Store.VerifyAdminPassword(store.DefaultInitialAdminPassword) {
		t.Fatal("fnOS upgrade must restore the known initial password 123456")
	}
	if _, err := os.Stat(initFile); !os.IsNotExist(err) {
		t.Fatalf("initial_password.txt must be removed on fnOS upgrade, stat err=%v", err)
	}

	// Existing custom passwords (owner changed the initial password, so no
	// initial_password.txt exists) are preserved and protection stays on.
	customCfg := testConfig(t)
	st, err = store.Open(customCfg.DBPath)
	if err != nil {
		t.Fatalf("open custom store: %v", err)
	}
	if err := st.SetAdminPassword("OwnerCustom456"); err != nil {
		t.Fatalf("seed custom password: %v", err)
	}
	st.Close()
	customApp, err := Open(customCfg, Options{Edition: "fnos", DisableUpdater: true})
	if err != nil {
		t.Fatalf("open custom fnOS app: %v", err)
	}
	defer customApp.Close()
	if !customApp.Store.HasAdminPassword() || !customApp.Store.VerifyAdminPassword("OwnerCustom456") || !customApp.Store.AdminPasswordEnabled() {
		t.Fatal("existing custom fnOS password must be preserved and protection forced on")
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
