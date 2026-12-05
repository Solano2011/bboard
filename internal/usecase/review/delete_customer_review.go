package review

import (
	"context"

	"bboard/internal/domain/review"
	"bboard/internal/domain/user"

	"github.com/sirupsen/logrus"
)

type DeleteCustomerReviewInput struct {
	ReviewID    int64
	ActorUserID int64
	ActorRole   user.Role
}

type DeleteCustomerReviewUseCase struct {
	reviewRepo review.Repository
	log        *logrus.Entry
}

func NewDeleteCustomerReviewUseCase(reviewRepo review.Repository, log *logrus.Logger) *DeleteCustomerReviewUseCase {
	return &DeleteCustomerReviewUseCase{
		reviewRepo: reviewRepo,
		log:        log.WithField("usecase", "review.delete_customer"),
	}
}

func (uc *DeleteCustomerReviewUseCase) Execute(ctx context.Context, input DeleteCustomerReviewInput) error {
	if input.ReviewID <= 0 {
		return review.ErrCustomerReviewNotFound
	}

	rev, err := uc.reviewRepo.GetCustomerReviewByID(ctx, input.ReviewID)
	if err != nil {
		return err
	}

	// Удалить отзыв может его автор (исполнитель) или модератор/администратор
	if rev.AuthorUserID != input.ActorUserID && !input.ActorRole.IsModeratorOrAdmin() {
		return review.ErrForbiddenReview
	}

	if err := uc.reviewRepo.DeleteCustomerReview(ctx, rev.ID); err != nil {
		return err
	}

	uc.log.WithFields(logrus.Fields{
		"customer_review_id": rev.ID,
		"actor_id":           input.ActorUserID,
		"actor_role":         input.ActorRole,
	}).Info("customer review deleted")
	return nil
}
