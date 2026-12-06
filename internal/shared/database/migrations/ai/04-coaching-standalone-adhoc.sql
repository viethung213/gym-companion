-- Standalone ad-hoc sessions can be created without an active Roadmap, WeekPlan, or DayPlan.
ALTER TABLE coaching.session_plans ALTER COLUMN day_plan_id DROP NOT NULL;
ALTER TABLE coaching.session_plans ALTER COLUMN week_plan_id DROP NOT NULL;
ALTER TABLE coaching.session_plans ALTER COLUMN roadmap_id DROP NOT NULL;

DO $$ BEGIN
    ALTER TABLE coaching.session_plans
        ADD CONSTRAINT chk_session_plans_parent_links CHECK (
            (day_plan_id IS NOT NULL AND week_plan_id IS NOT NULL AND roadmap_id IS NOT NULL)
            OR (day_plan_id IS NULL AND week_plan_id IS NULL AND roadmap_id IS NULL AND source = 'USER_ADHOC')
        );
EXCEPTION WHEN duplicate_object THEN NULL; END $$;
