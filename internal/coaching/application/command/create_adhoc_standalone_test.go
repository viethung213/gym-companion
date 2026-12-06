package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/coaching/domain/taxonomy"
)

type memStandaloneStore struct {
	sessions map[string]*roadmap.SessionPlan
	saveErr  error
}

func newMemStandaloneStore() *memStandaloneStore {
	return &memStandaloneStore{sessions: make(map[string]*roadmap.SessionPlan)}
}

func (s *memStandaloneStore) SaveStandaloneSession(_ context.Context, sp *roadmap.SessionPlan) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	s.sessions[sp.ID()] = sp
	return nil
}

func (s *memStandaloneStore) FindSessionPlanByID(_ context.Context, id string) (*roadmap.SessionPlan, error) {
	sp, ok := s.sessions[id]
	if !ok {
		return nil, roadmap.ErrSessionNotFound
	}
	return sp, nil
}

type errProfileReader struct{ err error }

func (r errProfileReader) GetProfile(context.Context, string) (port.Profile, error) {
	return port.Profile{}, r.err
}

func TestCreateAdhoc_StandaloneWithoutProfileOrRoadmap(t *testing.T) {
	now := time.Date(2026, 8, 3, 14, 0, 0, 0, time.UTC)
	store := newMemStandaloneStore()
	h := NewCreateAdhocSessionHandler(
		&transactionManagerMock{fn: func(ctx context.Context, f func(context.Context) error) error { return f(ctx) }},
		&roadmapRepositoryMock{
			findActiveByUserFn: func(context.Context, string) (*roadmap.Roadmap, error) {
				return nil, roadmap.ErrRoadmapNotFound
			},
		},
		benchOnly(),
		errProfileReader{err: port.ErrProfileNotFound},
		&idGeneratorMock{fn: func() string { return "sp-standalone-1" }},
		&clockMock{now: now},
	).WithStandaloneStore(store)

	res, err := h.Handle(context.Background(), CreateAdhocSessionCommand{
		UserID:      "user-new",
		ExerciseIDs: []string{"ex-1"},
	})
	if err != nil {
		t.Fatalf("Handle() err = %v, want nil", err)
	}
	if !res.SessionPlan.IsStandalone() {
		t.Errorf("SessionPlan.IsStandalone() = false, want true")
	}
	if got := res.SessionPlan.Info().Source; got != roadmap.SessionPlanSourceAdHoc {
		t.Errorf("Source = %q, want %q", got, roadmap.SessionPlanSourceAdHoc)
	}
	if _, ok := store.sessions["sp-standalone-1"]; !ok {
		t.Errorf("standalone session not persisted in store")
	}
}

func TestCreateAdhoc_StandaloneStillEnforcesInjuryGuardWhenProfileExists(t *testing.T) {
	now := time.Date(2026, 8, 3, 14, 0, 0, 0, time.UTC)
	store := newMemStandaloneStore()
	severe := injuredProfiles{
		injuries: []port.InjuryStatus{
			{Region: taxonomy.JointRegionChest, Severity: taxonomy.InjurySeveritySevere},
		},
	}
	h := NewCreateAdhocSessionHandler(
		&transactionManagerMock{fn: func(ctx context.Context, f func(context.Context) error) error { return f(ctx) }},
		&roadmapRepositoryMock{
			findActiveByUserFn: func(context.Context, string) (*roadmap.Roadmap, error) {
				return nil, roadmap.ErrRoadmapNotFound
			},
		},
		benchOnly(),
		severe,
		&idGeneratorMock{fn: func() string { return "sp-blocked" }},
		&clockMock{now: now},
	).WithStandaloneStore(store)

	_, err := h.Handle(context.Background(), CreateAdhocSessionCommand{
		UserID:      "user-1",
		ExerciseIDs: []string{"ex-1"},
	})
	if !errors.Is(err, ErrExerciseExcludedByInjury) {
		t.Fatalf("Handle() err = %v, want ErrExerciseExcludedByInjury", err)
	}
	if len(store.sessions) != 0 {
		t.Errorf("store has %d sessions, want 0", len(store.sessions))
	}
}

func TestCreateAdhoc_ProfileTransportErrorFailsLoud(t *testing.T) {
	now := time.Date(2026, 8, 3, 14, 0, 0, 0, time.UTC)
	boom := errors.New("profile service unavailable")
	h := NewCreateAdhocSessionHandler(
		&transactionManagerMock{fn: func(ctx context.Context, f func(context.Context) error) error { return f(ctx) }},
		&roadmapRepositoryMock{
			findActiveByUserFn: func(context.Context, string) (*roadmap.Roadmap, error) {
				return nil, roadmap.ErrRoadmapNotFound
			},
		},
		benchOnly(),
		errProfileReader{err: boom},
		&idGeneratorMock{fn: func() string { return "sp-err" }},
		&clockMock{now: now},
	).WithStandaloneStore(newMemStandaloneStore())

	_, err := h.Handle(context.Background(), CreateAdhocSessionCommand{
		UserID:      "user-1",
		ExerciseIDs: []string{"ex-1"},
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Handle() err = %v, want %v", err, boom)
	}
}

func TestCreateAdhoc_FutureRoadmapFallsBackToStandalone(t *testing.T) {
	start := time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 8, 8, 10, 0, 0, 0, time.UTC) // before roadmap starts
	rm := oneWeekRoadmap(t, start)
	store := newMemStandaloneStore()

	h := adHocHandler(rm, injuredProfiles{}, now).WithStandaloneStore(store)
	res, err := h.Handle(context.Background(), CreateAdhocSessionCommand{
		UserID:      "user-1",
		ExerciseIDs: []string{"ex-1"},
	})
	if err != nil {
		t.Fatalf("Handle() err = %v, want nil", err)
	}
	if !res.SessionPlan.IsStandalone() {
		t.Errorf("SessionPlan.IsStandalone() = false, want true")
	}
	if got := len(store.sessions); got != 1 {
		t.Errorf("standalone store count = %d, want 1", got)
	}
}
