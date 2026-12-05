-- 1. Таблица публичных отзывов исполнителей о заказчиках (максимум 1 отзыв на заказ)
CREATE TABLE customer_reviews (
    id               BIGSERIAL   PRIMARY KEY,
    task_id          BIGINT      NOT NULL UNIQUE REFERENCES tasks(id) ON DELETE CASCADE,
    author_user_id   BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,  -- исполнитель
    customer_user_id BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,  -- заказчик (tasks.author_id)
    rating           INT         NOT NULL CONSTRAINT ck_customer_reviews_rating CHECK (rating BETWEEN 1 AND 5),
    comment          TEXT        NOT NULL DEFAULT '' CONSTRAINT ck_customer_reviews_comment CHECK (LENGTH(comment) <= 2000),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_customer_reviews_not_self CHECK (author_user_id <> customer_user_id)
);

CREATE INDEX idx_customer_reviews_customer_id
    ON customer_reviews (customer_user_id, created_at DESC);

-- 2. Агрегированный рейтинг заказчика на пользователях (пересчитывается транзакционно)
ALTER TABLE users
    ADD COLUMN customer_rating_avg    NUMERIC(3,2) NOT NULL DEFAULT 0,
    ADD COLUMN customer_reviews_count INT          NOT NULL DEFAULT 0 CHECK (customer_reviews_count >= 0);

-- 3. Индекс для «Моих откликов» (список откликов по профилю исполнителя)
CREATE INDEX idx_task_responses_master_profile_id
    ON task_responses (master_profile_id, created_at DESC);

-- 4. Единый лимит длины комментария для отзывов об исполнителях.
-- NOT VALID: правило проверяется только для новых и обновляемых строк,
-- исторические записи не затрагиваются.
ALTER TABLE master_reviews
    ADD CONSTRAINT ck_master_reviews_comment CHECK (LENGTH(comment) <= 2000) NOT VALID;
