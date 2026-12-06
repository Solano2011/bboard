package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"bboard/internal/delivery/http/middleware"
	domainAuth "bboard/internal/domain/auth"
	"bboard/internal/domain/user"
	"bboard/internal/usecase/auth"

	"github.com/sirupsen/logrus"
)

const (
	refreshTokenCookieName = "refresh_token"
	refreshTokenCookiePath = "/api/v1/auth"
)

// AuthHandler обрабатывает HTTP-запросы, связанные с аутентификацией и регистрацией.
type AuthHandler struct {
	sendCodeUC              *auth.SendRegisterCodeUseCase
	registerUC              *auth.RegisterUseCase
	sendPasswordResetCodeUC *auth.SendPasswordResetCodeUseCase
	confirmPasswordResetUC  *auth.ConfirmPasswordResetUseCase
	loginUC                 *auth.LoginUseCase
	refreshUC               *auth.RefreshUseCase
	logoutUC                *auth.LogoutUseCase
	userRepo                user.Repository
	refreshTTL              time.Duration
	isProd                  bool
	log                     *logrus.Entry
}

// NewAuthHandler создаёт новый экземпляр HTTP-хэндлера авторизации.
func NewAuthHandler(
	sendCodeUC *auth.SendRegisterCodeUseCase,
	registerUC *auth.RegisterUseCase,
	sendPasswordResetCodeUC *auth.SendPasswordResetCodeUseCase,
	confirmPasswordResetUC *auth.ConfirmPasswordResetUseCase,
	loginUC *auth.LoginUseCase,
	refreshUC *auth.RefreshUseCase,
	logoutUC *auth.LogoutUseCase,
	userRepo user.Repository,
	refreshTTL time.Duration,
	isProd bool,
	log *logrus.Logger,
) *AuthHandler {
	return &AuthHandler{
		sendCodeUC:              sendCodeUC,
		registerUC:              registerUC,
		sendPasswordResetCodeUC: sendPasswordResetCodeUC,
		confirmPasswordResetUC:  confirmPasswordResetUC,
		loginUC:                 loginUC,
		refreshUC:               refreshUC,
		logoutUC:                logoutUC,
		userRepo:                userRepo,
		refreshTTL:              refreshTTL,
		isProd:                  isProd,
		log:                     log.WithField("handler", "auth"),
	}
}

type sendEmailCodeRequest struct {
	Email string `json:"email"`
}

type confirmPasswordResetRequest struct {
	Email              string `json:"email"`
	Code               string `json:"code"`
	NewPassword        string `json:"new_password"`
	NewPasswordConfirm string `json:"new_password_confirm"`
}

