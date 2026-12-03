package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

const (
	inviteLifetime        = 10 * time.Minute
	inviteCodeAttempts    = 3
	inviteUpdatedSignal   = "updated"
	defaultChallengerName = "Challenger"
	inviteRecoveryTimeout = 2 * time.Second
	invitePublishTimeout  = time.Second
)

type InviteDependencies struct {
	Store   port.InviteStore
	Players port.PlayerTransaction
	Starter interface {
		StartInvite(context.Context, string, string, string) (*aggregate.SoloMatch, error)
	}
	Matches interface {
		FindByID(context.Context, string) (*aggregate.SoloMatch, error)
		FindActiveByUserID(context.Context, string) (*aggregate.SoloMatch, error)
	}
	Queue interface {
		IsUserInQueue(context.Context, string) (bool, error)
	}
	Snapshots interface {
		FindByUserID(context.Context, string) (*entity.UserSnapshot, error)
	}
	Notifier interface {
		QueueInviteNotification(context.Context, *entity.Invite, string) error
	}
	Now func() time.Time
}

type InviteService struct {
	deps InviteDependencies
}

func NewInviteService(deps *InviteDependencies) *InviteService {
	return &InviteService{deps: *deps}
}

func (s *InviteService) Create(
	ctx context.Context, inviterID, inviteeID string, force bool,
) (*entity.Invite, error) {
	if inviteeID != "" {
		if _, err := uuid.Parse(inviteeID); err != nil || inviteeID == inviterID {
			return nil, derror.ErrInvalidInvitee
		}
		snapshot, err := s.deps.Snapshots.FindByUserID(ctx, inviteeID)
		if err != nil {
			return nil, fmt.Errorf("find invitee: %w", err)
		}
		if snapshot == nil {
			return nil, derror.ErrInvalidInvitee
		}
	}
	var invite *entity.Invite
	var replaced string
	err := s.deps.Players.WithPlayers(ctx, []string{inviterID}, func(txCtx context.Context) error {
		if err := s.checkAvailable(txCtx, inviterID); err != nil {
			return err
		}
		now := s.deps.Now().UTC()
		for range inviteCodeAttempts {
			candidate := &entity.Invite{
				Code: valueobject.NewInviteCode().String(), InviterID: inviterID, InviteeID: inviteeID,
				CreatedAt: now, ExpiresAt: now.Add(inviteLifetime),
			}
			var err error
			invite, replaced, err = s.deps.Store.Create(txCtx, candidate, force)
			if !errors.Is(err, derror.ErrInviteCodeCollision) {
				return err
			}
		}
		return derror.ErrInviteCodeCollision
	})
	if err != nil {
		return nil, err
	}
	if replaced != "" {
		s.signal(ctx, replaced)
	}
	return invite, nil
}

type PublicInvite struct {
	DisplayName string
	AvatarURL   string
	ExpiresAt   time.Time
}

func (s *InviteService) Get(ctx context.Context, code string) (*PublicInvite, error) {
	invite, err := s.deps.Store.Get(ctx, code)
	if err != nil || invite == nil {
		return nil, err
	}
	snapshot, err := s.deps.Snapshots.FindByUserID(ctx, invite.InviterID)
	if err != nil {
		return nil, fmt.Errorf("find inviter profile: %w", err)
	}
	view := &PublicInvite{DisplayName: defaultChallengerName, ExpiresAt: invite.ExpiresAt}
	if snapshot != nil {
		view.DisplayName = snapshot.DisplayName()
		view.AvatarURL = snapshot.AvatarURL()
	}
	return view, nil
}

func (s *InviteService) Notify(
	ctx context.Context, invite *entity.Invite, requestedInvitee string,
) (bool, error) {
	if requestedInvitee == "" || requestedInvitee != invite.InviteeID {
		return false, nil
	}
	err := s.deps.Players.WithPlayers(ctx, []string{invite.InviterID}, func(txCtx context.Context) error {
		open, err := s.openForAccept(txCtx, invite.Code, invite.InviterID)
		if err != nil {
			return err
		}
		if !open.CreatedAt.Equal(invite.CreatedAt) {
			return derror.ErrInviteNotFound
		}
		snapshot, err := s.deps.Snapshots.FindByUserID(txCtx, invite.InviterID)
		if err != nil {
			return fmt.Errorf("find inviter for notification: %w", err)
		}
		name := defaultChallengerName
		if snapshot != nil {
			name = snapshot.DisplayName()
		}
		if err := s.deps.Notifier.QueueInviteNotification(txCtx, invite, name); err != nil {
			return fmt.Errorf("queue solo invite notification: %w", err)
		}
		return nil
	})
	return err == nil, err
}

