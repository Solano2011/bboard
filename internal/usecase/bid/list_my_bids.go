package bid

import (
	"context"
	"errors"
	"fmt"

	"bboard/internal/domain/bid"
	"bboard/internal/domain/master"
	"bboard/internal/domain/task"

	"github.com/sirupsen/logrus"
)

// MyBidsOutput содержит отклики текущего исполнителя с вложенными задачами
// и их общее число до усечения лимитом.
type MyBidsOutput struct {
	Items     []*bid.Bid
	Total     int
	ProfileID int64 // профиль исполнителя (для is_assigned_to_me во вложенных задачах); 0, если профиля нет
}

type ListMyBidsInput struct {
	ActorUserID int64
	Limit       int
	Offset      int
}

type ListMyBidsUseCase struct {
	bidRepo    bid.Repository
	taskRepo   task.Repository
	masterRepo master.Repository
	log        *logrus.Entry
}

func NewListMyBidsUseCase(
	bidRepo bid.Repository,
	taskRepo task.Repository,
	masterRepo master.Repository,
	log *logrus.Logger,
) *ListMyBidsUseCase {
	return &ListMyBidsUseCase{
		bidRepo:    bidRepo,
		taskRepo:   taskRepo,
		masterRepo: masterRepo,
		log:        log.WithField("usecase", "bid.list_my"),
	}
}

func (uc *ListMyBidsUseCase) Execute(ctx context.Context, input ListMyBidsInput) (*MyBidsOutput, error) {
	if input.ActorUserID <= 0 {
		return nil, bid.ErrInvalidActor
	}

	// Отсутствие профиля исполнителя — не ошибка: просто нет откликов
	profile, err := uc.masterRepo.GetProfileByUserID(ctx, input.ActorUserID)
	if err != nil {
		if errors.Is(err, master.ErrProfileNotFound) {
			return &MyBidsOutput{Items: []*bid.Bid{}, Total: 0}, nil
		}
		return nil, fmt.Errorf("get actor master profile: %w", err)
	}

	if input.Limit <= 0 || input.Limit > 500 {
		input.Limit = 500
	}
	if input.Offset < 0 {
		input.Offset = 0
	}

	bids, total, err := uc.bidRepo.ListByMasterProfileID(ctx, profile.ID, input.Limit, input.Offset)
	if err != nil {
		uc.log.WithError(err).Error("failed to list my bids")
		return nil, fmt.Errorf("list my bids: %w", err)
	}

	// Вкладываем задачи в отклики одним батч-запросом
	taskIDs := make([]int64, 0, len(bids))
	for _, b := range bids {
		taskIDs = append(taskIDs, b.TaskID)
	}
	tasksByTaskID, err := uc.taskRepo.GetByTaskIDs(ctx, taskIDs)
	if err != nil {
		return nil, fmt.Errorf("load tasks for bids: %w", err)
	}
	for _, b := range bids {
		if t, ok := tasksByTaskID[b.TaskID]; ok {
			b.Task = t
		}
	}

	return &MyBidsOutput{Items: bids, Total: total, ProfileID: profile.ID}, nil
}
