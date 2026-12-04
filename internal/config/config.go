package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTP      HTTPConfig
	Database  DatabaseConfig
	Scheduler SchedulerConfig
}

type HTTPConfig struct {
	Port            string
	ShutdownTimeout time.Duration
}

type SchedulerConfig struct {
	Workers        int           // goroutines that execute due jobs
	WebhookTimeout time.Duration // limit for one webhook request, response included

	// WebhookAllowPrivate turns off the SSRF guard, e.g. for local
	// development or LAN services on a self-hosted instance.
	WebhookAllowPrivate bool
}

type DatabaseConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	Name     string
	Schema   string
	SSLMode  string
}

// DSN returns the Postgres connection string.
func (d DatabaseConfig) DSN() string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(d.User, d.Password),
		Host:     d.Host + ":" + d.Port,
		Path:     d.Name,
		RawQuery: url.Values{"sslmode": {d.SSLMode}}.Encode(),
	}
	return u.String()
}

// Load reads config from the environment and an optional .env file.
// Variables already set in the environment take precedence.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	cfg := Config{
		HTTP: HTTPConfig{
			Port:            getEnv("PORT", "8080"),
			ShutdownTimeout: 10 * time.Second,
		},
		Database: DatabaseConfig{
			Host:     getEnv("DB_HOST", "localhost"),
			Port:     getEnv("DB_PORT", "5432"),
			User:     os.Getenv("DB_USER"),
			Password: os.Getenv("DB_PASSWORD"),
			Name:     os.Getenv("DB_NAME"),
			Schema:   getEnv("DB_SCHEMA", "go_task_scheduler"),
			SSLMode:  getEnv("DB_SSLMODE", "disable"),
		},
	}

	if cfg.Database.User == "" || cfg.Database.Name == "" {
		return Config{}, errors.New("DB_USER and DB_NAME must be set")
	}

	workers, err := strconv.Atoi(getEnv("WORKERS", "4"))
	if err != nil || workers < 1 {
		return Config{}, fmt.Errorf("WORKERS must be a positive integer, got %q", os.Getenv("WORKERS"))
	}
	cfg.Scheduler.Workers = workers

	timeout, err := time.ParseDuration(getEnv("WEBHOOK_TIMEOUT", "30s"))
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("WEBHOOK_TIMEOUT must be a positive duration such as 30s, got %q", os.Getenv("WEBHOOK_TIMEOUT"))
	}
	cfg.Scheduler.WebhookTimeout = timeout

	allowPrivate, err := strconv.ParseBool(getEnv("WEBHOOK_ALLOW_PRIVATE", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("WEBHOOK_ALLOW_PRIVATE must be true or false, got %q", os.Getenv("WEBHOOK_ALLOW_PRIVATE"))
	}
	cfg.Scheduler.WebhookAllowPrivate = allowPrivate

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
