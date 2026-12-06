package database

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func TestStripBOM(t *testing.T) {
	tests := []struct {
		name string
		give []byte
		want []byte
	}{
		{
			name: "With UTF-8 BOM",
			give: append([]byte{0xEF, 0xBB, 0xBF}, []byte("SELECT 1;")...),
			want: []byte("SELECT 1;"),
		},
		{
			name: "Without BOM",
			give: []byte("SELECT 1;"),
			want: []byte("SELECT 1;"),
		},
		{
			name: "Empty slice",
			give: []byte{},
			want: []byte{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripUTF8BOM(tt.give)
			if !bytes.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveMigrationTargets(t *testing.T) {
	tests := []struct {
		name string
		give []string
		want []string
	}{
		{
			name: "empty defaults to core and ai",
			give: nil,
			want: []string{"core", "ai"},
		},
		{
			name: "all expands to core and ai",
			give: []string{"all"},
			want: []string{"core", "ai"},
		},
		{
			name: "single core target",
			give: []string{" CORE "},
			want: []string{"core"},
		},
		{
			name: "deduplicates repeated targets",
			give: []string{"core", "ai", "core"},
			want: []string{"core", "ai"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveMigrationTargets(tt.give)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunAutoMigrationsWithFS_TracksAndSkipsApplied(t *testing.T) {
	db, state := openFakeMigratorDB(t)

	mFS := fstest.MapFS{
		"migrations/core/01-auth.sql":     {Data: []byte("CREATE TABLE auth.users (id INT);")},
		"migrations/core/02-exercise.sql": {Data: []byte("CREATE TABLE exercise.items (id INT);")},
	}
	sFS := fstest.MapFS{
		"seeds/01-roles.sql": {Data: []byte("INSERT INTO auth.roles VALUES ('user');")},
	}

	// First run: applies both migrations and the seed.
	if err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "core"); err != nil {
		t.Fatalf("first run got err %v, want nil", err)
	}

	wantFirst := []string{
		"CREATE TABLE auth.users (id INT);",
		"CREATE TABLE exercise.items (id INT);",
	}
	if !slices.Equal(state.executedMigrations, wantFirst) {
		t.Fatalf("first run migrations: got %v, want %v", state.executedMigrations, wantFirst)
	}
	if state.lockCount != 2 || state.unlockCount != 2 {
		t.Fatalf("advisory lock counts: got lock=%d unlock=%d, want 2/2",
			state.lockCount, state.unlockCount)
	}
	wantLocks := []int64{migrationBootstrapLockID, migrationCoreLockID}
	if !slices.Equal(state.acquiredLocks, wantLocks) {
		t.Fatalf("acquired locks: got %v, want %v", state.acquiredLocks, wantLocks)
	}
	if !slices.Equal(state.releasedLocks, wantLocks) {
		t.Fatalf("released locks: got %v, want %v", state.releasedLocks, wantLocks)
	}
	if len(state.executedSeeds) != 1 {
		t.Fatalf("first run seeds: got %d, want 1", len(state.executedSeeds))
	}

	// Second run: skips all applied migrations.
	state.executedMigrations = nil
	if err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "core"); err != nil {
		t.Fatalf("second run got err %v, want nil", err)
	}
	if len(state.executedMigrations) != 0 {
		t.Fatalf("second run migrations: got %v, want none", state.executedMigrations)
	}

	// Third run with a newly added migration: executes only the new file.
	mFS["migrations/core/03-profile.sql"] = &fstest.MapFile{
		Data: []byte("CREATE TABLE profile.users (id INT);"),
	}
	if err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "core"); err != nil {
		t.Fatalf("third run got err %v, want nil", err)
	}
	wantThird := []string{"CREATE TABLE profile.users (id INT);"}
	if !slices.Equal(state.executedMigrations, wantThird) {
		t.Fatalf("third run migrations: got %v, want %v", state.executedMigrations, wantThird)
	}
}

func TestRunAutoMigrationsWithFS_ChecksumMismatch(t *testing.T) {
	db, state := openFakeMigratorDB(t)

	mFS := fstest.MapFS{
		"migrations/ai/01-coaching.sql": {Data: []byte("CREATE TABLE coaching.plans (id INT);")},
	}
	sFS := fstest.MapFS{}

	if err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "ai"); err != nil {
		t.Fatalf("initial run got err %v, want nil", err)
	}

	// Modify already-applied migration file.
	mFS["migrations/ai/01-coaching.sql"] = &fstest.MapFile{
		Data: []byte("CREATE TABLE coaching.plans (id BIGINT);"),
	}
	state.executedMigrations = nil

	err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "ai")
	if !errors.Is(err, ErrMigrationChecksumMismatch) {
		t.Fatalf("got err %v, want ErrMigrationChecksumMismatch", err)
	}
	if len(state.executedMigrations) != 0 {
		t.Fatalf("modified migration should not execute: got %v", state.executedMigrations)
	}
	if state.lockCount != state.unlockCount {
		t.Fatalf("advisory lock leaked: lock=%d unlock=%d", state.lockCount, state.unlockCount)
	}
}

func TestRunAutoMigrationsWithFS_RollbackOnError(t *testing.T) {
	db, state := openFakeMigratorDB(t)
	state.failOnSQL = "BROKEN SQL;"

	mFS := fstest.MapFS{
		"migrations/ai/01-ok.sql":     {Data: []byte("CREATE TABLE ai.ok (id INT);")},
		"migrations/ai/02-broken.sql": {Data: []byte("BROKEN SQL;")},
	}
	sFS := fstest.MapFS{}

	err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "ai")
	if err == nil {
		t.Fatal("got nil error, want error from broken migration")
	}
	if state.rollbackCount != 1 {
		t.Fatalf("rollback count: got %d, want 1", state.rollbackCount)
	}
	if _, recorded := state.applied["ai/01-ok.sql"]; !recorded {
		t.Fatal("01-ok.sql should remain committed in schema_migrations")
	}
	if _, recorded := state.applied["ai/02-broken.sql"]; recorded {
		t.Fatal("02-broken.sql should not be recorded in schema_migrations after rollback")
	}
	if state.lockCount != state.unlockCount {
		t.Fatalf("advisory lock leaked: lock=%d unlock=%d", state.lockCount, state.unlockCount)
	}
}

func TestRunAutoMigrationsWithFS_AITargetSkipsSeeds(t *testing.T) {
	db, state := openFakeMigratorDB(t)

	mFS := fstest.MapFS{
		"migrations/ai/01-coaching.sql": {Data: []byte("CREATE TABLE coaching.plans (id INT);")},
	}
	sFS := fstest.MapFS{
		"seeds/01-roles.sql": {Data: []byte("INSERT INTO auth.roles VALUES ('user');")},
	}

	if err := runAutoMigrationsWithFS(context.Background(), db, mFS, sFS, "ai"); err != nil {
		t.Fatalf("got err %v, want nil", err)
	}
	if len(state.executedSeeds) != 0 {
		t.Fatalf("ai target should not run core seeds: got %v", state.executedSeeds)
	}
	wantLocks := []int64{migrationBootstrapLockID, migrationAILockID}
	if !slices.Equal(state.acquiredLocks, wantLocks) {
		t.Fatalf("ai acquired locks: got %v, want %v", state.acquiredLocks, wantLocks)
	}
	if migrationCoreLockID == migrationAILockID {
		t.Fatal("core and ai must use distinct advisory lock IDs")
	}
}

// --- Lightweight in-memory sql/driver for migrator unit tests ---

type fakeMigratorState struct {
	mu                 sync.Mutex
	tableCreated       bool
	lockCount          int
	unlockCount        int
	acquiredLocks      []int64
	releasedLocks      []int64
	rollbackCount      int
	failOnSQL          string
	applied            map[string]string // "target/filename" -> checksum
	executedMigrations []string
	executedSeeds      []string
}

type fakeMigratorConnector struct {
	state *fakeMigratorState
}

var (
	_ driver.Connector      = (*fakeMigratorConnector)(nil)
	_ driver.Conn           = (*fakeMigratorConn)(nil)
	_ driver.ConnBeginTx    = (*fakeMigratorConn)(nil)
	_ driver.ExecerContext  = (*fakeMigratorConn)(nil)
	_ driver.QueryerContext = (*fakeMigratorConn)(nil)
	_ driver.Tx             = (*fakeMigratorTx)(nil)
	_ driver.Rows           = (*fakeMigratorRows)(nil)
)

func openFakeMigratorDB(t *testing.T) (*sql.DB, *fakeMigratorState) {
	t.Helper()

	state := &fakeMigratorState{
		applied: make(map[string]string),
	}
	db := sql.OpenDB(&fakeMigratorConnector{state: state})
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db, state
}

func (c *fakeMigratorConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeMigratorConn{state: c.state}, nil
}

func (c *fakeMigratorConnector) Driver() driver.Driver {
	return nil
}

type fakeMigratorConn struct {
	state      *fakeMigratorState
	inTx       bool
	pendingKey string
	pendingSum string
	pendingSQL string
}

func (c *fakeMigratorConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not implemented")
}

func (c *fakeMigratorConn) Close() error {
	return nil
}

func (c *fakeMigratorConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *fakeMigratorConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	c.inTx = true
	c.pendingKey = ""
	c.pendingSum = ""
	c.pendingSQL = ""
	return &fakeMigratorTx{conn: c}, nil
}

func (c *fakeMigratorConn) ExecContext(
	_ context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	trimmed := strings.TrimSpace(query)
	switch {
	case strings.Contains(trimmed, "pg_advisory_lock"):
		c.state.lockCount++
		if len(args) > 0 {
			if id, ok := args[0].Value.(int64); ok {
				c.state.acquiredLocks = append(c.state.acquiredLocks, id)
			}
		}
		return driver.RowsAffected(0), nil
	case strings.Contains(trimmed, "pg_advisory_unlock"):
		c.state.unlockCount++
		if len(args) > 0 {
			if id, ok := args[0].Value.(int64); ok {
				c.state.releasedLocks = append(c.state.releasedLocks, id)
			}
		}
		return driver.RowsAffected(0), nil
	case strings.Contains(trimmed, "CREATE TABLE IF NOT EXISTS public.schema_migrations"):
		c.state.tableCreated = true
		return driver.RowsAffected(0), nil
	case strings.HasPrefix(trimmed, "INSERT INTO public.schema_migrations"):
		target, _ := args[0].Value.(string)
		filename, _ := args[1].Value.(string)
		checksum, _ := args[2].Value.(string)
		key := target + "/" + filename
		if c.inTx {
			c.pendingKey = key
			c.pendingSum = checksum
		} else {
			c.state.applied[key] = checksum
		}
		return driver.RowsAffected(1), nil
	}

	if c.state.failOnSQL != "" && strings.Contains(trimmed, c.state.failOnSQL) {
		return nil, errors.New("simulated sql execution error")
	}

	if c.inTx {
		c.pendingSQL = trimmed
	} else {
		c.state.executedSeeds = append(c.state.executedSeeds, trimmed)
	}
	return driver.RowsAffected(1), nil
}

func (c *fakeMigratorConn) QueryContext(
	_ context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	if strings.Contains(query, "to_regclass") {
		return &fakeMigratorRows{
			columns: []string{"legacy"},
			data:    [][]driver.Value{{false}},
		}, nil
	}

	if strings.Contains(query, "FROM public.schema_migrations") {
		target, _ := args[0].Value.(string)
		prefix := target + "/"
		var rows [][]driver.Value
		for key, sum := range c.state.applied {
			if strings.HasPrefix(key, prefix) {
				rows = append(rows, []driver.Value{
					strings.TrimPrefix(key, prefix),
					sum,
				})
			}
		}
		return &fakeMigratorRows{
			columns: []string{"filename", "checksum"},
			data:    rows,
		}, nil
	}

	return nil, errors.New("unexpected query in fake migrator driver")
}

type fakeMigratorTx struct {
	conn *fakeMigratorConn
}

func (tx *fakeMigratorTx) Commit() error {
	tx.conn.state.mu.Lock()
	defer tx.conn.state.mu.Unlock()

	if tx.conn.pendingSQL != "" {
		tx.conn.state.executedMigrations = append(
			tx.conn.state.executedMigrations, tx.conn.pendingSQL,
		)
	}
	if tx.conn.pendingKey != "" {
		tx.conn.state.applied[tx.conn.pendingKey] = tx.conn.pendingSum
	}
	tx.conn.inTx = false
	return nil
}

func (tx *fakeMigratorTx) Rollback() error {
	tx.conn.state.mu.Lock()
	defer tx.conn.state.mu.Unlock()

	tx.conn.state.rollbackCount++
	tx.conn.pendingKey = ""
	tx.conn.pendingSum = ""
	tx.conn.pendingSQL = ""
	tx.conn.inTx = false
	return nil
}

type fakeMigratorRows struct {
	columns []string
	data    [][]driver.Value
	idx     int
}

func (r *fakeMigratorRows) Columns() []string {
	return r.columns
}

func (r *fakeMigratorRows) Close() error {
	return nil
}

func (r *fakeMigratorRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}
