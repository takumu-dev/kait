package config_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/takumu-dev/kait/internal/config"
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
