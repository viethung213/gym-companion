package command

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
)

type SyncUserSnapshotCommand struct {
	UserID    string
	FullName  string
	AvatarURL string
	Role      string
}

func (c SyncUserSnapshotCommand) Validate() error {
	if strings.TrimSpace(c.UserID) == "" {
		return derror.ErrUnauthorized
	}
	return nil
}

// SyncUserIdentityCommand carries identity-only profile updates without touching user role.
type SyncUserIdentityCommand struct {
	UserID    string
	FullName  string
	AvatarURL string
}

func (c SyncUserIdentityCommand) Validate() error {
	if strings.TrimSpace(c.UserID) == "" {
		return derror.ErrUnauthorized
	}
	return nil
}

type SyncUserSnapshotHandler struct {
	userSnapshotRepo repository.UserSnapshotRepository
	txManager        port.TransactionManager
}

func NewSyncUserSnapshotHandler(
	userSnapshotRepo repository.UserSnapshotRepository,
	txManager port.TransactionManager,
) *SyncUserSnapshotHandler {
	return &SyncUserSnapshotHandler{
		userSnapshotRepo: userSnapshotRepo,
		txManager:        txManager,
	}
}

func (h *SyncUserSnapshotHandler) Handle(ctx context.Context, cmd SyncUserSnapshotCommand) error {
	if err := cmd.Validate(); err != nil {
		return err
	}

	if strings.TrimSpace(cmd.Role) == "" {
		return h.HandleIdentity(ctx, SyncUserIdentityCommand{
			UserID:    cmd.UserID,
			FullName:  cmd.FullName,
			AvatarURL: cmd.AvatarURL,
		})
	}

	snapshot := entity.NewUserSnapshot(cmd.UserID, cmd.FullName, cmd.AvatarURL, cmd.Role, time.Now().UTC())

	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		err := h.userSnapshotRepo.Upsert(txCtx, snapshot)
		if err != nil {
			return fmt.Errorf("sync user snapshot: %w", err)
		}
		return nil
	})
}

// HandleIdentity synchronizes only identity fields (fullName, avatarURL) while preserving
// any existing role (e.g. brand, admin) in the snapshot store.
func (h *SyncUserSnapshotHandler) HandleIdentity(
	ctx context.Context,
	cmd SyncUserIdentityCommand,
) error {
	if err := cmd.Validate(); err != nil {
		return err
	}

	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		err := h.userSnapshotRepo.UpsertIdentity(txCtx, cmd.UserID, cmd.FullName, cmd.AvatarURL)
		if err != nil {
			return fmt.Errorf("sync user identity: %w", err)
		}
		return nil
	})
}
