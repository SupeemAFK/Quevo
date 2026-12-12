package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                  int
	DatabaseURL           string
	TicketDocumentsBucket string
	DBMaxIdleConns        int
	DBMaxOpenConns        int
	DBConnMaxLifetime     time.Duration
	SessionTTL            time.Duration
	WaitEstimateLookback  time.Duration
	FeedbackWindow        time.Duration
}

func Load() (Config, error) {
	values, err := godotenv.Read(".env")
	if err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	get := func(key string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		return values[key]
	}
	cfg := Config{
		Port:                  8080,
		DBMaxIdleConns:        5,
		DBMaxOpenConns:        10,
		DBConnMaxLifetime:     30 * time.Minute,
		SessionTTL:            12 * time.Hour,
		WaitEstimateLookback:  7 * 24 * time.Hour,
		FeedbackWindow:        7 * 24 * time.Hour,
		DatabaseURL:           strings.TrimSpace(get("DATABASE_URL")),
		TicketDocumentsBucket: strings.TrimSpace(get("TICKET_DOCUMENTS_BUCKET")),
	}

	if cfg.Port, err = intFromEnv(get, "PORT", cfg.Port); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxOpenConns, err = intFromEnv(get, "DB_MAX_OPEN_CONNS", cfg.DBMaxOpenConns); err != nil {
		return Config{}, err
	}
	idleConnDefault := cfg.DBMaxIdleConns
	if cfg.DBMaxOpenConns < idleConnDefault {
		idleConnDefault = cfg.DBMaxOpenConns
	}
	if cfg.DBMaxIdleConns, err = intFromEnv(get, "DB_MAX_IDLE_CONNS", idleConnDefault); err != nil {
		return Config{}, err
	}
	if cfg.DBConnMaxLifetime, err = durationFromEnv(get, "DB_CONN_MAX_LIFETIME", cfg.DBConnMaxLifetime); err != nil {
		return Config{}, err
	}
	if cfg.SessionTTL, err = durationFromEnv(get, "SESSION_TTL", cfg.SessionTTL); err != nil {
		return Config{}, err
	}

	if cfg.WaitEstimateLookback, err = durationFromEnv(get, "WAIT_ESTIMATE_LOOKBACK", cfg.WaitEstimateLookback); err != nil {
		return Config{}, err
	}
	if cfg.WaitEstimateLookback <= 0 {
		return Config{}, fmt.Errorf("WAIT_ESTIMATE_LOOKBACK must be greater than 0")
	}

	if cfg.FeedbackWindow, err = durationFromEnv(get, "TICKET_FEEDBACK_WINDOW", cfg.FeedbackWindow); err != nil {
		return Config{}, err
	}
	if cfg.FeedbackWindow <= 0 {
		return Config{}, fmt.Errorf("TICKET_FEEDBACK_WINDOW must be greater than 0")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("PORT must be between 1 and 65535")
	}
	if cfg.DBMaxOpenConns < 1 {
		return Config{}, fmt.Errorf("DB_MAX_OPEN_CONNS must be greater than 0")
	}
	if cfg.DBMaxIdleConns < 0 || cfg.DBMaxIdleConns > cfg.DBMaxOpenConns {
		return Config{}, fmt.Errorf("DB_MAX_IDLE_CONNS must be between 0 and DB_MAX_OPEN_CONNS")
	}
	if cfg.DBConnMaxLifetime <= 0 {
		return Config{}, fmt.Errorf("DB_CONN_MAX_LIFETIME must be greater than 0")
	}
	if cfg.SessionTTL <= 0 {
		return Config{}, fmt.Errorf("SESSION_TTL must be greater than 0")
	}
	if cfg.TicketDocumentsBucket != "" && !validBucketName(cfg.TicketDocumentsBucket) {
		return Config{}, fmt.Errorf("TICKET_DOCUMENTS_BUCKET must be a Cloud Storage bucket name")
	}

	return cfg, nil
}

func validBucketName(name string) bool {
	if len(name) < 3 || len(name) > 63 || strings.Contains(name, ".") {
		return false
	}
	for i, char := range name {
		valid := char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' || char == '_'
		if !valid || (i == 0 || i == len(name)-1) && !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9') {
			return false
		}
	}
	return true
}

func intFromEnv(get func(string) string, key string, fallback int) (int, error) {
	value := strings.TrimSpace(get(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return parsed, nil
}

func durationFromEnv(get func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(get(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a valid duration: %w", key, err)
	}
	return parsed, nil
}
