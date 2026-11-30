-- =====================================================================
-- BOUNDED CONTEXT: coaching (AI Coach, 4-tier DDD: Roadmap -> WeekPlan -> DayPlan -> SessionPlan)
-- Initial Schema, Transactional Outbox, Tables, and Invariant Indexes
-- =====================================================================

CREATE SCHEMA IF NOT EXISTS coaching;

-- 1. TRANSACTIONAL OUTBOX & AUDIT LOG
CREATE TABLE IF NOT EXISTS coaching.outbox (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL UNIQUE,
    aggregate_type VARCHAR(255),
    aggregate_id VARCHAR(255),
    event_type VARCHAR(255) NOT NULL,
    payload JSONB NOT NULL,
    partition_key VARCHAR(255) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    published BOOLEAN DEFAULT FALSE,
    published_at TIMESTAMP WITH TIME ZONE,
    status VARCHAR(50) DEFAULT 'PENDING' NOT NULL,
    locked_until TIMESTAMP WITH TIME ZONE
);

ALTER TABLE coaching.outbox ADD COLUMN IF NOT EXISTS aggregate_type VARCHAR(255);
ALTER TABLE coaching.outbox ADD COLUMN IF NOT EXISTS aggregate_id VARCHAR(255);

CREATE TABLE IF NOT EXISTS coaching.outbox_log (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL UNIQUE,
    event_type VARCHAR(255) NOT NULL,
    payload JSONB NOT NULL,
    partition_key VARCHAR(255) NOT NULL,
    processed_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    status VARCHAR(50) NOT NULL,
    error_message TEXT
);

CREATE INDEX IF NOT EXISTS idx_coaching_outbox_log_event_status ON coaching.outbox_log (event_id, status);
CREATE UNIQUE INDEX IF NOT EXISTS ux_coaching_outbox_log_event_id ON coaching.outbox_log (event_id);

-- 2. ROADMAPS (Aggregate Root, 4-week program)
CREATE TABLE IF NOT EXISTS coaching.roadmaps (
    roadmap_id  VARCHAR(255) PRIMARY KEY,
    user_id     VARCHAR(255) NOT NULL,
    status      VARCHAR(50)  NOT NULL DEFAULT 'ACTIVE',
    start_date  DATE         NOT NULL,
    end_date    DATE         NOT NULL,
    created_at  TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT chk_roadmap_status CHECK (status IN ('PLANNED', 'ACTIVE', 'COMPLETED'))
);

-- PLANNED is the next block, drafted during the last week of the active one.
-- Databases created before it existed get the wider constraint too.
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_roadmap_status'
               AND conrelid = 'coaching.roadmaps'::regclass
               AND pg_get_constraintdef(oid) NOT LIKE '%PLANNED%') THEN
        ALTER TABLE coaching.roadmaps DROP CONSTRAINT chk_roadmap_status;
        ALTER TABLE coaching.roadmaps ADD CONSTRAINT chk_roadmap_status CHECK (status IN ('PLANNED', 'ACTIVE', 'COMPLETED'));
    END IF;
END $$;

