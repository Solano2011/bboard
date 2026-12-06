-- 3. Возврат CHECK purpose к двум значениям из 000012 (безымянный — автоимя совпадёт)
ALTER TABLE email_verification_codes
    DROP CONSTRAINT IF EXISTS ck_email_verification_codes_purpose;

DELETE FROM email_verification_codes
WHERE purpose = 'password_change';

ALTER TABLE email_verification_codes
    ADD CHECK (purpose IN ('register', 'password_reset'));

-- 2. Восстановление display_name (из users.name) и avatar_url.
-- Оригинал (000008): display_name VARCHAR(120) NOT NULL без DEFAULT —
-- восстанавливаем 1-в-1: добавить nullable -> бэкфилл -> SET NOT NULL.
ALTER TABLE master_profiles
    ADD COLUMN display_name VARCHAR(120),
    ADD COLUMN avatar_url   TEXT NOT NULL DEFAULT '';

UPDATE master_profiles mp
SET display_name = u.name
FROM users u
WHERE mp.user_id = u.id;

ALTER TABLE master_profiles
    ALTER COLUMN display_name SET NOT NULL;

-- 1. Удаление единого профиля аккаунта
ALTER TABLE users
    DROP CONSTRAINT IF EXISTS ck_users_birth_date;

ALTER TABLE users
    DROP COLUMN birth_date,
    DROP COLUMN avatar_path;
