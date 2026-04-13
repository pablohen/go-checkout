package config

import (
	"os"
	"strings"
)

type Config struct {
	DatabaseURL     string
	RedisURL        string
	AMQPURL         string
	TreasuryBaseURL string
	HTTPAddr        string
	MigrationsPath  string
}

func FromEnv() Config {
	return Config{
		DatabaseURL:     getEnv("DATABASE_URL", "postgres://checkout:checkout@localhost:5432/checkout?sslmode=disable"),
		RedisURL:        getEnv("REDIS_URL", "redis://localhost:6379/0"),
		AMQPURL:         getEnv("AMQP_URL", "amqp://guest:guest@localhost:5672/"),
		TreasuryBaseURL: strings.TrimRight(getEnv("TREASURY_BASE_URL", "https://api.fiscaldata.treasury.gov/services/api/fiscal_service/v1/accounting/od/rates_of_exchange"), "/"),
		HTTPAddr:        getEnv("HTTP_ADDR", ":8080"),
		MigrationsPath:  getEnv("MIGRATIONS_PATH", "db/migrations"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
