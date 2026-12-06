-- =====================================================================
-- BOUNDED CONTEXT: nutrition (Nutrition Planning, Food Catalog & Meal Logs)
-- Initial Schema, Transactional Outbox, Tables, and Lookup Indexes
-- =====================================================================

CREATE SCHEMA IF NOT EXISTS nutrition;

-- 1. TRANSACTIONAL OUTBOX & AUDIT LOG
CREATE TABLE IF NOT EXISTS nutrition.outbox (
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

CREATE TABLE IF NOT EXISTS nutrition.outbox_log (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL UNIQUE,
    event_type VARCHAR(255) NOT NULL,
    payload JSONB NOT NULL,
    partition_key VARCHAR(255) NOT NULL,
    processed_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    status VARCHAR(50) NOT NULL,
    error_message TEXT
);

CREATE INDEX IF NOT EXISTS idx_nutrition_outbox_log_event_status ON nutrition.outbox_log (event_id, status);
CREATE UNIQUE INDEX IF NOT EXISTS ux_nutrition_outbox_log_event_id ON nutrition.outbox_log (event_id);

-- 2. FOOD ITEMS (Catalog & Partner Products per 100g, EN/VI JSONB)
CREATE TABLE IF NOT EXISTS nutrition.food_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name JSONB NOT NULL,
    category VARCHAR(100) NOT NULL,
    calories_per_100g NUMERIC(6, 2) NOT NULL,
    protein_per_100g NUMERIC(6, 2) NOT NULL,
    carbs_per_100g NUMERIC(6, 2) NOT NULL,
    fat_per_100g NUMERIC(6, 2) NOT NULL,
    allergen_tags JSONB DEFAULT '[]'::jsonb,
    protein_source VARCHAR(100),
    carb_source VARCHAR(100),
    is_nutifood_product BOOLEAN DEFAULT FALSE,
    price_per_100g NUMERIC(10, 2) NOT NULL DEFAULT 0,
    cost_tier VARCHAR(20) NOT NULL DEFAULT 'STANDARD',
    status VARCHAR(50) NOT NULL DEFAULT 'Active',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_food_items_category ON nutrition.food_items(category);
CREATE INDEX IF NOT EXISTS idx_food_items_status ON nutrition.food_items(status);
CREATE INDEX IF NOT EXISTS idx_food_items_cost_tier ON nutrition.food_items(cost_tier);
CREATE INDEX IF NOT EXISTS idx_food_items_name_en ON nutrition.food_items ((LOWER(name->>'en')));
CREATE INDEX IF NOT EXISTS idx_food_items_name_vi ON nutrition.food_items ((LOWER(name->>'vi')));

-- 3. RECIPES (Recipe Cache from AI with JSONB EN/VI Lazy Translate & Cache)
CREATE TABLE IF NOT EXISTS nutrition.recipes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ingredient_hash VARCHAR(255) NOT NULL UNIQUE,
    recipe_name JSONB NOT NULL,
    cooking_style VARCHAR(100) NOT NULL,
    ingredients_json JSONB NOT NULL,
    cooking_steps JSONB NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_recipes_hash ON nutrition.recipes(ingredient_hash);

-- 4. NUTRITION PLANS (Daily Menu Plans)
CREATE TABLE IF NOT EXISTS nutrition.nutrition_plans (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    plan_date DATE NOT NULL,
    locale VARCHAR(10) NOT NULL DEFAULT 'en',
    target_calories NUMERIC(6, 2) NOT NULL,
    target_protein NUMERIC(6, 2) NOT NULL,
    target_carbs NUMERIC(6, 2) NOT NULL,
    target_fat NUMERIC(6, 2) NOT NULL,
    meals_json JSONB NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT unique_user_plan_date UNIQUE(user_id, plan_date),
    CONSTRAINT chk_nutrition_plans_locale CHECK (locale IN ('en', 'vi'))
);

CREATE INDEX IF NOT EXISTS idx_nutrition_plans_user_date ON nutrition.nutrition_plans(user_id, plan_date);

-- 5. MEAL HISTORIES & LOGS
CREATE TABLE IF NOT EXISTS nutrition.meal_histories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL UNIQUE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS nutrition.meal_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    history_id UUID NOT NULL REFERENCES nutrition.meal_histories(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    meal_type VARCHAR(50) NOT NULL,
    meal_name JSONB NOT NULL,
    portion VARCHAR(100),
    calories NUMERIC(6, 2) NOT NULL,
    protein NUMERIC(6, 2) NOT NULL,
    carbs NUMERIC(6, 2) NOT NULL,
    fat NUMERIC(6, 2) NOT NULL,
    logged_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_meal_logs_user_logged ON nutrition.meal_logs(user_id, logged_at);

-- 7. USER MEAL SCHEDULES
CREATE TABLE IF NOT EXISTS nutrition.user_meal_schedules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    meal_type VARCHAR(50) NOT NULL,
    scheduled_time VARCHAR(10) NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT unique_user_meal_type UNIQUE(user_id, meal_type)
);

CREATE INDEX IF NOT EXISTS idx_user_meal_schedules_user ON nutrition.user_meal_schedules(user_id);

-- 8. WEEKLY NUTRITION INSIGHTS (summary stored as JSONB EN/VI for Lazy Translate & Cache)
CREATE TABLE IF NOT EXISTS nutrition.weekly_insights (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    start_date DATE NOT NULL,
    end_date DATE NOT NULL,
    overall_score INT NOT NULL,
    summary JSONB NOT NULL,
    predicted_cooking_style TEXT NOT NULL,
    preferred_ingredients JSONB NOT NULL DEFAULT '[]'::jsonb,
    improvement_areas JSONB NOT NULL DEFAULT '[]'::jsonb,
    consumed_calories NUMERIC(8, 2) NOT NULL DEFAULT 0,
    target_calories   NUMERIC(8, 2) NOT NULL DEFAULT 0,
    consumed_protein  NUMERIC(8, 2) NOT NULL DEFAULT 0,
    target_protein    NUMERIC(8, 2) NOT NULL DEFAULT 0,
    consumed_carbs    NUMERIC(8, 2) NOT NULL DEFAULT 0,
    target_carbs      NUMERIC(8, 2) NOT NULL DEFAULT 0,
    consumed_fat      NUMERIC(8, 2) NOT NULL DEFAULT 0,
    target_fat        NUMERIC(8, 2) NOT NULL DEFAULT 0,
    logged_meals_count INT NOT NULL DEFAULT 0,
    total_meals_count  INT NOT NULL DEFAULT 28,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT unique_user_week UNIQUE (user_id, start_date)
);

CREATE INDEX IF NOT EXISTS idx_weekly_insights_user_date ON nutrition.weekly_insights(user_id, start_date DESC);

-- 9. USER ALLERGIES & DIETARY RESTRICTIONS
CREATE TABLE IF NOT EXISTS nutrition.user_allergies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    allergen_name VARCHAR(100) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_nutrition_user_allergen UNIQUE (user_id, allergen_name)
);

CREATE INDEX IF NOT EXISTS idx_nutrition_user_allergies_user_id ON nutrition.user_allergies(user_id);

-- 10. MODEL USAGE
CREATE TABLE IF NOT EXISTS nutrition.model_usage (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    started_at TIMESTAMPTZ NOT NULL,
    model TEXT NOT NULL,
    feature TEXT NOT NULL,
    input_tokens BIGINT,
    output_tokens BIGINT,
    CONSTRAINT chk_model_usage_token_pair CHECK (
        (input_tokens IS NULL AND output_tokens IS NULL) OR
        (input_tokens IS NOT NULL AND output_tokens IS NOT NULL AND input_tokens >= 0 AND output_tokens >= 0)
    )
);

CREATE INDEX IF NOT EXISTS idx_nutrition_model_usage_started_at ON nutrition.model_usage(started_at);

