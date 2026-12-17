// Package testdb provides a shared PostgreSQL database with the shopmon
// schema applied. It is separate from testutil so packages that testutil itself
// depends on (e.g. internal/jobs) can run database-backed tests without an
// import cycle.
package testdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	reusableContainerName = "shopmon-test-pg"
	templateLockKey       = int64(0x73686f706d6f6e01)
	slotLockNamespace     = int32(0x73686f70)
	maxDBSlots          = 64
	defaultPoolMaxConns = 8
)

// shared holds the package-level database connection and pool.
var shared struct {
	once     sync.Once
	conn     string
	pool     *pgxpool.Pool
	lockConn *pgx.Conn // held open for the process lifetime to retain the slot advisory lock
	err      error
}

func initDatabase() {
	ctx := context.Background()

	adminConn, err := resolveAdminConn(ctx)
	if err != nil {
		shared.err = err
		return
	}

	dbConn, lockConn, err := acquirePackageDB(ctx, adminConn)
	if err != nil {
		shared.err = err
		return
	}

	poolCfg, err := pgxpool.ParseConfig(dbConn)
	if err != nil {
		_ = lockConn.Close(ctx)
		shared.err = fmt.Errorf("parse pool config: %w", err)
		return
	}
	poolCfg.MaxConns = defaultPoolMaxConns
	poolCfg.MinConns = 1
	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	poolCfg.ConnConfig.RuntimeParams["synchronous_commit"] = "off"

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		_ = lockConn.Close(ctx)
		shared.err = fmt.Errorf("create pool: %w", err)
		return
	}

	shared.conn = dbConn
	shared.pool = pool
	shared.lockConn = lockConn
}

// resolveAdminConn returns a connection string to the Postgres instance's
// maintenance database ("postgres"). When TEST_DATABASE_URL is set (e.g. a CI
// service container), it connects directly with zero container startup. Locally
// it reuses a single named tmpfs container across all test packages and runs.
func resolveAdminConn(ctx context.Context) (string, error) {
	if envURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); envURL != "" {
		return envURL, nil
	}

	useReusable := os.Getenv("CI") == "" && os.Getenv("TESTDB_EPHEMERAL") == ""
	if !useReusable {
		return startPostgresContainer(ctx, false)
	}

	urlFile := filepath.Join(os.TempDir(), reusableContainerName+".url")
	if cached, ok := probeCachedURL(ctx, urlFile); ok {
		return cached, nil
	}

	lockFile := filepath.Join(os.TempDir(), reusableContainerName+".lock")
	unlock, err := acquireFileLock(lockFile)
	if err != nil {
		return "", fmt.Errorf("lock postgres startup: %w", err)
	}
	defer unlock()

	// Re-check after acquiring the lock so sibling packages starting in parallel
	// reuse the container started by the first package without touching Docker.
	if cached, ok := probeCachedURL(ctx, urlFile); ok {
		return cached, nil
	}

	connStr, err := startPostgresContainer(ctx, true)
	if err != nil {
		return "", err
	}

	// Atomic write so concurrent readers never observe a partial URL.
	tmpFile := fmt.Sprintf("%s.%d.tmp", urlFile, os.Getpid())
	if writeErr := os.WriteFile(tmpFile, []byte(connStr), 0o600); writeErr == nil {
		_ = os.Rename(tmpFile, urlFile)
	}
	return connStr, nil
}

func probeCachedURL(ctx context.Context, urlFile string) (string, bool) {
	raw, err := os.ReadFile(urlFile)
	if err != nil {
		return "", false
	}
	connStr := strings.TrimSpace(string(raw))
	if connStr == "" {
		return "", false
	}

	probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	conn, err := pgx.Connect(probeCtx, connStr)
	if err != nil {
		return "", false
	}
	_ = conn.Close(probeCtx)
	return connStr, true
}

func acquireFileLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func startPostgresContainer(ctx context.Context, reuse bool) (string, error) {
	opts := []testcontainers.ContainerCustomizer{
		postgres.WithDatabase("postgres"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		testcontainers.WithTmpfs(map[string]string{"/var/lib/postgresql/data": "rw"}),
		testcontainers.WithCmdArgs(
			"-c", "synchronous_commit=off",
			"-c", "full_page_writes=off",
			"-c", "max_connections=200",
		),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second),
		),
	}
	if reuse {
		// Disable Ryuk for the shared reusable container so the reaper does not
		// terminate shopmon-test-pg 10s after the first package binary exits
		// (while slower sibling packages or subsequent test runs still use it).
		if os.Getenv("TESTCONTAINERS_RYUK_DISABLED") == "" {
			_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
		}
		opts = append(opts, testcontainers.WithReuseByName(reusableContainerName))
	}

	pgContainer, err := postgres.Run(ctx, "postgres:17-alpine", opts...)
	if err != nil {
		return "", fmt.Errorf("start postgres: %w", err)
	}
	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return "", fmt.Errorf("postgres conn string: %w", err)
	}
	if err := waitForPostgresReady(ctx, connStr); err != nil {
		return "", err
	}
	return connStr, nil
}

// waitForPostgresReady verifies Postgres accepts SQL connections. When a stopped
// reusable tmpfs container is restarted, Docker still retains log lines from its
// first boot, so wait.ForLog returns early while initdb is still running.
func waitForPostgresReady(ctx context.Context, connStr string) error {
	deadline := time.Now().Add(30 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		attemptCtx, cancel := context.WithTimeout(ctx, time.Second)
		conn, err := pgx.Connect(attemptCtx, connStr)
		if err == nil {
			err = conn.Ping(attemptCtx)
			_ = conn.Close(attemptCtx)
			cancel()
			if err == nil {
				return nil
			}
		} else {
			cancel()
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return fmt.Errorf("postgres not ready after 30s: %w", lastErr)
}

// acquirePackageDB ensures a schema-hashed template database exists on the
// shared Postgres instance, then claims an exclusive per-process database slot
// via a session-level advisory lock. The returned lockConn must stay open for
// the lifetime of the test binary so Postgres releases the slot automatically
// on process exit.
func acquirePackageDB(ctx context.Context, adminConnStr string) (string, *pgx.Conn, error) {
	schemaSQL, err := os.ReadFile(schemaPath())
	if err != nil {
		return "", nil, fmt.Errorf("read schema: %w", err)
	}
	sum := sha256.Sum256(schemaSQL)
	schemaHash := hex.EncodeToString(sum[:6])
	tplName := "shopmon_tpl_" + schemaHash

	lockConn, err := pgx.Connect(ctx, adminConnStr)
	if err != nil {
		return "", nil, fmt.Errorf("connect admin postgres: %w", err)
	}

	if err := ensureTemplateDB(ctx, lockConn, adminConnStr, tplName, string(schemaSQL)); err != nil {
		_ = lockConn.Close(ctx)
		return "", nil, err
	}

	slot, err := claimSlot(ctx, lockConn)
	if err != nil {
		_ = lockConn.Close(ctx)
		return "", nil, err
	}

	slotDB := fmt.Sprintf("shopmon_slot_%s_%d", schemaHash, slot)
	if err := ensureSlotDB(ctx, lockConn, slotDB, tplName); err != nil {
		_ = lockConn.Close(ctx)
		return "", nil, err
	}

	slotConnStr, err := replaceDatabase(adminConnStr, slotDB)
	if err != nil {
		_ = lockConn.Close(ctx)
		return "", nil, err
	}
	return slotConnStr, lockConn, nil
}

func ensureTemplateDB(ctx context.Context, adminConn *pgx.Conn, adminConnStr, tplName, schemaSQL string) error {
	exists, err := databaseExists(ctx, adminConn, tplName)
	if err != nil {
		return fmt.Errorf("check template db: %w", err)
	}
	if exists {
		return nil
	}

	if _, err := adminConn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return fmt.Errorf("lock template creation: %w", err)
	}
	defer func() {
		_, _ = adminConn.Exec(ctx, "SELECT pg_advisory_unlock($1)", templateLockKey)
	}()

	exists, err = databaseExists(ctx, adminConn, tplName)
	if err != nil {
		return fmt.Errorf("recheck template db: %w", err)
	}
	if exists {
		return nil
	}

	// Best-effort prune obsolete schema databases from earlier schema hashes so
	// tmpfs memory does not grow across schema edits.
	pruneOldDatabases(ctx, adminConn, tplName)

	buildDB := fmt.Sprintf("shopmon_build_%d", os.Getpid())
	_, _ = adminConn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{buildDB}.Sanitize())
	if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{buildDB}.Sanitize()); err != nil {
		return fmt.Errorf("create build db: %w", err)
	}

	buildConnStr, err := replaceDatabase(adminConnStr, buildDB)
	if err != nil {
		return err
	}
	if err := applySchemaAndHelpers(ctx, buildConnStr, schemaSQL); err != nil {
		_, _ = adminConn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{buildDB}.Sanitize())
		return err
	}

	if _, err := adminConn.Exec(ctx, fmt.Sprintf(
		"ALTER DATABASE %s RENAME TO %s",
		pgx.Identifier{buildDB}.Sanitize(),
		pgx.Identifier{tplName}.Sanitize(),
	)); err != nil {
		_, _ = adminConn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{buildDB}.Sanitize())
		return fmt.Errorf("rename template db: %w", err)
	}
	return nil
}

