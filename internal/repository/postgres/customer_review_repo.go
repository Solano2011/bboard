package postgres

import (
	"context"
	"errors"
	"fmt"

	"bboard/internal/domain/review"
	"bboard/internal/domain/task"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// lockUserTx блокирует строку пользователя FOR NO KEY UPDATE. Такой режим не
// конфликтует с FOR KEY SHARE, который ставят FK-проверки при вставке отзывов,
// поэтому единый порядок блокировок users -> master_profiles -> tasks не даёт циклов.
func lockUserTx(ctx context.Context, tx pgx.Tx, userID int64) error {
	var lockedID int64
	if err := tx.QueryRow(
		ctx,
		`SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`,
		userID,
	).Scan(&lockedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return review.ErrCustomerNotFound
		}
		return fmt.Errorf("lock user for customer review: %w", err)
	}
	return nil
}

// recalculateCustomerRatingTx пересчитывает публичный рейтинг заказчика в users
// в той же транзакции, что и изменение отзыва.
func recalculateCustomerRatingTx(ctx context.Context, tx pgx.Tx, customerUserID int64) error {
	query := `
		UPDATE users
		SET customer_rating_avg = COALESCE((
				SELECT ROUND(AVG(rating)::numeric, 2)
				FROM customer_reviews
				WHERE customer_user_id = $1
			), 0),
		    customer_reviews_count = (
				SELECT COUNT(*)::int
				FROM customer_reviews
				WHERE customer_user_id = $1
			),
		    updated_at = NOW()
		WHERE id = $1
	`
	cmdTag, err := tx.Exec(ctx, query, customerUserID)
	if err != nil {
		return fmt.Errorf("recalculate customer rating: %w", err)
	}
	if cmdTag.RowsAffected() == 0 {
		return review.ErrCustomerNotFound
	}
	return nil
}

const customerReviewCols = `
	cr.id, cr.task_id, cr.author_user_id, cr.customer_user_id,
	COALESCE(mp.display_name, ''), mp.id,
	t.title, t.category,
	cr.rating, cr.comment, cr.created_at, cr.updated_at
`

// Имя АВТОРА отзыва (исполнителя) берём из display_name его профиля: users.name
// исполнителя — регистрационное имя и наружу не публикуется. Имя получателя отзыва
// (заказчика) в users.name публично по тем же правилам, что и author_name отзывов
// об исполнителях в открытом профиле мастера.
const customerReviewFrom = `
	FROM customer_reviews cr
	JOIN tasks t ON t.id = cr.task_id
	LEFT JOIN master_profiles mp ON mp.user_id = cr.author_user_id
`

// CreateCustomerReview сохраняет отзыв о заказчике и в одной транзакции
// пересчитывает его публичный рейтинг. Бизнес-инварианты (заказ завершён,
// автор — назначенный исполнитель, получатель — автор заказа) проверяет сам SQL:
// INSERT ... SELECT перечитывает задачу и вставляет строку только при выполнении
// условий, поэтому гонка между чтением задачи в юзкейсе и вставкой не создаст
// некорректный отзыв.
func (r *ReviewRepo) CreateCustomerReview(ctx context.Context, rev *review.CustomerReview) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin create customer review tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Блокируем получателя рейтинга до вставки (FOR NO KEY UPDATE — см. lockUserTx).
	if err := lockUserTx(ctx, tx, rev.CustomerUserID); err != nil {
		return err
	}

	query := `
		INSERT INTO customer_reviews (task_id, author_user_id, customer_user_id, rating, comment, created_at, updated_at)
		SELECT t.id, $2, t.author_id, $3, $4, $5, $6
		FROM tasks t
		WHERE t.id = $1
		  AND t.status = 'completed'
		  AND t.assigned_master_id IS NOT NULL
		  AND t.assigned_master_id = (SELECT mp.id FROM master_profiles mp WHERE mp.user_id = $2)
		RETURNING id, customer_user_id
	`
	if err := tx.QueryRow(
		ctx, query,
		rev.TaskID, rev.AuthorUserID, rev.Rating, rev.Comment, rev.CreatedAt, rev.UpdatedAt,
	).Scan(&rev.ID, &rev.CustomerUserID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Условия не выполнены: заказ удалён либо изменились статус/назначение
			// между чтением в юзкейсе и вставкой
			return task.ErrTaskNotFound
		}
		return mapCustomerReviewPgError(err, "insert customer review")
	}

	if err := recalculateCustomerRatingTx(ctx, tx, rev.CustomerUserID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit create customer review tx: %w", err)
	}
	return nil
}

