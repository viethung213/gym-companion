-- =====================================================================
-- BOUNDED CONTEXT: profile (User Profiles, Athlete Metrics & Injuries)
-- Initial Schema, Transactional Outbox, and Tables
-- =====================================================================

CREATE SCHEMA IF NOT EXISTS profile;

-- 1. TRANSACTIONAL OUTBOX & AUDIT LOG
CREATE TABLE IF NOT EXISTS profile.outbox (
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

ALTER TABLE profile.outbox ADD COLUMN IF NOT EXISTS aggregate_type VARCHAR(255);
ALTER TABLE profile.outbox ADD COLUMN IF NOT EXISTS aggregate_id VARCHAR(255);

CREATE TABLE IF NOT EXISTS profile.outbox_log (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL UNIQUE,
    event_type VARCHAR(255) NOT NULL,
    payload JSONB NOT NULL,
    partition_key VARCHAR(255) NOT NULL,
    processed_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    status VARCHAR(50) NOT NULL,
    error_message TEXT
);

CREATE INDEX IF NOT EXISTS idx_profile_outbox_log_event_status ON profile.outbox_log (event_id, status);
CREATE UNIQUE INDEX IF NOT EXISTS ux_profile_outbox_log_event_id ON profile.outbox_log (event_id);

-- 2. USERS (Hồ sơ thông tin cơ bản)
CREATE TABLE IF NOT EXISTS profile.users (
    user_id UUID PRIMARY KEY,
    full_name VARCHAR(255) DEFAULT '',
    avatar_url TEXT DEFAULT 'https://lqhhwimtzrcrmyfhlizv.supabase.co/storage/v1/object/public/gym-companion-assets/avatar_default/male/avatar-vo-tri-loopy-cute.jpg',
    date_of_birth DATE,
    gender VARCHAR(20),
    height_cm NUMERIC(5,2) NOT NULL DEFAULT 0,
    experience_level VARCHAR(50),
    goals JSONB NOT NULL DEFAULT '[]',
    preferred_workout_times JSONB NOT NULL DEFAULT '[]',
    available_equipment JSONB NOT NULL DEFAULT '[]',
    preferred_muscle_groups JSONB NOT NULL DEFAULT '[]',
    coach_style VARCHAR(50),
    target_weight_kg NUMERIC(5,2) DEFAULT 0,
    target_body_fat_percent NUMERIC(5,2) DEFAULT 0,
    completion_rate NUMERIC(5,2) DEFAULT 0.0,
    ai_coach_activated BOOLEAN DEFAULT FALSE,
    onboarding_finished_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- IANA zone of the athlete; workout slot times are wall clock in it.
ALTER TABLE profile.users ADD COLUMN IF NOT EXISTS timezone VARCHAR(64) NOT NULL DEFAULT 'UTC';

-- Height is a profile field: body_metrics keeps the weight history only.
ALTER TABLE profile.users ADD COLUMN IF NOT EXISTS height_cm NUMERIC(5,2) NOT NULL DEFAULT 0;

-- Nothing is assumed for an athlete who has not chosen it.
ALTER TABLE profile.users ALTER COLUMN experience_level DROP DEFAULT;
ALTER TABLE profile.users ALTER COLUMN coach_style DROP DEFAULT;

-- 3. BODY METRICS (Lịch sử chỉ số cơ thể)
CREATE TABLE IF NOT EXISTS profile.body_metrics (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES profile.users(user_id) ON DELETE CASCADE,
    weight_kg NUMERIC(5,2) NOT NULL,
    height_cm NUMERIC(5,2) NOT NULL DEFAULT 0,
    body_fat_percent NUMERIC(5,2) DEFAULT 0,
    progress_photo_url TEXT DEFAULT '',
    logged_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_profile_body_metrics_user_id ON profile.body_metrics(user_id, logged_at DESC);

-- 4. INJURIES (Vết chấn thương)
-- region/muscle/side/severity hold the short codes of the proto enums in
-- contracts/supporting/exercise/v1/message/taxonomy.proto (docs/05 §5.2).
CREATE TABLE IF NOT EXISTS profile.injuries (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES profile.users(user_id) ON DELETE CASCADE,
    region TEXT NOT NULL,
    muscle TEXT,
    side TEXT NOT NULL DEFAULT 'BOTH',
    severity VARCHAR(50) NOT NULL DEFAULT 'MILD',
    notes TEXT DEFAULT '',
    reported_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    is_recovered BOOLEAN DEFAULT FALSE,
    recovered_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT chk_injuries_region CHECK (
        region IN (
            'NECK', 'SHOULDER', 'ELBOW', 'WRIST_HAND', 'UPPER_BACK', 'LOWER_BACK', 'CHEST', 'HIP',
            'KNEE', 'ANKLE_FOOT'
        )
    ),
    CONSTRAINT chk_injuries_muscle CHECK (
        muscle IN (
            'ABDOMINALS', 'ABDUCTORS', 'ADDUCTORS', 'BICEPS', 'CALVES', 'CHEST', 'FOREARMS', 'GLUTES',
            'HAMSTRINGS', 'LATS', 'LOWER_BACK', 'MIDDLE_BACK', 'NECK', 'QUADRICEPS', 'SHOULDERS', 'TRAPS',
            'TRICEPS'
        )
    ),
    CONSTRAINT chk_injuries_side CHECK (
        side IN ('LEFT', 'RIGHT', 'BOTH')
    ),
    CONSTRAINT chk_injuries_severity CHECK (
        severity IN ('MILD', 'MODERATE', 'SEVERE')
    )
);

CREATE INDEX IF NOT EXISTS idx_profile_injuries_user_id ON profile.injuries(user_id);

-- 5. ONE-TIME REPAIR of profiles saved before partial profiles existed.
-- Runs only on the boot that adds onboarding_finished_at (a fresh database
-- already has the column and no data to repair), so it never touches rows
-- written by the new code.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'profile' AND table_name = 'users' AND column_name = 'onboarding_finished_at'
    ) THEN
        ALTER TABLE profile.users ADD COLUMN onboarding_finished_at TIMESTAMP WITH TIME ZONE;

        -- Real heights move from the latest body metric onto the user row.
        UPDATE profile.users u
        SET height_cm = bm.height_cm
        FROM (
            SELECT DISTINCT ON (user_id) user_id, height_cm
            FROM profile.body_metrics
            WHERE height_cm > 1
            ORDER BY user_id, logged_at DESC
        ) bm
        WHERE bm.user_id = u.user_id AND u.height_cm = 0;

        -- The 1 kg / 1 cm placeholder rows written at registration are not measurements.
        DELETE FROM profile.body_metrics WHERE weight_kg = 1;

        -- Never onboarded (no goal was ever saved): drop the assumed level and coach style.
        UPDATE profile.users
        SET experience_level = '', coach_style = ''
        WHERE goals = '[]'::jsonb;

        -- Same 10-point rule as the profile's completion calculator.
        UPDATE profile.users u
        SET completion_rate = 10.0 * (
              (CASE WHEN COALESCE((SELECT bm.weight_kg FROM profile.body_metrics bm
                                   WHERE bm.user_id = u.user_id ORDER BY bm.logged_at DESC LIMIT 1), 0) > 0
                    THEN 1 ELSE 0 END)
            + (CASE WHEN u.height_cm > 0 THEN 1 ELSE 0 END)
            + (CASE WHEN u.date_of_birth IS NOT NULL AND u.date_of_birth <= CURRENT_DATE - INTERVAL '1 year'
                    THEN 1 ELSE 0 END)
            + (CASE WHEN COALESCE(u.gender, '') <> '' THEN 1 ELSE 0 END)
            + (CASE WHEN COALESCE(u.experience_level, '') <> '' THEN 1 ELSE 0 END)
            + (CASE WHEN u.goals <> '[]'::jsonb THEN 1 ELSE 0 END)
            + (CASE WHEN u.preferred_workout_times <> '[]'::jsonb THEN 1 ELSE 0 END)
            + (CASE WHEN u.available_equipment <> '[]'::jsonb THEN 1 ELSE 0 END)
            + (CASE WHEN u.preferred_muscle_groups <> '[]'::jsonb THEN 1 ELSE 0 END)
            + (CASE WHEN COALESCE(u.coach_style, '') <> '' THEN 1 ELSE 0 END));
        UPDATE profile.users SET ai_coach_activated = completion_rate >= 80;

        -- The old onboarding could not be left without a goal.
        UPDATE profile.users SET onboarding_finished_at = updated_at WHERE goals <> '[]'::jsonb;
    END IF;
END $$;
