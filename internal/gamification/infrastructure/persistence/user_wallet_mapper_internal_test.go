package persistence

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
)

func TestWalletMapper_KeepsShareRewardDate(t *testing.T) {
	share := "2026-11-30"
	w := aggregate.ReconstituteUserWallet("u-1", 5, nil, nil, nil, &share, time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))

	m := walletDomainToModel(w)
	if m.LastShareRewardDate == nil || m.LastShareRewardDate.Format("2006-01-02") != share {
		t.Fatalf("model LastShareRewardDate = %v", m.LastShareRewardDate)
	}
	back := walletModelToDomain(m)
	if got := back.LastShareRewardDate(); got == nil || *got != share {
		t.Fatalf("domain LastShareRewardDate = %v", got)
	}
}