func (r *ReviewRepo) GetCustomerReviewByID(ctx context.Context, id int64) (*review.CustomerReview, error) {
	query := "SELECT " + customerReviewCols + customerReviewFrom + `
		WHERE cr.id = $1
	`
	return r.scanCustomerReview(r.pool.QueryRow(ctx, query, id))
}

func (r *ReviewRepo) GetCustomerReviewByTaskID(ctx context.Context, taskID int64) (*review.CustomerReview, error) {
	query := "SELECT " + customerReviewCols + customerReviewFrom + `
		WHERE cr.task_id = $1
	`
	return r.scanCustomerReview(r.pool.QueryRow(ctx, query, taskID))
}

// GetCustomerReviewsByTaskIDs загружает отзывы о заказчиках по задачам.
// При authorUserID > 0 выбираются только отзывы этого автора («мои отклики»);
// authorUserID <= 0 — без фильтра по автору: отзыв уникален по задаче, поэтому
// в «моих заказах» это единственный отзыв о самом пользователе.
func (r *ReviewRepo) GetCustomerReviewsByTaskIDs(ctx context.Context, taskIDs []int64, authorUserID int64) (map[int64]*review.CustomerReview, error) {
	result := make(map[int64]*review.CustomerReview)
	if len(taskIDs) == 0 {
		return result, nil
	}

	query := "SELECT " + customerReviewCols + customerReviewFrom + `
		WHERE cr.task_id = ANY($1) AND ($2::bigint <= 0 OR cr.author_user_id = $2)
	`
	rows, err := r.pool.Query(ctx, query, taskIDs, authorUserID)
	if err != nil {
		return nil, fmt.Errorf("get customer reviews by task ids: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		rev, err := r.scanCustomerReview(rows)
		if err != nil {
			return nil, fmt.Errorf("scan customer review row: %w", err)
		}
		result[rev.TaskID] = rev
	}
	return result, rows.Err()
}

// ListByCustomerUserID возвращает отзывы о заказчике (новые сверху) и их общее число.
func (r *ReviewRepo) ListByCustomerUserID(ctx context.Context, customerUserID int64, limit, offset int) ([]*review.CustomerReview, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	query := "SELECT " + customerReviewCols + ", COUNT(*) OVER()::bigint AS total" + customerReviewFrom + `
		WHERE cr.customer_user_id = $1
		ORDER BY cr.created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, query, customerUserID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list customer reviews by customer id: %w", err)
	}
	defer rows.Close()

	var result []*review.CustomerReview
	total := 0
	for rows.Next() {
		rev, rowTotal, scanErr := r.scanCustomerReviewWithTotal(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("scan customer review row: %w", scanErr)
		}
		total = rowTotal
		result = append(result, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate customer review rows: %w", err)
	}
	return result, total, nil
}

// UpdateCustomerReview обновляет отзыв о заказчике и пересчитывает рейтинг заказчика.
func (r *ReviewRepo) UpdateCustomerReview(ctx context.Context, rev *review.CustomerReview) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin update customer review tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := lockUserTx(ctx, tx, rev.CustomerUserID); err != nil {
		return err
	}

	cmdTag, err := tx.Exec(
		ctx,
		`UPDATE customer_reviews SET rating = $1, comment = $2, updated_at = $3 WHERE id = $4`,
		rev.Rating, rev.Comment, rev.UpdatedAt, rev.ID,
	)
	if err != nil {
		return mapCustomerReviewPgError(err, "update customer review")
	}
	if cmdTag.RowsAffected() == 0 {
		return review.ErrCustomerReviewNotFound
	}

	if err := recalculateCustomerRatingTx(ctx, tx, rev.CustomerUserID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit update customer review tx: %w", err)
	}
	return nil
}

// DeleteCustomerReview удаляет отзыв о заказчике и пересчитывает его рейтинг.
func (r *ReviewRepo) DeleteCustomerReview(ctx context.Context, id int64) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete customer review tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var customerUserID int64
	if err := tx.QueryRow(
		ctx,
		`SELECT customer_user_id FROM customer_reviews WHERE id = $1`,
		id,
	).Scan(&customerUserID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return review.ErrCustomerReviewNotFound
		}
		return fmt.Errorf("find customer review for delete: %w", err)
	}

	if err := lockUserTx(ctx, tx, customerUserID); err != nil {
		return err
	}

	cmdTag, err := tx.Exec(ctx, `DELETE FROM customer_reviews WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete customer review: %w", err)
	}
	if cmdTag.RowsAffected() == 0 {
		return review.ErrCustomerReviewNotFound
	}

	if err := recalculateCustomerRatingTx(ctx, tx, customerUserID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete customer review tx: %w", err)
	}
	return nil
}

