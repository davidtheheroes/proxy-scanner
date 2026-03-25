package config

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Port            string
	RedisAddr       string
	RedisPassword   string
	RedisDB         int
	CheckWorkers    int
	RefreshInterval time.Duration
	CheckTimeout    time.Duration
	ProxyTTL        time.Duration
}

func Load() *Config {
	// Load .env file if exists — ignore error if not found
	_ = godotenv.Load()

	return &Config{
		Port:            getEnv("PORT", "8080"),
		RedisAddr:       getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:   getEnv("REDIS_PASSWORD", ""),
		RedisDB:         getEnvInt("REDIS_DB", 0),
		CheckWorkers:    getEnvInt("CHECK_WORKERS", 2000),
		RefreshInterval: getEnvDuration("REFRESH_INTERVAL", 5*time.Minute),
		CheckTimeout:    getEnvDuration("CHECK_TIMEOUT", 5*time.Second),
		ProxyTTL:        getEnvDuration("PROXY_TTL", 2*time.Hour),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Printf("[config] invalid %s=%q, using default %d", key, v, fallback)
		return fallback
	}
	return n
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		log.Printf("[config] invalid %s=%q, using default %s", key, v, fallback)
		return fallback
	}
	return d
}
