ALTER TABLE workout_execution.workout_sessions
    ADD COLUMN IF NOT EXISTS abort_category TEXT NOT NULL DEFAULT '';
