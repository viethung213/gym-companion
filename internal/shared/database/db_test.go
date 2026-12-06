package database

import (
	"database/sql"
	"strings"
	"testing"
)

func TestRegistry_GetPool_RequiresDatabaseURL(t *testing.T) {
	tests := []struct {
		name     string
		module   string
		groupKey string
	}{
		{
			name:     "core module without database env vars",
			module:   "auth",
			groupKey: "CORE_DATABASE_URL",
		},
		{
			name:     "ai module without database env vars",
			module:   "coaching",
			groupKey: "AI_DATABASE_URL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(strings.ToUpper(tt.module)+"_DATABASE_URL", "")
			t.Setenv(tt.groupKey, "")
			t.Setenv("DATABASE_URL", "")

			reg := &Registry{
				pools: make(map[string]*sql.DB),
			}

			pool, err := reg.GetPool(tt.module)
			if err == nil {
				t.Fatalf("got nil error, want error when database URL is unset")
			}
			if pool != nil {
				t.Fatalf("got non-nil pool, want nil")
			}
			if !strings.Contains(err.Error(), "DATABASE_URL") {
				t.Fatalf("got error %q, want error mentioning DATABASE_URL", err.Error())
			}
		})
	}
}
