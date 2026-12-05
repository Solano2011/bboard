package review

import (
	"context"
	"errors"
	"fmt"

	"bboard/internal/domain/master"
	"bboard/internal/domain/review"
	"bboard/internal/domain/task"

	"github.com/sirupsen/logrus"
)

type CreateCustomerReviewInput struct {
	TaskID      int64
	ActorUserID int64
	Rating      int
	Comment     string
}

type CreateCustomerReviewUseCase struct {
	reviewRepo review.Repository
	taskRepo   task.Repository
	masterRepo master.Repository
	log        *logrus.Entry
}

func NewCreateCustomerReviewUseCase(
	reviewRepo review.Repository,
	taskRepo task.Repository,
	masterRepo master.Repository,
	log *logrus.Logger,
) *CreateCustomerReviewUseCase {
	return &CreateCustomerReviewUseCase{
		reviewRepo: reviewRepo,
		taskRepo:   taskRepo,
		masterRepo: masterRepo,
		log:        log.WithField("usecase", "review.create_customer"),
	}
}

func (uc *CreateCustomerReviewUseCase) Execute(ctx context.Context, input CreateCustomerReviewInput) (*review.CustomerReview, error) {
	t, err := uc.taskRepo.GetByID(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}

	if t.Status != task.StatusCompleted || t.AssignedMasterID == nil {
		return nil, review.ErrTaskNotCompleted
	}

	// Оставить отзыв о заказчике может только исполнитель, назначенный на заказ.
	// Актёр сверяется с владельцем профиля (users.id), а не с id профиля.
	profile, err := uc.masterRepo.GetProfileByID(ctx, *t.AssignedMasterID)
	if err != nil {
		if errors.Is(err, master.ErrProfileNotFound) {
			return nil, review.ErrForbiddenReview
		}
		return nil, fmt.Errorf("verify assigned master profile: %w", err)
	}
	if profile.UserID != input.ActorUserID {
		return nil, review.ErrForbiddenReview
	}

	rev, err := review.NewCustomerReview(t.ID, input.ActorUserID, t.AuthorID, input.Rating, input.Comment)
	if err != nil {
		return nil, err
	}

	// Финальные инварианты дополнительно проверяет SQL репозитория (INSERT ... SELECT)
	if err := uc.reviewRepo.CreateCustomerReview(ctx, rev); err != nil {
		return nil, err
	}

	created, err := uc.reviewRepo.GetCustomerReviewByID(ctx, rev.ID)
	if err != nil {
		return nil, fmt.Errorf("reload created customer review: %w", err)
	}

	uc.log.WithFields(logrus.Fields{
		"customer_review_id": created.ID,
		"task_id":            created.TaskID,
		"customer_user_id":   created.CustomerUserID,
	}).Info("customer review created")
	return created, nil
}
