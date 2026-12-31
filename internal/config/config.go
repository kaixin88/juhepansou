package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime configuration sourced from environment variables.
type Config struct {
	Host             string
	Port             int
	DataDir          string
	DBPath           string
	CacheDir         string
	APIKeyOverride   string
	HTTPProxy        string
	RequestTimeoutMS int
	// StreamVerifyTimeoutMS is the extra budget (on top of RequestTimeoutMS)
	// granted to verify=stream searches that probe every candidate link.
	StreamVerifyTimeoutMS int
	CORSOrigins           string
	TrustProxy            bool
	LogLevel              string
}

// Load reads configuration from environment variables with sensible NAS defaults.
func Load() Config {
	// UGOS Pro native apps receive writable directories via UGAPP_* variables.
	// Explicit DATA_DIR / CACHE_DIR still take precedence (Docker, Linux, tests).
	dataDir := getEnv("DATA_DIR", "")
	cacheDir := getEnv("CACHE_DIR", "")
	if dataDir == "" {
		dataDir = getEnv("UGAPP_DATA_DIR", "./data")
		if cacheDir == "" {
			cacheDir = getEnv("UGAPP_CACHE_DIR", filepath.Join(dataDir, "cache"))
		}
	}
	if cacheDir == "" {
		cacheDir = filepath.Join(dataDir, "cache")
	}
	dbPath := getEnv("DB_PATH", filepath.Join(dataDir, "qidian.db"))

	return Config{
		Host:                  getEnv("HOST", "0.0.0.0"),
		Port:                  getEnvInt("PORT", 8080),
		DataDir:               dataDir,
		DBPath:                dbPath,
		CacheDir:              cacheDir,
		APIKeyOverride:        strings.TrimSpace(os.Getenv("API_KEY")),
		HTTPProxy:             strings.TrimSpace(firstNonEmpty(os.Getenv("PROXY_URL"), os.Getenv("SOCKS5_PROXY"), os.Getenv("HTTP_PROXY"))),
		// Search budget: 99pan API may take up to ~15s (transfers + own links),
		// docs recommend a client timeout of 20s+, so the default search budget
		// is 20s (+ StreamVerifyTimeoutMS for verify=stream).
		RequestTimeoutMS:      getEnvInt("SEARCH_TIMEOUT_MS", 20000),
		StreamVerifyTimeoutMS: getEnvInt("STREAM_VERIFY_TIMEOUT_MS", 45000),
		CORSOrigins:           getEnv("CORS_ORIGINS", "*"),
		TrustProxy:            getEnvBool("TRUST_PROXY", false),
		LogLevel:              strings.ToLower(getEnv("LOG_LEVEL", "info")),
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
