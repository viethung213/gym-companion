package service

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func TestReorderAndDiversify_NeverDuplicates(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	now := time.Now()
	for round := range 2000 {
		n := 1 + rng.Intn(40)
		authors := 1 + rng.Intn(4)
		in := make([]*aggregate.FeedItem, 0, n)
		for i := range n {
			p, _ := aggregate.NewPostItem(fmt.Sprintf("p%d", i), fmt.Sprintf("a%d", rng.Intn(authors)), "x", nil,
				vo.VisibilityPublic, 0, 0, now, now)
			in = append(in, p)
		}
		out := NewFeedDiversityService().ReorderAndDiversify(in, FeedDiversityConfig{MaxConsecutiveAuthor: 2, TargetSize: 20})
		seen := map[string]bool{}
		for _, it := range out {
			if seen[it.ID()] {
				t.Fatalf("round %d: %s returned twice (n=%d authors=%d)", round, it.ID(), n, authors)
			}
			seen[it.ID()] = true
		}
	}
}