func (s *InviteService) Accept(
	ctx context.Context, code, acceptorID string,
) (*aggregate.SoloMatch, error) {
	invite, lookupErr := s.deps.Store.Get(ctx, code)
	if lookupErr != nil {
		return nil, lookupErr
	}
	if invite == nil {
		return s.replay(ctx, code, acceptorID)
	}
	if invite.InviterID == acceptorID {
		return nil, derror.ErrInviteSelf
	}

	matchID := uuid.NewString()
	var match *aggregate.SoloMatch
	claimed := false
	txErr := s.deps.Players.WithPlayers(ctx, []string{invite.InviterID, acceptorID}, func(txCtx context.Context) error {
		if _, err := s.openForAccept(txCtx, code, invite.InviterID); err != nil {
			return err
		}
		if err := s.checkAvailable(txCtx, acceptorID); err != nil {
			return err
		}
		if err := s.checkAvailable(txCtx, invite.InviterID); err != nil {
			if errors.Is(err, derror.ErrActiveMatchAlreadyExists) || errors.Is(err, derror.ErrUserAlreadyInQueue) {
				return derror.ErrInviterBusy
			}
			return err
		}
		open, openErr := s.deps.Store.OpenByInviter(txCtx, acceptorID)
		if openErr != nil {
			return openErr
		}
		if open != nil {
			return derror.ErrInviteOpen
		}
		if _, err := s.deps.Store.ClaimForMatch(txCtx, code, invite.InviterID, acceptorID, matchID); err != nil {
			return err
		}
		claimed = true
		var startErr error
		match, startErr = s.deps.Starter.StartInvite(txCtx, matchID, invite.InviterID, acceptorID)
		return startErr
	})
	if txErr == nil {
		s.finish(ctx, code, matchID, entity.InviteMatched)
		return match, nil
	}
	if claimed {
		recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inviteRecoveryTimeout)
		defer cancel()
		recovered, recoveryErr := s.replay(recoveryCtx, code, acceptorID)
		if recoveryErr == nil {
			return recovered, nil
		}
		if errors.Is(recoveryErr, derror.ErrInviteNotFound) {
			slog.ErrorContext(ctx, "Invite closed after match creation failed", "code", code, "error", txErr)
			return nil, derror.ErrInviteNotFound
		}
	}
	if errors.Is(txErr, derror.ErrInviteNotFound) {
		return s.replay(ctx, code, acceptorID)
	}
	return nil, txErr
}

func (s *InviteService) Cancel(ctx context.Context, code, inviterID string) error {
	result, err := s.ownedResult(ctx, code, inviterID)
	if err != nil || result.Status != entity.InviteOpen {
		return err
	}
	closed, err := s.deps.Store.Cancel(ctx, code, inviterID)
	if err != nil {
		return err
	}
	if closed {
		s.signal(ctx, code)
	}
	return nil
}

func (s *InviteService) Observe(
	ctx context.Context, code, inviterID string,
) (*entity.InviteResult, *aggregate.SoloMatch, error) {
	result, err := s.ownedResult(ctx, code, inviterID)
	if err != nil {
		return nil, nil, err
	}
	if result.Status != entity.InviteClaimed && result.Status != entity.InviteMatched {
		return result, nil, nil
	}
	return s.resolve(ctx, code, result)
}

func (s *InviteService) Subscribe(
	ctx context.Context, code, inviterID string,
) (events <-chan string, unsubscribe func(), subscriptionErr error) {
	if _, err := s.ownedResult(ctx, code, inviterID); err != nil {
		return nil, nil, err
	}
	events, unsubscribe, subscriptionErr = s.deps.Store.SubscribeInvite(ctx, code)
	if subscriptionErr == nil || ctx.Err() != nil {
		return events, unsubscribe, subscriptionErr
	}
	slog.WarnContext(ctx, "Solo invite subscription unavailable; polling invite result", "error", subscriptionErr)
	return nil, func() {}, nil
}

