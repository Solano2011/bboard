package master

import (
	"context"
	"fmt"

	"bboard/internal/domain/master"
	"bboard/internal/domain/review"

	"github.com/sirupsen/logrus"
)

// ListMyReviewsUseCase загружает список отзывов по профилю текущего мастера.
type ListMyReviewsUseCase struct {
	masterRepo master.Repository
	reviewRepo review.Repository
	log        *logrus.Entry
}

// NewListMyReviewsUseCase создаёт экземпляр ListMyReviewsUseCase.
func NewListMyReviewsUseCase(
	masterRepo master.Repository,
	reviewRepo review.Repository,
	log *logrus.Logger,
) *ListMyReviewsUseCase {
	return &ListMyReviewsUseCase{
		masterRepo: masterRepo,
		reviewRepo: reviewRepo,
		log:        log.WithField("usecase", "master.list_my_reviews"),
	}
}

// Execute проверяет наличие профиля мастера и возвращает отзывы на него от новых к старым.
func (uc *ListMyReviewsUseCase) Execute(ctx context.Context, userID int64, limit, offset int) ([]*review.Review, error) {
	if userID <= 0 {
		return nil, master.ErrInvalidUserID
	}

	profile, err := uc.masterRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	reviews, err := uc.reviewRepo.ListByMasterProfileID(ctx, profile.ID, limit, offset)
	if err != nil {
		uc.log.WithError(err).WithFields(logrus.Fields{
			"user_id":           userID,
			"master_profile_id": profile.ID,
		}).Error("failed to list reviews for current master")
		return nil, fmt.Errorf("list my reviews: %w", err)
	}

	return reviews, nil
}
