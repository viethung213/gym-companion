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
	"gorm.io/gorm/clause"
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
			"move_to":      weekdayToRecord(info.MoveTo),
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

// LatestBySlot returns the newest B2 check-in whose canonical slot is key or "key-HH:MM".
func (r *CheckInRepository) LatestBySlot(ctx context.Context, userID, key string) (*checkin.CheckIn, error) {
	return r.findOne(r.getDB(ctx).
		Where("user_id = ? AND kind = ? AND (slot = ? OR slot LIKE ?)",
			userID, string(checkin.KindStuckSlot), key, key+"-%").
		Order("created_at DESC"))
}

// DeclineSlot records the declined slot key; a key already declined is kept as is.
func (r *CheckInRepository) DeclineSlot(ctx context.Context, userID, key string, at time.Time) error {
	rec := declinedSlotRecord{UserID: userID, Slot: key, DeclinedAt: at}
	if err := r.getDB(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rec).Error; err != nil {
		return fmt.Errorf("decline check-in slot: %w", err)
	}

	return nil
}

// DeclinedSlots returns the user's declined slot keys as a set.
func (r *CheckInRepository) DeclinedSlots(ctx context.Context, userID string) (map[string]bool, error) {
	var slots []string
	err := r.getDB(ctx).Model(&declinedSlotRecord{}).Where("user_id = ?", userID).Pluck("slot", &slots).Error
	if err != nil {
		return nil, fmt.Errorf("find declined check-in slots: %w", err)
	}
	out := make(map[string]bool, len(slots))
	for _, s := range slots {
		out[s] = true
	}

	return out, nil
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
		Slot:        info.Slot,
		Choice:      string(info.Choice),
		MoveTo:      weekdayToRecord(info.MoveTo),
		CreatedAt:   info.CreatedAt,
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
		Slot:        rec.Slot,
		Choice:      checkin.Choice(rec.Choice),
		MoveTo:      weekdayFromRecord(rec.MoveTo),
		CreatedAt:   rec.CreatedAt,
		RespondedAt: rec.RespondedAt,
	}, nil
}

func weekdayToRecord(d *time.Weekday) *int16 {
	if d == nil {
		return nil
	}
	v := int16(*d)
	return &v
}

func weekdayFromRecord(v *int16) *time.Weekday {
	if v == nil {
		return nil
	}
	d := time.Weekday(*v)
	return &d
}
