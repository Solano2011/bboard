package review

import "context"

// Repository определяет контракты хранения отзывов и пересчёта рейтингов
// мастеров и заказчиков. Пересчёт агрегатов выполняется внутри реализации
// в тех же транзакциях, что и изменения отзывов.
type Repository interface {
	// Отзывы заказчиков об исполнителях (master_reviews)
	Create(ctx context.Context, r *Review) error
	GetByID(ctx context.Context, id int64) (*Review, error)
	GetByTaskID(ctx context.Context, taskID int64) (*Review, error)
	GetByTaskIDs(ctx context.Context, taskIDs []int64) (map[int64]*Review, error)
	ListByMasterProfileID(ctx context.Context, masterProfileID int64, limit, offset int) ([]*Review, error)
	Update(ctx context.Context, r *Review) error
	Delete(ctx context.Context, id int64) error

	// Отзывы исполнителей о заказчиках (customer_reviews)
	CreateCustomerReview(ctx context.Context, r *CustomerReview) error
	GetCustomerReviewByID(ctx context.Context, id int64) (*CustomerReview, error)
	GetCustomerReviewByTaskID(ctx context.Context, taskID int64) (*CustomerReview, error)
	GetCustomerReviewsByTaskIDs(ctx context.Context, taskIDs []int64, authorUserID int64) (map[int64]*CustomerReview, error)
	ListByCustomerUserID(ctx context.Context, customerUserID int64, limit, offset int) ([]*CustomerReview, int, error)
	UpdateCustomerReview(ctx context.Context, r *CustomerReview) error
	DeleteCustomerReview(ctx context.Context, id int64) error
	GetCustomerSummary(ctx context.Context, customerUserID int64) (*CustomerSummary, error)
}
