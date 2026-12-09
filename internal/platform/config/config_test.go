package config_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/takumu-dev/kait/internal/platform/config"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	_, err := config.Load(env(nil))
	if err == nil || !strings.Contains(err.Error(), "KAIT_DATABASE_URL") {
		t.Fatalf("Load() error = %v, want an error that names KAIT_DATABASE_URL", err)
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	c, err := config.Load(env(map[string]string{"KAIT_DATABASE_URL": "postgres://db/kait"}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := config.Config{
		DatabaseURL:     "postgres://db/kait",
		HTTPAddr:        ":8080",
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 15 * time.Second,
	}
	if c != want {
		t.Fatalf("Load() = %+v, want %+v", c, want)
	}
}

func TestLoadReadsOverrides(t *testing.T) {
	base := map[string]string{"KAIT_DATABASE_URL": "postgres://db/kait"}
	tests := []struct {
		name  string
		key   string
		value string
		check func(config.Config) bool
	}{
		{"http addr", "KAIT_HTTP_ADDR", "127.0.0.1:9000", func(c config.Config) bool { return c.HTTPAddr == "127.0.0.1:9000" }},
		{"log level", "KAIT_LOG_LEVEL", "debug", func(c config.Config) bool { return c.LogLevel == slog.LevelDebug }},
		{"shutdown timeout", "KAIT_SHUTDOWN_TIMEOUT", "3s", func(c config.Config) bool { return c.ShutdownTimeout == 3*time.Second }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vars := map[string]string{tt.key: tt.value}
			for k, v := range base {
				vars[k] = v
			}
			c, err := config.Load(env(vars))
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if !tt.check(c) {
				t.Fatalf("Load() = %+v, want %s=%s applied", c, tt.key, tt.value)
			}
		})
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	tests := []struct {
		key   string
		value string
	}{
		{"KAIT_LOG_LEVEL", "loud"},
		{"KAIT_SHUTDOWN_TIMEOUT", "soon"},
		{"KAIT_SHUTDOWN_TIMEOUT", "0s"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:notaport/kait"},
		{"KAIT_HTTP_ADDR", "8080"},
		{"KAIT_HTTP_ADDR", "127.0.0.1:99999"},
		{"KAIT_DATABASE_URL", " "},
		{"KAIT_DATABASE_URL", `"postgres://kait@db/kait?sslmode=disable"`},
		{"KAIT_DATABASE_URL", "postgres:///kait"},
		{"KAIT_DATABASE_URL", "postgress://kait@db/kait?sslmode=disable"},
		{"KAIT_DATABASE_URL", "host=db user=kait"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{
				"KAIT_DATABASE_URL": "postgres://db/kait",
				tt.key:              tt.value,
			}))
			if err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Fatalf("Load() error = %v, want an error that names %s", err, tt.key)
			}
		})
	}
}

func TestLoadReportsEveryBadValueAtOnce(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"KAIT_LOG_LEVEL":        "loud",
		"KAIT_SHUTDOWN_TIMEOUT": "soon",
	}))
	for _, key := range []string{"KAIT_DATABASE_URL", "KAIT_LOG_LEVEL", "KAIT_SHUTDOWN_TIMEOUT"} {
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("Load() error = %v, want it to name %s", err, key)
		}
	}
}

func TestLoadDoesNotShowTheDatabasePassword(t *testing.T) {
	_, err := config.Load(env(map[string]string{"KAIT_DATABASE_URL": "postgres://kait:s3cret@db:notaport/kait"}))
	if err == nil {
		t.Fatal("Load() error = nil, want an error for the bad port")
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("Load() error shows the password: %v", err)
	}
}
