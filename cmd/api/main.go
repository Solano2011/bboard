package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bboard/internal/config"
	deliveryHTTP "bboard/internal/delivery/http"
	domainAuth "bboard/internal/domain/auth"
	"bboard/internal/repository/postgres"
	"bboard/internal/usecase/account"
	"bboard/internal/usecase/admin"
	"bboard/internal/usecase/auth"
	"bboard/internal/usecase/bid"
	"bboard/internal/usecase/master"
	"bboard/internal/usecase/review"
	"bboard/internal/usecase/task"
	"bboard/pkg/logger"
	"bboard/pkg/mailer"
	"bboard/pkg/storage"
	"bboard/pkg/token"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	// 1. Загружаем конфигурацию (.env и переменные окружения)
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	// 2. Инициализируем структурированный логгер
	log := logger.New(cfg.LogLevel, cfg.IsProd)
	log.WithField("env", cfg.AppEnv).Info("starting bboard API server")

	// 3. Подключаемся к PostgreSQL через пул соединений pgxpool
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dbPool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.WithError(err).Fatal("failed to create PostgreSQL pool")
	}
	defer dbPool.Close()

	if err := dbPool.Ping(ctx); err != nil {
		log.WithError(err).Fatal("failed to ping PostgreSQL")
	}
	log.Info("connected to PostgreSQL")

	// 4. Инициализируем инфраструктурные утилиты
	jwtManager, err := token.NewJWTManager(cfg.JWTSecret, cfg.AccessTokenTTL)
	if err != nil {
		log.WithError(err).Fatal("failed to initialize JWT manager")
	}

	photoStorage, err := storage.NewLocalPhotoStorage(cfg.UploadDir)
	if err != nil {
		log.WithError(err).Fatal("failed to initialize local photo storage")
	}

	var emailSender domainAuth.EmailSender
	if cfg.SMTPHost != "" {
		smtpMailer, err := mailer.NewSMTPMailer(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPassword, cfg.SMTPFrom)
		if err != nil {
			log.WithError(err).Fatal("failed to initialize SMTP mailer")
		}
		emailSender = smtpMailer
	} else {
		emailSender = mailer.NewLogMailer(log)
	}

	// 5. Собираем слой репозиториев (Infrastructure)
	userRepo := postgres.NewUserRepo(dbPool)
	refreshTokenRepo := postgres.NewRefreshTokenRepo(dbPool)
	emailVerificationRepo := postgres.NewEmailVerificationRepo(dbPool)
	taskRepo := postgres.NewTaskRepo(dbPool)
	masterRepo := postgres.NewMasterRepo(dbPool)
	bidRepo := postgres.NewBidRepo(dbPool)
	reviewRepo := postgres.NewReviewRepo(dbPool)

	// Bootstrap первого администратора по ADMIN_EMAIL (идемпотентно)
	if cfg.AdminEmail != "" {
		if err := userRepo.PromoteToAdminByEmail(ctx, cfg.AdminEmail); err != nil {
			log.WithError(err).WithField("admin_email", cfg.AdminEmail).Warn("failed to bootstrap admin role by email")
		} else {
			log.WithField("admin_email", cfg.AdminEmail).Info("admin bootstrap check completed")
		}
	}

	// 6. Собираем слой бизнес-сценариев (UseCases)
	sendRegisterCodeUC := auth.NewSendRegisterCodeUseCase(userRepo, emailVerificationRepo, emailSender, log)
	registerUC := auth.NewRegisterUseCase(userRepo, emailVerificationRepo, refreshTokenRepo, jwtManager, cfg.RefreshTokenTTL, cfg.AdminEmail, log)
	sendPasswordResetCodeUC := auth.NewSendPasswordResetCodeUseCase(userRepo, emailVerificationRepo, emailSender, log)
	confirmPasswordResetUC := auth.NewConfirmPasswordResetUseCase(emailVerificationRepo, log)
	loginUC := auth.NewLoginUseCase(userRepo, refreshTokenRepo, jwtManager, cfg.RefreshTokenTTL, log)
	refreshUC := auth.NewRefreshUseCase(userRepo, refreshTokenRepo, jwtManager, cfg.RefreshTokenTTL, log)
	logoutUC := auth.NewLogoutUseCase(refreshTokenRepo, log)

	// Настройки аккаунта (единый профиль, аватар-файл, смена пароля по email-коду)
	updateAccountProfileUC := account.NewUpdateAccountProfileUseCase(userRepo, log)
	sendPasswordChangeCodeUC := account.NewSendPasswordChangeCodeUseCase(userRepo, emailVerificationRepo, emailSender, log)
	confirmPasswordChangeUC := account.NewConfirmPasswordChangeUseCase(emailVerificationRepo, log)
	uploadAvatarUC := account.NewUploadAvatarUseCase(userRepo, photoStorage, log)
	deleteAvatarUC := account.NewDeleteAvatarUseCase(userRepo, photoStorage, log)

	createTaskUC := task.NewCreateTaskUseCase(taskRepo, userRepo, log)
	listTasksUC := task.NewListTasksUseCase(taskRepo, log)
	updateTaskUC := task.NewUpdateTaskUseCase(taskRepo, log)
	deleteTaskUC := task.NewDeleteTaskUseCase(taskRepo, photoStorage, log)
	assignMasterUC := task.NewAssignMasterUseCase(taskRepo, masterRepo, log)
	markCompletedUC := task.NewMarkTaskCompletedUseCase(taskRepo, masterRepo, log)
	completeTaskUC := task.NewCompleteTaskUseCase(taskRepo, log)
	cancelTaskUC := task.NewCancelTaskUseCase(taskRepo, log)
	uploadPhotosUC := task.NewUploadTaskPhotosUseCase(taskRepo, photoStorage, log)
	deletePhotoUC := task.NewDeleteTaskPhotoUseCase(taskRepo, photoStorage, log)

	upsertProfileUC := master.NewUpsertProfileUseCase(masterRepo, userRepo, log)
	getMyProfileUC := master.NewGetMyProfileUseCase(masterRepo, log)
	getPublicProfileUC := master.NewGetPublicProfileUseCase(masterRepo, reviewRepo, log)
	listMyReviewsUC := master.NewListMyReviewsUseCase(masterRepo, reviewRepo, log)
	deleteMyProfileUC := master.NewDeleteMyProfileUseCase(masterRepo, log)
	createServiceUC := master.NewCreateServiceUseCase(masterRepo, log)
	updateServiceUC := master.NewUpdateServiceUseCase(masterRepo, log)
	deleteServiceUC := master.NewDeleteServiceUseCase(masterRepo, log)
	listServicesUC := master.NewListServicesUseCase(masterRepo, log)

	createBidUC := bid.NewCreateBidUseCase(bidRepo, taskRepo, masterRepo, userRepo, log)
	listBidsUC := bid.NewListBidsUseCase(bidRepo, taskRepo, log)
	listMyTasksUC := task.NewListMyTasksUseCase(taskRepo, log)
	listMyBidsUC := bid.NewListMyBidsUseCase(bidRepo, taskRepo, masterRepo, log)

	createReviewUC := review.NewCreateReviewUseCase(reviewRepo, taskRepo, log)
	updateReviewUC := review.NewUpdateReviewUseCase(reviewRepo, log)
	deleteReviewUC := review.NewDeleteReviewUseCase(reviewRepo, log)

	createCustomerReviewUC := review.NewCreateCustomerReviewUseCase(reviewRepo, taskRepo, masterRepo, log)
	updateCustomerReviewUC := review.NewUpdateCustomerReviewUseCase(reviewRepo, log)
	deleteCustomerReviewUC := review.NewDeleteCustomerReviewUseCase(reviewRepo, log)
	listCustomerReviewsUC := review.NewListCustomerReviewsUseCase(reviewRepo, log)

	listUsersUC := admin.NewListUsersUseCase(userRepo, log)
	updateUserRoleUC := admin.NewUpdateUserRoleUseCase(userRepo, log)

	// 7. Собираем слой доставки (Delivery / HTTP)
	authHandler := deliveryHTTP.NewAuthHandler(sendRegisterCodeUC, registerUC, sendPasswordResetCodeUC, confirmPasswordResetUC, loginUC, refreshUC, logoutUC, userRepo, cfg.RefreshTokenTTL, cfg.IsProd, log)
	accountHandler := deliveryHTTP.NewAccountHandler(updateAccountProfileUC, sendPasswordChangeCodeUC, confirmPasswordChangeUC, uploadAvatarUC, deleteAvatarUC, log)
	taskHandler := deliveryHTTP.NewTaskHandler(createTaskUC, listTasksUC, updateTaskUC, deleteTaskUC, assignMasterUC, markCompletedUC, completeTaskUC, cancelTaskUC, uploadPhotosUC, deletePhotoUC, listMyTasksUC, taskRepo, masterRepo, reviewRepo, bidRepo, log)
	masterHandler := deliveryHTTP.NewMasterHandler(upsertProfileUC, getMyProfileUC, getPublicProfileUC, listMyReviewsUC, deleteMyProfileUC, createServiceUC, updateServiceUC, deleteServiceUC, listServicesUC, log)
	bidHandler := deliveryHTTP.NewBidHandler(createBidUC, listBidsUC, listMyBidsUC, taskRepo, reviewRepo, log)
	reviewHandler := deliveryHTTP.NewReviewHandler(createReviewUC, updateReviewUC, deleteReviewUC, createCustomerReviewUC, updateCustomerReviewUC, deleteCustomerReviewUC, listCustomerReviewsUC, log)
	adminHandler := deliveryHTTP.NewAdminHandler(listUsersUC, updateUserRoleUC, log)
	router := deliveryHTTP.NewRouter(authHandler, accountHandler, taskHandler, masterHandler, bidHandler, reviewHandler, adminHandler, jwtManager, userRepo, cfg.UploadDir, log)

	// 8. Настраиваем HTTP-сервер с таймаутами
	srv := &http.Server{
		Addr:         ":" + cfg.HTTPPort,
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Запускаем сервер в отдельной горутине
	go func() {
		log.WithField("port", cfg.HTTPPort).Info("HTTP server is listening")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.WithError(err).Fatal("HTTP server failed unexpectedly")
		}
	}()

	// 9. Ожидаем сигнал завершения (Ctrl+C / SIGTERM) для Graceful Shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("shutting down HTTP server...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.WithError(err).Error("forced server shutdown")
	}

	log.Info("server stopped cleanly")
}
