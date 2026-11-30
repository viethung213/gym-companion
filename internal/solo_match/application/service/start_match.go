package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

// MatchStore is the part of the match repository StartMatchService needs.
type MatchStore interface {
	Save(ctx context.Context, match *aggregate.SoloMatch) error
	FindActiveByUserID(ctx context.Context, userID string) (*aggregate.SoloMatch, error)
}

// StartMatchService creates every new match: queue pairs, bot fallbacks and accepted invites.
type StartMatchService struct {
	matches   MatchStore
	exercises port.ExerciseProvider
	events    port.EventRecorder
	tx        port.TransactionManager
	lock      port.UserLock
	now       func() time.Time
}

var _ port.MatchStarter = (*StartMatchService)(nil)

func NewStartMatchService(
	matches MatchStore,
	exercises port.ExerciseProvider,
	events port.EventRecorder,
	tx port.TransactionManager,
	lock port.UserLock,
	now func() time.Time,
) *StartMatchService {
	return &StartMatchService{matches: matches, exercises: exercises, events: events, tx: tx, lock: lock, now: now}
}

// StartPvP creates a match between two people. Both are locked while it is created, and a
// player who already has an unfinished match is rejected with ErrActiveMatchAlreadyExists.
func (s *StartMatchService) StartPvP(
	ctx context.Context,
	player1ID, player2ID string,
	source valueobject.MatchSource,
) (*aggregate.SoloMatch, error) {
	if player1ID == player2ID {
		return nil, fmt.Errorf("start pvp: %w", derror.ErrInvalidParticipantCount)
	}
	return s.start(ctx, player1ID, player2ID, "", source, player1ID, player2ID)
}

// StartWithBot creates a queue match between a person and a bot account.
func (s *StartMatchService) StartWithBot(ctx context.Context, userID, botUserID string) (*aggregate.SoloMatch, error) {
	if userID == botUserID {
		return nil, fmt.Errorf("start bot match: %w", derror.ErrInvalidParticipantCount)
	}
	return s.start(ctx, userID, botUserID, botUserID, valueobject.MatchSourceQueue, userID)
}

func (s *StartMatchService) start(
	ctx context.Context,
	player1ID, player2ID, botUserID string,
	source valueobject.MatchSource,
	humans ...string,
) (*aggregate.SoloMatch, error) {
	release, err := s.lock.Acquire(ctx, humans...)
	if err != nil {
		return nil, err
	}
	defer release()

	for _, id := range humans {
		active, findErr := s.matches.FindActiveByUserID(ctx, id)
		if findErr != nil {
			return nil, fmt.Errorf("check active match: %w", findErr)
		}
		if active != nil {
			return nil, derror.ErrActiveMatchAlreadyExists
		}
	}

	challenge, err := s.exercises.GetRandomChallenge(ctx)
	if err != nil {
		return nil, fmt.Errorf("get exercise challenge: %w", err)
	}

	matchID := uuid.NewString()
	now := s.now().UTC()
	p1, err := entity.NewMatchParticipant(uuid.NewString(), matchID, player1ID)
	if err != nil {
		return nil, fmt.Errorf("create participant: %w", err)
	}
	p2, err := entity.NewMatchParticipant(uuid.NewString(), matchID, player2ID)
	if err != nil {
		return nil, fmt.Errorf("create participant: %w", err)
	}
	match, err := aggregate.NewSoloMatchWithSource(matchID, challenge.ExerciseID, challenge.ExerciseName,
		challenge.ChallengeType, []*entity.MatchParticipant{p1, p2}, source, now)
	if err != nil {
		return nil, fmt.Errorf("create match: %w", err)
	}

	started := &event.SoloMatchStarted{
		MatchID:       matchID,
		ExerciseID:    challenge.ExerciseID,
		ExerciseName:  challenge.ExerciseName,
		ChallengeType: challenge.ChallengeType.String(),
		Player1ID:     player1ID,
		Player2ID:     player2ID,
		BotUserID:     botUserID,
		Source:        source.String(),
		StartedAt:     now,
	}
	err = s.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if saveErr := s.matches.Save(txCtx, match); saveErr != nil {
			return fmt.Errorf("save match: %w", saveErr)
		}
		if recErr := s.events.RecordEvents(txCtx, []any{started}); recErr != nil {
			return fmt.Errorf("record match started: %w", recErr)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return match, nil
}
