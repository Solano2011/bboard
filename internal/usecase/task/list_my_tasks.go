package task

import (
	"context"
	"fmt"

	"bboard/internal/domain/task"

	"github.com/sirupsen/logrus"
)

// MyTasksOutput содержит заказы текущего автора и их общее число до усечения лимитом.
type MyTasksOutput struct {
	Items []*task.Task
	Total int
}

type ListMyTasksInput struct {
	ActorID int64
	Limit   int
	Offset  int
}

type ListMyTasksUseCase struct {
	taskRepo task.Repository
	log      *logrus.Entry
}

func NewListMyTasksUseCase(taskRepo task.Repository, log *logrus.Logger) *ListMyTasksUseCase {
	return &ListMyTasksUseCase{
		taskRepo: taskRepo,
		log:      log.WithField("usecase", "task.list_my"),
	}
}

func (uc *ListMyTasksUseCase) Execute(ctx context.Context, input ListMyTasksInput) (*MyTasksOutput, error) {
	if input.ActorID <= 0 {
		return nil, task.ErrForbiddenAction
	}
	if input.Limit <= 0 || input.Limit > 500 {
		input.Limit = 500
	}
	if input.Offset < 0 {
		input.Offset = 0
	}

	items, total, err := uc.taskRepo.ListByAuthorID(ctx, input.ActorID, input.Limit, input.Offset)
	if err != nil {
		uc.log.WithError(err).Error("failed to list my tasks")
		return nil, fmt.Errorf("list my tasks: %w", err)
	}
	return &MyTasksOutput{Items: items, Total: total}, nil
}
