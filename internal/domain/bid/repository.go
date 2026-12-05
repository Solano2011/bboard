package bid

import "context"

type Repository interface {
	Create(ctx context.Context, b *Bid) error
	ListByTaskID(ctx context.Context, taskID int64) ([]*Bid, error)

	// Отклики профиля исполнителя (новые сверху) и их общее число до усечения лимитом.
	ListByMasterProfileID(ctx context.Context, masterProfileID int64, limit, offset int) ([]*Bid, int, error)

	// ID задач из переданного списка, на которые у профиля есть отклик (для флага my_bid).
	GetTaskIDsByMasterProfileID(ctx context.Context, masterProfileID int64, taskIDs []int64) ([]int64, error)
}
