-- 1. Единый профиль аккаунта: дата рождения и аватар-файл в users.
-- birth_date остаётся NULL у старых тестовых пользователей — их отсечёт софт-гейт домена.
ALTER TABLE users
    ADD COLUMN birth_date DATE,
    ADD COLUMN avatar_path TEXT NOT NULL DEFAULT '';  -- относительный storage-ключ avatars/<userID>/<rand>.jpg

ALTER TABLE users
    ADD CONSTRAINT ck_users_birth_date CHECK (
        birth_date IS NULL
        OR (birth_date >= CURRENT_DATE - INTERVAL '100 years'
            AND birth_date <= CURRENT_DATE - INTERVAL '14 years')
    );

-- 2. Публичные имя и аватар исполнителя теперь берутся только из users
ALTER TABLE master_profiles
    DROP COLUMN display_name,
    DROP COLUMN avatar_url;

-- 3. Новое назначение кода — смена пароля авторизованным пользователем.
-- CHECK из 000012 создан без имени (автоимя email_verification_codes_purpose_check).
ALTER TABLE email_verification_codes
    DROP CONSTRAINT email_verification_codes_purpose_check;

ALTER TABLE email_verification_codes
    ADD CONSTRAINT ck_email_verification_codes_purpose
    CHECK (purpose IN ('register', 'password_reset', 'password_change'));
