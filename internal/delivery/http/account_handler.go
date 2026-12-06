package http

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"bboard/internal/delivery/http/middleware"
	domainAuth "bboard/internal/domain/auth"
	"bboard/internal/domain/user"
	"bboard/internal/usecase/account"

	"github.com/sirupsen/logrus"
)

// maxAvatarRequestBodyBytes = файл 2 МБ + запас на multipart-границы и поля формы.
const maxAvatarRequestBodyBytes = account.MaxAvatarSizeBytes + 64<<10

// AccountHandler обрабатывает HTTP-запросы настроек аккаунта.
// Все эндпоинты работают ТОЛЬКО со своим аккаунтом: actorID берётся из JWT-сессии,
// id из пути или тела запроса не принимается.
type AccountHandler struct {
	updateProfileUC *account.UpdateAccountProfileUseCase
	sendCodeUC      *account.SendPasswordChangeCodeUseCase
	confirmChangeUC *account.ConfirmPasswordChangeUseCase
	uploadAvatarUC  *account.UploadAvatarUseCase
	deleteAvatarUC  *account.DeleteAvatarUseCase
	log             *logrus.Entry
}

// NewAccountHandler создаёт новый экземпляр HTTP-хэндлера настроек аккаунта.
func NewAccountHandler(
	updateProfileUC *account.UpdateAccountProfileUseCase,
	sendCodeUC *account.SendPasswordChangeCodeUseCase,
	confirmChangeUC *account.ConfirmPasswordChangeUseCase,
	uploadAvatarUC *account.UploadAvatarUseCase,
	deleteAvatarUC *account.DeleteAvatarUseCase,
	log *logrus.Logger,
) *AccountHandler {
	return &AccountHandler{
		updateProfileUC: updateProfileUC,
		sendCodeUC:      sendCodeUC,
		confirmChangeUC: confirmChangeUC,
		uploadAvatarUC:  uploadAvatarUC,
		deleteAvatarUC:  deleteAvatarUC,
		log:             log.WithField("handler", "account"),
	}
}

type updateAccountProfileRequest struct {
	Name      string  `json:"name"`
	BirthDate *string `json:"birth_date"` // ISO (ГГГГ-ММ-ДД); null/absent — не менять
}

type confirmPasswordChangeRequest struct {
	Code               string `json:"code"`
	NewPassword        string `json:"new_password"`
	NewPasswordConfirm string `json:"new_password_confirm"`
}

// UpdateProfile обрабатывает PUT /api/v1/account/profile.
func (h *AccountHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req updateAccountProfileRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode account profile request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	var birthDate *time.Time
	if req.BirthDate != nil && strings.TrimSpace(*req.BirthDate) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(*req.BirthDate))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: user.ErrInvalidBirthDate.Error()})
			return
		}
		birthDate = &parsed
	}

	u, err := h.updateProfileUC.Execute(r.Context(), actorID, account.UpdateAccountProfileInput{
		Name:      req.Name,
		BirthDate: birthDate,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, mapUserToResponse(u))
}

// SendPasswordChangeCode обрабатывает POST /api/v1/account/password/send-code.
// Email берётся из сессии, тело запроса не содержит параметров.
func (h *AccountHandler) SendPasswordChangeCode(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	if err := h.sendCodeUC.Execute(r.Context(), actorID); err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "sent",
		"cooldown_seconds":   int(domainAuth.VerificationResendWindow.Seconds()),
		"expires_in_seconds": int(domainAuth.VerificationCodeTTL.Seconds()),
	})
}

// ConfirmPasswordChange обрабатывает POST /api/v1/account/password/confirm.
// После смены пароля все сессии пользователя отзываются, включая текущую.
func (h *AccountHandler) ConfirmPasswordChange(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req confirmPasswordChangeRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode password change request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	err := h.confirmChangeUC.Execute(r.Context(), actorID, account.ConfirmPasswordChangeInput{
		Code:               req.Code,
		NewPassword:        req.NewPassword,
		NewPasswordConfirm: req.NewPasswordConfirm,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// UploadAvatar обрабатывает POST /api/v1/account/avatar (multipart, поле avatar).
func (h *AccountHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	// 2 МБ на файл + запас на multipart-обрамление
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarRequestBodyBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{Error: user.ErrAvatarTooLarge.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid multipart form"})
		return
	}

	file, _, err := r.FormFile("avatar")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "avatar file is required"})
		return
	}
	defer file.Close()

	// Читаем с запасом +1 байт: превышение лимита отсекает юзкейс
	data, err := io.ReadAll(io.LimitReader(file, account.MaxAvatarSizeBytes+1))
	if err != nil {
		h.log.WithError(err).Warn("failed to read avatar file")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "failed to read avatar file"})
		return
	}

	avatarPath, err := h.uploadAvatarUC.Execute(r.Context(), actorID, data)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"avatar_url": avatarPublicURL(avatarPath)})
}

// DeleteAvatar обрабатывает DELETE /api/v1/account/avatar.
func (h *AccountHandler) DeleteAvatar(w http.ResponseWriter, r *http.Request) {
	actorID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	if err := h.deleteAvatarUC.Execute(r.Context(), actorID); err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *AccountHandler) handleDomainError(w http.ResponseWriter, err error) {
	var cooldownErr *domainAuth.ResendCooldownError
	if errors.As(err, &cooldownErr) {
		retry := cooldownErr.RetryAfterSeconds
		writeJSON(w, http.StatusTooManyRequests, errorResponse{
			Error:             cooldownErr.Error(),
			RetryAfterSeconds: &retry,
		})
		return
	}

	switch {
	case errors.Is(err, user.ErrBirthDateRequired):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error(), Code: "birth_date_required"})

	case errors.Is(err, user.ErrAvatarTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{Error: err.Error()})

	case errors.Is(err, user.ErrEmptyName),
		errors.Is(err, user.ErrNameTooLong),
		errors.Is(err, user.ErrInvalidBirthDate),
		errors.Is(err, user.ErrWeakPassword),
		errors.Is(err, user.ErrEmptyAvatarFile),
		errors.Is(err, user.ErrInvalidAvatarFormat),
		errors.Is(err, domainAuth.ErrPasswordMismatch),
		errors.Is(err, domainAuth.ErrInvalidVerificationCode),
		errors.Is(err, domainAuth.ErrVerificationCodeNotFound),
		errors.Is(err, domainAuth.ErrVerificationCodeExpired):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})

	case errors.Is(err, domainAuth.ErrVerificationCodeExhausted),
		errors.Is(err, domainAuth.ErrVerificationResendTooSoon):
		writeJSON(w, http.StatusTooManyRequests, errorResponse{Error: err.Error()})

	case errors.Is(err, domainAuth.ErrEmailDeliveryFailed):
		h.log.WithError(err).Error("email delivery failed")
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: domainAuth.ErrEmailDeliveryFailed.Error()})

	case errors.Is(err, user.ErrUserNotFound):
		// Сессия указывает на удалённого пользователя — сессия невалидна
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})

	default:
		h.log.WithError(err).Error("unexpected internal error in account handler")
		writeJSON(w, http.StatusInternalServerError, errorResponse{
			Error: "internal server error",
		})
	}
}
