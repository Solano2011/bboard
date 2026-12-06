package http

import (
	"net/http"
	"strconv"
	"time"

	"bboard/internal/delivery/http/middleware"
	"bboard/internal/domain/review"
	reviewUC "bboard/internal/usecase/review"
)

type customerReviewRequest struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment"`
}

type customerReviewResponse struct {
	ID              int64     `json:"id"`
	TaskID          int64     `json:"task_id"`
	AuthorUserID    int64     `json:"author_user_id"`
	AuthorProfileID *int64    `json:"author_profile_id,omitempty"` // для ссылки «Профиль исполнителя»
	AuthorName      string    `json:"author_name"`                 // имя исполнителя из users.name
	AvatarURL       string    `json:"avatar_url,omitempty"`        // аватар автора из users
	TaskTitle       string    `json:"task_title,omitempty"`
	TaskCategory    string    `json:"task_category,omitempty"`
	Rating          int       `json:"rating"`
	Comment         string    `json:"comment"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type customerSummaryResponse struct {
	ID                   int64   `json:"id"`
	Name                 string  `json:"name"` // имя заказчика из users.name: публично при наличии отзывов
	AvatarURL            string  `json:"avatar_url,omitempty"`
	CustomerRatingAvg    float64 `json:"customer_rating_avg"`
	CustomerReviewsCount int     `json:"customer_reviews_count"`
}

type customerReviewsListResponse struct {
	Customer customerSummaryResponse  `json:"customer"`
	Reviews  []customerReviewResponse `json:"reviews"`
	Total    int                      `json:"total"`
}

func mapCustomerReviewToResponse(rev *review.CustomerReview) customerReviewResponse {
	return customerReviewResponse{
		ID:              rev.ID,
		TaskID:          rev.TaskID,
		AuthorUserID:    rev.AuthorUserID,
		AuthorProfileID: rev.AuthorProfileID,
		AuthorName:      rev.AuthorName,
		AvatarURL:       avatarPublicURL(rev.AuthorAvatarPath),
		TaskTitle:       rev.TaskTitle,
		TaskCategory:    rev.TaskCategory,
		Rating:          rev.Rating,
		Comment:         rev.Comment,
		CreatedAt:       rev.CreatedAt,
		UpdatedAt:       rev.UpdatedAt,
	}
}

func mapCustomerReviewsList(out *reviewUC.CustomerReviewsOutput) customerReviewsListResponse {
	reviews := make([]customerReviewResponse, 0, len(out.Items))
	for _, rev := range out.Items {
		reviews = append(reviews, mapCustomerReviewToResponse(rev))
	}
	return customerReviewsListResponse{
		Customer: customerSummaryResponse{
			ID:                   out.Summary.UserID,
			Name:                 out.Summary.Name,
			AvatarURL:            avatarPublicURL(out.Summary.AvatarPath),
			CustomerRatingAvg:    out.Summary.RatingAvg,
			CustomerReviewsCount: out.Summary.ReviewsCount,
		},
		Reviews: reviews,
		Total:   out.Total,
	}
}

func parseListParams(r *http.Request) (limit, offset int, badRequest bool) {
	q := r.URL.Query()
	// Дефолт 50 (не 500): без query-параметров публичные списки не должны
	// отдавать большие payload; явный limit допускается до 500.
	limit = 50
	if raw := q.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 500 {
			return 0, 0, true
		}
		limit = parsed
	}
	if raw := q.Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			return 0, 0, true
		}
		offset = parsed
	}
	return limit, offset, false
}

// CreateCustomerReview обрабатывает POST /api/v1/tasks/{id}/customer-review.
func (h *ReviewHandler) CreateCustomerReview(w http.ResponseWriter, r *http.Request) {
	actorUserID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	taskID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || taskID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task id in path"})
		return
	}

	var req customerReviewRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	created, err := h.createCustomerUC.Execute(r.Context(), reviewUC.CreateCustomerReviewInput{
		TaskID:      taskID,
		ActorUserID: actorUserID,
		Rating:      req.Rating,
		Comment:     req.Comment,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, mapCustomerReviewToResponse(created))
}

// UpdateCustomerReview обрабатывает PUT /api/v1/customer-reviews/{id}.
func (h *ReviewHandler) UpdateCustomerReview(w http.ResponseWriter, r *http.Request) {
	actorUserID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	reviewID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || reviewID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid customer review id in path"})
		return
	}

	var req customerReviewRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	updated, err := h.updateCustomerUC.Execute(r.Context(), reviewUC.UpdateCustomerReviewInput{
		ReviewID:    reviewID,
		ActorUserID: actorUserID,
		Rating:      req.Rating,
		Comment:     req.Comment,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, mapCustomerReviewToResponse(updated))
}

// DeleteCustomerReview обрабатывает DELETE /api/v1/customer-reviews/{id}.
func (h *ReviewHandler) DeleteCustomerReview(w http.ResponseWriter, r *http.Request) {
	actorUserID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}
	actorRole, _ := middleware.UserRoleFromContext(r.Context())

	reviewID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || reviewID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid customer review id in path"})
		return
	}

	if err := h.deleteCustomerUC.Execute(r.Context(), reviewUC.DeleteCustomerReviewInput{
		ReviewID:    reviewID,
		ActorUserID: actorUserID,
		ActorRole:   actorRole,
	}); err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ListMyCustomerReviews обрабатывает GET /api/v1/customer-profile/me/reviews.
func (h *ReviewHandler) ListMyCustomerReviews(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	limit, offset, badRequest := parseListParams(r)
	if badRequest {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid limit/offset query parameter"})
		return
	}

	out, err := h.listCustomerUC.Execute(r.Context(), reviewUC.ListCustomerReviewsInput{
		CustomerUserID: userID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, mapCustomerReviewsList(out))
}

// ListCustomerReviewsForUser обрабатывает публичный GET /api/v1/users/{userId}/customer-reviews.
func (h *ReviewHandler) ListCustomerReviewsForUser(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.ParseInt(r.PathValue("userId"), 10, 64)
	if err != nil || userID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid user id in path"})
		return
	}

	limit, offset, badRequest := parseListParams(r)
	if badRequest {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid limit/offset query parameter"})
		return
	}

	out, err := h.listCustomerUC.Execute(r.Context(), reviewUC.ListCustomerReviewsInput{
		CustomerUserID: userID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, mapCustomerReviewsList(out))
}
