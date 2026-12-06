package account

import (
	"context"
	"time"

	"bboard/internal/domain/user"

	"github.com/sirupsen/logrus"
)

// UpdateAccountProfileInput — входные данные для обновления профиля аккаунта.
type UpdateAccountProfileInput struct {
	Name      string
	BirthDate *time.Time // nil — не менять (используется текущее значение)
}

// UpdateAccountProfileUseCase обновляет имя и дату рождения своего аккаунта.
type UpdateAccountProfileUseCase struct {
	userRepo user.Repository
	log      *logrus.Entry
}

// NewUpdateAccountProfileUseCase собирает зависимости сценария.
func NewUpdateAccountProfileUseCase(userRepo user.Repository, log *logrus.Logger) *UpdateAccountProfileUseCase {
	return &UpdateAccountProfileUseCase{
		userRepo: userRepo,
		log:      log.WithField("usecase", "account.update_profile"),
	}
}

// Execute обновляет профиль только своего аккаунта (actorID берётся из сессии).
func (uc *UpdateAccountProfileUseCase) Execute(ctx context.Context, actorID int64, input UpdateAccountProfileInput) (*user.User, error) {
	if actorID <= 0 {
		return nil, user.ErrUserNotFound
	}

	u, err := uc.userRepo.GetByID(ctx, actorID)
	if err != nil {
		return nil, err
	}

	if err := u.UpdateProfile(input.Name, u.Phone); err != nil {
		uc.log.WithError(err).Warn("update account profile rejected: validation failed")
		return nil, err
	}

	// birth_date в запросе опциональна: nil — оставить как есть,
	// но аккаунт без даты рождения сохранить нельзя (возраст обязателен)
	if input.BirthDate != nil {
		if err := u.UpdateBirthDate(*input.BirthDate); err != nil {
			uc.log.WithError(err).Warn("update account profile rejected: birth date validation failed")
			return nil, err
		}
	} else if u.BirthDate == nil {
		return nil, user.ErrBirthDateRequired
	}

	// Сохраняем узким UPDATE (только name/phone/birth_date), чтобы не перезаписать
	// password_hash из устаревшей сущности при параллельной смене пароля
	if err := uc.userRepo.UpdateProfile(ctx, actorID, u.Name, u.Phone, u.BirthDate, u.UpdatedAt); err != nil {
		return nil, err
	}

	uc.log.WithField("user_id", actorID).Info("account profile updated")
	return u, nil
}
