-- =====================================================================
-- BOUNDED CONTEXT: social
-- Indexes for Admin Brand Sponsored Post Engagement Statistics
-- =====================================================================

CREATE INDEX IF NOT EXISTS idx_social_feed_items_sponsored_created
    ON social.feed_items (user_id, created_at DESC)
    WHERE item_type = 'SPONSORED';

CREATE INDEX IF NOT EXISTS idx_social_feed_items_sponsored_created_global
    ON social.feed_items (created_at DESC, id ASC)
    WHERE item_type = 'SPONSORED';
