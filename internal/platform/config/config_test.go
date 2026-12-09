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
	c, err := config.Load(env(map[string]string{"KAIT_DATABASE_URL": "postgres://kait@db:5432/kait"}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := config.Config{
		DatabaseURL:     "postgres://kait@db:5432/kait",
		HTTPAddr:        ":8080",
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 15 * time.Second,
	}
	if c != want {
		t.Fatalf("Load() = %+v, want %+v", c, want)
	}
}

func TestLoadReadsOverrides(t *testing.T) {
	base := map[string]string{"KAIT_DATABASE_URL": "postgres://kait@db:5432/kait"}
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
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/kait?host=db,other&port=5432,5432"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/kait?host=db,db&port=5432,6543"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432,other:5432/kait"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/kait#frag"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/kait?user="},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/kait?host="},
		{"KAIT_DATABASE_URL", "postgres://kait@db:6543/kait?port="},
		{"KAIT_DATABASE_URL", "postgres://kait@,:5432/kait"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/kait?dbname=other"},
		{"KAIT_DATABASE_URL", "postgres://db:5432/kait"},
		{"KAIT_DATABASE_URL", "postgres://kait@db:5432/"},
		{"KAIT_DATABASE_URL", "postgres://kait@db/kait"},
		{"KAIT_DATABASE_URL", "postgres://kait@:5432/kait"},
		{"KAIT_DATABASE_URL", "POSTGRES://kait@db:5432/kait?sslmode=disable"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{
				"KAIT_DATABASE_URL": "postgres://kait@db:5432/kait",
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
	for _, u := range []string{
		"postgres://kait:s3cret@db:notaport/kait",
		"postgres://kait:top@s3cret@db:5432/kait", // a raw @ in the password
	} {
		_, err := config.Load(env(map[string]string{"KAIT_DATABASE_URL": u}))
		if err == nil {
			t.Errorf("Load(%q) error = nil, want an error", u)
			continue
		}
		if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Load() error shows the password: %v", err)
		}
	}
}

func TestLoadSaysWhatIsWrongWithTheDatabaseURL(t *testing.T) {
	tests := []struct {
		url, want string
	}{
		{"POSTGRES://kait@db:5432/kait", "must start with postgres://"},
		{"postgres://kait:top@secret@db:5432/kait", "%40"},
		{"postgres://kait@:5432/kait", "must name a host"},
		{"postgres://kait@db/kait", "must name a port"},
		{"postgres://db:5432/kait", "must name a user"},
		{"postgres://kait@db:5432/", "must name a database"},
		{"postgres://kait@db:5432/kait?dbname=other", "nothing else in it may change them"},
		{"postgres://kait@db:5432/kait ", "white space"},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{"KAIT_DATABASE_URL": tt.url}))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Load() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
