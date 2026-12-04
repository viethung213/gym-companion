ALTER TABLE workout_execution.workout_sessions
    ADD COLUMN IF NOT EXISTS solo_match_id VARCHAR(255);

CREATE INDEX IF NOT EXISTS idx_workout_sessions_solo_match_in_progress
    ON workout_execution.workout_sessions(solo_match_id)
    WHERE status = 'IN_PROGRESS';
