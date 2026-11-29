package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	domainAuth "bboard/internal/domain/auth"
	"bboard/internal/domain/user"
	"bboard/pkg/token"

	"github.com/sirupsen/logrus"
)

// SendPasswordResetCodeInput — входные данные для запроса кода сброса пароля.
type SendPasswordResetCodeInput struct {
	Email string
}

// SendPasswordResetCodeUseCase генерирует и отправляет 6-значный код сброса пароля.
type SendPasswordResetCodeUseCase struct {
	userRepo         user.Repository
	verificationRepo domainAuth.EmailVerificationRepository
	emailSender      domainAuth.EmailSender
	log              *logrus.Entry
}

// NewSendPasswordResetCodeUseCase создаёт экземпляр SendPasswordResetCodeUseCase.
func NewSendPasswordResetCodeUseCase(
	userRepo user.Repository,
	verificationRepo domainAuth.EmailVerificationRepository,
	emailSender domainAuth.EmailSender,
	log *logrus.Logger,
) *SendPasswordResetCodeUseCase {
	return &SendPasswordResetCodeUseCase{
		userRepo:         userRepo,
		verificationRepo: verificationRepo,
		emailSender:      emailSender,
		log:              log.WithField("usecase", "auth.send_password_reset_code"),
	}
}

// Execute проверяет существование пользователя, сохраняет код с целью password_reset и отправляет письмо до коммита.
func (uc *SendPasswordResetCodeUseCase) Execute(ctx context.Context, input SendPasswordResetCodeInput) error {
	normalizedEmail, err := user.NormalizeAndValidateEmail(input.Email)
	if err != nil {
		return err
	}

	log := uc.log.WithField("email", normalizedEmail)

	_, err = uc.userRepo.GetByEmail(ctx, normalizedEmail)
	if err != nil {
		// Не раскрываем наличие или отсутствие аккаунта для защиты от перебора email.
		if errors.Is(err, user.ErrUserNotFound) {
			log.Warn("password reset code skipped: user not found")
			return nil
		}
		log.WithError(err).Error("failed to lookup user before sending password reset code")
		return fmt.Errorf("lookup user by email: %w", err)
	}

	code, err := token.GenerateVerificationCode()
	if err != nil {
		log.WithError(err).Error("failed to generate password reset code")
		return fmt.Errorf("generate password reset code: %w", err)
	}

	codeHash := token.HashVerificationCode(code)
	now := time.Now().UTC()
	expiresAt := now.Add(domainAuth.VerificationCodeTTL)

	err = uc.verificationRepo.SaveAndSendCode(
		ctx,
		normalizedEmail,
		domainAuth.PurposePasswordReset,
		codeHash,
		now,
		expiresAt,
		domainAuth.MaxVerificationAttempts,
		func() error {
			if sendErr := uc.emailSender.SendPasswordResetCode(ctx, normalizedEmail, code); sendErr != nil {
				return fmt.Errorf("%w: %w", domainAuth.ErrEmailDeliveryFailed, sendErr)
			}
			return nil
		},
	)
	if err != nil {
		if errors.Is(err, domainAuth.ErrVerificationResendTooSoon) {
			log.WithError(err).Warn("password reset code resend blocked by cooldown")
			return err
		}
		log.WithError(err).Error("failed to save or send password reset code")
		return err
	}

	log.Info("password reset code sent successfully")
	return nil
}
