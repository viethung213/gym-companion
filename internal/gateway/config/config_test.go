package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartupConfig_DefaultsAndCustomValues(t *testing.T) {
	t.Setenv("INTERNAL_SECRET", "test-secret")
	t.Setenv("GATEWAY_ADMIN_KEY", "test-admin-key")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	// 1. Test Default Values
	cfg, err := LoadStartupConfig()
	require.NoError(t, err)
	assert.NotEmpty(t, cfg.Port)
	assert.NotEmpty(t, cfg.ConfigPath)
	assert.Equal(t, "test-secret", cfg.InternalSecret)
	assert.Equal(t, time.Minute, cfg.TokenTTL)
	assert.Equal(t, 2*time.Second, cfg.WatchInterval)
	assert.Equal(t, "127.0.0.1", cfg.AdminHost)
	assert.Equal(t, "8001", cfg.AdminPort)
	assert.Equal(t, "8002", cfg.InternalPort)
	assert.Equal(t, "test-admin-key", cfg.AdminKey)
	assert.True(t, cfg.AdminEnabled)
	assert.Equal(t, 2000, cfg.TraceBufferSize)
	assert.Equal(t, []string{"http://localhost:3000", "http://localhost:5173"}, cfg.CORSAllowedOrigins)
}

func TestStartupConfig_LoadsFromEnvFile(t *testing.T) {
	tmpDir := t.TempDir()
	customEnv := filepath.Join(tmpDir, "custom.env")
	envContent := []byte(`
GATEWAY_PORT=9999
GATEWAY_INTERNAL_PORT=8005
GATEWAY_ADMIN_HOST=0.0.0.0
GATEWAY_ADMIN_KEY=unit-test-admin-key-from-env-file
INTERNAL_SECRET=unit-test-secret-from-env-file
TOKEN_TTL=45s
WATCH_INTERVAL=5s
ENFORCE_TLS=true
CORS_ALLOWED_ORIGINS=https://fitai.chien204.id.vn/, http://localhost:3000/
`)
	require.NoError(t, os.WriteFile(customEnv, envContent, 0o600))

	t.Setenv("GATEWAY_ENV_FILE", customEnv)
	t.Setenv("GATEWAY_PORT", "")
	t.Setenv("GATEWAY_INTERNAL_PORT", "")
	t.Setenv("GATEWAY_ADMIN_HOST", "")
	t.Setenv("GATEWAY_ADMIN_KEY", "")
	t.Setenv("INTERNAL_SECRET", "")
	t.Setenv("TOKEN_TTL", "")
	t.Setenv("WATCH_INTERVAL", "")
	t.Setenv("ENFORCE_TLS", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")

	cfg, err := LoadStartupConfig()
	require.NoError(t, err)
	assert.Equal(t, "9999", cfg.Port)
	assert.Equal(t, "8005", cfg.InternalPort)
	assert.Equal(t, "0.0.0.0", cfg.AdminHost)
	assert.Equal(t, "unit-test-admin-key-from-env-file", cfg.AdminKey)
	assert.Equal(t, "unit-test-secret-from-env-file", cfg.InternalSecret)
	assert.Equal(t, 45*time.Second, cfg.TokenTTL)
	assert.Equal(t, 5*time.Second, cfg.WatchInterval)
	assert.True(t, cfg.EnforceTLS)
	assert.Equal(t, []string{"https://fitai.chien204.id.vn", "http://localhost:3000"}, cfg.CORSAllowedOrigins)
}

func TestStartupConfig_Validation(t *testing.T) {
	t.Run("fails when INTERNAL_SECRET is missing", func(t *testing.T) {
		cfg := &StartupConfig{AppEnv: "development", InternalSecret: ""}
		err := cfg.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "INTERNAL_SECRET")
	})

	t.Run("fails in production when using hardcoded default secret", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:         "production",
			InternalSecret: "gym-companion-internal-secret-2026-key",
		}
		err := cfg.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "forbidden in production")
	})

	t.Run("fails when GATEWAY_ADMIN_KEY is missing while admin is enabled", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:         "development",
			InternalSecret: "valid-secret",
			AdminEnabled:   true,
			AdminKey:       "",
		}
		err := cfg.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GATEWAY_ADMIN_KEY")
	})

	t.Run("fails in production when using hardcoded default admin key", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:         "production",
			InternalSecret: "a-strong-production-internal-secret-key-32bytes",
			AdminEnabled:   true,
			AdminKey:       "gym-companion-admin-secret-2026",
		}
		err := cfg.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GATEWAY_ADMIN_KEY")
		assert.Contains(t, err.Error(), "forbidden in production")
	})

	t.Run("fails in production when CORS_ALLOWED_ORIGINS is empty", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:         "production",
			InternalSecret: "a-strong-production-internal-secret-key-32bytes",
			AdminEnabled:   false,
		}
		err := cfg.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "CORS_ALLOWED_ORIGINS")
	})

	t.Run("fails in production when CORS_ALLOWED_ORIGINS contains wildcard", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:             "production",
			InternalSecret:     "a-strong-production-internal-secret-key-32bytes",
			AdminEnabled:       false,
			CORSAllowedOrigins: []string{"*"},
		}
		err := cfg.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "forbidden in production")
	})

	t.Run("succeeds when admin is disabled without GATEWAY_ADMIN_KEY", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:             "production",
			InternalSecret:     "a-strong-production-internal-secret-key-32bytes",
			AdminEnabled:       false,
			AdminKey:           "",
			CORSAllowedOrigins: []string{"https://fitai.chien204.id.vn"},
		}
		require.NoError(t, cfg.Validate())
	})

	t.Run("succeeds when INTERNAL_SECRET, GATEWAY_ADMIN_KEY, and CORS_ALLOWED_ORIGINS are provided", func(t *testing.T) {
		cfg := &StartupConfig{
			AppEnv:             "production",
			InternalSecret:     "a-strong-production-internal-secret-key-32bytes",
			AdminEnabled:       true,
			AdminKey:           "a-strong-production-admin-key-32bytes",
			CORSAllowedOrigins: []string{"https://fitai.chien204.id.vn"},
		}
		require.NoError(t, cfg.Validate())
	})

	t.Run("LoadStartupConfig fails when GATEWAY_ADMIN_KEY is missing", func(t *testing.T) {
		t.Setenv("GATEWAY_ENV_FILE", "/non-existent-path")
		t.Setenv("INTERNAL_SECRET", "valid-secret")
		t.Setenv("GATEWAY_ADMIN_KEY", "")
		t.Setenv("GATEWAY_ADMIN_ENABLED", "true")
		cfg, err := LoadStartupConfig()
		require.Error(t, err)
		assert.Nil(t, cfg)
		assert.Contains(t, err.Error(), "GATEWAY_ADMIN_KEY")
	})

	t.Run("LoadStartupConfig fails when INTERNAL_SECRET is missing", func(t *testing.T) {
		t.Setenv("GATEWAY_ENV_FILE", "/non-existent-path")
		t.Setenv("INTERNAL_SECRET", "")
		cfg, err := LoadStartupConfig()
		require.Error(t, err)
		assert.Nil(t, cfg)
		assert.Contains(t, err.Error(), "INTERNAL_SECRET")
	})
}
