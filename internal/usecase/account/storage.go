package account

import "context"

// AvatarStorage определяет контракт хранения файлов аватаров.
type AvatarStorage interface {
	SaveAvatar(ctx context.Context, userID int64, ext string, data []byte) (string, error)
	DeleteAvatar(ctx context.Context, storageKey string) error
}