func applySchemaAndHelpers(ctx context.Context, connStr, schemaSQL string) error {
	conn, err := pgx.Connect(ctx, connStr)
	if err != nil {
		return fmt.Errorf("connect build db: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	if _, err := conn.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}

	// Pre-compile a static PL/pgSQL reset function so each test resets only
	// tables that actually hold rows using DELETE under replica replication role
	// (avoiding TRUNCATE's relfilenode churn across all 50 tables).
	rows, err := conn.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY tablename`)
	if err != nil {
		return fmt.Errorf("list public tables: %w", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("scan table name: %w", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate public tables: %w", err)
	}

	var deleteBody strings.Builder
	var truncateTargets []string
	for _, tbl := range tables {
		ident := "public." + pgx.Identifier{tbl}.Sanitize()
		truncateTargets = append(truncateTargets, ident)
		fmt.Fprintf(&deleteBody, "    IF EXISTS (SELECT 1 FROM %s LIMIT 1) THEN DELETE FROM %s; END IF;\n", ident, ident)
	}

	// If the connected role lacks superuser privileges for session_replication_role
	// (e.g. a restricted external TEST_DATABASE_URL), fall back to TRUNCATE.
	fnSQL := fmt.Sprintf(`
CREATE OR REPLACE FUNCTION public._shopmon_test_reset() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    prev_role text := current_setting('session_replication_role');
BEGIN
    BEGIN
        PERFORM set_config('session_replication_role', 'replica', true);
    EXCEPTION WHEN insufficient_privilege THEN
        TRUNCATE TABLE %s CASCADE;
        RETURN;
    END;
%s
    PERFORM set_config('session_replication_role', prev_role, true);
END;
$$;`, strings.Join(truncateTargets, ", "), deleteBody.String())

	if _, err := conn.Exec(ctx, fnSQL); err != nil {
		return fmt.Errorf("create test reset function: %w", err)
	}
	return nil
}

func pruneOldDatabases(ctx context.Context, adminConn *pgx.Conn, currentTpl string) {
	currentPrefix := strings.TrimPrefix(currentTpl, "shopmon_tpl_")
	rows, err := adminConn.Query(ctx, `
		SELECT datname FROM pg_database
		WHERE (datname LIKE 'shopmon_tpl_%' OR datname LIKE 'shopmon_slot_%')
		  AND datname <> $1
		  AND datname NOT LIKE $2
	`, currentTpl, "shopmon_slot_"+currentPrefix+"_%")
	if err != nil {
		return
	}
	var stale []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			stale = append(stale, name)
		}
	}
	rows.Close()
	for _, name := range stale {
		_, _ = adminConn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize())
	}
}

func claimSlot(ctx context.Context, conn *pgx.Conn) (int32, error) {
	for slot := range int32(maxDBSlots) {
		var ok bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1, $2)", slotLockNamespace, slot).Scan(&ok); err != nil {
			return 0, fmt.Errorf("acquire db slot lock: %w", err)
		}
		if ok {
			return slot, nil
		}
	}
	return 0, fmt.Errorf("no free test database slots (all %d in use)", maxDBSlots)
}

func ensureSlotDB(ctx context.Context, adminConn *pgx.Conn, slotDB, tplName string) error {
	exists, err := databaseExists(ctx, adminConn, slotDB)
	if err != nil {
		return fmt.Errorf("check slot db: %w", err)
	}
	if exists {
		return nil
	}

	// Serialize CREATE DATABASE ... WITH TEMPLATE against the shared template
	// because Postgres rejects concurrent copies from the same template (55006).
	if _, err := adminConn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return fmt.Errorf("lock template copy: %w", err)
	}
	defer func() {
		_, _ = adminConn.Exec(ctx, "SELECT pg_advisory_unlock($1)", templateLockKey)
	}()

	exists, err = databaseExists(ctx, adminConn, slotDB)
	if err != nil {
		return fmt.Errorf("recheck slot db: %w", err)
	}
	if exists {
		return nil
	}

	if _, err := adminConn.Exec(ctx, fmt.Sprintf(
		"CREATE DATABASE %s WITH TEMPLATE %s",
		pgx.Identifier{slotDB}.Sanitize(),
		pgx.Identifier{tplName}.Sanitize(),
	)); err != nil {
		return fmt.Errorf("clone slot db %s from %s: %w", slotDB, tplName, err)
	}
	return nil
}

func databaseExists(ctx context.Context, conn *pgx.Conn, name string) (bool, error) {
	var exists bool
	err := conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists)
	return exists, err
}

func replaceDatabase(connStr, dbName string) (string, error) {
	parsed, err := url.Parse(connStr)
	if err != nil {
		return "", fmt.Errorf("parse database url: %w", err)
	}
	parsed.Path = "/" + dbName
	return parsed.String(), nil
}

// ConnString returns the connection string of this package's isolated database,
// starting or connecting to the shared Postgres instance on first use.
func ConnString(t *testing.T) string {
	t.Helper()
	shared.once.Do(initDatabase)
	if shared.err != nil {
		t.Fatalf("failed to start postgres database: %v", shared.err)
	}
	return shared.conn
}

// Pool returns the package-level shared connection pool. Callers must not close
// the returned pool; it is reused across tests in the same package binary.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	shared.once.Do(initDatabase)
	if shared.err != nil {
		t.Fatalf("failed to start postgres database: %v", shared.err)
	}
	return shared.pool
}

// Setup returns the shared package pool with all tables emptied so each test
// starts from a clean slate.
func Setup(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := Pool(t)
	TruncateAll(t, pool)
	return pool
}

// TruncateAll empties every table in the public schema.
func TruncateAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	if _, err := pool.Exec(context.Background(), `SELECT public._shopmon_test_reset()`); err == nil {
		return
	} else {
		// Fall back if called against a pool whose database was not created by testdb.
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42883" {
			t.Fatalf("failed to reset tables: %v", err)
		}
	}

	_, err := pool.Exec(context.Background(), `
		DO $$
		DECLARE targets text;
		BEGIN
			SELECT string_agg(format('%I.%I', schemaname, tablename), ', ')
			INTO targets
			FROM pg_tables WHERE schemaname = 'public';

			EXECUTE 'TRUNCATE TABLE ' || targets || ' CASCADE';
		END $$;
	`)
	if err != nil {
		t.Fatalf("failed to truncate tables: %v", err)
	}
}

// schemaPath returns the absolute path to sql/schema.sql relative to this file.
func schemaPath() string {
	_, filename, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(filename), "..", "..", "..", "sql", "schema.sql")
}