type registerRequest struct {
	Name            string `json:"name"`
	Email           string `json:"email"`
	Phone           string `json:"phone"`
	BirthDate       string `json:"birth_date"`
	Password        string `json:"password"`
	PasswordConfirm string `json:"password_confirm"`
	Code            string `json:"code"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	Phone           string     `json:"phone,omitempty"`
	Role            user.Role  `json:"role"`
	BirthDate       *string    `json:"birth_date"` // ISO (ГГГГ-ММ-ДД) или null
	Age             *int       `json:"age"`        // полных лет или null
	AvatarURL       string     `json:"avatar_url"` // '' или /uploads/<storage_key>
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

type authResponse struct {
	AccessToken string       `json:"access_token"`
	User        userResponse `json:"user"`
}

type errorResponse struct {
	Error             string `json:"error"`
	Code              string `json:"code,omitempty"` // машиночитаемый код (напр. birth_date_required)
	RetryAfterSeconds *int   `json:"retry_after_seconds,omitempty"`
}

// SendRegisterCode обрабатывает POST /api/v1/auth/register/send-code.
func (h *AuthHandler) SendRegisterCode(w http.ResponseWriter, r *http.Request) {
	var req sendEmailCodeRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode send-code request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	if err := h.sendCodeUC.Execute(r.Context(), auth.SendRegisterCodeInput{Email: req.Email}); err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "sent",
		"cooldown_seconds":   int(domainAuth.VerificationResendWindow.Seconds()),
		"expires_in_seconds": int(domainAuth.VerificationCodeTTL.Seconds()),
	})
}

// SendPasswordResetCode обрабатывает POST /api/v1/auth/password-reset/send-code.
func (h *AuthHandler) SendPasswordResetCode(w http.ResponseWriter, r *http.Request) {
	var req sendEmailCodeRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode password-reset send-code request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	if err := h.sendPasswordResetCodeUC.Execute(r.Context(), auth.SendPasswordResetCodeInput{Email: req.Email}); err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "sent",
		"cooldown_seconds":   int(domainAuth.VerificationResendWindow.Seconds()),
		"expires_in_seconds": int(domainAuth.VerificationCodeTTL.Seconds()),
	})
}

// ConfirmPasswordReset обрабатывает POST /api/v1/auth/password-reset/confirm.
func (h *AuthHandler) ConfirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req confirmPasswordResetRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode password-reset confirm request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	err := h.confirmPasswordResetUC.Execute(r.Context(), auth.ConfirmPasswordResetInput{
		Email:              req.Email,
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

// Register обрабатывает POST /api/v1/auth/register.
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode register request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	out, err := h.registerUC.Execute(r.Context(), auth.RegisterInput{
		Name:            req.Name,
		Email:           req.Email,
		Phone:           req.Phone,
		BirthDate:       req.BirthDate,
		Password:        req.Password,
		PasswordConfirm: req.PasswordConfirm,
		Code:            req.Code,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	h.setRefreshCookie(w, out.RefreshToken)
	writeJSON(w, http.StatusCreated, authResponse{
		AccessToken: out.AccessToken,
		User:        mapUserToResponse(out.User),
	})
}

// Login обрабатывает POST /api/v1/auth/login.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		h.log.WithError(err).Warn("failed to decode login request body")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON payload"})
		return
	}

	out, err := h.loginUC.Execute(r.Context(), auth.LoginInput{
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	h.setRefreshCookie(w, out.RefreshToken)
	writeJSON(w, http.StatusOK, authResponse{
		AccessToken: out.AccessToken,
		User:        mapUserToResponse(out.User),
	})
}

// Refresh обрабатывает POST /api/v1/auth/refresh.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(refreshTokenCookieName)
	if err != nil || cookie.Value == "" {
		h.clearRefreshCookie(w)
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "missing refresh token"})
		return
	}

	out, err := h.refreshUC.Execute(r.Context(), cookie.Value)
	if err != nil {
		h.clearRefreshCookie(w)
		h.handleDomainError(w, err)
		return
	}

	h.setRefreshCookie(w, out.RefreshToken)
	writeJSON(w, http.StatusOK, authResponse{
		AccessToken: out.AccessToken,
		User:        mapUserToResponse(out.User),
	})
}

// Logout обрабатывает POST /api/v1/auth/logout.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(refreshTokenCookieName); err == nil && cookie.Value != "" {
		if err := h.logoutUC.Execute(r.Context(), cookie.Value); err != nil {
			h.log.WithError(err).Error("failed to revoke refresh token on logout")
		}
	}

	h.clearRefreshCookie(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Me обрабатывает GET /api/v1/auth/me и возвращает актуальные данные пользователя из БД.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	u, err := h.userRepo.GetByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "user not found"})
			return
		}
		h.log.WithError(err).Error("failed to load current user in /auth/me")
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
		return
	}

	writeJSON(w, http.StatusOK, mapUserToResponse(u))
}

func (h *AuthHandler) setRefreshCookie(w http.ResponseWriter, rawToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshTokenCookieName,
		Value:    rawToken,
		Path:     refreshTokenCookiePath,
		MaxAge:   int(h.refreshTTL.Seconds()),
		HttpOnly: true,
		Secure:   h.isProd,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *AuthHandler) clearRefreshCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshTokenCookieName,
		Value:    "",
		Path:     refreshTokenCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.isProd,
		SameSite: http.SameSiteLaxMode,
	})
}

func mapUserToResponse(u *user.User) userResponse {
	role := u.Role
	if role == "" {
		role = user.RoleUser
	}
	var birthDate *string
	var age *int
	if u.BirthDate != nil {
		iso := u.BirthDate.Format("2006-01-02")
		birthDate = &iso
		computed := user.ComputeAge(*u.BirthDate, time.Now().UTC())
		age = &computed
	}
	return userResponse{
		ID:              u.ID,
		Name:            u.Name,
		Email:           u.Email,
		Phone:           u.Phone,
		Role:            role,
		BirthDate:       birthDate,
		Age:             age,
		AvatarURL:       avatarPublicURL(u.AvatarPath),
		EmailVerifiedAt: u.EmailVerifiedAt,
		CreatedAt:       u.CreatedAt,
	}
}

// avatarPublicURL строит публичный URL из storage-ключа (” — аватара нет).
func avatarPublicURL(avatarPath string) string {
	if avatarPath == "" {
		return ""
	}
	return "/uploads/" + avatarPath
}

func (h *AuthHandler) handleDomainError(w http.ResponseWriter, err error) {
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

	case errors.Is(err, user.ErrEmptyName),
		errors.Is(err, user.ErrNameTooLong),
		errors.Is(err, user.ErrInvalidBirthDate),
		errors.Is(err, user.ErrEmptyEmail),
		errors.Is(err, user.ErrInvalidEmail),
		errors.Is(err, user.ErrWeakPassword),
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

	case errors.Is(err, user.ErrUserAlreadyExist):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})

	case errors.Is(err, user.ErrUserNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})

	case errors.Is(err, user.ErrInvalidCreds),
		errors.Is(err, domainAuth.ErrInvalidRefreshToken),
		errors.Is(err, domainAuth.ErrRefreshTokenExpired),
		errors.Is(err, domainAuth.ErrRefreshTokenRevoked):
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: err.Error()})

	default:
		h.log.WithError(err).Error("unexpected internal error in auth handler")
		writeJSON(w, http.StatusInternalServerError, errorResponse{
			Error: "internal server error",
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
