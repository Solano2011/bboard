package postgres

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"bboard/internal/domain/auth"
	"bboard/internal/domain/user"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ auth.EmailVerificationRepository = (*EmailVerificationRepo)(nil)

type EmailVerificationRepo struct {
	pool *pgxpool.Pool
}

func NewEmailVerificationRepo(pool *pgxpool.Pool) *EmailVerificationRepo {
	return &EmailVerificationRepo{pool: pool}
}

// SaveAndSendCode атомарно проверяет окно повторной отправки, сохраняет новый код для purpose и отправляет письмо до коммита.
func (r *EmailVerificationRepo) SaveAndSendCode(
	ctx context.Context,
	email string,
	purpose auth.VerificationPurpose,
	codeHash string,
	now, expiresAt time.Time,
	maxAttempts int,
	sendFn func() error,
) error {
	if !purpose.IsValid() {
		return fmt.Errorf("invalid verification purpose %q", purpose)
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if maxAttempts <= 0 {
		maxAttempts = auth.MaxVerificationAttempts
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin email verification tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// Блокируем пару (email, purpose), чтобы коды регистрации и сброса пароля не конфликтовали друг с другом.
	lockKey := email + ":" + string(purpose)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lockKey); err != nil {
		return fmt.Errorf("acquire advisory lock for email verification: %w", err)
	}

	var lastSentAt time.Time
	err = tx.QueryRow(
		ctx,
		`SELECT last_sent_at FROM email_verification_codes WHERE email = $1 AND purpose = $2 FOR UPDATE`,
		email,
		purpose,
	).Scan(&lastSentAt)
	if err == nil {
		codeState := auth.EmailVerificationCode{LastSentAt: lastSentAt}
		if ok, retrySecs := codeState.CanResend(now); !ok {
			return &auth.ResendCooldownError{RetryAfterSeconds: retrySecs}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check existing verification code: %w", err)
	}

	upsertQuery := `
		INSERT INTO email_verification_codes (
			email, purpose, code_hash, expires_at, last_sent_at, attempts, max_attempts, used_at, created_at
		)
		VALUES ($1, $2, $3, $4, $5, 0, $6, NULL, $7)
		ON CONFLICT (email, purpose) DO UPDATE SET
			code_hash = EXCLUDED.code_hash,
			expires_at = EXCLUDED.expires_at,
			last_sent_at = EXCLUDED.last_sent_at,
			attempts = 0,
			max_attempts = EXCLUDED.max_attempts,
			used_at = NULL
	`
	if _, err := tx.Exec(ctx, upsertQuery, email, purpose, codeHash, expiresAt, now, maxAttempts, now); err != nil {
		return fmt.Errorf("upsert verification code: %w", err)
	}

	if err := sendFn(); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit email verification tx: %w", err)
	}
	return nil
}

// VerifyCodeAndCreateUser проверяет одноразовый код регистрации и создаёт подтверждённого пользователя в одной транзакции.
func (r *EmailVerificationRepo) VerifyCodeAndCreateUser(
	ctx context.Context,
	email, codeHash string,
	now time.Time,
	u *user.User,
) error {
	return r.verifyAndConsumeCode(ctx, email, auth.PurposeRegister, codeHash, now, func(tx pgx.Tx) error {
		if u.Role == "" {
			u.Role = user.RoleUser
		}
		if u.EmailVerifiedAt == nil {
			verifiedAt := now
			u.EmailVerifiedAt = &verifiedAt
		}

		insertUserQuery := `
			INSERT INTO users (name, email, phone, role, password_hash, birth_date, avatar_path, email_verified_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING id
		`
		err := tx.QueryRow(
			ctx,
			insertUserQuery,
			u.Name,
			u.Email,
			u.Phone,
			u.Role,
			u.PasswordHash,
			u.BirthDate,
			u.AvatarPath,
			u.EmailVerifiedAt,
			u.CreatedAt,
			u.UpdatedAt,
		).Scan(&u.ID)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return user.ErrUserAlreadyExist
			}
			return fmt.Errorf("insert verified user into postgres: %w", err)
		}
		return nil
	})
}

// VerifyCodeAndResetPassword проверяет код сброса пароля, обновляет пароль пользователя и отзывает все refresh-токены.
func (r *EmailVerificationRepo) VerifyCodeAndResetPassword(
	ctx context.Context,
	email, codeHash, newPasswordHash string,
	now time.Time,
) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	return r.verifyAndConsumeCode(ctx, normalizedEmail, auth.PurposePasswordReset, codeHash, now, func(tx pgx.Tx) error {
		var userID int64
		updateUserQuery := `
			UPDATE users
			SET password_hash = $1,
			    email_verified_at = COALESCE(email_verified_at, $2),
			    updated_at = $2
			WHERE email = $3
			RETURNING id
		`
		if err := tx.QueryRow(ctx, updateUserQuery, newPasswordHash, now, normalizedEmail).Scan(&userID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return user.ErrUserNotFound
			}
			return fmt.Errorf("update password for user: %w", err)
		}

		revokeTokensQuery := `
			UPDATE refresh_tokens
			SET revoked_at = $1
			WHERE user_id = $2 AND revoked_at IS NULL
		`
		if _, err := tx.Exec(ctx, revokeTokensQuery, now, userID); err != nil {
			return fmt.Errorf("revoke refresh tokens after password reset: %w", err)
		}
		return nil
	})
}