// GetCustomerSummary возвращает сводку публичного рейтинга заказчика из users.
func (r *ReviewRepo) GetCustomerSummary(ctx context.Context, customerUserID int64) (*review.CustomerSummary, error) {
	query := `
		SELECT id, name, customer_rating_avg::float8, customer_reviews_count
		FROM users
		WHERE id = $1
	`
	var s review.CustomerSummary
	err := r.pool.QueryRow(ctx, query, customerUserID).Scan(&s.UserID, &s.Name, &s.RatingAvg, &s.ReviewsCount)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, review.ErrCustomerNotFound
		}
		return nil, fmt.Errorf("get customer summary: %w", err)
	}
	// users.name публикуем только при наличии отзывов: иначе перебор
	// /users/{id}/customer-reviews раскрывает регистрационные имена всех пользователей.
	// У исполнителей регистрационное имя не публикуется вовсе (только display_name).
	if s.ReviewsCount == 0 {
		s.Name = ""
	}
	return &s, nil
}

func (r *ReviewRepo) scanCustomerReview(row pgx.Row) (*review.CustomerReview, error) {
	var rev review.CustomerReview
	err := row.Scan(
		&rev.ID, &rev.TaskID, &rev.AuthorUserID, &rev.CustomerUserID,
		&rev.AuthorName, &rev.AuthorProfileID,
		&rev.TaskTitle, &rev.TaskCategory,
		&rev.Rating, &rev.Comment, &rev.CreatedAt, &rev.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, review.ErrCustomerReviewNotFound
		}
		return nil, fmt.Errorf("scan customer review: %w", err)
	}
	return &rev, nil
}

func (r *ReviewRepo) scanCustomerReviewWithTotal(row pgx.Row) (*review.CustomerReview, int, error) {
	var rev review.CustomerReview
	var total int
	err := row.Scan(
		&rev.ID, &rev.TaskID, &rev.AuthorUserID, &rev.CustomerUserID,
		&rev.AuthorName, &rev.AuthorProfileID,
		&rev.TaskTitle, &rev.TaskCategory,
		&rev.Rating, &rev.Comment, &rev.CreatedAt, &rev.UpdatedAt,
		&total,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, review.ErrCustomerReviewNotFound
		}
		return nil, 0, fmt.Errorf("scan customer review with total: %w", err)
	}
	return &rev, total, nil
}

func mapCustomerReviewPgError(err error, action string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			if pgErr.ConstraintName == "customer_reviews_task_id_key" {
				return review.ErrCustomerReviewAlreadyExists
			}
		case "23503":
			// Узкая гонка: заказ удалён параллельной транзакцией во время вставки
			// (FK-проверка на tasks); обычный случай отсекается WHERE в INSERT ... SELECT
			return task.ErrTaskNotFound
		case "23514":
			switch pgErr.ConstraintName {
			case "ck_customer_reviews_not_self":
				return review.ErrSelfCustomerReviewNotAllowed
			case "ck_customer_reviews_comment":
				return review.ErrCommentTooLong
			default:
				return review.ErrInvalidRating
			}
		}
	}
	return fmt.Errorf("%s: %w", action, err)
}
