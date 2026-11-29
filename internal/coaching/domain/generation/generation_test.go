package generation_test

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
)

func TestRetryDelay_GrowsAndStaysInJitterBand(t *testing.T) {
	for attempts, base := range map[int]time.Duration{1: 30 * time.Second, 2: time.Minute, 3: 2 * time.Minute, 5: 8 * time.Minute} {
		if got := generation.RetryDelay(attempts, 0); got != base {
			t.Errorf("RetryDelay(%d, 0) = %v, want %v", attempts, got, base)
		}
		low, high := generation.RetryDelay(attempts, -1), generation.RetryDelay(attempts, 1)
		if low != base*8/10 || high != base*12/10 {
			t.Errorf("RetryDelay(%d, ±1) = %v..%v, want %v..%v", attempts, low, high, base*8/10, base*12/10)
		}
	}
	if got := generation.RetryDelay(0, 0); got != 30*time.Second {
		t.Errorf("RetryDelay(0, 0) = %v, want the first delay", got)
	}
	if got := generation.RetryDelay(1, 5); got != 36*time.Second {
		t.Errorf("jitter beyond ±1 must clamp: got %v", got)
	}
}

func TestStatus_Finished(t *testing.T) {
	for s, want := range map[generation.Status]bool{
		generation.StatusQueued: false, generation.StatusRunning: false,
		generation.StatusSucceeded: true, generation.StatusFailed: true, generation.StatusCancelled: true,
	} {
		if got := s.Finished(); got != want {
			t.Errorf("%s.Finished() = %v, want %v", s, got, want)
		}
	}
}
