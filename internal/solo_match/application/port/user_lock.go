package port

import "context"

// UserLock serializes match creation per player so nobody ends up in two matches at once.
type UserLock interface {
	// Acquire locks every id or none of them; it returns derror.ErrUserBusy when any id is held.
	Acquire(ctx context.Context, userIDs ...string) (release func(), err error)
}
