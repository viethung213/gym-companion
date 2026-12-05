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
