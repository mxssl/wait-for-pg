package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/spf13/pflag"
)

func TestBuildConnString(t *testing.T) {
	tests := []struct {
		name string
		cfg  config
		want string
	}{
		{
			name: "all fields set",
			cfg: config{
				host:     "localhost",
				port:     5432,
				user:     "postgres",
				password: "secret",
				dbname:   "testdb",
				sslmode:  "disable",
			},
			want: "host=localhost port=5432 user=postgres password=secret dbname=testdb sslmode=disable connect_timeout=1",
		},
		{
			name: "custom port",
			cfg: config{
				host:     "db.example.com",
				port:     5433,
				user:     "admin",
				password: "pass",
				dbname:   "mydb",
				sslmode:  "require",
			},
			want: "host=db.example.com port=5433 user=admin password=pass dbname=mydb sslmode=require connect_timeout=1",
		},
		{
			name: "empty fields",
			cfg: config{
				host:     "",
				port:     0,
				user:     "",
				password: "",
				dbname:   "",
				sslmode:  "",
			},
			want: "connect_timeout=1",
		},
		{
			name: "special characters are quoted",
			cfg: config{
				host:     "localhost",
				port:     5432,
				user:     "postgres",
				password: `p@ss w0rd'\x`,
				dbname:   "testdb",
				sslmode:  "disable",
			},
			want: `host=localhost port=5432 user=postgres password='p@ss w0rd\'\\x' dbname=testdb sslmode=disable connect_timeout=1`,
		},
		{
			name: "unicode whitespace is quoted, empty password is omitted",
			cfg: config{
				host:     "localhost",
				port:     5432,
				user:     "pg user",
				password: "",
				dbname:   "a\u00a0b",
				sslmode:  "disable",
			},
			want: "host=localhost port=5432 user='pg user' dbname='a\u00a0b' sslmode=disable connect_timeout=1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildConnString(tt.cfg)
			if got != tt.want {
				t.Errorf("buildConnString() = %q, want %q", got, tt.want)
			}
		})
	}
}

// clearPGEnv unsets all PG* variables for the duration of the test, so the
// developer's or CI's environment can't change what lib/pq parses.
func clearPGEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "PG") {
			t.Setenv(k, "") // registers restoring the original value
			if err := os.Unsetenv(k); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestBuildConnString_ParsesWithPQ(t *testing.T) {
	clearPGEnv(t)
	for _, password := range []string{"secret", "p@ss w0rd$", `it's`, `back\slash`, "nb\u00a0sp", "trailing ", "a=b c=d"} {
		t.Run(password, func(t *testing.T) {
			cfg, err := pq.NewConfig(buildConnString(config{
				host:     "localhost",
				port:     5432,
				user:     "pguser",
				password: password,
				dbname:   "app db",
				sslmode:  "disable",
			}))
			if err != nil {
				t.Fatalf("pq.NewConfig() error = %v", err)
			}
			if cfg.Password != password || cfg.Database != "app db" || cfg.User != "pguser" {
				t.Errorf("parsed password=%q dbname=%q user=%q, want %q, %q, %q",
					cfg.Password, cfg.Database, cfg.User, password, "app db", "pguser")
			}
		})
	}
}

func TestBuildConnString_EmptyValuesFallBackToEnv(t *testing.T) {
	clearPGEnv(t)
	t.Setenv("PGPASSWORD", "from-env")
	t.Setenv("PGDATABASE", "envdb")

	cfg, err := pq.NewConfig(
		buildConnString(config{host: "localhost", port: 5432, user: "pguser", sslmode: "disable"}),
	)
	if err != nil {
		t.Fatalf("pq.NewConfig() error = %v", err)
	}
	if cfg.Password != "from-env" || cfg.Database != "envdb" {
		t.Errorf(
			"parsed password=%q dbname=%q, want values from PGPASSWORD/PGDATABASE",
			cfg.Password,
			cfg.Database,
		)
	}
}

func TestTryConnect_InvalidHost(t *testing.T) {
	connString := buildConnString(config{
		host:     "invalid-host-that-does-not-exist",
		port:     5432,
		user:     "postgres",
		password: "postgres",
		dbname:   "postgres",
		sslmode:  "disable",
	})

	err := tryConnect(t.Context(), connString)
	if err == nil {
		t.Error("tryConnect() expected error for invalid host, got nil")
	}
}

func TestCheckWithRetry_Failure(t *testing.T) {
	cfg := config{
		host:     "invalid-host-that-does-not-exist",
		port:     5432,
		user:     "postgres",
		password: "postgres",
		dbname:   "postgres",
		retry:    2,
		sleep:    0,
		sslmode:  "disable",
	}

	err := checkWithRetry(t.Context(), cfg)
	if err == nil {
		t.Error("checkWithRetry() expected error after exhausting retries, got nil")
	}
}

func TestCheckWithRetry_ZeroRetries(t *testing.T) {
	cfg := config{
		host:     "localhost",
		port:     5432,
		user:     "postgres",
		password: "postgres",
		dbname:   "postgres",
		retry:    0,
		sleep:    0,
		sslmode:  "disable",
	}

	err := checkWithRetry(t.Context(), cfg)
	if err == nil {
		t.Error("checkWithRetry() with 0 retries expected error, got nil")
	}
}

func TestCheckWithRetry_Canceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	cfg := config{
		host:    "localhost",
		port:    5432,
		user:    "postgres",
		retry:   5,
		sleep:   60,
		sslmode: "disable",
	}

	start := time.Now()
	err := checkWithRetry(ctx, cfg)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("checkWithRetry() error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("checkWithRetry() took %s after cancellation, want immediate return", elapsed)
	}
}

func TestCheckCommand_InvalidInput(t *testing.T) {
	clearPGEnv(t)

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"extra argument", []string{"check", "--user=pg", "oops"}, "unknown command"},
		{"unknown flag", []string{"check", "--retyr=1"}, "unknown flag"},
		{
			"port zero",
			[]string{"check", "--user=pg", "--port=0"},
			"--port must be between 1 and 65535",
		},
		{
			"port too large",
			[]string{"check", "--user=pg", "--port=70000"},
			"--port must be between 1 and 65535",
		},
		{"zero retries", []string{"check", "--user=pg", "--retry=0"}, "--retry must be at least 1"},
		{
			"negative sleep",
			[]string{"check", "--user=pg", "--sleep=-1"},
			"--sleep must not be negative",
		},
		{"no user", []string{"check", "--user="}, "--user or PGUSER is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Flags live in package state, so reset them between runs.
			c = config{port: 5432, retry: 1, sleep: 1, sslmode: "require"}
			checkCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
			rootCmd.SetOut(io.Discard)
			rootCmd.SetErr(io.Discard)
			rootCmd.SetArgs(tt.args)

			err := rootCmd.ExecuteContext(t.Context())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Execute(%q) error = %v, want it to contain %q", tt.args, err, tt.wantErr)
			}
		})
	}
}