-- IANA zone the schedule's scheduled_date / slot_time wall clock is in.
ALTER TABLE coaching.roadmaps ADD COLUMN IF NOT EXISTS timezone VARCHAR(64) NOT NULL DEFAULT 'UTC';
-- Optimistic lock: a save must start from the stored version (see Roadmap.Version).
ALTER TABLE coaching.roadmaps ADD COLUMN IF NOT EXISTS version BIGINT NOT NULL DEFAULT 0;
-- A profile change the schedule could not absorb yet (the model unavailable);
-- the lifecycle worker retries it until RegenerationGiveUpAfter.
ALTER TABLE coaching.roadmaps ADD COLUMN IF NOT EXISTS regenerate_due_since TIMESTAMP WITH TIME ZONE;
ALTER TABLE coaching.roadmaps ADD COLUMN IF NOT EXISTS regenerate_reason VARCHAR(64) NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_roadmaps_regenerate_due ON coaching.roadmaps(regenerate_due_since) WHERE regenerate_due_since IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_roadmaps_user_id ON coaching.roadmaps(user_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_roadmaps_user_active ON coaching.roadmaps(user_id) WHERE status = 'ACTIVE';
CREATE UNIQUE INDEX IF NOT EXISTS ux_roadmaps_user_planned ON coaching.roadmaps(user_id) WHERE status = 'PLANNED';

-- 3. WEEK PLANS (4 per roadmap, one per phase)
CREATE TABLE IF NOT EXISTS coaching.week_plans (
    week_plan_id       VARCHAR(255) PRIMARY KEY,
    roadmap_id         VARCHAR(255) NOT NULL REFERENCES coaching.roadmaps(roadmap_id) ON DELETE CASCADE,
    user_id            VARCHAR(255) NOT NULL,
    week_number        SMALLINT     NOT NULL,
    phase              VARCHAR(50)  NOT NULL,
    target_rpe         NUMERIC(3,1) NOT NULL,
    start_date         DATE         NOT NULL,
    end_date           DATE         NOT NULL,
    muscle_split_type  VARCHAR(100) NOT NULL DEFAULT '',
    created_at         TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT chk_week_number CHECK (week_number BETWEEN 1 AND 4),
    CONSTRAINT chk_week_phase  CHECK (phase IN ('ACCUMULATION', 'OVERLOAD', 'PEAK', 'DELOAD')),
    CONSTRAINT uq_week_roadmap_number UNIQUE (roadmap_id, week_number)
);

CREATE INDEX IF NOT EXISTS idx_week_plans_roadmap_id ON coaching.week_plans(roadmap_id);
-- When the week was closed for the adaptive cycle (BR-AC-04); NULL while open.
ALTER TABLE coaching.week_plans ADD COLUMN IF NOT EXISTS reviewed_at TIMESTAMP WITH TIME ZONE;
CREATE INDEX IF NOT EXISTS idx_week_plans_open_end ON coaching.week_plans(end_date) WHERE reviewed_at IS NULL;

-- 4. DAY PLANS (7 per week)
CREATE TABLE IF NOT EXISTS coaching.day_plans (
    day_plan_id      VARCHAR(255) PRIMARY KEY,
    week_plan_id     VARCHAR(255) NOT NULL REFERENCES coaching.week_plans(week_plan_id) ON DELETE CASCADE,
    roadmap_id       VARCHAR(255) NOT NULL,
    user_id          VARCHAR(255) NOT NULL,
    scheduled_date   DATE         NOT NULL,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_day_week_date UNIQUE (week_plan_id, scheduled_date)
);

CREATE INDEX IF NOT EXISTS idx_day_plans_week_plan_id ON coaching.day_plans(week_plan_id);
CREATE INDEX IF NOT EXISTS idx_day_plans_user_date   ON coaching.day_plans(user_id, scheduled_date);

-- 5. SESSION PLANS (0-N per day)
CREATE TABLE IF NOT EXISTS coaching.session_plans (
    session_plan_id       VARCHAR(255) PRIMARY KEY,
    day_plan_id           VARCHAR(255) NOT NULL REFERENCES coaching.day_plans(day_plan_id) ON DELETE CASCADE,
    week_plan_id          VARCHAR(255) NOT NULL,
    roadmap_id            VARCHAR(255) NOT NULL,
    user_id               VARCHAR(255) NOT NULL,
    scheduled_date        DATE         NOT NULL,
    slot_time             VARCHAR(50)  NOT NULL DEFAULT '',
    estimated_duration_minutes INT      NOT NULL DEFAULT 45,
    status                VARCHAR(50)  NOT NULL DEFAULT 'PENDING',
    source                VARCHAR(50)  NOT NULL DEFAULT 'COACH_SCHEDULED',
    target_muscle_groups  JSONB        NOT NULL DEFAULT '[]',
    prescription          JSONB        NOT NULL DEFAULT '{}',
    reasoning             TEXT         NOT NULL DEFAULT '',
    generated_at          TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    completed_at          TIMESTAMP WITH TIME ZONE,
    session_scr           NUMERIC(5,2),
    session_delta_rpe     NUMERIC(4,2),
    CONSTRAINT chk_session_status CHECK (status IN ('PENDING', 'COMPLETED', 'SKIPPED', 'ABORTED')),
    CONSTRAINT chk_session_source CHECK (source IN ('COACH_SCHEDULED', 'USER_ADHOC', 'SOLO_MATCH'))
);

CREATE INDEX IF NOT EXISTS idx_session_plans_day_plan_id  ON coaching.session_plans(day_plan_id);
CREATE INDEX IF NOT EXISTS idx_session_plans_user_date    ON coaching.session_plans(user_id, scheduled_date);
CREATE INDEX IF NOT EXISTS ix_session_plans_pending       ON coaching.session_plans(user_id, scheduled_date) WHERE status = 'PENDING';

-- Why an ABORTED session was stopped; a stop for pain is left out of the weekly review.
ALTER TABLE coaching.session_plans ADD COLUMN IF NOT EXISTS abort_reason VARCHAR(500) NOT NULL DEFAULT '';
ALTER TABLE coaching.session_plans ADD COLUMN IF NOT EXISTS eased_at TIMESTAMPTZ NULL;
-- Only the reason's category is kept: rows saved with the athlete's note
-- ("pain: <note>") or free text become their category, or "other".
UPDATE coaching.session_plans
SET abort_reason = CASE
    WHEN lower(trim(split_part(abort_reason, ':', 1))) IN
        ('pain', 'out-of-time', 'uncomfortable', 'user_cancelled', 'timeout', 'new_solo_match_started')
    THEN lower(trim(split_part(abort_reason, ':', 1)))
    ELSE 'other'
END
WHERE abort_reason <> '' AND abort_reason NOT IN
    ('pain', 'out-of-time', 'uncomfortable', 'user_cancelled', 'timeout', 'new_solo_match_started', 'other');

-- TRAINING sessions count toward the weekly cap (BR-AC-01); RECOVERY ones are active recovery.
ALTER TABLE coaching.session_plans ADD COLUMN IF NOT EXISTS session_kind VARCHAR(20) NOT NULL DEFAULT 'TRAINING';
DO $$ BEGIN
    ALTER TABLE coaching.session_plans ADD CONSTRAINT chk_session_plans_kind CHECK (session_kind IN ('TRAINING', 'RECOVERY'));
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- Check-in proposals; at most one PENDING per user.
CREATE TABLE IF NOT EXISTS coaching.check_ins (
    check_in_id  VARCHAR(36) PRIMARY KEY,
    user_id      VARCHAR(36) NOT NULL,
    kind         VARCHAR(32) NOT NULL,
    status       VARCHAR(16) NOT NULL,
    evidence     JSONB NOT NULL DEFAULT '[]',
    choice       VARCHAR(32) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    responded_at TIMESTAMPTZ NULL
);
-- Proposals have no deadline (BR-AC-05): drop the column older databases still carry.
ALTER TABLE coaching.check_ins DROP COLUMN IF EXISTS expires_at;
CREATE UNIQUE INDEX IF NOT EXISTS ux_check_ins_user_pending ON coaching.check_ins(user_id) WHERE status = 'PENDING';
CREATE INDEX IF NOT EXISTS ix_check_ins_user_kind_created ON coaching.check_ins(user_id, kind, created_at DESC);
-- B2 (stuck slot): the canonical profile slot and, for MOVE_SLOT, the new weekday (0 = Sunday).
ALTER TABLE coaching.check_ins ADD COLUMN IF NOT EXISTS slot VARCHAR(32) NOT NULL DEFAULT '';
ALTER TABLE coaching.check_ins ADD COLUMN IF NOT EXISTS move_to SMALLINT NULL;

-- Slot keys ("wed:17:30") the athlete chose to keep: B2 never asks about them again.
CREATE TABLE IF NOT EXISTS coaching.declined_check_in_slots (
    user_id     VARCHAR(36) NOT NULL,
    slot        VARCHAR(32) NOT NULL,
    declined_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, slot)
);