func (r *EmailVerificationRepo) verifyAndConsumeCode(
	ctx context.Context,
	email string,
	purpose auth.VerificationPurpose,
	codeHash string,
	now time.Time,
	onVerified func(tx pgx.Tx) error,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin verify code tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	return r.consumeCodeTx(ctx, tx, email, purpose, codeHash, now, onVerified)
}

// consumeCodeTx выполняет проверку и погашение кода в переданной транзакции:
// SELECT ... FOR UPDATE, проверки used/expired/attempts, constant-time сравнение
// хэша, отметка used_at и вызов onVerified. При неверном коде попытка фиксируется
// отдельным коммитом. Транзакцию открывает и завершает вызывающая сторона.
func (r *EmailVerificationRepo) consumeCodeTx(
	ctx context.Context,
	tx pgx.Tx,
	email string,
	purpose auth.VerificationPurpose,
	codeHash string,
	now time.Time,
	onVerified func(tx pgx.Tx) error,
) error {
	if !purpose.IsValid() {
		return fmt.Errorf("invalid verification purpose %q", purpose)
	}
	email = strings.ToLower(strings.TrimSpace(email))

	var rec auth.EmailVerificationCode
	selectQuery := `
		SELECT id, code_hash, expires_at, attempts, max_attempts, used_at
		FROM email_verification_codes
		WHERE email = $1 AND purpose = $2
		FOR UPDATE
	`
	err := tx.QueryRow(ctx, selectQuery, email, purpose).Scan(
		&rec.ID,
		&rec.CodeHash,
		&rec.ExpiresAt,
		&rec.Attempts,
		&rec.MaxAttempts,
		&rec.UsedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrVerificationCodeNotFound
		}
		return fmt.Errorf("select verification code for update: %w", err)
	}

	if rec.IsUsed() {
		return auth.ErrVerificationCodeNotFound
	}
	if rec.IsExpired(now) {
		return auth.ErrVerificationCodeExpired
	}
	if rec.IsExhausted() {
		return auth.ErrVerificationCodeExhausted
	}

	if subtle.ConstantTimeCompare([]byte(rec.CodeHash), []byte(codeHash)) != 1 {
		if _, err := tx.Exec(ctx, `UPDATE email_verification_codes SET attempts = attempts + 1 WHERE id = $1`, rec.ID); err != nil {
			return fmt.Errorf("increment verification attempts: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit verification attempt increment: %w", err)
		}
		rec.Attempts++
		if rec.IsExhausted() {
			return auth.ErrVerificationCodeExhausted
		}
		return auth.ErrInvalidVerificationCode
	}

	if _, err := tx.Exec(ctx, `UPDATE email_verification_codes SET used_at = $1 WHERE id = $2`, now, rec.ID); err != nil {
		return fmt.Errorf("mark verification code used: %w", err)
	}

	if err := onVerified(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit verify code tx: %w", err)
	}
	return nil
}

// VerifyCodeAndChangePassword проверяет код смены пароля для авторизованного пользователя,
// обновляет пароль и отзывает все refresh-токены (включая текущую сессию) в одной транзакции.
func (r *EmailVerificationRepo) VerifyCodeAndChangePassword(
	ctx context.Context,
	userID int64,
	codeHash, newPasswordHash string,
	now time.Time,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin verify code tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// Блокируем строку пользователя: фиксируем email для поиска кода и исключаем
	// одновременную смену пароля по двум кодам
	var email string
	if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return user.ErrUserNotFound
		}
		return fmt.Errorf("lock user for password change: %w", err)
	}

	return r.consumeCodeTx(ctx, tx, email, auth.PurposePasswordChange, codeHash, now, func(tx pgx.Tx) error {
		updateUserQuery := `
			UPDATE users
			SET password_hash = $1,
			    updated_at = $2
			WHERE id = $3
		`
		cmdTag, err := tx.Exec(ctx, updateUserQuery, newPasswordHash, now, userID)
		if err != nil {
			return fmt.Errorf("update password for user: %w", err)
		}
		if cmdTag.RowsAffected() == 0 {
			return user.ErrUserNotFound
		}

		revokeTokensQuery := `
			UPDATE refresh_tokens
			SET revoked_at = $1
			WHERE user_id = $2 AND revoked_at IS NULL
		`
		if _, err := tx.Exec(ctx, revokeTokensQuery, now, userID); err != nil {
			return fmt.Errorf("revoke refresh tokens after password change: %w", err)
		}
		return nil
	})
}
