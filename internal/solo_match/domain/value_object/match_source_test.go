package valueobject_test

import (
	"testing"
	"time"

	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

func TestMatchSource_CheckInWindow(t *testing.T) {
	if got := valueobject.MatchSourceQueue.CheckInWindow(); got != 60*time.Second {
		t.Fatalf("queue window = %s, want 60s", got)
	}
	if got := valueobject.MatchSourceInvite.CheckInWindow(); got != 180*time.Second {
		t.Fatalf("invite window = %s, want 180s", got)
	}
}

func TestNewMatchSource(t *testing.T) {
	for _, s := range []string{"QUEUE", "INVITE"} {
		if _, err := valueobject.NewMatchSource(s); err != nil {
			t.Fatalf("NewMatchSource(%q) err: %v", s, err)
		}
	}
	if _, err := valueobject.NewMatchSource("FRIEND"); err == nil {
		t.Fatal("expected error for unknown source")
	}
	if got, _ := valueobject.NewMatchSource(""); got != valueobject.MatchSourceQueue {
		t.Fatalf("empty source = %q, want QUEUE (legacy rows)", got)
	}
}
