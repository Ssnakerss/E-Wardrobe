package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds all configuration loaded from environment variables.
type Config struct {
	// Database connection string (DSN).
	DatabaseURL string

	// HTTP server configuration.
	HTTPAddr string
	// Maximum duration for reading requests.
	HTTPReadTimeout time.Duration
	// Maximum duration for writing responses.
	HTTPWriteTimeout time.Duration
	// Maximum duration for idle connections.
	HTTPIdleTimeout time.Duration

	// Public base URL for generating absolute URLs.
	PublicBaseURL string

	// Photo storage directory on the filesystem.
	PhotoStorageDir string

	// Session configuration.
	SessionCookieSecure bool
	SessionTTL          time.Duration

	// Invitation configuration.
	InvitationDefaultTTL time.Duration

	// Maximum upload size in bytes (default 12 MiB).
	MaxUploadBytes int64

	// Log level: debug, info, warn, error.
	LogLevel string

	// Trusted proxies for rate limiting and CORS.
	TrustedProxies []string

	// Photo reconciliation interval (0 disables).
	ReconcileInterval time.Duration
}

// Load reads configuration from environment variables.
// All required fields must be present; otherwise an error is returned.
func Load() (*Config, error) {
	c := &Config{
		DatabaseURL:        getEnv("DATABASE_URL", ""),
		HTTPAddr:           getEnv("HTTP_ADDR", ":8080"),
		HTTPReadTimeout:    parseDuration("HTTP_READ_TIMEOUT", 15*time.Second),
		HTTPWriteTimeout:   parseDuration("HTTP_WRITE_TIMEOUT", 15*time.Second),
		HTTPIdleTimeout:    parseDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		PublicBaseURL:      getEnv("PUBLIC_BASE_URL", "http://localhost:8080"),
		PhotoStorageDir:    getEnv("PHOTO_STORAGE_DIR", "./photos"),
		SessionCookieSecure: parseBool("SESSION_COOKIE_SECURE", false),
		SessionTTL:         parseDuration("SESSION_TTL", 24*time.Hour),
		InvitationDefaultTTL: parseDuration("INVITATION_DEFAULT_TTL", 7*24*time.Hour),
		MaxUploadBytes:     parseInt64("MAX_UPLOAD_BYTES", 12*1024*1024),
		LogLevel:           getEnv("LOG_LEVEL", "info"),
		TrustedProxies:     parseStringSlice("TRUSTED_PROXIES", nil),
		ReconcileInterval:  parseDuration("PHOTO_RECONCILE_INTERVAL", 6*time.Hour),
	}

	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	return c, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return fallback
}

func parseDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		d, err := time.ParseDuration(v)
		if err == nil {
			return d
		}
	}
	return fallback
}

func parseInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err == nil {
			return n
		}
	}
	return fallback
}

// parseStringSlice splits a comma-separated env var into a slice of strings.
func parseStringSlice(key string, fallback []string) []string {
	if v := os.Getenv(key); v != "" {
		result := make([]string, 0)
		for _, s := range splitCSV(v) {
			s = trim(s)
			if s != "" {
				result = append(result, s)
			}
		}
		return result
	}
	return fallback
}

func splitCSV(s string) []string {
	result := make([]string, 0, 1)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			result = append(result, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

func trim(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	j := len(s)
	for j > i && (s[j-1] == ' ' || s[j-1] == '\t') {
		j--
	}
	return s[i:j]
}
