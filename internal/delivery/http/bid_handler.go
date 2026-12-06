package http

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"bboard/internal/delivery/http/middleware"
	"bboard/internal/domain/bid"
	"bboard/internal/domain/review"
	"bboard/internal/domain/task"
	"bboard/internal/domain/user"
	bidUC "bboard/internal/usecase/bid"

	"github.com/sirupsen/logrus"
)

type BidHandler struct {
	createUC   *bidUC.CreateBidUseCase
	listUC     *bidUC.ListBidsUseCase
	listMyUC   *bidUC.ListMyBidsUseCase
	taskRepo   task.Repository
	reviewRepo review.Repository
	log        *logrus.Entry
}

func NewBidHandler(
	createUC *bidUC.CreateBidUseCase,
	listUC *bidUC.ListBidsUseCase,
	listMyUC *bidUC.ListMyBidsUseCase,
	taskRepo task.Repository,
	reviewRepo review.Repository,
	log *logrus.Logger,
) *BidHandler {
	return &BidHandler{
		createUC:   createUC,
		listUC:     listUC,
		listMyUC:   listMyUC,
		taskRepo:   taskRepo,
		reviewRepo: reviewRepo,
		log:        log.WithField("handler", "bid"),
	}
}

type createBidRequest struct {
	ProposedPrice *int64 `json:"proposed_price"`
	Comment       string `json:"comment"`
}

type bidResponse struct {
	ID                         int64     `json:"id"`
	TaskID                     int64     `json:"task_id"`
	MasterProfileID            int64     `json:"master_profile_id"`
	ProposedPrice              *int64    `json:"proposed_price,omitempty"`
	Comment                    string    `json:"comment"`
	MasterDisplayName          string    `json:"master_display_name"`
	MasterAvatarURL            string    `json:"master_avatar_url,omitempty"`
	MasterRatingAvg            float64   `json:"master_rating_avg"`
	MasterReviewsCount         int       `json:"master_reviews_count"`
	MasterCompletedOrdersCount int       `json:"master_completed_orders_count"`
	CreatedAt                  time.Time `json:"created_at"`

	// Задача из «Моих откликов» (вложенный taskResponse; в остальных списках nil)
	Task *taskResponse `json:"task,omitempty"`
}

type bidListResponse struct {
	Items []bidResponse `json:"items"`
	Total int           `json:"total"`
}

// Create обрабатывает POST /api/v1/tasks/{id}/bids (отклик мастера на задачу).
func (h *BidHandler) Create(w http.ResponseWriter, r *http.Request) {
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

	var req createBidRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode create response request")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	created, err := h.createUC.Execute(r.Context(), bidUC.CreateBidInput{
		TaskID:        taskID,
		ActorUserID:   actorUserID,
		ProposedPrice: req.ProposedPrice,
		Comment:       req.Comment,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, mapBidToResponse(created))
}

// ListByTask обрабатывает GET /api/v1/tasks/{id}/bids (список откликов для автора задачи или модератора/админа).
func (h *BidHandler) ListByTask(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}
	actorRole, _ := middleware.UserRoleFromContext(r.Context())

	taskID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || taskID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task id in path"})
		return
	}

	bids, err := h.listUC.Execute(r.Context(), bidUC.ListBidsInput{
		TaskID:    taskID,
		ActorID:   actorID,
		ActorRole: actorRole,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	resp := make([]bidResponse, 0, len(bids))
	for _, b := range bids {
		resp = append(resp, mapBidToResponse(b))
	}

	writeJSON(w, http.StatusOK, resp)
}

// ListMine обрабатывает GET /api/v1/bids/mine — отклики текущего исполнителя
// с вложенными задачами.
func (h *BidHandler) ListMine(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}
	actorRole, _ := middleware.UserRoleFromContext(r.Context())

	limit, offset, badRequest := parseListParams(r)
	if badRequest {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid limit/offset query parameter"})
		return
	}

	out, err := h.listMyUC.Execute(r.Context(), bidUC.ListMyBidsInput{ActorUserID: actorID, Limit: limit, Offset: offset})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	// Задачи уже вложены юзкейсом; собираем их срез для батч-маппинга
	tasks := make([]*task.Task, 0, len(out.Items))
	for _, b := range out.Items {
		if b.Task != nil {
			tasks = append(tasks, b.Task)
		}
	}

	completedIDs := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		if t.Status == task.StatusCompleted {
			completedIDs = append(completedIDs, t.ID)
		}
	}

	// my_customer_review = только собственный отзыв исполнителя (authorUserID = actor);
	// my_review здесь не загружается — это отзыв заказчика, а не зрителя.
	customerReviewsByTaskID, err := h.reviewRepo.GetCustomerReviewsByTaskIDs(r.Context(), completedIDs, actorID)
	if err != nil {
		h.log.WithError(err).Warn("failed to batch-load customer reviews")
	}

	// Все задачи в «Моих откликах» уже содержат отклик текущего исполнителя
	myBidTaskIDs := make(map[int64]bool, len(tasks))
	for _, t := range tasks {
		myBidTaskIDs[t.ID] = true
	}

	taskResponses := buildTaskListResponses(r.Context(), h.taskRepo, h.log, tasks,
		actorID, actorRole, out.ProfileID, nil, customerReviewsByTaskID, myBidTaskIDs)

	items := make([]bidResponse, 0, len(out.Items))
	for _, b := range out.Items {
		item := mapBidToResponse(b)
		if b.Task != nil {
			tr := taskResponses[b.Task.ID]
			item.Task = &tr
		}
		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, bidListResponse{Items: items, Total: out.Total})
}

func mapBidToResponse(b *bid.Bid) bidResponse {
	return bidResponse{
		ID:                         b.ID,
		TaskID:                     b.TaskID,
		MasterProfileID:            b.MasterProfileID,
		ProposedPrice:              b.ProposedPrice,
		Comment:                    b.Comment,
		MasterDisplayName:          b.MasterName,
		MasterAvatarURL:            avatarPublicURL(b.MasterAvatarPath),
		MasterRatingAvg:            b.MasterRatingAvg,
		MasterReviewsCount:         b.MasterReviewsCount,
		MasterCompletedOrdersCount: b.MasterCompletedOrdersCount,
		CreatedAt:                  b.CreatedAt,
	}
}

func (h *BidHandler) handleDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, user.ErrBirthDateRequired):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error(), Code: "birth_date_required"})

	case errors.Is(err, bid.ErrInvalidTaskID),
		errors.Is(err, bid.ErrInvalidMasterID),
		errors.Is(err, bid.ErrInvalidActor),
		errors.Is(err, bid.ErrInvalidPrice):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})

	case errors.Is(err, bid.ErrMasterProfileNeeded),
		errors.Is(err, bid.ErrForbiddenView),
		errors.Is(err, bid.ErrSelfBidNotAllowed):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: err.Error()})

	case errors.Is(err, task.ErrTaskNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})

	case errors.Is(err, bid.ErrBidAlreadyExists),
		errors.Is(err, bid.ErrTaskNotOpenForBids):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})

	default:
		h.log.WithError(err).Error("unexpected internal error in bid handler")
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}
}
