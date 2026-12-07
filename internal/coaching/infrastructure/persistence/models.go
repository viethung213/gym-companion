package persistence

import (
	"database/sql"
	"time"
)

// roadmapRecord maps coaching.roadmaps.
type roadmapRecord struct {
	RoadmapID string    `gorm:"column:roadmap_id;primaryKey"`
	UserID    string    `gorm:"column:user_id;not null"`
	Status    string    `gorm:"column:status;not null"`
	StartDate time.Time `gorm:"column:start_date;not null;type:date"`
	EndDate   time.Time `gorm:"column:end_date;not null;type:date"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
	Timezone  string    `gorm:"column:timezone;not null"`
	Locale    string    `gorm:"column:locale;not null;default:'en'"`
	Version   int64     `gorm:"column:version;not null"`
	// RegenerateDueSince / RegenerateReason hold a profile change the
	// schedule has yet to absorb (roadmap.RegenerationDue).
	RegenerateDueSince sql.NullTime `gorm:"column:regenerate_due_since"`
	RegenerateReason   string       `gorm:"column:regenerate_reason;not null"`
}

func (roadmapRecord) TableName() string { return "coaching.roadmaps" }

// weekPlanRecord maps coaching.week_plans.
type weekPlanRecord struct {
	WeekPlanID      string     `gorm:"column:week_plan_id;primaryKey"`
	RoadmapID       string     `gorm:"column:roadmap_id;not null"`
	UserID          string     `gorm:"column:user_id;not null"`
	WeekNumber      int16      `gorm:"column:week_number;not null"`
	Phase           string     `gorm:"column:phase;not null"`
	TargetRPE       float32    `gorm:"column:target_rpe;not null"`
	StartDate       time.Time  `gorm:"column:start_date;not null;type:date"`
	EndDate         time.Time  `gorm:"column:end_date;not null;type:date"`
	MuscleSplitType string     `gorm:"column:muscle_split_type"`
	ReviewedAt      *time.Time `gorm:"column:reviewed_at"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
}

func (weekPlanRecord) TableName() string { return "coaching.week_plans" }

// dayPlanRecord maps coaching.day_plans.
type dayPlanRecord struct {
	DayPlanID     string    `gorm:"column:day_plan_id;primaryKey"`
	WeekPlanID    string    `gorm:"column:week_plan_id;not null"`
	RoadmapID     string    `gorm:"column:roadmap_id;not null"`
	UserID        string    `gorm:"column:user_id;not null"`
	ScheduledDate time.Time `gorm:"column:scheduled_date;not null;type:date"`
	CreatedAt     time.Time `gorm:"column:created_at"`
}

func (dayPlanRecord) TableName() string { return "coaching.day_plans" }

// sessionPlanRecord maps coaching.session_plans. Prescription and
// TargetMuscleGroups are JSONB blobs.
type sessionPlanRecord struct {
	SessionPlanID            string          `gorm:"column:session_plan_id;primaryKey"`
	DayPlanID                sql.NullString  `gorm:"column:day_plan_id"`
	WeekPlanID               sql.NullString  `gorm:"column:week_plan_id"`
	RoadmapID                sql.NullString  `gorm:"column:roadmap_id"`
	UserID                   string          `gorm:"column:user_id;not null"`
	ScheduledDate            time.Time       `gorm:"column:scheduled_date;not null;type:date"`
	SlotTime                 string          `gorm:"column:slot_time"`
	EstimatedDurationMinutes int32           `gorm:"column:estimated_duration_minutes"`
	Status                   string          `gorm:"column:status;not null"`
	Source                   string          `gorm:"column:source;not null"`
	Kind                     string          `gorm:"column:session_kind;not null"`
	TargetMuscleGroups       []byte          `gorm:"column:target_muscle_groups;type:jsonb"`
	Prescription             []byte          `gorm:"column:prescription;type:jsonb"`
	Reasoning                []byte          `gorm:"column:reasoning;type:jsonb"`
	GeneratedAt              time.Time       `gorm:"column:generated_at"`
	CompletedAt              sql.NullTime    `gorm:"column:completed_at"`
	SessionSCR               sql.NullFloat64 `gorm:"column:session_scr"`
	SessionDeltaRPE          sql.NullFloat64 `gorm:"column:session_delta_rpe"`
	AbortReason              string          `gorm:"column:abort_reason"`
	EasedAt                  sql.NullTime    `gorm:"column:eased_at"`
}

func (sessionPlanRecord) TableName() string { return "coaching.session_plans" }

// outboxRecord maps coaching.outbox.
type outboxRecord struct {
	ID            string       `gorm:"column:id;primaryKey"`
	EventID       string       `gorm:"column:event_id;not null"`
	AggregateType string       `gorm:"column:aggregate_type"`
	AggregateID   string       `gorm:"column:aggregate_id"`
	EventType     string       `gorm:"column:event_type;not null"`
	Payload       []byte       `gorm:"column:payload;not null;type:jsonb"`
	PartitionKey  string       `gorm:"column:partition_key;not null"`
	CreatedAt     time.Time    `gorm:"column:created_at"`
	Published     bool         `gorm:"column:published;default:false"`
	PublishedAt   sql.NullTime `gorm:"column:published_at"`
	Status        string       `gorm:"column:status;default:PENDING"`
	LockedUntil   sql.NullTime `gorm:"column:locked_until"`
	RetryCount    int          `gorm:"column:retry_count;default:0;not null"`
	MaxRetries    int          `gorm:"column:max_retries;default:3;not null"`
	LastError     string       `gorm:"column:last_error"`
}

func (outboxRecord) TableName() string { return "coaching.outbox" }

// outboxLogRecord maps coaching.outbox_log (D9 consumer idempotency).
type outboxLogRecord struct {
	ID           string    `gorm:"column:id;primaryKey"`
	EventID      string    `gorm:"column:event_id;not null"`
	EventType    string    `gorm:"column:event_type;not null"`
	Payload      []byte    `gorm:"column:payload;not null;type:jsonb"`
	PartitionKey string    `gorm:"column:partition_key;not null"`
	ProcessedAt  time.Time `gorm:"column:processed_at"`
	Status       string    `gorm:"column:status;not null"`
	ErrorMessage string    `gorm:"column:error_message"`
}

func (outboxLogRecord) TableName() string { return "coaching.outbox_log" }

// checkInRecord maps coaching.check_ins; Evidence is JSONB RFC3339 timestamps.
type checkInRecord struct {
	CheckInID   string     `gorm:"column:check_in_id;primaryKey"`
	UserID      string     `gorm:"column:user_id;not null"`
	Kind        string     `gorm:"column:kind;not null"`
	Status      string     `gorm:"column:status;not null"`
	Evidence    []byte     `gorm:"column:evidence;type:jsonb;not null"`
	Slot        string     `gorm:"column:slot;not null"`
	Choice      string     `gorm:"column:choice;not null"`
	MoveTo      *int16     `gorm:"column:move_to"`
	CreatedAt   time.Time  `gorm:"column:created_at;not null"`
	RespondedAt *time.Time `gorm:"column:responded_at"`
}

func (checkInRecord) TableName() string { return "coaching.check_ins" }

type declinedSlotRecord struct {
	UserID     string    `gorm:"column:user_id;primaryKey"`
	Slot       string    `gorm:"column:slot;primaryKey"` // checkin.SlotKey, "wed:17:30"
	DeclinedAt time.Time `gorm:"column:declined_at;not null"`
}

func (declinedSlotRecord) TableName() string { return "coaching.declined_check_in_slots" }
