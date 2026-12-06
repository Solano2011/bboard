package user

import "errors"

var (
	// Ошибки бизнес-валидации сущности
	ErrEmptyEmail    = errors.New("email cannot be empty")
	ErrInvalidEmail  = errors.New("invalid email format")
	ErrEmptyName     = errors.New("user name cannot be empty")
	ErrWeakPassword  = errors.New("password must be at least 8 characters long")
	ErrEmptyPassword = errors.New("password hash cannot be empty")
	ErrInvalidRole   = errors.New("invalid user role")

	// Ошибки валидации профиля аккаунта и аватара
	ErrBirthDateRequired   = errors.New("birth date is required: set it in account settings")
	ErrInvalidBirthDate    = errors.New("birth date must correspond to age between 14 and 100 years")
	ErrNameTooLong         = errors.New("user name must not exceed 100 characters")
	ErrEmptyAvatarFile     = errors.New("avatar file cannot be empty")
	ErrAvatarTooLarge      = errors.New("avatar must not exceed 2 MB and 4096x4096 pixels")
	ErrInvalidAvatarFormat = errors.New("avatar must be a valid JPEG or PNG image")

	// Ошибки состояния / хранилища / прав
	ErrUserNotFound        = errors.New("user not found")
	ErrUserAlreadyExist    = errors.New("user with this email already exists")
	ErrInvalidCreds        = errors.New("invalid email or password")
	ErrForbiddenRoleChange = errors.New("user is not allowed to change this role")
	ErrCannotChangeOwnRole = errors.New("admin cannot change their own role")
)
