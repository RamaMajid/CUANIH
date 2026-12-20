package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Config holds runtime settings for the CUANIH Core API.
type Config struct {
	AppEnv                string
	Port                  string
	DatabaseURL           string
	RedisURL              string
	JWKSURL               string
	JWTIssuer             string
	JWTAudience           string
	AllowedOrigins        []string
	JWKSRefreshInterval   time.Duration
	OllamaBaseURL         string
	OllamaModel           string
	MLEngineURL           string
	MLEngineInternalToken string
	RateLimitGeneral      int
	RateLimitHeavy        int
}

// Load reads environment variables and validates required runtime settings.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:                getEnvDefault("APP_ENV", "local"),
		Port:                  getEnvDefault("BACKEND_PORT", "8080"),
		DatabaseURL:           strings.TrimSpace(os.Getenv("DATABASE_URL")),
		RedisURL:              strings.TrimSpace(os.Getenv("REDIS_URL")),
		JWKSURL:               strings.TrimSpace(os.Getenv("JWKS_URL")),
		JWTIssuer:             strings.TrimSpace(os.Getenv("JWT_ISSUER")),
		JWTAudience:           strings.TrimSpace(os.Getenv("JWT_AUDIENCE")),
		AllowedOrigins:        splitCSV(getEnvDefault("ALLOWED_ORIGINS", "http://localhost:3000")),
		JWKSRefreshInterval:   15 * time.Minute,
		OllamaBaseURL:         strings.TrimRight(getEnvDefault("OLLAMA_BASE_URL", "http://localhost:11434"), "/"),
		OllamaModel:           strings.TrimSpace(os.Getenv("OLLAMA_MODEL")),
		MLEngineURL:           strings.TrimRight(getEnvDefault("ML_ENGINE_URL", "http://localhost:8001"), "/"),
		MLEngineInternalToken: strings.TrimSpace(os.Getenv("ML_ENGINE_INTERNAL_TOKEN")),
		RateLimitGeneral:      120,
		RateLimitHeavy:        25,
	}

	if raw := strings.TrimSpace(os.Getenv("JWKS_REFRESH_INTERVAL")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("invalid JWKS_REFRESH_INTERVAL: %w", err)
		}
		cfg.JWKSRefreshInterval = d
	}

	var missing []string
	if cfg.DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if cfg.JWKSURL == "" {
		missing = append(missing, "JWKS_URL")
	}
	if cfg.JWTIssuer == "" {
		missing = append(missing, "JWT_ISSUER")
	}
	if cfg.JWTAudience == "" {
		missing = append(missing, "JWT_AUDIENCE")
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	return cfg, nil
}

func getEnvDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
