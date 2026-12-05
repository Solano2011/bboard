package review

import (
	"context"
	"fmt"

	"bboard/internal/domain/review"

	"github.com/sirupsen/logrus"
)

type UpdateCustomerReviewInput struct {
	ReviewID    int64
	ActorUserID int64
	Rating      int
	Comment     string
}

type UpdateCustomerReviewUseCase struct {
	reviewRepo review.Repository
	log        *logrus.Entry
}

func NewUpdateCustomerReviewUseCase(reviewRepo review.Repository, log *logrus.Logger) *UpdateCustomerReviewUseCase {
	return &UpdateCustomerReviewUseCase{
		reviewRepo: reviewRepo,
		log:        log.WithField("usecase", "review.update_customer"),
	}
}

func (uc *UpdateCustomerReviewUseCase) Execute(ctx context.Context, input UpdateCustomerReviewInput) (*review.CustomerReview, error) {
	if input.ReviewID <= 0 {
		return nil, review.ErrCustomerReviewNotFound
	}

	rev, err := uc.reviewRepo.GetCustomerReviewByID(ctx, input.ReviewID)
	if err != nil {
		return nil, err
	}

	if err := rev.Update(input.ActorUserID, input.Rating, input.Comment); err != nil {
		return nil, err
	}

	if err := uc.reviewRepo.UpdateCustomerReview(ctx, rev); err != nil {
		return nil, err
	}

	updated, err := uc.reviewRepo.GetCustomerReviewByID(ctx, rev.ID)
	if err != nil {
		return nil, fmt.Errorf("reload updated customer review: %w", err)
	}

	uc.log.WithField("customer_review_id", updated.ID).Info("customer review updated")
	return updated, nil
}
