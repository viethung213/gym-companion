package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"gorm.io/gorm"
)

// pendingCheckInConstraint is the index allowing one PENDING check-in per user.
const pendingCheckInConstraint = "ux_check_ins_user_pending"

// CheckInRepository is the GORM-backed adapter for port.CheckInRepository.
type CheckInRepository struct {
	db *gorm.DB
}

var _ port.CheckInRepository = (*CheckInRepository)(nil)

// NewCheckInRepository constructs the repository.
func NewCheckInRepository(db *gorm.DB) *CheckInRepository {
	return &CheckInRepository{db: db}
}

func (r *CheckInRepository) getDB(ctx context.Context) *gorm.DB {
	if tx := GetTx(ctx); tx != nil {
		return tx
	}

	return r.db.WithContext(ctx)
}

// Create inserts the check-in.
func (r *CheckInRepository) Create(ctx context.Context, c *checkin.CheckIn) error {
	if c == nil {
		return errors.New("nil check-in")
	}
	info := c.Info()
	rec, err := toCheckInRecord(&info)
	if err != nil {
		return err
	}
	err = r.getDB(ctx).Create(&rec).Error
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == uniqueViolation && pqErr.Constraint == pendingCheckInConstraint {
			return fmt.Errorf("%w: %s", checkin.ErrOpenCheckInExists, rec.UserID)
		}
		return fmt.Errorf("create check-in: %w", err)
	}

	return nil
}

// Transition writes the new status only if the stored row is still PENDING.
func (r *CheckInRepository) Transition(ctx context.Context, c *checkin.CheckIn) error {
	if c == nil {
		return errors.New("nil check-in")
	}
	info := c.Info()
	res := r.getDB(ctx).Model(&checkInRecord{}).
		Where("check_in_id = ? AND status = ?", info.ID, string(checkin.StatusPending)).
		Updates(map[string]any{
			"status":       string(info.Status),
			"choice":       string(info.Choice),
			"responded_at": info.RespondedAt,
		})
	if res.Error != nil {
		return fmt.Errorf("transition check-in: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("%w: %s", checkin.ErrNotPending, info.ID)
	}

	return nil
}

// FindByID returns checkin.ErrNotFound when absent.
func (r *CheckInRepository) FindByID(ctx context.Context, id string) (*checkin.CheckIn, error) {
	c, err := r.findOne(r.getDB(ctx).Where("check_in_id = ?", id))
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("%w: %s", checkin.ErrNotFound, id)
	}

	return c, nil
}

// FindPendingByUser returns nil, nil when the user has no PENDING check-in.
func (r *CheckInRepository) FindPendingByUser(ctx context.Context, userID string) (*checkin.CheckIn, error) {
	return r.findOne(r.getDB(ctx).Where("user_id = ? AND status = ?", userID, string(checkin.StatusPending)))
}

// LatestByKind returns the newest check-in of the kind, or nil, nil.
func (r *CheckInRepository) LatestByKind(ctx context.Context, userID string, kind checkin.Kind) (*checkin.CheckIn, error) {
	return r.findOne(r.getDB(ctx).Where("user_id = ? AND kind = ?", userID, string(kind)).Order("created_at DESC"))
}

func (r *CheckInRepository) findOne(q *gorm.DB) (*checkin.CheckIn, error) {
	var recs []checkInRecord
	if err := q.Limit(1).Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("find check-in: %w", err)
	}
	if len(recs) == 0 {
		return nil, nil
	}
	info, err := fromCheckInRecord(&recs[0])
	if err != nil {
		return nil, err
	}

	return checkin.Rehydrate(&info), nil
}

func toCheckInRecord(info *checkin.Info) (checkInRecord, error) {
	stamps := make([]string, len(info.Evidence))
	for i, e := range info.Evidence {
		stamps[i] = e.UTC().Format(time.RFC3339Nano)
	}
	raw, err := json.Marshal(stamps)
	if err != nil {
		return checkInRecord{}, fmt.Errorf("encode check-in evidence: %w", err)
	}

	return checkInRecord{
		CheckInID:   info.ID,
		UserID:      info.UserID,
		Kind:        string(info.Kind),
		Status:      string(info.Status),
		Evidence:    raw,
		Choice:      string(info.Choice),
		CreatedAt:   info.CreatedAt,
		ExpiresAt:   info.ExpiresAt,
		RespondedAt: info.RespondedAt,
	}, nil
}

func fromCheckInRecord(rec *checkInRecord) (checkin.Info, error) {
	var stamps []string
	if err := json.Unmarshal(rec.Evidence, &stamps); err != nil {
		return checkin.Info{}, fmt.Errorf("decode check-in evidence: %w", err)
	}
	evidence := make([]time.Time, len(stamps))
	for i, s := range stamps {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return checkin.Info{}, fmt.Errorf("decode check-in evidence: %w", err)
		}
		evidence[i] = t
	}

	return checkin.Info{
		ID:          rec.CheckInID,
		UserID:      rec.UserID,
		Kind:        checkin.Kind(rec.Kind),
		Status:      checkin.Status(rec.Status),
		Evidence:    evidence,
		Choice:      checkin.Choice(rec.Choice),
		CreatedAt:   rec.CreatedAt,
		ExpiresAt:   rec.ExpiresAt,
		RespondedAt: rec.RespondedAt,
	}, nil
}
