ALTER TABLE email_verification_codes
DROP CONSTRAINT IF EXISTS uq_email_verification_codes_email_purpose;

DELETE FROM email_verification_codes
WHERE purpose <> 'register';

ALTER TABLE email_verification_codes
ADD CONSTRAINT email_verification_codes_email_key UNIQUE (email);

ALTER TABLE email_verification_codes
DROP COLUMN IF EXISTS purpose;
