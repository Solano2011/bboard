package postgres

import (
	"context"
	"errors"
	"fmt"

	"bboard/internal/domain/bid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ bid.Repository = (*BidRepo)(nil)

type BidRepo struct {
	pool *pgxpool.Pool
}

func NewBidRepo(pool *pgxpool.Pool) *BidRepo {
	return &BidRepo{pool: pool}
}

func (r *BidRepo) Create(ctx context.Context, b *bid.Bid) error {
	query := `
		INSERT INTO task_responses (task_id, master_profile_id, proposed_price, comment, created_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`
	err := r.pool.QueryRow(
		ctx, query,
		b.TaskID, b.MasterProfileID, b.ProposedPrice, b.Comment, b.CreatedAt,
	).Scan(&b.ID)

	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23505":
				if pgErr.ConstraintName == "uq_task_responses_task_master" {
					return bid.ErrBidAlreadyExists
				}
			case "23503":
				return bid.ErrInvalidTaskID
			case "23514":
				return bid.ErrInvalidPrice
			}
		}
		return fmt.Errorf("insert task response: %w", err)
	}
	return nil
}

func (r *BidRepo) ListByTaskID(ctx context.Context, taskID int64) ([]*bid.Bid, error) {
	query := `
		SELECT tr.id, tr.task_id, tr.master_profile_id, tr.proposed_price, tr.comment, tr.created_at,
		       u.name, u.avatar_path, mp.rating_avg::float8, mp.reviews_count, mp.completed_orders_count
		FROM task_responses tr
		JOIN master_profiles mp ON mp.id = tr.master_profile_id
		JOIN users u ON u.id = mp.user_id
		WHERE tr.task_id = $1
		ORDER BY tr.created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, taskID)
	if err != nil {
		return nil, fmt.Errorf("list task responses: %w", err)
	}
	defer rows.Close()

	var result []*bid.Bid
	for rows.Next() {
		var b bid.Bid
		if err := rows.Scan(
			&b.ID, &b.TaskID, &b.MasterProfileID, &b.ProposedPrice, &b.Comment, &b.CreatedAt,
			&b.MasterName, &b.MasterAvatarPath, &b.MasterRatingAvg, &b.MasterReviewsCount, &b.MasterCompletedOrdersCount,
		); err != nil {
			return nil, fmt.Errorf("scan task response row: %w", err)
		}
		result = append(result, &b)
	}
	return result, rows.Err()
}

// ListByMasterProfileID возвращает отклики профиля исполнителя (новые сверху)
// и их общее число до усечения лимитом.
func (r *BidRepo) ListByMasterProfileID(ctx context.Context, masterProfileID int64, limit, offset int) ([]*bid.Bid, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	query := `
		SELECT tr.id, tr.task_id, tr.master_profile_id, tr.proposed_price, tr.comment, tr.created_at,
		       u.name, u.avatar_path, mp.rating_avg::float8, mp.reviews_count, mp.completed_orders_count,
		       COUNT(*) OVER()::bigint AS total
		FROM task_responses tr
		JOIN master_profiles mp ON mp.id = tr.master_profile_id
		JOIN users u ON u.id = mp.user_id
		WHERE tr.master_profile_id = $1
		ORDER BY tr.created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, query, masterProfileID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list task responses by master profile: %w", err)
	}
	defer rows.Close()

	var result []*bid.Bid
	total := 0
	for rows.Next() {
		var b bid.Bid
		if err := rows.Scan(
			&b.ID, &b.TaskID, &b.MasterProfileID, &b.ProposedPrice, &b.Comment, &b.CreatedAt,
			&b.MasterName, &b.MasterAvatarPath, &b.MasterRatingAvg, &b.MasterReviewsCount, &b.MasterCompletedOrdersCount,
			&total,
		); err != nil {
			return nil, 0, fmt.Errorf("scan task response row: %w", err)
		}
		result = append(result, &b)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate task response rows: %w", err)
	}
	return result, total, nil
}

// GetTaskIDsByMasterProfileID возвращает задачи из переданного списка,
// на которые у профиля исполнителя уже есть отклик.
func (r *BidRepo) GetTaskIDsByMasterProfileID(ctx context.Context, masterProfileID int64, taskIDs []int64) ([]int64, error) {
	if masterProfileID <= 0 || len(taskIDs) == 0 {
		return nil, nil
	}

	query := `
		SELECT task_id
		FROM task_responses
		WHERE master_profile_id = $1 AND task_id = ANY($2)
	`
	rows, err := r.pool.Query(ctx, query, masterProfileID, taskIDs)
	if err != nil {
		return nil, fmt.Errorf("get task ids by master profile: %w", err)
	}
	defer rows.Close()

	var result []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan task id: %w", err)
		}
		result = append(result, id)
	}
	return result, rows.Err()
}
