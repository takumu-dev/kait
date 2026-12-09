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

	"github.com/jackc/pgx/v5/pgconn"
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
	default:
		if err := checkDatabaseURL(c.DatabaseURL); err != nil {
			errs = append(errs, fmt.Errorf("KAIT_DATABASE_URL %w", err))
		} else if pc, err := pgxpool.ParseConfig(c.DatabaseURL); err != nil {
			errs = append(errs, fmt.Errorf("KAIT_DATABASE_URL: %w", err)) // pgx masks the password
		} else if err := checkPgxAgrees(c.DatabaseURL, pc.ConnConfig.Config); err != nil {
			errs = append(errs, fmt.Errorf("KAIT_DATABASE_URL %w", err))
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

// checkDatabaseURL accepts only a full postgres URL. pgx also reads keyword=value
// strings, and fills every part that a string leaves out from the PG* variables, so
// anything less could reach another database. The errors never quote the URL, which
// holds the password.
func checkDatabaseURL(s string) error {
	// pgx reads only lowercase schemes as URLs, while url.Parse lowercases them.
	if !strings.HasPrefix(s, "postgres://") && !strings.HasPrefix(s, "postgresql://") {
		return errors.New("must start with postgres:// or postgresql://")
	}
	// url.Parse splits user and host at the last @ and pgx at the first, so a raw @ in
	// the password would send the rest of the password to pgx as the host name.
	authority, _, _ := strings.Cut(s[strings.Index(s, "://")+3:], "/")
	if strings.Count(authority, "@") > 1 {
		return errors.New("must write @ in the user or password as %40")
	}
	u, err := url.Parse(s)
	if err != nil {
		return errors.New("is not a valid URL")
	}
	if u.Hostname() == "" {
		return errors.New("must name a host")
	}
	if u.Port() == "" {
		return errors.New("must name a port, or pgx takes it from PGPORT")
	}
	if u.User.Username() == "" {
		return errors.New("must name a user, or pgx takes it from PGUSER")
	}
	if strings.Trim(u.Path, "/") == "" {
		return errors.New("must name a database, or pgx takes it from PGDATABASE")
	}
	return nil
}

// checkPgxAgrees makes sure that pgx connects to exactly the user, host, port and
// database that the URL names. pgx parses URLs its own way: it splits hosts at commas,
// lets query parameters such as dbname= replace parts of the URL, and trims spaces.
// s has passed checkDatabaseURL.
func checkPgxAgrees(s string, pc pgconn.Config) error {
	u, _ := url.Parse(s)
	port, _ := strconv.ParseUint(u.Port(), 10, 16)
	bad := pc.User != u.User.Username() || pc.Host != u.Hostname() || uint64(pc.Port) != port ||
		pc.Database != strings.TrimPrefix(u.Path, "/")
	// pgx tries the other hosts of a list as fallbacks. sslmode=prefer also adds one
	// try without TLS to the same host and port, which is the only fallback allowed.
	for _, f := range pc.Fallbacks {
		bad = bad || f.Host != pc.Host || f.Port != pc.Port
	}
	if bad {
		return errors.New("must name exactly one user, host, port and database, and nothing else in it may change them")
	}
	return nil
}
