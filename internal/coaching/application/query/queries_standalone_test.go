package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

type stubStandaloneStore struct {
	sessions map[string]*roadmap.SessionPlan
}

func (s *stubStandaloneStore) SaveStandaloneSession(_ context.Context, sp *roadmap.SessionPlan) error {
	s.sessions[sp.ID()] = sp
	return nil
}

func (s *stubStandaloneStore) FindSessionPlanByID(_ context.Context, id string) (*roadmap.SessionPlan, error) {
	sp, ok := s.sessions[id]
	if !ok {
		return nil, roadmap.ErrSessionNotFound
	}
	return sp, nil
}

type standaloneQueryRepo struct {
	*memRepo
	standalone map[string]*roadmap.SessionPlan
}

func (r *standaloneQueryRepo) FindSessionByID(_ context.Context, id string) (*roadmap.Roadmap, error) {
	if _, ok := r.standalone[id]; ok {
		return nil, roadmap.ErrRoadmapNotFound
	}
	return nil, roadmap.ErrSessionNotFound
}

func TestGetSessionPlan_StandaloneSession(t *testing.T) {
	now := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)
	sp, err := roadmap.NewSessionPlan(&roadmap.SessionPlanInfo{
		SessionPlanID: "sp-standalone-1",
		UserID:        "user-1",
		ScheduledDate: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
		Source:        roadmap.SessionPlanSourceAdHoc,
	}, now)
	if err != nil {
		t.Fatalf("NewSessionPlan() err = %v", err)
	}

	store := &stubStandaloneStore{sessions: map[string]*roadmap.SessionPlan{sp.ID(): sp}}
	repo := &standaloneQueryRepo{memRepo: &memRepo{}, standalone: store.sessions}
	h := NewHandlers(repo).WithStandaloneStore(store)

	got, err := h.GetSessionPlan(context.Background(), GetSessionPlanQuery{
		UserID:        "user-1",
		SessionPlanID: "sp-standalone-1",
	})
	if err != nil {
		t.Fatalf("GetSessionPlan() err = %v", err)
	}
	if got.ID() != "sp-standalone-1" {
		t.Errorf("got ID %q, want %q", got.ID(), "sp-standalone-1")
	}

	if _, err := h.GetSessionPlan(context.Background(), GetSessionPlanQuery{
		UserID:        "other-user",
		SessionPlanID: "sp-standalone-1",
	}); !errors.Is(err, roadmap.ErrRoadmapNotFound) {
		t.Errorf("other user err = %v, want ErrRoadmapNotFound", err)
	}

	if _, err := h.GetSessionPlan(context.Background(), GetSessionPlanQuery{
		UserID:        "user-1",
		SessionPlanID: "missing",
	}); !errors.Is(err, roadmap.ErrSessionNotFound) {
		t.Errorf("missing err = %v, want ErrSessionNotFound", err)
	}
}
