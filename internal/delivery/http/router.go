package http

import (
	"io/fs"
	"net/http"

	"bboard/internal/delivery/http/middleware"
	"bboard/internal/domain/user"

	"github.com/sirupsen/logrus"
)

type noDirListingFS struct {
	fs http.FileSystem
}

func (n noDirListingFS) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}

// NewRouter регистрирует все HTTP-маршруты приложения и оборачивает их в middleware.
func NewRouter(
	authHandler *AuthHandler,
	accountHandler *AccountHandler,
	taskHandler *TaskHandler,
	masterHandler *MasterHandler,
	bidHandler *BidHandler,
	reviewHandler *ReviewHandler,
	adminHandler *AdminHandler,
	tokenParser middleware.TokenParser,
	userProvider middleware.UserProvider,
	uploadDir string,
	log *logrus.Logger,
) http.Handler {
	mux := http.NewServeMux()
	authMW := middleware.Auth(tokenParser, userProvider, log)
	optAuthMW := middleware.OptionalAuth(tokenParser, userProvider, log)
	adminMW := middleware.RequireRole(user.RoleAdmin)

	// Проверка работоспособности сервера (Healthcheck)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Публичные маршруты аутентификации
	mux.HandleFunc("POST /api/v1/auth/register/send-code", authHandler.SendRegisterCode)
	mux.HandleFunc("POST /api/v1/auth/register", authHandler.Register)
	mux.HandleFunc("POST /api/v1/auth/password-reset/send-code", authHandler.SendPasswordResetCode)
	mux.HandleFunc("POST /api/v1/auth/password-reset/confirm", authHandler.ConfirmPasswordReset)
	mux.HandleFunc("POST /api/v1/auth/login", authHandler.Login)
	mux.HandleFunc("POST /api/v1/auth/refresh", authHandler.Refresh)
	mux.HandleFunc("POST /api/v1/auth/logout", authHandler.Logout)

	// Защищённый маршрут текущего пользователя (актуальные данные и роль из БД)
	mux.Handle("GET /api/v1/auth/me", authMW(http.HandlerFunc(authHandler.Me)))

	// Настройки аккаунта (только свой аккаунт — actorID из сессии)
	mux.Handle("PUT /api/v1/account/profile", authMW(http.HandlerFunc(accountHandler.UpdateProfile)))
	mux.Handle("POST /api/v1/account/password/send-code", authMW(http.HandlerFunc(accountHandler.SendPasswordChangeCode)))
	mux.Handle("POST /api/v1/account/password/confirm", authMW(http.HandlerFunc(accountHandler.ConfirmPasswordChange)))
	mux.Handle("POST /api/v1/account/avatar", authMW(http.HandlerFunc(accountHandler.UploadAvatar)))
	mux.Handle("DELETE /api/v1/account/avatar", authMW(http.HandlerFunc(accountHandler.DeleteAvatar)))

	// Объявления заказчиков и фотографии
	mux.Handle("GET /api/v1/tasks", optAuthMW(http.HandlerFunc(taskHandler.List)))
	mux.Handle("POST /api/v1/tasks", authMW(http.HandlerFunc(taskHandler.Create)))
	mux.Handle("PUT /api/v1/tasks/{id}", authMW(http.HandlerFunc(taskHandler.Update)))
	mux.Handle("DELETE /api/v1/tasks/{id}", authMW(http.HandlerFunc(taskHandler.Delete)))
	mux.Handle("POST /api/v1/tasks/{id}/assign", authMW(http.HandlerFunc(taskHandler.AssignMaster)))
	mux.Handle("POST /api/v1/tasks/{id}/mark-completed", authMW(http.HandlerFunc(taskHandler.MarkCompleted)))
	mux.Handle("POST /api/v1/tasks/{id}/complete", authMW(http.HandlerFunc(taskHandler.Complete)))
	mux.Handle("POST /api/v1/tasks/{id}/cancel", authMW(http.HandlerFunc(taskHandler.Cancel)))
	mux.Handle("POST /api/v1/tasks/{id}/photos", authMW(http.HandlerFunc(taskHandler.UploadPhotos)))
	mux.Handle("DELETE /api/v1/tasks/{id}/photos/{photoId}", authMW(http.HandlerFunc(taskHandler.DeletePhoto)))

	// Отклики мастеров на объявления
	mux.Handle("POST /api/v1/tasks/{id}/bids", authMW(http.HandlerFunc(bidHandler.Create)))
	mux.Handle("GET /api/v1/tasks/{id}/bids", authMW(http.HandlerFunc(bidHandler.ListByTask)))

	// Отзывы по завершённым заказам
	mux.Handle("POST /api/v1/tasks/{id}/review", authMW(http.HandlerFunc(reviewHandler.Create)))
	mux.Handle("PUT /api/v1/reviews/{id}", authMW(http.HandlerFunc(reviewHandler.Update)))
	mux.Handle("DELETE /api/v1/reviews/{id}", authMW(http.HandlerFunc(reviewHandler.Delete)))

	// Мои заказы и мои отклики (кабинет)
	mux.Handle("GET /api/v1/tasks/mine", authMW(http.HandlerFunc(taskHandler.ListMine)))
	mux.Handle("GET /api/v1/bids/mine", authMW(http.HandlerFunc(bidHandler.ListMine)))

	// Отзывы исполнителей о заказчиках
	mux.Handle("POST /api/v1/tasks/{id}/customer-review", authMW(http.HandlerFunc(reviewHandler.CreateCustomerReview)))
	mux.Handle("PUT /api/v1/customer-reviews/{id}", authMW(http.HandlerFunc(reviewHandler.UpdateCustomerReview)))
	mux.Handle("DELETE /api/v1/customer-reviews/{id}", authMW(http.HandlerFunc(reviewHandler.DeleteCustomerReview)))
	mux.Handle("GET /api/v1/customer-profile/me/reviews", authMW(http.HandlerFunc(reviewHandler.ListMyCustomerReviews)))
	mux.Handle("GET /api/v1/users/{userId}/customer-reviews", optAuthMW(http.HandlerFunc(reviewHandler.ListCustomerReviewsForUser)))

	// Профили мастеров и анкеты услуг
	mux.Handle("GET /api/v1/master-profile/me", authMW(http.HandlerFunc(masterHandler.GetMyProfile)))
	mux.Handle("PUT /api/v1/master-profile/me", authMW(http.HandlerFunc(masterHandler.UpsertMyProfile)))
	mux.Handle("GET /api/v1/master-profile/me/reviews", authMW(http.HandlerFunc(masterHandler.ListMyReviews)))
	mux.Handle("DELETE /api/v1/master-profile/me", authMW(http.HandlerFunc(masterHandler.DeleteMyProfile)))
	mux.Handle("GET /api/v1/masters", optAuthMW(http.HandlerFunc(masterHandler.ListServices)))
	mux.Handle("GET /api/v1/masters/{id}", optAuthMW(http.HandlerFunc(masterHandler.GetPublicProfile)))
	mux.Handle("GET /api/v1/master-services", optAuthMW(http.HandlerFunc(masterHandler.ListServices)))
	mux.Handle("POST /api/v1/master-services", authMW(http.HandlerFunc(masterHandler.CreateService)))
	mux.Handle("PUT /api/v1/master-services/{id}", authMW(http.HandlerFunc(masterHandler.UpdateService)))
	mux.Handle("DELETE /api/v1/master-services/{id}", authMW(http.HandlerFunc(masterHandler.DeleteService)))

	// Администрирование (только admin)
	mux.Handle("GET /api/v1/admin/users", authMW(adminMW(http.HandlerFunc(adminHandler.ListUsers))))
	mux.Handle("PATCH /api/v1/admin/users/{id}/role", authMW(adminMW(http.HandlerFunc(adminHandler.UpdateUserRole))))

	// Безопасная раздача загруженных фотографий без листинга директорий и 301-редиректов
	uploadsServer := http.StripPrefix("/uploads/", http.FileServer(noDirListingFS{http.Dir(uploadDir)}))
	mux.Handle("GET /uploads/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		uploadsServer.ServeHTTP(w, r)
	}))

	fileServer := http.FileServer(http.Dir("web"))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	}))
	// Оборачиваем весь роутер в глобальный middleware логирования
	return middleware.Logger(log)(mux)
}
