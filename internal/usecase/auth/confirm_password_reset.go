package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	domainAuth "bboard/internal/domain/auth"
	"bboard/internal/domain/user"
	"bboard/pkg/hash"
	"bboard/pkg/token"

	"github.com/sirupsen/logrus"
)

// ConfirmPasswordResetInput — входные данные для подтверждения сброса пароля.
type ConfirmPasswordResetInput struct {
	Email              string
	Code               string
	NewPassword        string
	NewPasswordConfirm string
}

// ConfirmPasswordResetUseCase проверяет код сброса пароля, задаёт новый пароль и отзывает активные сессии.
type ConfirmPasswordResetUseCase struct {
	verificationRepo domainAuth.EmailVerificationRepository
	log              *logrus.Entry
}

// NewConfirmPasswordResetUseCase создаёт экземпляр ConfirmPasswordResetUseCase.
func NewConfirmPasswordResetUseCase(
	verificationRepo domainAuth.EmailVerificationRepository,
	log *logrus.Logger,
) *ConfirmPasswordResetUseCase {
	return &ConfirmPasswordResetUseCase{
		verificationRepo: verificationRepo,
		log:              log.WithField("usecase", "auth.confirm_password_reset"),
	}
}

// Execute проверяет код и устанавливает новый пароль пользователя.
func (uc *ConfirmPasswordResetUseCase) Execute(ctx context.Context, input ConfirmPasswordResetInput) error {
	normalizedEmail, err := user.NormalizeAndValidateEmail(input.Email)
	if err != nil {
		return err
	}
	log := uc.log.WithField("email", normalizedEmail)

	if len(strings.TrimSpace(input.NewPassword)) < minPasswordLength {
		log.Warn("password reset rejected: weak password")
		return user.ErrWeakPassword
	}
	if input.NewPassword != input.NewPasswordConfirm {
		log.Warn("password reset rejected: password confirmation mismatch")
		return domainAuth.ErrPasswordMismatch
	}
	code := strings.TrimSpace(input.Code)
	if !isValidSixDigitCode(code) {
		log.Warn("password reset rejected: invalid code format")
		return domainAuth.ErrInvalidVerificationCode
	}

	passwordHash, err := hash.HashPassword(input.NewPassword, 0)
	if err != nil {
		log.WithError(err).Error("failed to hash new password")
		return fmt.Errorf("hash password: %w", err)
	}

	codeHash := token.HashVerificationCode(code)
	now := time.Now().UTC()

	if err := uc.verificationRepo.VerifyCodeAndResetPassword(ctx, normalizedEmail, codeHash, passwordHash, now); err != nil {
		if errors.Is(err, domainAuth.ErrInvalidVerificationCode) ||
			errors.Is(err, domainAuth.ErrVerificationCodeNotFound) ||
			errors.Is(err, domainAuth.ErrVerificationCodeExpired) ||
			errors.Is(err, domainAuth.ErrVerificationCodeExhausted) ||
			errors.Is(err, user.ErrUserNotFound) {
			log.WithError(err).Warn("password reset rejected")
			return err
		}
		log.WithError(err).Error("failed to reset password")
		return fmt.Errorf("verify code and reset password: %w", err)
	}

	log.Info("password reset completed successfully")
	return nil
}
