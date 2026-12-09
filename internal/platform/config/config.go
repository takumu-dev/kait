// Package config reads the process configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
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
	switch {
	case c.DatabaseURL == "":
		errs = append(errs, errors.New("KAIT_DATABASE_URL is required"))
	case strings.TrimSpace(c.DatabaseURL) != c.DatabaseURL:
		// pgx reads a blank URL as "use the PG* variables", which can reach another database.
		errs = append(errs, errors.New("KAIT_DATABASE_URL has leading or trailing white space"))
	case !isPostgresURL(c.DatabaseURL):
		// pgx also reads keyword=value strings, and falls back to the PG* variables for
		// what a string leaves out, so anything but a URL can reach another database.
		errs = append(errs, errors.New("KAIT_DATABASE_URL must be a postgres:// or postgresql:// URL with a host"))
	default:
		if _, err := pgxpool.ParseConfig(c.DatabaseURL); err != nil {
			errs = append(errs, fmt.Errorf("KAIT_DATABASE_URL: %w", err)) // pgx masks the password
		}
	}
	if c.HTTPAddr == "" {
		c.HTTPAddr = ":8080"
	} else if err := checkAddr(c.HTTPAddr); err != nil {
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

// checkAddr accepts host:port, where the port is a number from 0 to 65535.
func checkAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("port %q is not a number from 0 to 65535", port)
	}
	return nil
}

// isPostgresURL reports whether s is a URL with a postgres or postgresql scheme and
// a host. Without a host, pgx would take one from PGHOST.
func isPostgresURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") && u.Host != ""
}
