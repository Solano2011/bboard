ALTER TABLE email_verification_codes
ADD COLUMN purpose VARCHAR(32) NOT NULL DEFAULT 'register'
CHECK (purpose IN ('register', 'password_reset'));

ALTER TABLE email_verification_codes
DROP CONSTRAINT IF EXISTS email_verification_codes_email_key;

ALTER TABLE email_verification_codes
ADD CONSTRAINT uq_email_verification_codes_email_purpose UNIQUE (email, purpose);
