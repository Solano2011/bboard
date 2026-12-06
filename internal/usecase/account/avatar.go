package account

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg" // регистрирует декодер JPEG
	_ "image/png"  // регистрирует декодер PNG
	"time"

	"bboard/internal/domain/user"

	"github.com/sirupsen/logrus"
)

const (
	// MaxAvatarSizeBytes ограничивает размер файла аватара (2 МБ).
	MaxAvatarSizeBytes = 2 << 20
	// maxAvatarDimension ограничивает сторону изображения (клиент шлёт 512×512).
	maxAvatarDimension = 4096
)

// UploadAvatarUseCase загружает аватар аккаунта: валидирует изображение, сохраняет
// файл и обновляет users.avatar_path. Один аватар на аккаунт: новая загрузка
// заменяет старый файл.
type UploadAvatarUseCase struct {
	userRepo      user.Repository
	avatarStorage AvatarStorage
	log           *logrus.Entry
}

// NewUploadAvatarUseCase собирает зависимости сценария.
func NewUploadAvatarUseCase(userRepo user.Repository, avatarStorage AvatarStorage, log *logrus.Logger) *UploadAvatarUseCase {
	return &UploadAvatarUseCase{
		userRepo:      userRepo,
		avatarStorage: avatarStorage,
		log:           log.WithField("usecase", "account.upload_avatar"),
	}
}

// Execute сохраняет новый аватар и возвращает его относительный storage-ключ.
func (uc *UploadAvatarUseCase) Execute(ctx context.Context, actorID int64, data []byte) (string, error) {
	if actorID <= 0 {
		return "", user.ErrUserNotFound
	}
	log := uc.log.WithField("user_id", actorID)

	if len(data) == 0 {
		return "", user.ErrEmptyAvatarFile
	}
	if len(data) > MaxAvatarSizeBytes {
		return "", user.ErrAvatarTooLarge
	}

	// Дешёвая проверка заголовка до полного декодирования: сервер принимает только
	// JPEG/PNG (webp не принимаем — клиент шлёт JPEG), не-изображения отсекаются
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		log.Warn("avatar upload rejected: not a valid JPEG or PNG image")
		return "", user.ErrInvalidAvatarFormat
	}
	// Ограничение размеров до декодирования защищает от decompression bomb
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxAvatarDimension || cfg.Height > maxAvatarDimension {
		log.WithField("width", cfg.Width).WithField("height", cfg.Height).Warn("avatar upload rejected: image dimensions out of range")
		return "", user.ErrAvatarTooLarge
	}

	u, err := uc.userRepo.GetByID(ctx, actorID)
	if err != nil {
		return "", err
	}
	oldPath := u.AvatarPath

	ext := ".png"
	if format == "jpeg" {
		ext = ".jpg"
	}
	newPath, err := uc.avatarStorage.SaveAvatar(ctx, actorID, ext, data)
	if err != nil {
		return "", err
	}

	if err := uc.userRepo.UpdateAvatarPath(ctx, actorID, newPath, time.Now().UTC()); err != nil {
		// при ошибке UPDATE удаляем только что записанный файл, чтобы не оставить осиротевший объект
		if delErr := uc.avatarStorage.DeleteAvatar(ctx, newPath); delErr != nil {
			log.WithError(delErr).Error("failed to cleanup avatar file after failed db update")
		}
		return "", err
	}

	// после успешного обновления БД удаляем предыдущий аватар
	if oldPath != "" && oldPath != newPath {
		if delErr := uc.avatarStorage.DeleteAvatar(ctx, oldPath); delErr != nil {
			log.WithError(delErr).Warn("failed to delete old avatar file")
		}
	}

	log.WithField("avatar_path", newPath).Info("account avatar updated")
	return newPath, nil
}

// DeleteAvatarUseCase снимает аватар аккаунта и удаляет файл из хранилища.
type DeleteAvatarUseCase struct {
	userRepo      user.Repository
	avatarStorage AvatarStorage
	log           *logrus.Entry
}

// NewDeleteAvatarUseCase собирает зависимости сценария.
func NewDeleteAvatarUseCase(userRepo user.Repository, avatarStorage AvatarStorage, log *logrus.Logger) *DeleteAvatarUseCase {
	return &DeleteAvatarUseCase{
		userRepo:      userRepo,
		avatarStorage: avatarStorage,
		log:           log.WithField("usecase", "account.delete_avatar"),
	}
}

// Execute очищает avatar_path и удаляет файл (отсутствие аватара — не ошибка).
func (uc *DeleteAvatarUseCase) Execute(ctx context.Context, actorID int64) error {
	if actorID <= 0 {
		return user.ErrUserNotFound
	}
	log := uc.log.WithField("user_id", actorID)

	u, err := uc.userRepo.GetByID(ctx, actorID)
	if err != nil {
		return err
	}
	if u.AvatarPath == "" {
		return nil
	}
	oldPath := u.AvatarPath

	if err := uc.userRepo.UpdateAvatarPath(ctx, actorID, "", time.Now().UTC()); err != nil {
		return err
	}

	if err := uc.avatarStorage.DeleteAvatar(ctx, oldPath); err != nil {
		log.WithError(err).Warn("failed to delete avatar file")
	}

	log.Info("account avatar deleted")
	return nil
}
