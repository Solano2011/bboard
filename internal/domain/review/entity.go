package review

import (
	"strings"
	"time"
)

// MaxReviewCommentLength ограничивает длину комментария отзывов (и о мастере, и о заказчике).
const MaxReviewCommentLength = 2000

// Review представляет отзыв заказчика о работе мастера по завершённому заказу.
type Review struct {
	ID               int64
	TaskID           int64
	MasterProfileID  int64
	AuthorUserID     int64
	AuthorName       string // Имя автора из users (заполняется при чтении)
	AuthorAvatarPath string // Storage-ключ аватара автора из users (заполняется при чтении)
	TaskTitle        string // Название заказа из tasks (заполняется при чтении)
	TaskCategory     string // Категория заказа из tasks (заполняется при чтении)
	Rating           int
	Comment          string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// NewReview создаёт и валидирует новый отзыв.
func NewReview(taskID, masterProfileID, authorUserID int64, rating int, comment string) (*Review, error) {
	if taskID <= 0 {
		return nil, ErrInvalidTaskID
	}
	if masterProfileID <= 0 {
		return nil, ErrInvalidMasterID
	}
	if authorUserID <= 0 {
		return nil, ErrInvalidAuthorID
	}
	if rating < 1 || rating > 5 {
		return nil, ErrInvalidRating
	}

	comment = strings.TrimSpace(comment)
	if len([]rune(comment)) > MaxReviewCommentLength {
		return nil, ErrCommentTooLong
	}

	now := time.Now().UTC()
	return &Review{
		TaskID:          taskID,
		MasterProfileID: masterProfileID,
		AuthorUserID:    authorUserID,
		Rating:          rating,
		Comment:         comment,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, nil
}

// Update обновляет оценку и текст отзыва с проверкой прав автора.
func (r *Review) Update(actorUserID int64, rating int, comment string) error {
	if r.AuthorUserID != actorUserID {
		return ErrForbiddenReview
	}
	if rating < 1 || rating > 5 {
		return ErrInvalidRating
	}

	comment = strings.TrimSpace(comment)
	if len([]rune(comment)) > MaxReviewCommentLength {
		return ErrCommentTooLong
	}

	r.Rating = rating
	r.Comment = comment
	r.UpdatedAt = time.Now().UTC()
	return nil
}

// CustomerReview представляет публичный отзыв исполнителя о заказчике по завершённому заказу.
type CustomerReview struct {
	ID               int64
	TaskID           int64
	AuthorUserID     int64  // исполнитель
	CustomerUserID   int64  // заказчик (tasks.author_id)
	AuthorName       string // имя исполнителя из users.name (заполняется при чтении)
	AuthorAvatarPath string // storage-ключ аватара автора из users (заполняется при чтении)
	AuthorProfileID  *int64 // master_profiles.id автора (заполняется при чтении; nil, если анкеты нет)
	TaskTitle        string // Название заказа из tasks (заполняется при чтении)
	TaskCategory     string // Категория заказа из tasks (заполняется при чтении)
	Rating           int
	Comment          string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// CustomerSummary — сводка публичного рейтинга заказчика (агрегаты из users).
// Name — регистрационное имя заказчика: для получателей отзывов оно публично
// по тем же правилам, что и author_name отзывов об исполнителях в открытом
// профиле мастера. Имя АВТОРА отзыва (исполнителя) в users.name не публикуется.
type CustomerSummary struct {
	UserID       int64
	Name         string
	AvatarPath   string // storage-ключ аватара заказчика из users (заполняется при чтении)
	RatingAvg    float64
	ReviewsCount int
}

// NewCustomerReview создаёт и валидирует новый отзыв о заказчике.
func NewCustomerReview(taskID, authorUserID, customerUserID int64, rating int, comment string) (*CustomerReview, error) {
	if taskID <= 0 {
		return nil, ErrInvalidTaskID
	}
	if authorUserID <= 0 {
		return nil, ErrInvalidAuthorID
	}
	if customerUserID <= 0 {
		return nil, ErrInvalidCustomerID
	}
	if authorUserID == customerUserID {
		return nil, ErrSelfCustomerReviewNotAllowed
	}
	if rating < 1 || rating > 5 {
		return nil, ErrInvalidRating
	}

	comment = strings.TrimSpace(comment)
	if len([]rune(comment)) > MaxReviewCommentLength {
		return nil, ErrCommentTooLong
	}

	now := time.Now().UTC()
	return &CustomerReview{
		TaskID:         taskID,
		AuthorUserID:   authorUserID,
		CustomerUserID: customerUserID,
		Rating:         rating,
		Comment:        comment,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, nil
}

// Update обновляет оценку и текст отзыва о заказчике с проверкой прав автора.
func (r *CustomerReview) Update(actorUserID int64, rating int, comment string) error {
	if r.AuthorUserID != actorUserID {
		return ErrForbiddenReview
	}
	if rating < 1 || rating > 5 {
		return ErrInvalidRating
	}

	comment = strings.TrimSpace(comment)
	if len([]rune(comment)) > MaxReviewCommentLength {
		return ErrCommentTooLong
	}

	r.Rating = rating
	r.Comment = comment
	r.UpdatedAt = time.Now().UTC()
	return nil
}
