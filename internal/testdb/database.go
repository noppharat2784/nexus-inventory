//go:build integration

// Package testdb provisions isolated schemas on a verified disposable PostgreSQL instance.
package testdb

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const databaseName = "nexus_g02_test"

var (
	ownershipToken = regexp.MustCompile(`^[0-9a-f]{32}$`)
	errOwnership   = errors.New("PostgreSQL test database identity or ownership marker did not match")
	errSearchPath  = errors.New("unexpected PostgreSQL test search_path")
)

// poolConfig rejects ambiguous endpoints and URL options before attempting any connection.
func poolConfig(rawURL, token string) (*pgxpool.Config, error) {
	if rawURL == "" {
		return nil, errors.New("TEST_DATABASE_URL must be set in integration mode")
	}
	if !ownershipToken.MatchString(token) {
		return nil, errors.New("TEST_DATABASE_OWNER must be a per-run 32-character lowercase hex token")
	}
	endpoint, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("invalid TEST_DATABASE_URL")
	}
	port, portErr := strconv.ParseUint(endpoint.Port(), 10, 16)
	password, hasPassword := endpoint.User.Password()
	if endpoint.Scheme != "postgresql" || endpoint.Hostname() != "127.0.0.1" ||
		portErr != nil || port == 0 || endpoint.Path != "/"+databaseName ||
		endpoint.User.Username() != databaseName || !hasPassword || password == "" ||
		endpoint.RawQuery != "sslmode=disable" || endpoint.Fragment != "" {
		return nil, errors.New("unsafe TEST_DATABASE_URL: expected the dedicated loopback test database, role, port and sslmode=disable")
	}

	config, err := pgxpool.ParseConfig(endpoint.String())
	if err != nil {
		return nil, errors.New("could not configure TEST_DATABASE_URL")
	}
	conn := config.ConnConfig
	if conn.Host != "127.0.0.1" || conn.Port != uint16(port) || conn.Database != databaseName ||
		conn.User != databaseName || conn.Password != password || conn.TLSConfig != nil || len(conn.Fallbacks) != 0 {
		return nil, errors.New("resolved PostgreSQL connection settings do not match TEST_DATABASE_URL")
	}
	conn.ConnectTimeout = 5 * time.Second
	conn.RuntimeParams = map[string]string{
		"search_path":                         "pg_catalog",
		"statement_timeout":                   "10000",
		"lock_timeout":                        "5000",
		"idle_in_transaction_session_timeout": "10000",
	}
	config.MaxConns = 8
	config.MinConns = 0
	config.MinIdleConns = 0
	return config, nil
}

func verifyConnection(ctx context.Context, conn *pgx.Conn, token string, searchPath []string) error {
	var owned bool
	var path []string
	err := conn.QueryRow(ctx, `
		SELECT current_database() = $1 AND session_user = $1 AND current_user = $1
			AND pg_get_userbyid(datdba) = $1
			AND COALESCE(shobj_description(oid, 'pg_database') = $2, false),
			current_schemas(false)::text[]
		FROM pg_database WHERE datname = current_database()`,
		databaseName, "nexus-g02:"+token).Scan(&owned, &path)
	if err != nil || !owned {
		return errOwnership
	}
	if !slices.Equal(path, searchPath) {
		return errSearchPath
	}
	return nil
}

// Context bounds a test's database operations. Cleanup uses independent contexts.
func Context(t testing.TB) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// openPool verifies the target and the effective search_path on every new connection.
func openPool(t testing.TB, config *pgxpool.Config, token string, path []string) *pgxpool.Pool {
	t.Helper()
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return verifyConnection(ctx, conn, token, path)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("could not construct PostgreSQL test pool")
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		// Connection errors may contain credentials or connection parameters.
		if ctx.Err() != nil {
			t.Fatalf("PostgreSQL test pool ping timed out: %v", ctx.Err())
		}
		if errors.Is(err, errOwnership) || errors.Is(err, errSearchPath) {
			t.Fatal(err)
		}
		t.Fatal("PostgreSQL test pool ping failed; check loopback listener and test credentials")
	}
	return pool
}

// Open creates a schema for this test and installs the production DDL.
// Pass seed=true only for a test that needs the fresh-install fixtures.
func Open(t testing.TB, seed bool) *pgxpool.Pool {
	t.Helper()
	token := os.Getenv("TEST_DATABASE_OWNER")
	config, err := poolConfig(os.Getenv("TEST_DATABASE_URL"), token)
	if err != nil {
		t.Fatal(err)
	}
	control := openPool(t, config, token, []string{"pg_catalog"})
	schema := "nexus_it_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{schema}.Sanitize()
	ctx := Context(t)
	if _, err := control.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, err := control.Acquire(ctx)
		if err != nil {
			t.Errorf("acquire test cleanup connection: %T", err)
			return
		}
		defer conn.Release()
		if err := verifyConnection(ctx, conn.Conn(), token, []string{"pg_catalog"}); err != nil {
			t.Errorf("refused schema cleanup: %v", err)
			return
		}
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("drop owned test schema: %v", err)
		}
	})

	isolated := config.Copy()
	isolated.ConnConfig.RuntimeParams["search_path"] = schema + ", pg_catalog"
	pool := openPool(t, isolated, token, []string{schema, "pg_catalog"})
	runSQLFile(t, ctx, pool, "001_schema.sql")
	if seed {
		runSQLFile(t, ctx, pool, "002_seed.sql")
	}
	return pool
}

func runSQLFile(t testing.TB, ctx context.Context, pool *pgxpool.Pool, name string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	content, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "sql", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if _, err := pool.Exec(ctx, string(content), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("apply %s: %v", name, err)
	}
}
