package roadmap

import (
	"errors"
	"testing"
	"time"
)

func TestSessionPlan_StandaloneValidation(t *testing.T) {
	now := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)
	date := time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		give           SessionPlanInfo
		wantErr        error
		wantStandalone bool
	}{
		{
			name: "standalone ad-hoc session is valid",
			give: SessionPlanInfo{
				SessionPlanID: "sp-standalone",
				UserID:        "user-1",
				ScheduledDate: date,
				Source:        SessionPlanSourceAdHoc,
			},
			wantStandalone: true,
		},
		{
			name: "scheduled session without parent links is rejected",
			give: SessionPlanInfo{
				SessionPlanID: "sp-scheduled",
				UserID:        "user-1",
				ScheduledDate: date,
				Source:        SessionPlanSourceScheduled,
			},
			wantErr: ErrInvalidRoadmap,
		},
		{
			name: "partial parent links with roadmap only is rejected",
			give: SessionPlanInfo{
				SessionPlanID: "sp-partial-rm",
				RoadmapID:     "rm-1",
				UserID:        "user-1",
				ScheduledDate: date,
				Source:        SessionPlanSourceAdHoc,
			},
			wantErr: ErrInvalidRoadmap,
		},
		{
			name: "partial parent links with day and week but no roadmap is rejected",
			give: SessionPlanInfo{
				SessionPlanID: "sp-partial-week",
				DayPlanID:     "dp-1",
				WeekPlanID:    "wp-1",
				UserID:        "user-1",
				ScheduledDate: date,
				Source:        SessionPlanSourceAdHoc,
			},
			wantErr: ErrInvalidRoadmap,
		},
		{
			name: "roadmap-linked ad-hoc session is not standalone",
			give: SessionPlanInfo{
				SessionPlanID: "sp-linked",
				DayPlanID:     "dp-1",
				WeekPlanID:    "wp-1",
				RoadmapID:     "rm-1",
				UserID:        "user-1",
				ScheduledDate: date,
				Source:        SessionPlanSourceAdHoc,
			},
			wantStandalone: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := tt.give
			sp, err := NewSessionPlan(&info, now)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("NewSessionPlan() err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewSessionPlan() unexpected err = %v", err)
			}
			if got := sp.IsStandalone(); got != tt.wantStandalone {
				t.Errorf("IsStandalone() = %v, want %v", got, tt.wantStandalone)
			}
		})
	}
}
