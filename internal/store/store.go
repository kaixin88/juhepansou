package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"

	"github.com/kaixin88/qidianpansou/internal/model"
)

// Store wraps pure-Go SQLite persistence.
type Store struct {
	db *sql.DB
	// lastUsedSync throttles api_keys.last_used_at writes (see ValidateAPIKey).
	lastUsedMu   sync.Mutex
	lastUsedSync map[string]time.Time
}

const (
	lastUsedSyncInterval   = time.Minute
	lastUsedSyncMaxEntries = 1024
)

// VerifyCacheEntry holds a cached anonymous link verification result.
type VerifyCacheEntry struct {
	LinkKey   string
	Platform  string
	URL       string
	Status    string
	StatusMsg string
	UpdatedAt string
	CheckedAt time.Time
	ExpiresAt time.Time
}

// Open initializes SQLite database and runs idempotent migrations.
func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	s := &Store{db: db, lastUsedSync: make(map[string]time.Time)}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.seedDefaults(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS plugins (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'web',
			enabled INTEGER NOT NULL DEFAULT 1,
			priority INTEGER NOT NULL DEFAULT 50,
			level INTEGER NOT NULL DEFAULT 2,
			base_url TEXT NOT NULL DEFAULT '',
			need_proxy INTEGER NOT NULL DEFAULT 0,
			note TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS api_keys (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			key_value TEXT NOT NULL UNIQUE,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			last_used_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS verify_cache (
			link_key TEXT PRIMARY KEY,
			platform TEXT NOT NULL,
			url TEXT NOT NULL,
			status TEXT NOT NULL,
			status_msg TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT '',
			checked_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS link_subscriptions (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			url TEXT NOT NULL,
			platform TEXT NOT NULL,
			share_id TEXT NOT NULL,
			pwd TEXT NOT NULL DEFAULT '',
			group_name TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			auto_check INTEGER NOT NULL DEFAULT 1,
			status TEXT NOT NULL DEFAULT 'unchecked',
			status_msg TEXT NOT NULL DEFAULT '',
			last_checked_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS keyword_subscriptions (
			id TEXT PRIMARY KEY,
			keyword TEXT NOT NULL,
			aliases_json TEXT NOT NULL DEFAULT '[]',
			category TEXT NOT NULL DEFAULT '剧集',
			preferred_platforms_json TEXT NOT NULL DEFAULT '[]',
			include_terms_json TEXT NOT NULL DEFAULT '[]',
			exclude_terms_json TEXT NOT NULL DEFAULT '[]',
			auto_search INTEGER NOT NULL DEFAULT 1,
			interval_hours INTEGER NOT NULL DEFAULT 6,
			last_run_at TEXT NOT NULL DEFAULT '',
			last_summary TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS subscription_updates (
			id TEXT PRIMARY KEY,
			subscription_id TEXT NOT NULL,
			title TEXT NOT NULL,
			platform TEXT NOT NULL,
			url TEXT NOT NULL,
			share_id TEXT NOT NULL,
			pwd TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL,
			from_static INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'unchecked',
			score REAL NOT NULL DEFAULT 0,
			state TEXT NOT NULL DEFAULT 'unread',
			resource_size TEXT NOT NULL DEFAULT '',
			discovered_at TEXT NOT NULL,
			UNIQUE(subscription_id, platform, share_id)
		)`,
		`CREATE TABLE IF NOT EXISTS query_cache (
			cache_key TEXT PRIMARY KEY,
			payload_json TEXT NOT NULL,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sub_updates_sub ON subscription_updates(subscription_id, state)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate failed: %w", err)
		}
	}
	// Backward-compatible additive migration for existing databases: old
	// installations must keep their bookmarks and gain the update-tracking
	// columns without losing data.
	cols := []struct{ name, ddl string }{
		{"has_update", "INTEGER NOT NULL DEFAULT 0"},
		{"update_note", "TEXT NOT NULL DEFAULT ''"},
		{"update_at", "TEXT NOT NULL DEFAULT ''"},
		{"content_sig", "TEXT NOT NULL DEFAULT ''"},
		{"content_summary", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, c := range cols {
		if err := s.ensureColumn("link_subscriptions", c.name, c.ddl); err != nil {
			return fmt.Errorf("migrate link_subscriptions.%s failed: %w", c.name, err)
		}
	}
	if err := s.ensureColumn("verify_cache", "updated_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("migrate verify_cache.updated_at failed: %w", err)
	}
	if err := s.ensureColumn("plugins", "level", "INTEGER NOT NULL DEFAULT 2"); err != nil {
		return fmt.Errorf("migrate plugins.level failed: %w", err)
	}
	return nil
}

// ensureColumn adds a column to an existing table when it does not exist yet.
func (s *Store) ensureColumn(table, column, ddl string) error {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + ddl)
	return err
}

func (s *Store) seedDefaults() error {
	// Seed default settings if absent.
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM settings WHERE key='app_settings'`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if err := s.SaveSettings(model.DefaultSettings()); err != nil {
			return err
		}
	}

	// Seed built-in PanSou-style plugins metadata if absent.
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM plugins`).Scan(&count); err != nil {
		return err
	}
	defaults := []model.PluginConfig{
		{ID: "ikantv", Name: "爱看公开源", Kind: "web", Enabled: true, Priority: 62, BaseURL: "https://api.naspt.vip", NeedProxy: false, Note: "公开 JSON 搜索源"},
		{ID: "melost", Name: "影盘社公开源", Kind: "web", Enabled: true, Priority: 60, BaseURL: "https://www.melost.cn", NeedProxy: false, Note: "公开 JSON 搜索源"},
		{ID: "meitizy", Name: "美体影视资源", Kind: "web", Enabled: true, Priority: 66, BaseURL: "https://apis.451024.xyz", NeedProxy: false, Note: "公开 JSON 搜索源，影视、学习、软件多类覆盖"},
		{ID: "xiaoyu", Name: "小鱼影视搜索", Kind: "web", Enabled: true, Priority: 64, BaseURL: "https://xykmovie.com", NeedProxy: false, Note: "公开网页搜索源，多网盘链接"},
		{ID: "haitunsou", Name: "海豚搜", Kind: "web", Enabled: true, Priority: 63, BaseURL: "https://www.haitunsou.com", NeedProxy: false, Note: "公开网页搜索源，夸克等网盘资源"},
		{ID: "miosou", Name: "米欧搜", Kind: "web", Enabled: true, Priority: 61, BaseURL: "https://miosou.cc", NeedProxy: false, Note: "公开聚合搜索源，影视、考研、软件覆盖强"},
		{ID: "huban", Name: "湖伴搜索", Kind: "web", Enabled: true, Priority: 59, BaseURL: "http://xhban.xyz:20720", NeedProxy: false, Note: "公开网页搜索源，多节点自动选择"},
		{ID: "jutoushe", Name: "剧透社", Kind: "web", Enabled: true, Priority: 57, BaseURL: "https://1.star2.cn", NeedProxy: false, Note: "公开网页搜索源，影视资源为主"},
		{ID: "quarkres", Name: "热门夸克资源", Kind: "web", Enabled: false, Priority: 58, BaseURL: "https://squark.cc.cd", NeedProxy: false, Note: "公开 JSON 搜索源（上游长期不可用，默认关闭）"},
		{ID: "pansou_public", Name: "PanSou 公共聚合源", Kind: "external_api", Enabled: true, Priority: 70, BaseURL: "https://so.252035.xyz", NeedProxy: false, Note: "公开 PanSou 聚合接口，覆盖影视/学习/软件等多网盘资源"},
		{ID: "pan666_web", Name: "Pan666 公开搜索", Kind: "web", Enabled: false, Priority: 50, BaseURL: "https://pan666.net", NeedProxy: false, Note: "内置 PanSou 风格网页插件（当前上游 404，默认关闭）"},
		{ID: "panyq_web", Name: "网盘搜公开节点", Kind: "web", Enabled: false, Priority: 48, BaseURL: "https://www.pansearch.me", NeedProxy: false, Note: "内置多网盘聚合网页插件"},
		{ID: "ext_pansou_api", Name: "外部 PanSou / 自定义 API", Kind: "external_api", Enabled: false, Priority: 60, BaseURL: "http://host.docker.internal:18899", NeedProxy: false, Note: "可选扩展：填入任意兼容 PanSou 的 HTTP API 地址（如本机 PanSou/快影内置 18899）"},
	}
	if count == 0 {
		for _, p := range defaults {
			if err := s.UpsertPlugin(p); err != nil {
				return err
			}
		}
	} else {
		// Backward-compatible migration: add newly introduced default plugins
		// if they do not exist yet, without overwriting user's edits.
		for _, p := range defaults {
			var exists int
			_ = s.db.QueryRow(`SELECT COUNT(1) FROM plugins WHERE id=?`, p.ID).Scan(&exists)
			if exists == 0 {
				if err := s.UpsertPlugin(p); err != nil {
					return err
				}
			}
		}
		// 上游已确认 404 的内置源做一次安全迁移；如果用户曾手动改过
		// BaseURL，则视为自定义配置，不覆盖。
		// 宝库在线 API 插件已随静态分片体系一起下线：移除旧的插件记录。
		_, _ = s.db.Exec(`DELETE FROM plugins WHERE id='baoku_api'`)
		// 已下线的旧镜像插件记录不再保留。
		_, _ = s.db.Exec(`DELETE FROM plugins WHERE kind='tg'`)
		_, _ = s.db.Exec(`UPDATE plugins SET enabled=0
			WHERE id='quarkres'
			  AND base_url='https://squark.cc.cd'
			  AND enabled=1`)
	}

	return nil
}

// --- Settings & Admin Password ---

func (s *Store) GetSettings() (model.AppSettings, error) {
	def := model.DefaultSettings()
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key='app_settings'`).Scan(&raw)
	if err == sql.ErrNoRows {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	_ = json.Unmarshal([]byte(raw), &def)
	if def.Pan99Level < 1 {
		def.Pan99Level = 1
	}
	def.AdminPasswordEnabled = s.AdminPasswordEnabled()
	return def, nil
}

func (s *Store) SaveSettings(cfg model.AppSettings) error {
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(key, value) VALUES('app_settings', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b))
	return err
}

func (s *Store) getRawSetting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) setRawSetting(key, val string) error {
	if val == "" {
		_, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, key)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, val)
	return err
}

// GetRawSetting reads an internal settings-table value (used by cloud config
// and update caches). Missing keys return an empty string.
func (s *Store) GetRawSetting(key string) string {
	v, _ := s.getRawSetting(key)
	return v
}

// SetRawSetting writes or deletes (empty value) an internal settings entry.
func (s *Store) SetRawSetting(key, val string) error {
	return s.setRawSetting(key, val)
}

func (s *Store) HasAdminPassword() bool {
	return s.AdminPasswordHash() != ""
}

// AdminPasswordEnabled reports whether console password protection is
// currently turned on. On non-fnOS platforms a stored password hash alone
// does not enable protection unless the switch is on; fnOS forces protection
// on at the server level and uses first-run setup when no hash exists.
func (s *Store) AdminPasswordEnabled() bool {
	return s.GetRawSetting("admin_password_enabled") == "true"
}

// SetAdminPasswordEnabled turns console password protection on or off. The
// stored password hash is kept when switching off so the owner can re-enable
// protection without having to reset the password.
func (s *Store) SetAdminPasswordEnabled(enabled bool) error {
	if enabled {
		return s.setRawSetting("admin_password_enabled", "true")
	}
	return s.setRawSetting("admin_password_enabled", "false")
}

// AdminPasswordHash returns the stored bcrypt hash ("" when no password set).
func (s *Store) AdminPasswordHash() string {
	h, _ := s.getRawSetting("admin_password_hash")
	return h
}

func (s *Store) SetAdminPassword(plain string) error {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return fmt.Errorf("管理密码不能为空")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.setRawSetting("admin_password_hash", string(hash))
}

// ClearAdminPassword removes the configured admin password. Console protection
// on non-fnOS platforms is optional, so the owner can turn it off explicitly.
func (s *Store) ClearAdminPassword() error {
	if err := s.setRawSetting("admin_password_hash", ""); err != nil {
		return err
	}
	return s.SetAdminPasswordEnabled(false)
}

// VerifyAdminPassword checks plain against the stored hash. When no password
// hash exists (corrupted or tampered database) it refuses access instead of
// falling back to passwordless mode.
func (s *Store) VerifyAdminPassword(plain string) bool {
	h, err := s.getRawSetting("admin_password_hash")
	if err != nil || h == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(h), []byte(plain)) == nil
}

// InitialPasswordFile is the file name under the data directory that holds the
// default first-run admin password until the user changes it.
const InitialPasswordFile = "initial_password.txt"

// DefaultInitialAdminPassword is the documented first-run password for the
// fnOS edition. Users are expected to change it after the first login.
const DefaultInitialAdminPassword = "123456"

// EnsureAdminPassword makes sure the console is always protected by an admin
// password. If no password is configured yet (fresh install or upgrade from a
// passwordless version), it installs the documented default password, stores
// its bcrypt hash and writes the plaintext to <dataDir>/initial_password.txt
// (0600) so the local NAS owner can read it and change it after login. If an
// earlier build's untouched auto-generated initial password file is still
// present, it is migrated to the documented default password as well.
func (s *Store) EnsureAdminPassword(dataDir string) (initial string, created bool, err error) {
	initial = DefaultInitialAdminPassword
	if s.AdminPasswordHash() != "" {
		if dataDir != "" {
			path := filepath.Join(dataDir, InitialPasswordFile)
			if _, statErr := os.Stat(path); statErr == nil && !s.VerifyAdminPassword(initial) {
				if err := s.SetAdminPassword(initial); err != nil {
					return "", false, err
				}
				if err := writeInitialPasswordFile(path, initial); err != nil {
					return initial, true, err
				}
				return initial, true, nil
			}
		}
		return "", false, nil
	}
	if err := s.SetAdminPassword(initial); err != nil {
		return "", false, err
	}
	if dataDir != "" {
		if err := writeInitialPasswordFile(filepath.Join(dataDir, InitialPasswordFile), initial); err != nil {
			return initial, true, err
		}
	}
	return initial, true, nil
}

func writeInitialPasswordFile(path, initial string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := "初始管理密码：" + initial + "\n\n首次登录后请在「设置」中修改管理密码；修改成功后本文件会自动删除。\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

const securePasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// GenerateSecureAdminPassword returns a random 12-character password using a
// confusion-free alphabet with both letters and digits (well within bcrypt's
// 72-byte limit).
func GenerateSecureAdminPassword() (string, error) {
	max := big.NewInt(int64(len(securePasswordAlphabet)))
	buf := make([]byte, 12)
	for {
		for i := range buf {
			n, err := rand.Int(rand.Reader, max)
			if err != nil {
				return "", err
			}
			buf[i] = securePasswordAlphabet[n.Int64()]
		}
		pw := string(buf)
		hasLetter, hasDigit := false, false
		for _, r := range pw {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				hasLetter = true
			}
			if r >= '0' && r <= '9' {
				hasDigit = true
			}
		}
		if hasLetter && hasDigit {
			return pw, nil
		}
	}
}

// EnsureSecureAdminPassword seeds a strong random initial admin password when
// no password exists (used by fnOS to keep protection enabled from first boot).
// The plaintext is written to <dataDir>/initial_password.txt (0600) so the NAS
// owner can log in and change it.
func (s *Store) EnsureSecureAdminPassword(dataDir string) (initial string, created bool, err error) {
	if s.AdminPasswordHash() != "" {
		return "", false, nil
	}
	initial, err = GenerateSecureAdminPassword()
	if err != nil {
		return "", false, err
	}
	if err := s.SetAdminPassword(initial); err != nil {
		return "", false, err
	}
	if dataDir != "" {
		if err := writeInitialPasswordFile(filepath.Join(dataDir, InitialPasswordFile), initial); err != nil {
			return initial, true, err
		}
	}
	return initial, true, nil
}

// ClearInitialPasswordFile removes the first-run password file after the user
// has changed the admin password.
func ClearInitialPasswordFile(dataDir string) {
	if dataDir == "" {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, InitialPasswordFile))
}

func (s *Store) GetOrCreateSessionSecret() (string, error) {
	sec, err := s.getRawSetting("session_secret")
	if err != nil {
		return "", err
	}
	if sec != "" {
		return sec, nil
	}
	sec = randomHex(32)
	if err := s.setRawSetting("session_secret", sec); err != nil {
		return "", err
	}
	return sec, nil
}

// --- API Keys ---

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func maskKey(k string) string {
	if len(k) <= 10 {
		return "****"
	}
	return k[:6] + "••••••••" + k[len(k)-4:]
}

func (s *Store) EnsureDefaultAPIKey(override string) (model.APIKeyRecord, error) {
	if override != "" {
		var exists int
		_ = s.db.QueryRow(`SELECT COUNT(1) FROM api_keys WHERE key_value=?`, override).Scan(&exists)
		if exists != 0 {
			// The override already exists (e.g. created from the console): return
			// that exact key instead of an arbitrary first key in the table.
			if rec, ok := s.findAPIKeyByValue(override); ok {
				return rec, nil
			}
		} else {
			rec := model.APIKeyRecord{
				ID:        "env-default",
				Name:      "环境变量默认密钥",
				KeyValue:  override,
				KeyMasked: maskKey(override),
				Enabled:   true,
				CreatedAt: model.NowISO(),
			}
			_, err := s.db.Exec(`INSERT INTO api_keys(id, name, key_value, enabled, created_at, last_used_at)
				VALUES(?, ?, ?, 1, ?, '')
				ON CONFLICT(id) DO UPDATE SET key_value=excluded.key_value, enabled=1`,
				rec.ID, rec.Name, rec.KeyValue, rec.CreatedAt)
			return rec, err
		}
	}
	keys, err := s.ListAPIKeys(true)
	if err != nil {
		return model.APIKeyRecord{}, err
	}
	if len(keys) > 0 {
		return keys[0], nil
	}
	return s.CreateAPIKey("默认密钥 (NAS 控制台)")
}

func (s *Store) findAPIKeyByValue(keyVal string) (model.APIKeyRecord, bool) {
	var r model.APIKeyRecord
	var en int
	err := s.db.QueryRow(`SELECT id, name, key_value, enabled, created_at, last_used_at FROM api_keys WHERE key_value=?`, keyVal).
		Scan(&r.ID, &r.Name, &r.KeyValue, &en, &r.CreatedAt, &r.LastUsedAt)
	if err != nil {
		return model.APIKeyRecord{}, false
	}
	r.Enabled = en == 1
	r.KeyMasked = maskKey(r.KeyValue)
	return r, true
}

func (s *Store) CreateAPIKey(name string) (model.APIKeyRecord, error) {
	if strings.TrimSpace(name) == "" {
		name = "API 密钥"
	}
	keyVal := "ag_" + randomHex(20)
	rec := model.APIKeyRecord{
		ID:        "k_" + randomHex(6),
		Name:      strings.TrimSpace(name),
		KeyValue:  keyVal,
		KeyMasked: maskKey(keyVal),
		Enabled:   true,
		CreatedAt: model.NowISO(),
	}
	_, err := s.db.Exec(`INSERT INTO api_keys(id, name, key_value, enabled, created_at, last_used_at) VALUES(?, ?, ?, 1, ?, '')`,
		rec.ID, rec.Name, rec.KeyValue, rec.CreatedAt)
	return rec, err
}

func (s *Store) ListAPIKeys(includeSecret bool) ([]model.APIKeyRecord, error) {
	rows, err := s.db.Query(`SELECT id, name, key_value, enabled, created_at, last_used_at FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.APIKeyRecord
	for rows.Next() {
		var r model.APIKeyRecord
		var keyVal string
		var en int
		if err := rows.Scan(&r.ID, &r.Name, &keyVal, &en, &r.CreatedAt, &r.LastUsedAt); err != nil {
			return nil, err
		}
		r.Enabled = en == 1
		r.KeyMasked = maskKey(keyVal)
		if includeSecret {
			r.KeyValue = keyVal
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) RotateAPIKey(id string) (model.APIKeyRecord, error) {
	newVal := "ag_" + randomHex(20)
	res, err := s.db.Exec(`UPDATE api_keys SET key_value=?, enabled=1 WHERE id=?`, newVal, id)
	if err != nil {
		return model.APIKeyRecord{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return model.APIKeyRecord{}, sql.ErrNoRows
	}
	var r model.APIKeyRecord
	var en int
	err = s.db.QueryRow(`SELECT id, name, key_value, enabled, created_at, last_used_at FROM api_keys WHERE id=?`, id).
		Scan(&r.ID, &r.Name, &r.KeyValue, &en, &r.CreatedAt, &r.LastUsedAt)
	r.Enabled = en == 1
	r.KeyMasked = maskKey(r.KeyValue)
	return r, err
}

func (s *Store) DeleteAPIKey(id string) error {
	_, err := s.db.Exec(`DELETE FROM api_keys WHERE id=?`, id)
	return err
}

// ValidateAPIKey checks the key and refreshes last_used_at at most once per
// minute per key, so busy API traffic does not turn every request into a write.
func (s *Store) ValidateAPIKey(candidate string) bool {
	c := strings.TrimSpace(candidate)
	if c == "" {
		return false
	}
	var id string
	err := s.db.QueryRow(`SELECT id FROM api_keys WHERE key_value=? AND enabled=1`, c).Scan(&id)
	if err != nil {
		return false
	}
	now := time.Now()
	s.lastUsedMu.Lock()
	if t, ok := s.lastUsedSync[id]; !ok || now.Sub(t) >= lastUsedSyncInterval {
		s.lastUsedSync[id] = now
		s.lastUsedMu.Unlock()
		_, _ = s.db.Exec(`UPDATE api_keys SET last_used_at=? WHERE id=?`, model.NowISO(), id)
		return true
	}
	s.lastUsedMu.Unlock()
	return true
}

// PruneExpiredCache deletes rows whose TTL has passed so the SQLite file does
// not grow forever. Safe to call on a schedule; errors are returned for logging.
func (s *Store) PruneExpiredCache() error {
	now := time.Now().Unix()
	if _, err := s.db.Exec(`DELETE FROM verify_cache WHERE expires_at < ?`, now); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM query_cache WHERE expires_at < ?`, now); err != nil {
		return err
	}
	s.lastUsedMu.Lock()
	if len(s.lastUsedSync) > lastUsedSyncMaxEntries {
		s.lastUsedSync = make(map[string]time.Time)
	}
	s.lastUsedMu.Unlock()
	return nil
}

// --- Built-in Plugins ---

func (s *Store) ListPlugins() ([]model.PluginConfig, error) {
	rows, err := s.db.Query(`SELECT id, name, kind, enabled, priority, level, base_url, need_proxy, note FROM plugins ORDER BY level ASC, priority DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.PluginConfig
	for rows.Next() {
		var p model.PluginConfig
		var en, np int
		if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &en, &p.Priority, &p.Level, &p.BaseURL, &np, &p.Note); err != nil {
			return nil, err
		}
		p.Enabled = en == 1
		p.NeedProxy = np == 1
		if p.Level < 1 {
			p.Level = 2
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) UpsertPlugin(p model.PluginConfig) error {
	en, np := 0, 0
	if p.Enabled {
		en = 1
	}
	if p.NeedProxy {
		np = 1
	}
	if p.Level < 1 {
		p.Level = 2
	}
	if p.Level > 5 {
		p.Level = 5
	}
	_, err := s.db.Exec(`INSERT INTO plugins(id, name, kind, enabled, priority, level, base_url, need_proxy, note)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		name=excluded.name, kind=excluded.kind, enabled=excluded.enabled, priority=excluded.priority,
		level=excluded.level, base_url=excluded.base_url, need_proxy=excluded.need_proxy, note=excluded.note`,
		p.ID, p.Name, p.Kind, en, p.Priority, p.Level, p.BaseURL, np, p.Note)
	return err
}

// --- Verify Cache ---

func (s *Store) GetVerifyCache(linkKey string) (*VerifyCacheEntry, bool) {
	var e VerifyCacheEntry
	var checked, expires int64
	err := s.db.QueryRow(`SELECT link_key, platform, url, status, status_msg, updated_at, checked_at, expires_at FROM verify_cache WHERE link_key=?`, linkKey).
		Scan(&e.LinkKey, &e.Platform, &e.URL, &e.Status, &e.StatusMsg, &e.UpdatedAt, &checked, &expires)
	if err != nil {
		return nil, false
	}
	e.CheckedAt = time.Unix(checked, 0)
	e.ExpiresAt = time.Unix(expires, 0)
	if time.Now().After(e.ExpiresAt) {
		return nil, false
	}
	return &e, true
}

func (s *Store) PutVerifyCache(e VerifyCacheEntry) error {
	_, err := s.db.Exec(`INSERT INTO verify_cache(link_key, platform, url, status, status_msg, updated_at, checked_at, expires_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(link_key) DO UPDATE SET
		status=excluded.status, status_msg=excluded.status_msg, updated_at=excluded.updated_at,
		checked_at=excluded.checked_at, expires_at=excluded.expires_at`,
		e.LinkKey, e.Platform, e.URL, e.Status, e.StatusMsg, e.UpdatedAt, e.CheckedAt.Unix(), e.ExpiresAt.Unix())
	return err
}

func (s *Store) ClearVerifyCache() error {
	_, err := s.db.Exec(`DELETE FROM verify_cache`)
	return err
}

// --- Query Cache ---

func (s *Store) GetQueryCache(key string) (string, bool) {
	var payload string
	var expires int64
	err := s.db.QueryRow(`SELECT payload_json, expires_at FROM query_cache WHERE cache_key=?`, key).Scan(&payload, &expires)
	if err != nil || time.Now().Unix() > expires {
		return "", false
	}
	return payload, true
}

func (s *Store) PutQueryCache(key, payload string, ttl time.Duration) error {
	_, err := s.db.Exec(`INSERT INTO query_cache(cache_key, payload_json, expires_at) VALUES(?, ?, ?)
		ON CONFLICT(cache_key) DO UPDATE SET payload_json=excluded.payload_json, expires_at=excluded.expires_at`,
		key, payload, time.Now().Add(ttl).Unix())
	return err
}

// --- Link Subscriptions ---

func (s *Store) ListLinkSubscriptions() ([]model.LinkSubscription, error) {
	rows, err := s.db.Query(`SELECT id, title, url, platform, share_id, pwd, group_name, note, auto_check,
		status, status_msg, last_checked_at, has_update, update_note, update_at, content_sig, content_summary,
		created_at, updated_at
		FROM link_subscriptions
		WHERE platform <> 'magnet' AND lower(url) NOT LIKE 'magnet:%'
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.LinkSubscription
	for rows.Next() {
		var r model.LinkSubscription
		var ac, hu int
		if err := rows.Scan(&r.ID, &r.Title, &r.URL, &r.Platform, &r.ShareID, &r.Pwd, &r.GroupName, &r.Note,
			&ac, &r.Status, &r.StatusMsg, &r.LastCheckedAt, &hu, &r.UpdateNote, &r.UpdateAt,
			&r.ContentSig, &r.ContentSummary, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.AutoCheck = ac == 1
		r.HasUpdate = hu == 1
		out = append(out, r)
	}
	if out == nil {
		out = []model.LinkSubscription{}
	}
	return out, nil
}

func (s *Store) UpsertLinkSubscription(r model.LinkSubscription) (model.LinkSubscription, error) {
	now := model.NowISO()
	if r.ID == "" {
		r.ID = "ls_" + randomHex(6)
	}
	if r.Status == "" {
		r.Status = model.StatusUnchecked
	}
	if r.CreatedAt == "" {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	ac := 0
	if r.AutoCheck {
		ac = 1
	}
	hu := 0
	if r.HasUpdate {
		hu = 1
	}
	_, err := s.db.Exec(`INSERT INTO link_subscriptions(
		id, title, url, platform, share_id, pwd, group_name, note, auto_check,
		status, status_msg, last_checked_at, has_update, update_note, update_at, content_sig, content_summary,
		created_at, updated_at
	) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		title=excluded.title, url=excluded.url, platform=excluded.platform, share_id=excluded.share_id,
		pwd=excluded.pwd, group_name=excluded.group_name, note=excluded.note, auto_check=excluded.auto_check,
		status=CASE WHEN excluded.last_checked_at<>'' THEN excluded.status ELSE link_subscriptions.status END,
		status_msg=CASE WHEN excluded.last_checked_at<>'' THEN excluded.status_msg ELSE link_subscriptions.status_msg END,
		last_checked_at=CASE WHEN excluded.last_checked_at<>'' THEN excluded.last_checked_at ELSE link_subscriptions.last_checked_at END,
		updated_at=excluded.updated_at`,
		r.ID, r.Title, r.URL, r.Platform, r.ShareID, r.Pwd, r.GroupName, r.Note, ac,
		r.Status, r.StatusMsg, r.LastCheckedAt, hu, r.UpdateNote, r.UpdateAt, r.ContentSig, r.ContentSummary,
		r.CreatedAt, r.UpdatedAt)
	return r, err
}

func (s *Store) UpdateLinkSubStatus(id, status, msg, checkedAt string) error {
	_, err := s.db.Exec(`UPDATE link_subscriptions SET status=?, status_msg=?, last_checked_at=?, updated_at=? WHERE id=?`,
		status, msg, checkedAt, model.NowISO(), id)
	return err
}

// UpdateLinkSubCheckResult persists a full check outcome including content
// snapshot and update-detection fields.
func (s *Store) UpdateLinkSubCheckResult(r model.LinkSubscription) error {
	hu := 0
	if r.HasUpdate {
		hu = 1
	}
	_, err := s.db.Exec(`UPDATE link_subscriptions SET
		status=?, status_msg=?, last_checked_at=?, has_update=?, update_note=?, update_at=?,
		content_sig=?, content_summary=?, updated_at=?
		WHERE id=?`,
		r.Status, r.StatusMsg, r.LastCheckedAt, hu, r.UpdateNote, r.UpdateAt,
		r.ContentSig, r.ContentSummary, model.NowISO(), r.ID)
	return err
}

// AckLinkSubscriptionUpdate marks a detected update as acknowledged.
func (s *Store) AckLinkSubscriptionUpdate(id string) error {
	_, err := s.db.Exec(`UPDATE link_subscriptions SET has_update=0, updated_at=? WHERE id=?`, model.NowISO(), id)
	return err
}

// CountLinkUpdates returns how many bookmarks currently have unacknowledged updates.
func (s *Store) CountLinkUpdates() int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM link_subscriptions WHERE has_update=1 AND platform <> 'magnet' AND lower(url) NOT LIKE 'magnet:%'`).Scan(&n)
	return n
}

func (s *Store) DeleteLinkSubscription(id string) error {
	_, err := s.db.Exec(`DELETE FROM link_subscriptions WHERE id=?`, id)
	return err
}

// --- Keyword Subscriptions ---

func (s *Store) ListKeywordSubscriptions() ([]model.KeywordSubscription, error) {
	rows, err := s.db.Query(`SELECT k.id, k.keyword, k.aliases_json, k.category, k.preferred_platforms_json,
		k.include_terms_json, k.exclude_terms_json, k.auto_search, k.interval_hours, k.last_run_at,
		k.last_summary, k.created_at, k.updated_at,
		COALESCE((SELECT COUNT(1) FROM subscription_updates u WHERE u.subscription_id=k.id AND u.state='unread'), 0)
		FROM keyword_subscriptions k ORDER BY k.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.KeywordSubscription
	for rows.Next() {
		var r model.KeywordSubscription
		var aJSON, pJSON, iJSON, eJSON string
		var as int
		if err := rows.Scan(&r.ID, &r.Keyword, &aJSON, &r.Category, &pJSON, &iJSON, &eJSON,
			&as, &r.IntervalHours, &r.LastRunAt, &r.LastSummary, &r.CreatedAt, &r.UpdatedAt, &r.UnreadCount); err != nil {
			return nil, err
		}
		r.AutoSearch = as == 1
		_ = json.Unmarshal([]byte(aJSON), &r.Aliases)
		_ = json.Unmarshal([]byte(pJSON), &r.PreferredPlatforms)
		_ = json.Unmarshal([]byte(iJSON), &r.IncludeTerms)
		_ = json.Unmarshal([]byte(eJSON), &r.ExcludeTerms)
		out = append(out, r)
	}
	if out == nil {
		out = []model.KeywordSubscription{}
	}
	return out, nil
}

func (s *Store) UpsertKeywordSubscription(r model.KeywordSubscription) (model.KeywordSubscription, error) {
	now := model.NowISO()
	if r.ID == "" {
		r.ID = "kw_" + randomHex(6)
	}
	if r.Category == "" {
		r.Category = "剧集"
	}
	if r.IntervalHours <= 0 {
		r.IntervalHours = 6
	}
	if r.CreatedAt == "" {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	aJSON, _ := json.Marshal(r.Aliases)
	pJSON, _ := json.Marshal(r.PreferredPlatforms)
	iJSON, _ := json.Marshal(r.IncludeTerms)
	eJSON, _ := json.Marshal(r.ExcludeTerms)
	as := 0
	if r.AutoSearch {
		as = 1
	}
	_, err := s.db.Exec(`INSERT INTO keyword_subscriptions(
		id, keyword, aliases_json, category, preferred_platforms_json, include_terms_json, exclude_terms_json,
		auto_search, interval_hours, last_run_at, last_summary, created_at, updated_at
	) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		keyword=excluded.keyword, aliases_json=excluded.aliases_json, category=excluded.category,
		preferred_platforms_json=excluded.preferred_platforms_json, include_terms_json=excluded.include_terms_json,
		exclude_terms_json=excluded.exclude_terms_json, auto_search=excluded.auto_search,
		interval_hours=excluded.interval_hours, updated_at=excluded.updated_at`,
		r.ID, r.Keyword, string(aJSON), r.Category, string(pJSON), string(iJSON), string(eJSON),
		as, r.IntervalHours, r.LastRunAt, r.LastSummary, r.CreatedAt, r.UpdatedAt)
	return r, err
}

func (s *Store) UpdateKeywordRunMeta(id, runAt, summary string) error {
	_, err := s.db.Exec(`UPDATE keyword_subscriptions SET last_run_at=?, last_summary=?, updated_at=? WHERE id=?`,
		runAt, summary, model.NowISO(), id)
	return err
}

func (s *Store) DeleteKeywordSubscription(id string) error {
	_, _ = s.db.Exec(`DELETE FROM subscription_updates WHERE subscription_id=?`, id)
	_, err := s.db.Exec(`DELETE FROM keyword_subscriptions WHERE id=?`, id)
	return err
}

func (s *Store) InsertSubscriptionUpdate(u model.SubscriptionUpdate) (bool, error) {
	if u.ID == "" {
		u.ID = "su_" + randomHex(6)
	}
	if u.State == "" {
		u.State = "unread"
	}
	if u.DiscoveredAt == "" {
		u.DiscoveredAt = model.NowISO()
	}
	fs := 0
	if u.From99Pan {
		fs = 1
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO subscription_updates(
		id, subscription_id, title, platform, url, share_id, pwd, source, from_static,
		status, score, state, resource_size, discovered_at
	) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.SubscriptionID, u.Title, u.Platform, u.URL, u.ShareID, u.Pwd, u.Source, fs,
		u.Status, u.Score, u.State, u.ResourceSize, u.DiscoveredAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) ListSubscriptionUpdates(subID, state string, limit int) ([]model.SubscriptionUpdate, error) {
	if limit <= 0 {
		limit = 100
	}
	query := `SELECT u.id, u.subscription_id, COALESCE(k.keyword,''), u.title, u.platform, u.url, u.share_id, u.pwd,
		u.source, u.from_static, u.status, u.score, u.state, u.resource_size, u.discovered_at
		FROM subscription_updates u
		LEFT JOIN keyword_subscriptions k ON k.id = u.subscription_id
		WHERE 1=1`
	var args []any
	if subID != "" {
		query += ` AND u.subscription_id=?`
		args = append(args, subID)
	}
	if state != "" {
		query += ` AND u.state=?`
		args = append(args, state)
	}
	query += ` ORDER BY u.from_static DESC, u.score DESC, u.discovered_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SubscriptionUpdate
	for rows.Next() {
		var u model.SubscriptionUpdate
		var fs int
		if err := rows.Scan(&u.ID, &u.SubscriptionID, &u.Keyword, &u.Title, &u.Platform, &u.URL, &u.ShareID,
			&u.Pwd, &u.Source, &fs, &u.Status, &u.Score, &u.State, &u.ResourceSize, &u.DiscoveredAt); err != nil {
			return nil, err
		}
		u.From99Pan = fs == 1
		out = append(out, u)
	}
	if out == nil {
		out = []model.SubscriptionUpdate{}
	}
	return out, nil
}

func (s *Store) SetSubscriptionUpdateState(id, state string) error {
	_, err := s.db.Exec(`UPDATE subscription_updates SET state=? WHERE id=?`, state, id)
	return err
}

func (s *Store) CountUnreadUpdates() int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM subscription_updates WHERE state='unread'`).Scan(&n)
	return n
}

func (s *Store) StatsSummary() map[string]any {
	var linkSubs, kwSubs, unread, verifyCount, linkUpdates int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM link_subscriptions`).Scan(&linkSubs)
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM link_subscriptions WHERE has_update=1`).Scan(&linkUpdates)
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM keyword_subscriptions`).Scan(&kwSubs)
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM subscription_updates WHERE state='unread'`).Scan(&unread)
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM verify_cache`).Scan(&verifyCount)
	return map[string]any{
		"link_subscriptions":    linkSubs,
		"link_updates":          linkUpdates,
		"keyword_subscriptions": kwSubs,
		"unread_updates":        unread,
		"verify_cache_count":    verifyCount,
	}
}
