package review

import (
	"context"
	"fmt"

	"bboard/internal/domain/review"

	"github.com/sirupsen/logrus"
)

// CustomerReviewsOutput — публичный список отзывов о заказчике со сводкой рейтинга.
type CustomerReviewsOutput struct {
	Summary *review.CustomerSummary
	Items   []*review.CustomerReview
	Total   int
}

type ListCustomerReviewsInput struct {
	CustomerUserID int64
	Limit          int
	Offset         int
}

type ListCustomerReviewsUseCase struct {
	reviewRepo review.Repository
	log        *logrus.Entry
}

func NewListCustomerReviewsUseCase(reviewRepo review.Repository, log *logrus.Logger) *ListCustomerReviewsUseCase {
	return &ListCustomerReviewsUseCase{
		reviewRepo: reviewRepo,
		log:        log.WithField("usecase", "review.list_customer"),
	}
}

// Execute возвращает сводку заказчика и отзывы о нём (новые сверху).
func (uc *ListCustomerReviewsUseCase) Execute(ctx context.Context, input ListCustomerReviewsInput) (*CustomerReviewsOutput, error) {
	if input.CustomerUserID <= 0 {
		return nil, review.ErrInvalidCustomerID
	}
	if input.Limit <= 0 || input.Limit > 500 {
		input.Limit = 500
	}
	if input.Offset < 0 {
		input.Offset = 0
	}

	summary, err := uc.reviewRepo.GetCustomerSummary(ctx, input.CustomerUserID)
	if err != nil {
		return nil, err
	}

	items, total, err := uc.reviewRepo.ListByCustomerUserID(ctx, input.CustomerUserID, input.Limit, input.Offset)
	if err != nil {
		uc.log.WithError(err).Error("failed to list customer reviews")
		return nil, fmt.Errorf("list customer reviews: %w", err)
	}

	return &CustomerReviewsOutput{Summary: summary, Items: items, Total: total}, nil
}
