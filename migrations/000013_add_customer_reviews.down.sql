-- Откат миграции 000013: обратные операции в обратном порядке

ALTER TABLE master_reviews
    DROP CONSTRAINT IF EXISTS ck_master_reviews_comment;

DROP INDEX IF EXISTS idx_task_responses_master_profile_id;

ALTER TABLE users
    DROP COLUMN IF EXISTS customer_reviews_count,
    DROP COLUMN IF EXISTS customer_rating_avg;

DROP INDEX IF EXISTS idx_customer_reviews_customer_id;

DROP TABLE IF EXISTS customer_reviews;
