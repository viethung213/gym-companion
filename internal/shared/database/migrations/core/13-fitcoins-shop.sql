CREATE TABLE IF NOT EXISTS gamification.user_shop (
    user_id UUID PRIMARY KEY REFERENCES gamification.user_streak(user_id) ON DELETE CASCADE,
    freeze_acquired_at TIMESTAMPTZ,
    owned_frame_key TEXT NOT NULL DEFAULT '',
    active_frame_key TEXT NOT NULL DEFAULT '',
    appearance_revision BIGINT NOT NULL DEFAULT 0,
    CHECK (active_frame_key = '' OR active_frame_key = owned_frame_key)
);

CREATE TABLE IF NOT EXISTS gamification.shop_redemptions (
    user_id UUID NOT NULL REFERENCES gamification.user_shop(user_id) ON DELETE CASCADE,
    idempotency_key TEXT NOT NULL,
    sku TEXT NOT NULL,
    price BIGINT NOT NULL CHECK (price > 0),
    transaction_id UUID NOT NULL UNIQUE REFERENCES gamification.coin_ledger(id),
    PRIMARY KEY (user_id, idempotency_key)
);

ALTER TABLE gamification.user_streak ADD COLUMN IF NOT EXISTS last_resolved_date DATE;
ALTER TABLE gamification.user_streak ADD COLUMN IF NOT EXISTS streak_retry_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_gamification_streak_due
    ON gamification.user_streak ((GREATEST(last_active_date, last_resolved_date)), user_id)
    WHERE current_streak > 0;

CREATE TABLE IF NOT EXISTS gamification.streak_activity_inbox (
    event_id TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    payload JSONB NOT NULL,
    retry_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    processed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_gamification_streak_activity_due
    ON gamification.streak_activity_inbox (retry_at, occurred_at)
    WHERE processed_at IS NULL;

ALTER TABLE gamification.user_shop ADD COLUMN IF NOT EXISTS freeze_price BIGINT NOT NULL DEFAULT 30;
ALTER TABLE gamification.streak_activity_inbox ADD COLUMN IF NOT EXISTS attempts INT NOT NULL DEFAULT 0;
ALTER TABLE gamification.streak_activity_inbox ADD COLUMN IF NOT EXISTS last_error TEXT;

CREATE TABLE IF NOT EXISTS gamification.streak_day_resolutions (
    user_id UUID NOT NULL REFERENCES gamification.user_streak(user_id) ON DELETE CASCADE,
    day DATE NOT NULL,
    previous_streak INT NOT NULL CHECK (previous_streak >= 0),
    freeze_acquired_at TIMESTAMPTZ,
    freeze_price BIGINT,
    reconciled_at TIMESTAMPTZ,
    PRIMARY KEY (user_id, day),
    CHECK ((freeze_acquired_at IS NULL AND freeze_price IS NULL)
        OR (freeze_acquired_at IS NOT NULL AND freeze_price IS NOT NULL AND freeze_price > 0))
);
