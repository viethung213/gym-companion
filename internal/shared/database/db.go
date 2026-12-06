package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	_ "github.com/lib/pq" // PostgreSQL driver registration.
)

// Registry manages and isolates database connection pools for all modules.
type Registry struct {
	mu             sync.RWMutex
	pools          map[string]*sql.DB
	migrationOnces sync.Map
}

var (
	//nolint:gochecknoglobals // Singleton database registry instance.
	instance *Registry
	//nolint:gochecknoglobals // Ensures singleton initialization once.
	once sync.Once
)

// GetRegistry returns the singleton instance of the database connection Registry.
func GetRegistry() *Registry {
	once.Do(func() {
		instance = &Registry{
			pools: make(map[string]*sql.DB),
		}
	})
	return instance
}

// GetPool retrieves or instantiates a PostgreSQL connection pool dedicated to a specific module.
// It resolves the connection string by reading module-specific environment variables
// (e.g. AUTH_DATABASE_URL).
// Fallback is database-wide DATABASE_URL with a schema search_path query parameter.
func (r *Registry) GetPool(module string) (*sql.DB, error) {
	module = strings.ToLower(module)

	// Thread-safe read lock check
	r.mu.RLock()
	db, exists := r.pools[module]
	r.mu.RUnlock()

	if exists {
		return db, nil
	}

	// Lock for writing and double-check
	r.mu.Lock()
	defer r.mu.Unlock()

	db, exists = r.pools[module]
	if exists {
		return db, nil
	}

	// 1. Resolve Connection String
	// Look up module-specific URL (e.g., AUTH_DATABASE_URL)
	envKey := strings.ToUpper(module) + "_DATABASE_URL"
	dbURL := os.Getenv(envKey)

	group := getModuleGroup(module)
	groupEnvKey := strings.ToUpper(group) + "_DATABASE_URL"

	if dbURL == "" {
		// Look up group-level URL (e.g., CORE_DATABASE_URL or AI_DATABASE_URL)
		dbURL = os.Getenv(groupEnvKey)
	}

	if dbURL == "" {
		// Fallback to global DATABASE_URL
		dbURL = os.Getenv("DATABASE_URL")
	}

	if dbURL == "" {
		return nil, fmt.Errorf("database URL not configured for module %s (set %s, %s, or DATABASE_URL)", module, envKey, groupEnvKey)
	}

	// Inject search_path parameter to enforce module schema isolation at query time
	// while allowing fallback to public schema for shared extensions and functions
	if !strings.Contains(dbURL, "search_path") {
		if strings.Contains(dbURL, "?") {
			dbURL = fmt.Sprintf("%s&search_path=%s,public", dbURL, module)
		} else {
			dbURL = fmt.Sprintf("%s?search_path=%s,public", dbURL, module)
		}
	}

	// Enforce UTC timezone to ensure consistency between application and database
	if !strings.Contains(strings.ToLower(dbURL), "timezone=") {
		if strings.Contains(dbURL, "?") {
			dbURL += "&timezone=UTC"
		} else {
			dbURL += "?timezone=UTC"
		}
	}

	// 2. Open Connection
	conn, err := sql.Open("postgres", dbURL)
	if err != nil {
		return nil, fmt.Errorf("open db pool for module %s: %w", module, err)
	}

	// Configure pool parameters
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(15)
	conn.SetConnMaxLifetime(5 * time.Minute)

	// Verify connection
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping db pool for module %s: %w", module, err)
	}

	r.pools[module] = conn

	// Ensure embedded database schema migrations and seeds are automatically applied
	// for this module's target group safely across processes/pods using a PostgreSQL distributed advisory lock.
	onceVal, _ := r.migrationOnces.LoadOrStore(group, &sync.Once{})
	groupOnce, ok := onceVal.(*sync.Once)
	if !ok {
		return nil, fmt.Errorf("unexpected type for migration once: %T", onceVal)
	}

	var migErr error
	groupOnce.Do(func() {
		migCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		migErr = RunAutoMigrations(migCtx, conn, group)
	})
	if migErr != nil {
		return nil, fmt.Errorf("auto-migrate database on pool initialization for module %s (%s): %w", module, group, migErr)
	}

	return conn, nil
}

func getModuleGroup(module string) string {
	switch strings.ToLower(module) {
	case "coaching", "nutrition", "notification":
		return "ai"
	default:
		return "core"
	}
}

// CloseAll closes all open database connection pools in the registry.
func (r *Registry) CloseAll() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for module, pool := range r.pools {
		if pool != nil {
			_ = pool.Close()
		}
		delete(r.pools, module)
	}
}