func (s *InviteService) ownedResult(ctx context.Context, code, owner string) (*entity.InviteResult, error) {
	result, err := s.deps.Store.Result(ctx, code)
	if err != nil {
		return nil, err
	}
	if result == nil || result.InviterID != owner {
		return nil, derror.ErrInviteNotFound
	}
	return result, nil
}

func (s *InviteService) openForAccept(ctx context.Context, code, inviterID string) (*entity.Invite, error) {
	invite, err := s.deps.Store.Get(ctx, code)
	if err != nil {
		return nil, err
	}
	if invite == nil || invite.InviterID != inviterID {
		return nil, derror.ErrInviteNotFound
	}
	return invite, nil
}

func (s *InviteService) checkAvailable(ctx context.Context, userID string) error {
	match, err := s.deps.Matches.FindActiveByUserID(ctx, userID)
	if err != nil {
		return fmt.Errorf("check active match: %w", err)
	}
	if match != nil {
		return derror.ErrActiveMatchAlreadyExists
	}
	queued, err := s.deps.Queue.IsUserInQueue(ctx, userID)
	if err != nil {
		return fmt.Errorf("check matchmaking queue: %w", err)
	}
	if queued {
		return derror.ErrUserAlreadyInQueue
	}
	return nil
}

func (s *InviteService) replay(
	ctx context.Context, code, acceptorID string,
) (*aggregate.SoloMatch, error) {
	result, err := s.deps.Store.Result(ctx, code)
	if err != nil {
		return nil, err
	}
	if result == nil || result.AcceptorID != acceptorID ||
		(result.Status != entity.InviteClaimed && result.Status != entity.InviteMatched) {
		return nil, derror.ErrInviteNotFound
	}
	_, match, err := s.resolve(ctx, code, result)
	if err != nil {
		return nil, err
	}
	if match == nil {
		return nil, derror.ErrInviteNotFound
	}
	return match, nil
}

func (s *InviteService) resolve(
	ctx context.Context, code string, result *entity.InviteResult,
) (*entity.InviteResult, *aggregate.SoloMatch, error) {
	match, err := s.deps.Matches.FindByID(ctx, result.MatchID)
	if err != nil {
		return nil, nil, err
	}
	if match == nil && result.Status == entity.InviteClaimed {
		err = s.deps.Players.WithPlayers(ctx, []string{result.InviterID}, func(txCtx context.Context) error {
			var readErr error
			match, readErr = s.deps.Matches.FindByID(txCtx, result.MatchID)
			return readErr
		})
		if err != nil {
			return nil, nil, err
		}
	}
	if match == nil {
		if result.Status == entity.InviteMatched {
			return nil, nil, fmt.Errorf("%w: matched invite references a missing match", derror.ErrInviteInconsistent)
		}
		result.Status = entity.InviteFailed
		s.finish(ctx, code, result.MatchID, result.Status)
		return result, nil, nil
	}
	if match.Source() != valueobject.MatchSourceInvite || !hasInvitePlayers(match, result) {
		return nil, nil, fmt.Errorf("%w: invite result does not match its participants", derror.ErrInviteInconsistent)
	}
	if result.Status != entity.InviteMatched {
		result.Status = entity.InviteMatched
		s.finish(ctx, code, result.MatchID, result.Status)
	}
	return result, match, nil
}

func (s *InviteService) finish(ctx context.Context, code, matchID string, outcome entity.InviteOutcome) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invitePublishTimeout)
	defer cancel()
	if changed, err := s.deps.Store.Finish(ctx, code, matchID, outcome); err != nil {
		slog.WarnContext(ctx, "Could not store solo invite result", "error", err)
	} else if changed {
		s.signal(ctx, code)
	}
}

func (s *InviteService) signal(ctx context.Context, code string) {
	if err := s.deps.Store.PublishInviteEvent(ctx, code, inviteUpdatedSignal); err != nil {
		slog.WarnContext(ctx, "Could not notify solo invite watchers", "error", err)
	}
}

func hasInvitePlayers(match *aggregate.SoloMatch, result *entity.InviteResult) bool {
	players := match.Participants()
	if len(players) != 2 {
		return false
	}
	first, second := players[0].UserID(), players[1].UserID()
	return (first == result.InviterID && second == result.AcceptorID) ||
		(first == result.AcceptorID && second == result.InviterID)
}
