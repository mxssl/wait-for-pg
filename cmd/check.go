package cmd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "github.com/lib/pq"
	"github.com/spf13/cobra"
)

type config struct {
	host     string
	port     int
	user     string
	password string
	dbname   string
	retry    int
	sleep    int
	sslmode  string
}

var c config

// checkCmd represents the check command
var checkCmd = &cobra.Command{
	Use:   "check",
	Short: "Check if pg is ready",
	Long:  `Check if pg is ready`,
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Flags parsed fine: from here on errors are about the database, not usage.
		cmd.SilenceUsage = true
		cfg := c
		if !cmd.Flags().Changed("port") {
			// Leave the port out so lib/pq uses PGPORT, or 5432 if that is unset.
			cfg.port = 0
		} else if cfg.port < 1 || cfg.port > 65535 {
			return fmt.Errorf("--port must be between 1 and 65535, got %d", cfg.port)
		}
		return checkWithRetry(cmd.Context(), cfg)
	},
}

func init() {
	rootCmd.AddCommand(checkCmd)

	checkCmd.Flags().StringVar(&c.host,
		"host",
		c.host,
		"host (falls back to PGHOST)")

	checkCmd.Flags().IntVar(&c.port,
		"port",
		5432,
		"port (falls back to PGPORT)")

	checkCmd.Flags().StringVar(&c.user,
		"user",
		c.user,
		"user (falls back to PGUSER)")

	checkCmd.Flags().StringVar(&c.password,
		"password",
		c.password,
		"password (falls back to PGPASSWORD)")

	checkCmd.Flags().StringVar(&c.dbname,
		"dbname",
		c.dbname,
		"database name (falls back to PGDATABASE)")

	checkCmd.Flags().IntVar(&c.retry,
		"retry",
		1,
		"number of connection attempts")

	checkCmd.Flags().IntVar(&c.sleep,
		"sleep",
		1,
		"seconds to wait before each attempt")

	checkCmd.Flags().StringVar(&c.sslmode,
		"sslmode",
		"require",
		"SSL mode: disable, allow, prefer, require, verify-ca or verify-full")
}

// buildConnString builds a lib/pq key/value connection string. Empty values
// are left out, so lib/pq falls back to the PG* environment variables and its
// own defaults for them.
func buildConnString(c config) string {
	params := []struct{ key, value string }{
		{"host", c.host},
		{"port", portString(c.port)},
		{"user", c.user},
		{"password", c.password},
		{"dbname", c.dbname},
		{"sslmode", c.sslmode},
		{"connect_timeout", "1"},
	}
	parts := make([]string, 0, len(params))
	for _, p := range params {
		if p.value != "" {
			parts = append(parts, p.key+"="+quoteConnValue(p.value))
		}
	}
	return strings.Join(parts, " ")
}

func portString(port int) string {
	if port == 0 {
		return ""
	}
	return strconv.Itoa(port)
}

// quoteConnValue quotes a key/value connection string value when it contains
// characters that would otherwise break parsing (whitespace, quotes, backslashes).
func quoteConnValue(v string) string {
	if !strings.ContainsFunc(v, unicode.IsSpace) && !strings.ContainsAny(v, `'\`) {
		return v
	}
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `'`, `\'`)
	return "'" + v + "'"
}

func tryConnect(ctx context.Context, connString string) error {
	db, err := sql.Open("postgres", connString)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Printf("Error closing database connection: %s", closeErr)
		}
	}()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	return nil
}

func checkWithRetry(ctx context.Context, c config) error {
	if c.retry < 1 {
		return errors.New("--retry must be at least 1")
	}
	if c.sleep < 0 {
		return errors.New("--sleep must not be negative")
	}
	if c.user == "" && os.Getenv("PGUSER") == "" {
		// Without it lib/pq falls back to the OS user, which in a container is
		// "nonroot" or, for an arbitrary UID, fails with a confusing error.
		return errors.New("--user or PGUSER is required")
	}

	connString := buildConnString(c)
	var lastErr error
	for range c.retry {
		select {
		case <-ctx.Done():
			return fmt.Errorf("DB isn't ready! Interrupted: %w", context.Cause(ctx))
		case <-time.After(time.Duration(c.sleep) * time.Second):
		}
		if err := tryConnect(ctx, connString); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("DB isn't ready! Interrupted: %w", context.Cause(ctx))
			}
			log.Printf("Error: %s", err)
			lastErr = err
			continue
		}
		log.Print("DB is ready!")
		return nil
	}
	return fmt.Errorf("DB isn't ready! Retry counter exceeded: %w", lastErr)
}
