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
	tx        port.PlayerTransaction
	now       func() time.Time
}

var _ port.MatchStarter = (*StartMatchService)(nil)

func NewStartMatchService(
	matches MatchStore,
	exercises port.ExerciseProvider,
	events port.EventRecorder,
	tx port.PlayerTransaction,
	now func() time.Time,
) *StartMatchService {
	return &StartMatchService{matches: matches, exercises: exercises, events: events, tx: tx, now: now}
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
	return s.start(ctx, uuid.NewString(), player1ID, player2ID, "", source, []string{player1ID, player2ID})
}

func (s *StartMatchService) StartInvite(
	ctx context.Context, matchID, inviterID, acceptorID string,
) (*aggregate.SoloMatch, error) {
	if inviterID == acceptorID {
		return nil, derror.ErrInviteSelf
	}
	return s.start(ctx, matchID, inviterID, acceptorID, "", valueobject.MatchSourceInvite,
		[]string{inviterID, acceptorID})
}

// StartWithBot creates a queue match between a person and a bot account.
func (s *StartMatchService) StartWithBot(ctx context.Context, userID, botUserID string) (*aggregate.SoloMatch, error) {
	if userID == botUserID {
		return nil, fmt.Errorf("start bot match: %w", derror.ErrInvalidParticipantCount)
	}
	return s.start(ctx, uuid.NewString(), userID, botUserID, botUserID,
		valueobject.MatchSourceQueue, []string{userID})
}

func (s *StartMatchService) start(
	ctx context.Context,
	matchID, player1ID, player2ID, botUserID string,
	source valueobject.MatchSource,
	humans []string,
) (*aggregate.SoloMatch, error) {
	var match *aggregate.SoloMatch
	err := s.tx.WithPlayers(ctx, humans, func(txCtx context.Context) error {
		for _, id := range humans {
			active, err := s.matches.FindActiveByUserID(txCtx, id)
			if err != nil {
				return fmt.Errorf("check active match: %w", err)
			}
			if active != nil {
				return derror.ErrActiveMatchAlreadyExists
			}
		}
		var err error
		match, err = s.create(txCtx, matchID, player1ID, player2ID, botUserID, source)
		return err
	})
	if err != nil {
		return nil, err
	}
	return match, nil
}

func (s *StartMatchService) create(
	ctx context.Context,
	matchID, player1ID, player2ID, botUserID string,
	source valueobject.MatchSource,
) (*aggregate.SoloMatch, error) {
	challenge, err := s.exercises.GetRandomChallenge(ctx)
	if err != nil {
		return nil, fmt.Errorf("get exercise challenge: %w", err)
	}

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
	if err := s.matches.Save(ctx, match); err != nil {
		return nil, fmt.Errorf("save match: %w", err)
	}
	if err := s.events.RecordEvents(ctx, []any{started}); err != nil {
		return nil, fmt.Errorf("record match started: %w", err)
	}
	return match, nil
}