-- Roadmap generations: the queue the dispatcher draws from and the status the
-- athlete sees (QUEUED, RUNNING, SUCCEEDED, FAILED, CANCELLED).
CREATE TABLE IF NOT EXISTS coaching.roadmap_generations (
    id                     VARCHAR(36) PRIMARY KEY,
    user_id                VARCHAR(36) NOT NULL,
    status                 VARCHAR(16) NOT NULL,
    trigger                VARCHAR(16) NOT NULL,
    source_event_id        VARCHAR(64) NULL,
    error                  TEXT NOT NULL DEFAULT '',
    roadmap_id             VARCHAR(36) NOT NULL DEFAULT '',
    attempts               INTEGER NOT NULL DEFAULT 0,
    pending_profile_change BOOLEAN NOT NULL DEFAULT FALSE,
    created_at             TIMESTAMPTZ NOT NULL,
    next_run_at            TIMESTAMPTZ NOT NULL,
    started_at             TIMESTAMPTZ NULL,
    finished_at            TIMESTAMPTZ NULL
);
DO $$ BEGIN
    ALTER TABLE coaching.roadmap_generations ADD CONSTRAINT chk_roadmap_generations_status
        CHECK (status IN ('QUEUED', 'RUNNING', 'SUCCEEDED', 'FAILED', 'CANCELLED'));
EXCEPTION WHEN duplicate_object THEN NULL; END $$;
-- At most one unfinished generation per athlete.
CREATE UNIQUE INDEX IF NOT EXISTS ux_roadmap_generations_user_unfinished
    ON coaching.roadmap_generations(user_id) WHERE status IN ('QUEUED', 'RUNNING');
-- One event asks for one generation, even after that one was cancelled.
CREATE UNIQUE INDEX IF NOT EXISTS ux_roadmap_generations_source_event
    ON coaching.roadmap_generations(source_event_id) WHERE source_event_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_roadmap_generations_due
    ON coaching.roadmap_generations(next_run_at) WHERE status = 'QUEUED';
CREATE INDEX IF NOT EXISTS ix_roadmap_generations_user_created
    ON coaching.roadmap_generations(user_id, created_at DESC);
