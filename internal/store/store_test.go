package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/kaixin88/qidianpansou/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestUpsertKeywordPreservesRunMetaOnEdit(t *testing.T) {
	st := openTestStore(t)
	saved, err := st.UpsertKeywordSubscription(model.KeywordSubscription{
		Keyword:       "测试剧",
		AutoSearch:    true,
		IntervalHours: 6,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := st.UpdateKeywordRunMeta(saved.ID, "2026-12-22T10:00:00+08:00", "检查候选 2 条，新增推荐 1 条"); err != nil {
		t.Fatalf("update run meta: %v", err)
	}

	// Editing from the UI sends no last_run_at/last_summary; they must survive.
	_, err = st.UpsertKeywordSubscription(model.KeywordSubscription{
		ID:            saved.ID,
		Keyword:       "测试剧 第二季",
		AutoSearch:    false,
		IntervalHours: 12,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	list, err := st.ListKeywordSubscriptions()
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	got := list[0]
	if got.Keyword != "测试剧 第二季" || got.AutoSearch || got.IntervalHours != 12 {
		t.Fatalf("edit not applied: %+v", got)
	}
	if got.LastRunAt != "2026-12-22T10:00:00+08:00" || got.LastSummary == "" {
		t.Fatalf("run meta wiped by edit: %+v", got)
	}
}

func TestUpsertLinkPreservesStatusWhenNoCheckProvided(t *testing.T) {
	st := openTestStore(t)
	saved, err := st.UpsertLinkSubscription(model.LinkSubscription{
		Title:    "收藏",
		URL:      "https://pan.quark.cn/s/abc",
		Platform: model.PlatformQuark,
		ShareID:  "abc",
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := st.UpdateLinkSubStatus(saved.ID, model.StatusValid, "有效", "2026-12-22T10:00:00+08:00"); err != nil {
		t.Fatalf("update status: %v", err)
	}

	// Re-saving metadata without a fresh check must not reset the status.
	_, err = st.UpsertLinkSubscription(model.LinkSubscription{
		ID:       saved.ID,
		Title:    "改了备注",
		URL:      saved.URL,
		Platform: model.PlatformQuark,
		ShareID:  "abc",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	list, _ := st.ListLinkSubscriptions()
	if len(list) != 1 || list[0].Status != model.StatusValid || list[0].LastCheckedAt != "2026-12-22T10:00:00+08:00" {
		t.Fatalf("status reset by edit: %+v", list)
	}

	// A real check result (with checked_at) still overwrites the status.
	_, err = st.UpsertLinkSubscription(model.LinkSubscription{
		ID:            saved.ID,
		Title:         list[0].Title,
		URL:           saved.URL,
		Platform:      model.PlatformQuark,
		ShareID:       "abc",
		Status:        model.StatusInvalid,
		LastCheckedAt: "2026-12-22T12:00:00+08:00",
	})
	if err != nil {
		t.Fatalf("update with check: %v", err)
	}
	list, _ = st.ListLinkSubscriptions()
	if list[0].Status != model.StatusInvalid {
		t.Fatalf("checked status not applied: %+v", list[0])
	}
}

func TestLinkUpdateFieldsRoundTripAndAck(t *testing.T) {
	st := openTestStore(t)
	saved, err := st.UpsertLinkSubscription(model.LinkSubscription{
		Title:    "测试剧 合集",
		URL:      "https://pan.quark.cn/s/abc",
		Platform: model.PlatformQuark,
		ShareID:  "abc",
		Pwd:      "1234",
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	saved.Status = model.StatusValid
	saved.LastCheckedAt = "2026-12-22T10:00:00+08:00"
	saved.ContentSig = "sig-a"
	saved.ContentSummary = "2 个文件 · 200 MB"
	if err := st.UpdateLinkSubCheckResult(saved); err != nil {
		t.Fatalf("update check result: %v", err)
	}
	if got := st.CountLinkUpdates(); got != 0 {
		t.Fatalf("expected 0 updates after baseline, got %d", got)
	}

	saved.HasUpdate = true
	saved.UpdateNote = "分享内容有更新（2 个文件 → 3 个文件）"
	saved.UpdateAt = "2026-12-22T16:00:00+08:00"
	saved.ContentSig = "sig-b"
	saved.ContentSummary = "3 个文件 · 300 MB"
	if err := st.UpdateLinkSubCheckResult(saved); err != nil {
		t.Fatalf("update check result 2: %v", err)
	}
	if got := st.CountLinkUpdates(); got != 1 {
		t.Fatalf("expected 1 update, got %d", got)
	}
	list, err := st.ListLinkSubscriptions()
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	item := list[0]
	if !item.HasUpdate || item.UpdateNote == "" || item.ContentSig != "sig-b" || item.ContentSummary != "3 个文件 · 300 MB" {
		t.Fatalf("update fields not persisted: %+v", item)
	}

	if err := st.AckLinkSubscriptionUpdate(saved.ID); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if got := st.CountLinkUpdates(); got != 0 {
		t.Fatalf("expected 0 updates after ack, got %d", got)
	}
	list, _ = st.ListLinkSubscriptions()
	if list[0].HasUpdate {
		t.Fatalf("has_update should be cleared after ack: %+v", list[0])
	}
	if list[0].UpdateNote == "" {
		t.Fatalf("update note should be kept after ack: %+v", list[0])
	}
}

func TestMigrateAddsLinkUpdateColumnsToLegacyDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE link_subscriptions (
		id TEXT PRIMARY KEY, title TEXT NOT NULL, url TEXT NOT NULL, platform TEXT NOT NULL DEFAULT '',
		share_id TEXT NOT NULL DEFAULT '', pwd TEXT NOT NULL DEFAULT '', group_name TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '', auto_check INTEGER NOT NULL DEFAULT 1, status TEXT NOT NULL DEFAULT 'unchecked',
		status_msg TEXT NOT NULL DEFAULT '', last_checked_at TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO link_subscriptions(id, title, url, platform, share_id, auto_check, status, created_at, updated_at)
		VALUES('ls_old', '旧收藏', 'https://pan.quark.cn/s/old', 'quark', 'old', 1, 'valid', '2026-01-01T00:00:00+08:00', '2026-01-01T00:00:00+08:00')`); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	_ = db.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	defer st.Close()
	list, err := st.ListLinkSubscriptions()
	if err != nil {
		t.Fatalf("list after migration: %v", err)
	}
	if len(list) != 1 || list[0].ID != "ls_old" || list[0].Title != "旧收藏" || list[0].HasUpdate {
		t.Fatalf("legacy bookmark not preserved: %+v", list)
	}
	// New fields must be writable after migration.
	list[0].HasUpdate = true
	list[0].UpdateNote = "链接已失效"
	list[0].ContentSig = "sig"
	if err := st.UpdateLinkSubCheckResult(list[0]); err != nil {
		t.Fatalf("update migrated row: %v", err)
	}
	if got := st.CountLinkUpdates(); got != 1 {
		t.Fatalf("expected 1 update on migrated db, got %d", got)
	}
}

func TestEnsureDefaultAPIKeyReturnsExactOverride(t *testing.T) {
	st := openTestStore(t)
	first, err := st.CreateAPIKey("已有密钥")
	if err != nil {
		t.Fatalf("create key: %v", err)
	}
	rec, err := st.EnsureDefaultAPIKey(first.KeyValue)
	if err != nil {
		t.Fatalf("ensure override: %v", err)
	}
	if rec.KeyValue != first.KeyValue || rec.ID != first.ID {
		t.Fatalf("expected exact override key %+v, got %+v", first, rec)
	}
}

func TestEnsureAdminPasswordGeneratesAndPersists(t *testing.T) {
	st := openTestStore(t)
	dir := t.TempDir()
	if st.HasAdminPassword() {
		t.Fatal("fresh store should not have an admin password yet")
	}
	if st.VerifyAdminPassword("") {
		t.Fatal("empty password must never pass verification without a hash")
	}
	pw, created, err := st.EnsureAdminPassword(dir)
	if err != nil || !created || pw != DefaultInitialAdminPassword {
		t.Fatalf("ensure: pw=%q created=%v err=%v", pw, created, err)
	}
	if !st.HasAdminPassword() || !st.VerifyAdminPassword(pw) || st.VerifyAdminPassword("wrong") || st.VerifyAdminPassword("") {
		t.Fatal("generated password should verify and reject wrong/empty input")
	}
	raw, err := os.ReadFile(filepath.Join(dir, InitialPasswordFile))
	if err != nil {
		t.Fatalf("read initial password file: %v", err)
	}
	if !strings.Contains(string(raw), pw) {
		t.Fatalf("initial password file does not contain generated password")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, InitialPasswordFile))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("initial password file perm = %v err=%v", info.Mode().Perm(), err)
		}
	}
	if pw2, created2, err := st.EnsureAdminPassword(dir); err != nil || created2 || pw2 != "" {
		t.Fatalf("second ensure must be a no-op, got %q %v %v", pw2, created2, err)
	}
	if err := st.SetAdminPassword(""); err == nil {
		t.Fatal("clearing admin password must be rejected")
	}
	ClearInitialPasswordFile(dir)
	if _, err := os.Stat(filepath.Join(dir, InitialPasswordFile)); !os.IsNotExist(err) {
		t.Fatalf("initial password file should be removed, stat err=%v", err)
	}
	if err := st.ClearAdminPassword(); err != nil || st.HasAdminPassword() {
		t.Fatalf("clear admin password: err=%v has=%v", err, st.HasAdminPassword())
	}
}

func TestEnsureAdminPasswordMigratesLegacyInitialFile(t *testing.T) {
	st := openTestStore(t)
	dir := t.TempDir()
	if err := st.SetAdminPassword("LegacyRandom1"); err != nil {
		t.Fatalf("set legacy password: %v", err)
	}
	if err := writeInitialPasswordFile(filepath.Join(dir, InitialPasswordFile), "LegacyRandom1"); err != nil {
		t.Fatalf("write legacy initial file: %v", err)
	}
	pw, created, err := st.EnsureAdminPassword(dir)
	if err != nil || !created || pw != DefaultInitialAdminPassword || !st.VerifyAdminPassword(DefaultInitialAdminPassword) {
		t.Fatalf("legacy initial password should migrate to default: pw=%q created=%v err=%v", pw, created, err)
	}

	st2 := openTestStore(t)
	dir2 := t.TempDir()
	if err := st2.SetAdminPassword("custom-password"); err != nil {
		t.Fatalf("set custom password: %v", err)
	}
	if pw2, created2, err := st2.EnsureAdminPassword(dir2); err != nil || created2 || pw2 != "" || !st2.VerifyAdminPassword("custom-password") {
		t.Fatalf("changed custom password must not be reset: pw=%q created=%v err=%v", pw2, created2, err)
	}
}
