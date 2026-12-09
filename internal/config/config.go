// Package config reads the process configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Config is the process configuration.
type Config struct {
	DatabaseURL     string
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
}

// Load reads the configuration through getenv, which is os.Getenv outside tests.
// It reports every bad or missing variable in one error.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	c := Config{
		DatabaseURL:     getenv("KAIT_DATABASE_URL"),
		HTTPAddr:        getenv("KAIT_HTTP_ADDR"),
		ShutdownTimeout: 15 * time.Second,
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("KAIT_DATABASE_URL is required"))
	} else if _, err := pgxpool.ParseConfig(c.DatabaseURL); err != nil {
		errs = append(errs, fmt.Errorf("KAIT_DATABASE_URL: %w", err)) // pgx masks the password
	}
	if c.HTTPAddr == "" {
		c.HTTPAddr = ":8080"
	} else if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		errs = append(errs, fmt.Errorf("KAIT_HTTP_ADDR: %w", err))
	}
	if v := getenv("KAIT_LOG_LEVEL"); v != "" {
		if err := c.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("KAIT_LOG_LEVEL: %w", err))
		}
	}
	if v := getenv("KAIT_SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("KAIT_SHUTDOWN_TIMEOUT: %w", err))
		case d <= 0:
			errs = append(errs, fmt.Errorf("KAIT_SHUTDOWN_TIMEOUT: %s is not positive", v))
		}
		c.ShutdownTimeout = d
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}
