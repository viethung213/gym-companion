package persistence

import (
	usagepostgres "github.com/viethung213/gym-companion/internal/shared/aiusage/postgres"
	"gorm.io/gorm"
)

func NewModelUsageRepository(db *gorm.DB) *usagepostgres.Repository {
	return usagepostgres.NewRepository(db, "coaching")
}
