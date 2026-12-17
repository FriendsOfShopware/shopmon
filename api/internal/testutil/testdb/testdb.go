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
	"strconv"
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

	stateDir, err := testdbStateDir()
	if err != nil {
		return "", fmt.Errorf("resolve testdb state dir: %w", err)
	}

	urlFile := filepath.Join(stateDir, reusableContainerName+".url")
	if cached, ok := probeCachedURL(ctx, urlFile); ok {
		return cached, nil
	}

	lockFile := filepath.Join(stateDir, reusableContainerName+".lock")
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

	// Atomic write via an exclusively created temp file in the user-private dir
	// so concurrent readers never observe a partial URL and no other local user
	// can pre-plant a symlink.
	writeCachedURL(stateDir, urlFile, connStr)
	return connStr, nil
}

func testdbStateDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, fmt.Sprintf("%s-%d", reusableContainerName, os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("state path %q is not a regular directory", dir)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Getuid() {
		return "", fmt.Errorf("state directory %q is owned by uid %d, want %d", dir, stat.Uid, os.Getuid())
	}
	if info.Mode().Perm() != 0o700 {
		_ = os.Chmod(dir, 0o700)
	}
	return dir, nil
}

func writeCachedURL(dir, urlFile, connStr string) {
	tmp, err := os.CreateTemp(dir, reusableContainerName+".url.*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(connStr); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, urlFile); err != nil {
		_ = os.Remove(tmpName)
	}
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
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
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

// acquirePackageDB claims an exclusive per-process database slot via a
// session-level advisory lock, then ensures a schema-hashed slot database
// exists (cloning from a schema-hashed template under a single lock when
// needed). The returned lockConn must stay open for the lifetime of the test
// binary so Postgres releases the slot automatically on process exit.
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

	slot, err := claimSlot(ctx, lockConn)
	if err != nil {
		_ = lockConn.Close(ctx)
		return "", nil, err
	}

	slotDB := fmt.Sprintf("shopmon_slot_%s_%d", schemaHash, slot)
	if err := ensureSlotDB(ctx, lockConn, adminConnStr, slotDB, tplName, string(schemaSQL)); err != nil {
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

// ensureTemplateDBLocked creates tplName if absent. Callers must hold templateLockKey.
func ensureTemplateDBLocked(ctx context.Context, adminConn *pgx.Conn, adminConnStr, tplName, schemaSQL string) error {
	exists, err := databaseExists(ctx, adminConn, tplName)
	if err != nil {
		return fmt.Errorf("check template db: %w", err)
	}
	if exists {
		return nil
	}

	// Best-effort prune obsolete schema databases whose slots are not currently
	// locked by any active test process so tmpfs memory does not grow across
	// schema edits.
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
	// Skip slot databases whose slot advisory lock is currently held by another
	// process (e.g. a sibling worktree running tests with a different schema
	// hash whose pool has not opened its first connection yet).
	activeSlots := map[int32]struct{}{}
	lockRows, err := adminConn.Query(ctx, `
		SELECT objid::int4 FROM pg_locks
		WHERE locktype = 'advisory' AND classid = $1::oid AND granted
	`, uint32(slotLockNamespace))
	if err != nil {
		return
	}
	for lockRows.Next() {
		var slot int32
		if scanErr := lockRows.Scan(&slot); scanErr == nil {
			activeSlots[slot] = struct{}{}
		}
	}
	lockRows.Close()
	if lockRows.Err() != nil {
		return
	}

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
			if strings.HasPrefix(name, "shopmon_slot_") {
				idx := strings.LastIndex(name, "_")
				if idx < 0 {
					continue
				}
				slotNum, parseErr := strconv.ParseInt(name[idx+1:], 10, 32)
				if parseErr != nil {
					continue
				}
				if _, busy := activeSlots[int32(slotNum)]; busy {
					continue
				}
			}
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

func ensureSlotDB(ctx context.Context, adminConn *pgx.Conn, adminConnStr, slotDB, tplName, schemaSQL string) error {
	exists, err := databaseExists(ctx, adminConn, slotDB)
	if err != nil {
		return fmt.Errorf("check slot db: %w", err)
	}
	if exists {
		return nil
	}

	// Hold one lock across template creation and CREATE DATABASE ... WITH TEMPLATE
	// so concurrent worktrees with different schema hashes cannot prune a template
	// before another process finishes cloning it, and concurrent copies from the
	// same template never hit SQLSTATE 55006.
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

	if err := ensureTemplateDBLocked(ctx, adminConn, adminConnStr, tplName, schemaSQL); err != nil {
		return err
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
	// pgx applies dbname/database query parameters after the URL path; strip
	// them so callers passing e.g. ?dbname=postgres still connect to dbName.
	query := parsed.Query()
	for k := range query {
		if strings.EqualFold(k, "dbname") || strings.EqualFold(k, "database") {
			query.Del(k)
		}
	}
	parsed.RawQuery = query.Encode()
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
