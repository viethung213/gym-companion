package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
	"time"
)

//go:embed migrations/*/*.sql
var migrationFS embed.FS

//go:embed seeds/*.sql
var seedFS embed.FS

const (
	// migrationBootstrapLockID is a 64-bit integer derived from "FITAI" in hex (0x4649544149).
	// It is held briefly only while ensuring public.schema_migrations exists.
	migrationBootstrapLockID int64 = 0x4649544149
	// migrationCoreLockID serializes core schema migrations and seeds across pods.
	migrationCoreLockID int64 = 0x4649544149 + 1
	// migrationAILockID serializes AI schema migrations across pods independently of core.
	migrationAILockID int64 = 0x4649544149 + 2

	advisoryUnlockTimeout = 5 * time.Second

	createSchemaMigrationsTableSQL = `
CREATE TABLE IF NOT EXISTS public.schema_migrations (
	target     VARCHAR(64) NOT NULL,
	filename   VARCHAR(255) NOT NULL,
	checksum   VARCHAR(64) NOT NULL,
	applied_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (target, filename)
);`
)

// ErrMigrationChecksumMismatch is returned when an already-applied migration file's content
// differs from the SHA-256 checksum recorded in public.schema_migrations.
var ErrMigrationChecksumMismatch = errors.New("migration checksum mismatch")

// RunAutoMigrations executes versioned SQL migration scripts and seeds embedded in the binary.
// Applied migrations are tracked in public.schema_migrations so each file runs once.
// targets specifies which subdirectories to run ("core", "ai"). If omitted or empty,
// all targets ("core", "ai") are run.
func RunAutoMigrations(ctx context.Context, db *sql.DB, targets ...string) error {
	return runAutoMigrationsWithFS(ctx, db, migrationFS, seedFS, targets...)
}

// RunSeeds executes initial seed SQL scripts embedded in the binary.
func RunSeeds(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire dedicated connection for seeds: %w", err)
	}
	defer conn.Close()

	return runSeedsOnConn(ctx, conn, seedFS)
}

func runAutoMigrationsWithFS(
	ctx context.Context,
	db *sql.DB,
	mFS, sFS fs.FS,
	targets ...string,
) error {
	conn, connErr := db.Conn(ctx)
	if connErr != nil {
		return fmt.Errorf("acquire dedicated connection for migrations: %w", connErr)
	}
	defer conn.Close()

	if err := withAdvisoryLock(ctx, conn, migrationBootstrapLockID, func() error {
		return ensureSchemaMigrationsTable(ctx, conn)
	}); err != nil {
		return err
	}

	dirs := resolveMigrationTargets(targets)
	for _, dir := range dirs {
		lockID := advisoryLockIDForTarget(dir)
		if err := withAdvisoryLock(ctx, conn, lockID, func() error {
			if err := runTargetMigrations(ctx, conn, mFS, dir); err != nil {
				return err
			}
			if dir == "core" {
				if seedErr := runSeedsOnConn(ctx, conn, sFS); seedErr != nil {
					return fmt.Errorf("run seeds: %w", seedErr)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}

	return nil
}

func withAdvisoryLock(
	ctx context.Context,
	conn *sql.Conn,
	lockID int64,
	fn func() error,
) error {
	if _, lockErr := conn.ExecContext(
		ctx, "SELECT pg_advisory_lock($1)", lockID,
	); lockErr != nil {
		return fmt.Errorf("acquire migration advisory lock %d: %w", lockID, lockErr)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), advisoryUnlockTimeout)
		defer cancel()
		if _, unlockErr := conn.ExecContext(
			unlockCtx, "SELECT pg_advisory_unlock($1)", lockID,
		); unlockErr != nil {
			slog.Warn(
				"release migration advisory lock failed",
				"lock_id", lockID,
				"error", unlockErr,
			)
		}
	}()

	return fn()
}

func advisoryLockIDForTarget(target string) int64 {
	switch target {
	case "core":
		return migrationCoreLockID
	case "ai":
		return migrationAILockID
	default:
		h := fnv.New64a()
		_, _ = h.Write([]byte("fitai:migration:" + target))
		return int64(h.Sum64())
	}
}

func resolveMigrationTargets(targets []string) []string {
	if len(targets) == 0 {
		return []string{"core", "ai"}
	}

	dirs := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "all" || t == "" {
			return []string{"core", "ai"}
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		dirs = append(dirs, t)
	}
	return dirs
}

func ensureSchemaMigrationsTable(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, createSchemaMigrationsTableSQL); err != nil {
		return fmt.Errorf("ensure public.schema_migrations table: %w", err)
	}
	return nil
}

func runTargetMigrations(ctx context.Context, conn *sql.Conn, mFS fs.FS, dir string) error {
	subDirPath := "migrations/" + dir
	entries, readDirErr := fs.ReadDir(mFS, subDirPath)
	if readDirErr != nil {
		return fmt.Errorf("read embedded migrations directory %s: %w", subDirPath, readDirErr)
	}

	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)

	if dir == "core" {
		if legacyErr := logLegacyExerciseSchema(ctx, conn); legacyErr != nil {
			return legacyErr
		}
	}

	applied, err := loadAppliedMigrations(ctx, conn, dir)
	if err != nil {
		return err
	}

	var appliedCount, skippedCount int
	for _, file := range files {
		filePath := subDirPath + "/" + file
		content, readFileErr := fs.ReadFile(mFS, filePath)
		if readFileErr != nil {
			return fmt.Errorf("read embedded migration file %s: %w", filePath, readFileErr)
		}

		content = stripUTF8BOM(content)
		checksum := checksumSQL(content)

		if existingChecksum, ok := applied[file]; ok {
			if existingChecksum != checksum {
				return fmt.Errorf(
					"%w for %s: applied=%s current=%s",
					ErrMigrationChecksumMismatch, filePath, existingChecksum, checksum,
				)
			}
			skippedCount++
			continue
		}

		if err := applyMigrationFile(
			ctx, conn, dir, file, string(content), checksum,
		); err != nil {
			return fmt.Errorf("apply embedded migration %s: %w", filePath, err)
		}
		appliedCount++
		slog.InfoContext(ctx, "Applied SQL migration", "dir", dir, "file", file)
	}

	slog.InfoContext(
		ctx,
		"SQL migrations up to date",
		"dir", dir,
		"applied", appliedCount,
		"skipped", skippedCount,
		"total", len(files),
	)
	return nil
}

