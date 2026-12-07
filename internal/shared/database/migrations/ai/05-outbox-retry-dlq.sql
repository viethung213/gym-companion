-- Add retry_count, max_retries (default 3), and last_error to AI outbox tables
-- to support Poison Pill Guard (DEAD_LETTER) consistent with gamification.outbox.

ALTER TABLE coaching.outbox
    ADD COLUMN IF NOT EXISTS retry_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_retries INT NOT NULL DEFAULT 3,
    ADD COLUMN IF NOT EXISTS last_error  TEXT;

ALTER TABLE nutrition.outbox
    ADD COLUMN IF NOT EXISTS retry_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_retries INT NOT NULL DEFAULT 3,
    ADD COLUMN IF NOT EXISTS last_error  TEXT;

ALTER TABLE notification.outbox
    ADD COLUMN IF NOT EXISTS retry_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_retries INT NOT NULL DEFAULT 3,
    ADD COLUMN IF NOT EXISTS last_error  TEXT;
