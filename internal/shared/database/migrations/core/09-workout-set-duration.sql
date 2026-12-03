ALTER TABLE workout_execution.workout_set_logs
 ADD COLUMN IF NOT EXISTS target_duration_seconds INTEGER NOT NULL DEFAULT 0,
 ADD COLUMN IF NOT EXISTS actual_duration_seconds INTEGER NOT NULL DEFAULT 0;

DO $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM pg_constraint
  WHERE conname = 'workout_set_duration_units'
   AND conrelid = 'workout_execution.workout_set_logs'::regclass
 ) THEN
  ALTER TABLE workout_execution.workout_set_logs
   ADD CONSTRAINT workout_set_duration_units CHECK (
    (target_duration_seconds = 0 AND actual_duration_seconds = 0) OR
    (target_duration_seconds BETWEEN 1 AND 14400 AND actual_duration_seconds BETWEEN 1 AND 14400
     AND target_reps = 0 AND actual_reps = 0)
   );
 END IF;
END $$;