func loadAppliedMigrations(
	ctx context.Context,
	conn *sql.Conn,
	target string,
) (map[string]string, error) {
	rows, err := conn.QueryContext(
		ctx,
		"SELECT filename, checksum FROM public.schema_migrations WHERE target = $1",
		target,
	)
	if err != nil {
		return nil, fmt.Errorf("query applied migrations for %s: %w", target, err)
	}
	defer rows.Close()

	applied := make(map[string]string)
	for rows.Next() {
		var filename, checksum string
		if scanErr := rows.Scan(&filename, &checksum); scanErr != nil {
			return nil, fmt.Errorf("scan applied migration for %s: %w", target, scanErr)
		}
		applied[filename] = checksum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate applied migrations for %s: %w", target, err)
	}

	return applied, nil
}

func applyMigrationFile(
	ctx context.Context,
	conn *sql.Conn,
	target, file, sqlContent, checksum string,
) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer func() {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			slog.Warn("rollback migration transaction failed",
				"dir", target, "file", file, "error", rbErr)
		}
	}()

	if _, err := tx.ExecContext(ctx, sqlContent); err != nil {
		return fmt.Errorf("execute sql: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		"INSERT INTO public.schema_migrations (target, filename, checksum) VALUES ($1, $2, $3)",
		target, file, checksum,
	); err != nil {
		return fmt.Errorf("record schema migration: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration transaction: %w", err)
	}
	return nil
}

// logLegacyExerciseSchema reports a database created before the exercise
// catalog refactor (docs/05 D4).
func logLegacyExerciseSchema(ctx context.Context, conn *sql.Conn) error {
	var legacy bool
	err := conn.QueryRowContext(
		ctx, "SELECT to_regclass('exercise.body_parts') IS NOT NULL",
	).Scan(&legacy)
	if err != nil {
		return fmt.Errorf("check legacy exercise schema: %w", err)
	}
	if legacy {
		slog.ErrorContext(
			ctx,
			"Legacy exercise schema detected (table exercise.body_parts exists); "+
				"reset the database (docker compose down -v) before starting, "+
				"see docs/05_exercise_catalog_refactor_spec.md D4",
		)
	}

	return nil
}

func runSeedsOnConn(ctx context.Context, conn *sql.Conn, sFS fs.FS) error {
	entries, readDirErr := fs.ReadDir(sFS, "seeds")
	if readDirErr != nil {
		return fmt.Errorf("read embedded seeds directory: %w", readDirErr)
	}

	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)

	slog.InfoContext(ctx, "Executing embedded SQL seeds", "count", len(files))

	for _, file := range files {
		content, readFileErr := fs.ReadFile(sFS, "seeds/"+file)
		if readFileErr != nil {
			return fmt.Errorf("read embedded seed file %s: %w", file, readFileErr)
		}

		content = stripUTF8BOM(content)

		if _, execErr := conn.ExecContext(ctx, string(content)); execErr != nil {
			return fmt.Errorf("execute embedded seed %s: %w", file, execErr)
		}
		slog.InfoContext(ctx, "Successfully applied SQL seed", "file", file)
	}

	return nil
}

func stripUTF8BOM(content []byte) []byte {
	return bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))
}

func checksumSQL(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
