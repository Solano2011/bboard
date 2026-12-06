package account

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

const minPasswordLength = 8

// SendPasswordChangeCodeUseCase отправляет код смены пароля на email текущей сессии.
type SendPasswordChangeCodeUseCase struct {
	userRepo         user.Repository
	verificationRepo domainAuth.EmailVerificationRepository
	emailSender      domainAuth.EmailSender
	log              *logrus.Entry
}

// NewSendPasswordChangeCodeUseCase собирает зависимости сценария.
func NewSendPasswordChangeCodeUseCase(
	userRepo user.Repository,
	verificationRepo domainAuth.EmailVerificationRepository,
	emailSender domainAuth.EmailSender,
	log *logrus.Logger,
) *SendPasswordChangeCodeUseCase {
	return &SendPasswordChangeCodeUseCase{
		userRepo:         userRepo,
		verificationRepo: verificationRepo,
		emailSender:      emailSender,
		log:              log.WithField("usecase", "account.send_password_change_code"),
	}
}

// Execute берёт email из сессии (не из тела запроса) и отправляет код с purpose=password_change.
func (uc *SendPasswordChangeCodeUseCase) Execute(ctx context.Context, actorID int64) error {
	if actorID <= 0 {
		return user.ErrUserNotFound
	}

	u, err := uc.userRepo.GetByID(ctx, actorID)
	if err != nil {
		return err
	}

	code, err := token.GenerateVerificationCode()
	if err != nil {
		uc.log.WithError(err).Error("failed to generate password change code")
		return fmt.Errorf("generate password change code: %w", err)
	}

	codeHash := token.HashVerificationCode(code)
	now := time.Now().UTC()
	expiresAt := now.Add(domainAuth.VerificationCodeTTL)

	err = uc.verificationRepo.SaveAndSendCode(
		ctx,
		u.Email,
		domainAuth.PurposePasswordChange,
		codeHash,
		now,
		expiresAt,
		domainAuth.MaxVerificationAttempts,
		func() error {
			if sendErr := uc.emailSender.SendPasswordChangeCode(ctx, u.Email, code); sendErr != nil {
				return fmt.Errorf("%w: %w", domainAuth.ErrEmailDeliveryFailed, sendErr)
			}
			return nil
		},
	)
	if err != nil {
		if errors.Is(err, domainAuth.ErrVerificationResendTooSoon) {
			uc.log.WithError(err).Warn("password change code resend blocked by cooldown")
			return err
		}
		uc.log.WithError(err).Error("failed to save or send password change code")
		return err
	}

	uc.log.WithField("user_id", actorID).Info("password change code sent successfully")
	return nil
}

// ConfirmPasswordChangeInput — входные данные для подтверждения смены пароля.
type ConfirmPasswordChangeInput struct {
	Code               string
	NewPassword        string
	NewPasswordConfirm string
}

// ConfirmPasswordChangeUseCase подтверждает смену пароля по коду из письма;
// репозиторий в одной транзакции гасит код, обновляет пароль и отзывает все сессии.
type ConfirmPasswordChangeUseCase struct {
	verificationRepo domainAuth.EmailVerificationRepository
	log              *logrus.Entry
}

// NewConfirmPasswordChangeUseCase собирает зависимости сценария.
func NewConfirmPasswordChangeUseCase(
	verificationRepo domainAuth.EmailVerificationRepository,
	log *logrus.Logger,
) *ConfirmPasswordChangeUseCase {
	return &ConfirmPasswordChangeUseCase{
		verificationRepo: verificationRepo,
		log:              log.WithField("usecase", "account.confirm_password_change"),
	}
}

// Execute проверяет новый пароль и код, после чего репозиторий атомарно меняет пароль
// и отзывает все refresh-токены пользователя (включая текущую сессию).
func (uc *ConfirmPasswordChangeUseCase) Execute(ctx context.Context, actorID int64, input ConfirmPasswordChangeInput) error {
	if actorID <= 0 {
		return user.ErrUserNotFound
	}
	log := uc.log.WithField("user_id", actorID)

	if len(strings.TrimSpace(input.NewPassword)) < minPasswordLength {
		log.Warn("password change rejected: weak password")
		return user.ErrWeakPassword
	}
	if input.NewPassword != input.NewPasswordConfirm {
		log.Warn("password change rejected: confirmation mismatch")
		return domainAuth.ErrPasswordMismatch
	}
	code := strings.TrimSpace(input.Code)
	if !isValidSixDigitCode(code) {
		log.Warn("password change rejected: invalid verification code format")
		return domainAuth.ErrInvalidVerificationCode
	}

	passwordHash, err := hash.HashPassword(input.NewPassword, 0)
	if err != nil {
		log.WithError(err).Error("failed to hash new password")
		return fmt.Errorf("hash new password: %w", err)
	}

	err = uc.verificationRepo.VerifyCodeAndChangePassword(ctx, actorID, token.HashVerificationCode(code), passwordHash, time.Now().UTC())
	if err != nil {
		if errors.Is(err, domainAuth.ErrInvalidVerificationCode) ||
			errors.Is(err, domainAuth.ErrVerificationCodeNotFound) ||
			errors.Is(err, domainAuth.ErrVerificationCodeExpired) ||
			errors.Is(err, domainAuth.ErrVerificationCodeExhausted) {
			log.WithError(err).Warn("password change rejected: email verification failed")
			return err
		}
		log.WithError(err).Error("failed to change password")
		return err
	}

	log.Info("password changed successfully, all sessions revoked")
	return nil
}

// isValidSixDigitCode проверяет формат 6-значного кода (копия приватного хелпера
// usecase/auth: usecase-пакеты не импортируют друг друга).
func isValidSixDigitCode(code string) bool {
	if len(code) != domainAuth.VerificationCodeLength {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}
