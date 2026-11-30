package matchmaker_test

import (
	"context"
	"errors"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/matchmaker"
)

func TestRedisUserLock_AllOrNothing(t *testing.T) {
	mr := miniredis.RunT(t)
	lock := matchmaker.NewRedisUserLock(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()

	release, err := lock.Acquire(ctx, "b", "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Acquire(ctx, "c", "a"); !errors.Is(err, derror.ErrUserBusy) {
		t.Fatalf("err = %v, want ErrUserBusy", err)
	}
	if mr.Exists("solo_match:user_lock:c") {
		t.Fatal("a failed acquire must not leave c locked")
	}
	release()
	release2, err := lock.Acquire(ctx, "c", "a")
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	release2()
}
