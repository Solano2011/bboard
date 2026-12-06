# Bboard Backend — Архитектура (Clean Architecture & DDD)

- **Стек:** Go 1.22+ / PostgreSQL 16 (`jackc/pgx/v5`)
- **Архитектура:** Clean Architecture + Domain-Driven Design (DDD)
- **Правило зависимостей:** `Outer → Inner` (внутренние слои `domain` и `usecase` не импортируют внешние пакеты и работают только через интерфейсы).

---

## Дерево проекта

```text
bboard/
├── cmd/api/main.go
├── internal/
│   ├── config/config.go
│   ├── domain/
│   │   ├── category/  (category.go)
│   │   ├── auth/      (entity.go, errors.go, repository.go)
│   │   ├── user/      (entity.go, errors.go, repository.go)
│   │   ├── task/      (entity.go, entity_test.go, errors.go, repository.go)
│   │   ├── master/    (entity.go, errors.go, repository.go)
│   │   ├── bid/       (entity.go, errors.go, repository.go)
│   │   └── review/    (entity.go, entity_test.go, errors.go, repository.go)
│   ├── usecase/
│   │   ├── auth/      (tokens.go, send_register_code.go, register.go, send_password_reset_code.go, confirm_password_reset.go, login.go, refresh.go, logout.go)
│   │   ├── account/   (profile.go, avatar.go, password.go, storage.go)
│   │   ├── task/      (create_task.go, list_tasks.go, list_my_tasks.go, update_task.go, delete_task.go, assign_master.go, mark_completed.go, complete_task.go, cancel_task.go, photo_storage.go, upload_photos.go, delete_photo.go)
│   │   ├── master/    (upsert_profile.go, get_my_profile.go, get_public_profile.go, list_my_reviews.go, delete_my_profile.go, create_service.go, update_service.go, delete_service.go, list_services.go)
│   │   ├── bid/       (create_bid.go, list_bids.go, list_my_bids.go)
│   │   ├── review/    (create_review.go, update_review.go, delete_review.go, create_customer_review.go, update_customer_review.go, delete_customer_review.go, list_customer_reviews.go)
│   │   └── admin/     (list_users.go, update_user_role.go)
│   ├── repository/postgres/
│   │   ├── user_repo.go
│   │   ├── email_verification_repo.go
│   │   ├── refresh_token_repo.go
│   │   ├── task_repo.go
│   │   ├── master_repo.go
│   │   ├── bid_repo.go
│   │   ├── review_repo.go
│   │   └── customer_review_repo.go
│   └── delivery/http/
│       ├── middleware/ (logger.go, auth.go)
│       ├── router.go
│       ├── auth_handler.go
│       ├── account_handler.go
│       ├── json.go
│       ├── task_handler.go
│       ├── master_handler.go
│       ├── bid_handler.go
│       ├── review_handler.go
│       ├── customer_review_handler.go
│       └── admin_handler.go
├── pkg/
│   ├── logger/logger.go
│   ├── mailer/smtp.go
│   ├── storage/local.go
│   └── token/ (jwt.go, refresh.go, verification.go)
├── migrations/
│   ├── 000001_create_users_table.up.sql
│   ├── 000002_create_tasks_table.up.sql
│   ├── 000003_create_master_profiles.up.sql
│   ├── 000004_create_task_bids.up.sql
│   ├── 000005_add_master_contact_phone.up.sql
│   ├── 000006_add_task_location_and_contacts.up.sql
│   ├── 000007_create_refresh_tokens_table.up.sql
│   ├── 000008_rework_masters_tasks_reviews.up.sql
│   ├── 000009_add_user_roles.up.sql
│   ├── 000010_create_task_photos_table.up.sql
│   ├── 000011_add_email_verification.up.sql
│   ├── 000012_add_password_reset_purpose.up.sql
│   ├── 000013_add_customer_reviews.up.sql
│   └── 000014_account_settings.up.sql
├── docker-compose.yml
├── go.mod
├── .env
└── .gitignore
```

---

## 1. Точки входа и конфигурация

### `cmd/api/main.go` (Composition Root)
Единственное место в программе, знающее обо всех слоях одновременно:
- Загружает конфигурацию из `.env` через `config.Load()` (при ошибке выводит сообщение в `os.Stderr` и завершает процесс с кодом `1`).
- Инициализирует логгер `logrus` и открывает пул соединений `pgxpool` к PostgreSQL.
- Инициализирует отправитель писем (`SMTPMailer` при заданном `SMTP_HOST`, иначе dev-заглушку `LogMailer`) и локальное файловое хранилище (`LocalPhotoStorage` — фото заказов и аватары аккаунтов).
- Создаёт экземпляры репозиториев (`UserRepo`, `EmailVerificationRepo`, `RefreshTokenRepo`, `TaskRepo`, `MasterRepo`, `BidRepo`, `ReviewRepo`).
- Связывает зависимости: репозитории → юзкейсы → HTTP-хэндлеры → роутер.
- Запускает `http.Server` с таймаутами и реализует Graceful Shutdown по сигналам `SIGINT` / `SIGTERM`.

### `internal/config/config.go`
- Загружает переменные из `.env` (через `godotenv`) и системного окружения в структуру `Config` (`HTTP_PORT`, `DATABASE_URL`, `JWT_SECRET`, `ACCESS_TOKEN_TTL`, `REFRESH_TOKEN_TTL`, `ADMIN_EMAIL`, `UPLOAD_DIR`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM`, `LOG_LEVEL`, `APP_ENV`).
- Завершает запуск с ошибкой при отсутствии критически важных параметров (`JWT_SECRET`, `DATABASE_URL`).
- В `prod`/`production` дополнительно требует явного задания `SMTP_HOST` и `SMTP_FROM`.

---

## 2. Слой Домена — `internal/domain` (Core)

Самый внутренний и независимый слой. Не имеет внешних зависимостей (ни SQL, ни HTTP, ни JSON-тегов). Определяет бизнес-сущности, инварианты, доменные ошибки и интерфейсы репозиториев.

### `internal/domain/category` (Категории работ)
- **`category.go`**: общий словарь допустимых категорий (`electric`, `plumbing`, `earthworks`, `repair`, `cargo`, `other`), функции `Normalize(raw)` и `IsValid(cat)` для строгой валидации (whitelist) на уровне домена.

### `internal/domain/auth` (Refresh-токены и подтверждение email)
- **`entity.go`**: сущность `RefreshToken` (`IsRevoked()`, `IsExpired(now)`), тип `VerificationPurpose` (`PurposeRegister`, `PurposePasswordReset`, `PurposePasswordChange`, метод `IsValid()`) и `EmailVerificationCode` (6 цифр, TTL `5m`, окно повторной отправки `2m`, до `5` попыток) с методами `IsUsed()`, `IsExpired(now)`, `IsExhausted()`, `CanResend(now)`.
- **`errors.go`**: `ErrInvalidRefreshToken`, `ErrRefreshTokenExpired`, `ErrRefreshTokenRevoked`, `ErrPasswordMismatch`, `ErrInvalidVerificationCode`, `ErrVerificationCodeNotFound`, `ErrVerificationCodeExpired`, `ErrVerificationCodeExhausted`, `ErrVerificationResendTooSoon`, `ResendCooldownError`, `ErrEmailDeliveryFailed`.
- **`repository.go`**: интерфейсы `RefreshTokenRepository`, `EmailVerificationRepository` (`SaveAndSendCode`, `VerifyCodeAndCreateUser`, `VerifyCodeAndResetPassword`, `VerifyCodeAndChangePassword`) и `EmailSender` (`SendVerificationCode`, `SendPasswordResetCode`, `SendPasswordChangeCode`).

### `internal/domain/user` (Пользователи)
- **`entity.go`**: структура `User` (включая `EmailVerifiedAt *time.Time`, `BirthDate *time.Time` — дата рождения обязательна, `AvatarPath` — относительный storage-ключ аватара (`''` — нет), и ролевую модель `Role`: `user`, `moderator`, `admin`), константы `MinAge` / `MaxAge` (14 / 100) и `MaxNameLength` (100), строгий валидатор `NormalizeAndValidateEmail` (проверка через `net/mail` с запретом display-name, CR/LF и пробелов), `ComputeAge` / `ValidateBirthDate` (полных лет 14–100), конструктор `NewUser` (требует дату рождения) и методы `UpdateProfile` (лимит имени 100 символов), `UpdateBirthDate`, `ChangePassword`, `ChangeModeratorRole`.
- **`errors.go`**: `ErrUserNotFound`, `ErrEmailAlreadyExists`, `ErrInvalidCreds`, `ErrInvalidEmail`, `ErrInvalidRole`, `ErrForbiddenRoleChange`, `ErrCannotChangeOwnRole`, `ErrEmptyName`, `ErrNameTooLong`, `ErrWeakPassword`, `ErrBirthDateRequired`, `ErrInvalidBirthDate`, `ErrEmptyAvatarFile`, `ErrAvatarTooLarge` (2 МБ / 4096×4096), `ErrInvalidAvatarFormat` (только JPEG/PNG).
- **`repository.go`**: интерфейс `Repository` (`Create`, `GetByID`, `GetByEmail`, `List`, `Update`, `UpdateProfile` — узкий UPDATE `name`/`phone`/`birth_date` без перезаписи `password_hash`, `UpdateAvatarPath`, `UpdateRole`, `PromoteToAdminByEmail`).

### `internal/domain/task` (Объявления)
- **`entity.go`**: богатая доменная модель `Task` со State Machine статусов (`open → in_progress → pending_completion → completed / canceled`), ссылкой `AssignedMasterID` на `master_profiles.id` и полями `District`, `ContactPhone`, `WorkAddress` (read-поля `AuthorName`, `AssignedMasterDisplayName`, `CustomerRatingAvg`, `CustomerReviewsCount` заполняются при чтении; имена в публичный DTO не публикуются):
  - `NewTask` и `Update`: переиспользуют хелпер `validateAndNormalizeFields`.
  - `AssignMaster(actorID, masterProfileID, masterUserID)`: проверяет права автора, запрещает самоназначение (`t.AuthorID != masterUserID`) и переводит статус в `in_progress`.
  - `MarkCompletedByMaster(actorProfileID)`: переводит задачу из `in_progress` в `pending_completion` назначенным мастером.
  - `Complete(actorID)`: закрывает задачу из `in_progress` или `pending_completion` автором (при отсутствии исполнителя возвращает `ErrMasterNotAssigned`).
  - `Cancel(actorID)`: отменяет незавершённую задачу, блокируя повторную отмену.
- **`errors.go`**: `ErrTaskNotFound`, `ErrForbiddenAction`, `ErrInvalidStatus`, `ErrSelfAssignment`, `ErrInvalidMaster`, `ErrMasterNotAssigned`, `ErrDistrictTooLong`, `ErrInvalidPhone`, `ErrAddressTooLong`, `ErrEmptyCategory`, `ErrInvalidCategory`.
- **`repository.go`**: интерфейс `Repository` (`Create`, `GetByID`, `List`, `Update(ctx, t, allowedPrevStatuses...)`, `CompleteAndIncrementMasterCounter`, `ListByAuthorID` — возвращает total, `GetByTaskIDs`, работа с фото).

### `internal/domain/master` (Профили мастеров и анкеты услуг)
- **`entity.go`**:
  - `Profile` (1 на `user_id`): `About`, `City`, `District`, `ContactPhone` (`+7XXXXXXXXXX`), `Telegram`, `IsContactsPublic`, агрегаты `RatingAvg`, `ReviewsCount`, `CompletedOrdersCount`; публичные `Name`, `AvatarPath` и `Age` — read-поля, заполняются при чтении из `users` (единый источник профиля аккаунта после миграции 000014 — колонки `display_name`/`avatar_url` из `master_profiles` удалены).
  - `Service` (до `MaxActiveServices = 3` активных на профиль): `Category` (whitelist), `Title`, `ExperienceDescription`, `Price`, `IsActive`.
  - `ServiceCatalogItem`: read-модель каталога услуг с `MasterName`, `MasterAvatarPath`, `MasterAge` (из `users`) и метриками профиля мастера.
- **`errors.go`**: `ErrProfileNotFound`, `ErrProfileAlreadyExists`, `ErrServiceNotFound`, `ErrServiceCategoryExists`, `ErrMaxActiveServicesReached`, `ErrCityTooLong`, `ErrTelegramTooLong`, `ErrEmptyTitle`, `ErrTitleTooShort`, `ErrTitleTooLong`, `ErrInvalidPrice`, `ErrEmptyContactPhone`, `ErrInvalidPhone`, `ErrDistrictTooLong`, `ErrForbiddenAction`, `ErrProfileInUse`, `ErrEmptyCategory`, `ErrInvalidCategory` (ошибки `DisplayName`/`AvatarURL` удалены вместе с полями; валидация имени аккаунта — в `domain/user`).
- **`repository.go`**: методы профиля (`CreateProfile`, `GetProfileByID`, `GetProfileByUserID`, `UpdateProfile`, `DeleteProfile`, `HasSharedTaskWithProfile`) и услуг (`CreateService`, `GetServiceByID`, `UpdateService`, `DeleteService`, `CountActiveServices`, `ListServicesByProfileID`, `ListCatalogServices`).

### `internal/domain/bid` (Отклики мастеров)
- **`entity.go`**: сущность `Bid` (`task_responses`) с `MasterProfileID`, опциональными `ProposedPrice (*int64)` и `Comment`, краткими метриками профиля мастера и вложенной задачей `Task *task.Task` (заполняется при чтении списков).
- **`errors.go`**: `ErrBidAlreadyExists`, `ErrSelfBidNotAllowed`, `ErrTaskNotOpenForBids`, `ErrMasterProfileNeeded`, `ErrForbiddenView`, `ErrInvalidActor`.
- **`repository.go`**: интерфейс `Repository` (`Create`, `ListByTaskID`, `ListByMasterProfileID` — возвращает total, `GetTaskIDsByMasterProfileID`).

### `internal/domain/review` (Отзывы и рейтинг)
- **`entity.go`**: сущность `Review` (`TaskID`, `MasterProfileID`, `AuthorUserID`, `AuthorName`, `TaskTitle`, `TaskCategory`, `Rating 1..5`, `Comment`) с конструктором `NewReview` и методом `Update` (лимит комментария `MaxReviewCommentLength = 2000`); сущность `CustomerReview` — публичный отзыв исполнителя о заказчике (`AuthorName` = display_name из `master_profiles`, `AuthorProfileID *int64`; `users.name` исполнителя не публикуется) с конструктором `NewCustomerReview` и `Update`; read-модель `CustomerSummary` (имя заказчика из `users.name` — публично, как author_name отзывов об исполнителях).
- **`errors.go`**: `ErrInvalidTaskID`, `ErrInvalidMasterID`, `ErrInvalidAuthorID`, `ErrReviewNotFound`, `ErrReviewAlreadyExists`, `ErrInvalidRating`, `ErrTaskNotCompleted`, `ErrForbiddenReview`, а также `ErrInvalidCustomerID`, `ErrSelfCustomerReviewNotAllowed`, `ErrCustomerReviewNotFound`, `ErrCustomerReviewAlreadyExists`, `ErrCustomerNotFound`, `ErrCommentTooLong`.
- **`repository.go`**: интерфейс `Repository` — для `master_reviews`: `Create`, `GetByID`, `GetByTaskID`, `GetByTaskIDs`, `ListByMasterProfileID`, `Update`, `Delete`; для `customer_reviews`: `CreateCustomerReview`, `GetCustomerReviewByID`, `GetCustomerReviewByTaskID`, `GetCustomerReviewsByTaskIDs` (authorUserID <= 0 — без фильтра по автору), `ListByCustomerUserID` (возвращает total), `UpdateCustomerReview`, `DeleteCustomerReview`, `GetCustomerSummary`.

---

## 3. Слой Бизнес-сценариев — `internal/usecase` (Application)

### `internal/usecase/auth`
- **`tokens.go`**, **`send_register_code.go`**, **`register.go`**, **`send_password_reset_code.go`**, **`confirm_password_reset.go`**, **`login.go`**, **`refresh.go`**, **`logout.go`**: отправка одноразовых 6-значных кодов подтверждения (`register`, `password_reset` и `password_change` с защитой от перебора email), проверка подтверждения пароля и кода при регистрации (с обязательной датой рождения 14–100, ISO ГГГГ-ММ-ДД), сбросе и смене пароля, выпуск пары JWT access + refresh (SHA-256), атомарная ротация с отзывом всех сессий при повторном использовании, выход.

### `internal/usecase/account`
- **`profile.go` (`UpdateAccountProfileUseCase`)**: обновление имени и даты рождения только своего аккаунта (`actorID` из сессии, id из тела не принимается); `birth_date` опциональна (`nil` — не менять), но аккаунт без даты рождения сохранить нельзя; сохранение узким UPDATE без перезаписи `password_hash` из устаревшей сущности.
- **`avatar.go` (`UploadAvatarUseCase` / `DeleteAvatarUseCase`)**: JPEG/PNG до 2 МБ и 4096×4096 (`DecodeConfig` до полного декодирования — защита от decompression bomb); один аватар на аккаунт: новая загрузка заменяет старый файл, при ошибке БД удаляется осиротевший файл; удаление очищает `avatar_path` (отсутствие аватара — не ошибка).
- **`password.go` (`SendPasswordChangeCodeUseCase` / `ConfirmPasswordChangeUseCase`)**: код `password_change` уходит на email из сессии (не из тела запроса), новый пароль от 8 символов с подтверждением; репозиторий атомарно гасит код, меняет пароль и отзывает все refresh-токены пользователя (включая текущую сессию).
- **`storage.go`**: интерфейс `AvatarStorage` (`SaveAvatar`, `DeleteAvatar`) — реализуется `LocalPhotoStorage` из `pkg/storage`.

### `internal/usecase/task`
- **`create_task.go`** (с софт-гейтом даты рождения автора — `ErrBirthDateRequired`), **`list_tasks.go`**, **`update_task.go`**, **`cancel_task.go`**: базовый жизненный цикл объявлений.
- **`list_my_tasks.go` (`ListMyTasksUseCase`)**: заказы текущего пользователя (`{items, total}`, лимит до 500).
- **`assign_master.go` (`AssignMasterUseCase`)**: проверяет существование `master_profiles` по `MasterProfileID` и запрещает самоназначение.
- **`mark_completed.go` (`MarkTaskCompletedUseCase`)**: перевод назначенным мастером `in_progress → pending_completion`.
- **`complete_task.go` (`CompleteTaskUseCase`)**: закрытие автором (`in_progress` / `pending_completion → completed`) через `CompleteAndIncrementMasterCounter`.

### `internal/usecase/master`
- **`upsert_profile.go` (`UpsertProfileUseCase`)**: создание или обновление профиля мастера (с поддержкой `*bool` для `IsContactsPublic`); софт-гейт — анкета доступна только аккаунтам с указанной датой рождения (`ErrBirthDateRequired`); публичное имя и аватар в анкете более не вводятся — берутся из `users`.
- **`get_my_profile.go` (`GetMyProfileUseCase`)**: возвращает свой профиль и все услуги (включая скрытые).
- **`get_public_profile.go` (`GetPublicProfileUseCase`)**: возвращает публичный профиль, активные услуги, отзывы и фильтрует контакты на бэкенде при `is_contacts_public == false`; контакты приватного профиля раскрываются участникам совместного заказа (`HasSharedTaskWithProfile`: назначение в `in_progress`/`pending_completion`/`completed`) и модераторам/админам — глобально, включая каталог (участник назначения видит телефон приватного исполнителя откуда угодно).
- **`list_my_reviews.go` (`ListMyReviewsUseCase`)**: загружает отзывы для профиля мастера текущего пользователя.
- **`create_service.go`**, **`update_service.go`**, **`delete_service.go`**, **`list_services.go`**: CRUD анкет услуг и публичный каталог.

### `internal/usecase/bid`
- **`create_bid.go` (`CreateBidUseCase`)**: проверяет наличие профиля и `CountActiveServices > 0`, статус задачи (`open`), запрет самоотклика и софт-гейт даты рождения аккаунта (`ErrBirthDateRequired`).
- **`list_bids.go` (`ListBidsUseCase`)**: возвращает отклики автору задачи.
- **`list_my_bids.go` (`ListMyBidsUseCase`)**: отклики текущего исполнителя с вложенными задачами (батч) и `ProfileID`; без профиля — пустой список, а не ошибка.

### `internal/usecase/review`
- **`create_review.go`**, **`update_review.go`**, **`delete_review.go`**: создание (только автор, только `completed` заказ), редактирование и удаление отзыва.
- **`create_customer_review.go`**: отзыв о заказчике — только назначенный исполнитель (`profile.UserID == actor`), заказ `completed`; инварианты дополнительно проверяет SQL репозитория.
- **`update_customer_review.go`**: редактирование только автором; **`delete_customer_review.go`**: автор или модератор/админ.
- **`list_customer_reviews.go`**: сводка заказчика (`GetCustomerSummary`) и отзывы о нём (`{items, total}`), новые сверху.

---

## 4. Слой Хранения — `internal/repository/postgres` (Infrastructure)

- **`user_repo.go` (`UserRepo`)**: работа с `users`, включая узкий `UpdateProfile` (`name`/`phone`/`birth_date`) и `UpdateAvatarPath`.
- **`email_verification_repo.go` (`EmailVerificationRepo`)**: `SaveAndSendCode` (валидация `purpose.IsValid()`, блокировка `pg_advisory_xact_lock` по `email:purpose` + `FOR UPDATE`, проверка cooldown `2m`, сброс `attempts = 0`/`used_at = NULL`, отправка письма до коммита), `VerifyCodeAndCreateUser` (`purpose = 'register'`) и `VerifyCodeAndResetPassword` (`purpose = 'password_reset'`, обновление `password_hash`, `email_verified_at`, `updated_at` и отзыв всех активных `refresh_tokens` пользователя в одной транзакции) и `VerifyCodeAndChangePassword` (`purpose = 'password_change'`, смена пароля и отзыв всех сессий в одной транзакции, поиск кода по `user_id`, а не email).
- **`refresh_token_repo.go` (`RefreshTokenRepo`)**: работа с `refresh_tokens`.
- **`task_repo.go` (`TaskRepo`)**: `assigned_master_id`, оптимистическая проверка `allowedPrevStatuses` в `Update`; общий `taskWithAuthor` (`JOIN users`, `LEFT JOIN master_profiles`) заполняет read-поля в `List`, `GetByID`, `ListByAuthorID` и `GetByTaskIDs`; `CompleteAndIncrementMasterCounter` и `Delete` следуют единому порядку блокировок `users → master_profiles → tasks` с TOCTOU-сверкой исполнителя под блокировкой (расхождение → `ErrInvalidStatus`); `Delete` в одной транзакции пересчитывает рейтинг исполнителя и заказчика.
- **`master_repo.go` (`MasterRepo`)**: CRUD профилей и услуг, блокировка профиля `FOR UPDATE` при создании/активации услуги для соблюдения лимита `3`, маппинг `pgErr.ConstraintName` (`23505` / `23503` / `23514`), проверка совместных заказов `HasSharedTaskWithProfile`.
- **`bid_repo.go` (`BidRepo`)**: работа с `task_responses` с `JOIN master_profiles`; `ListByMasterProfileID` с `COUNT(*) OVER() AS total`; `GetTaskIDsByMasterProfileID` — батч-проверка «есть ли отклик профиля на задачи из списка» (флаг `my_bid`).
- **`review_repo.go` (`ReviewRepo`)**: CRUD по `master_reviews` с `JOIN users` и `JOIN tasks` (заполнение `AuthorName`, `TaskTitle`, `TaskCategory` через общий `scanReview`), блокировкой профиля `FOR UPDATE` и транзакционным пересчётом `rating_avg` / `reviews_count`, батч-загрузка `GetByTaskIDs` (`ANY($1)`), пагинация `ListByMasterProfileID` (кламп лимита 500) и маппинг 23514 по имени констрейнта (`ck_master_reviews_comment` → `ErrCommentTooLong`).
- **`customer_review_repo.go`** (методы `ReviewRepo`): CRUD `customer_reviews` с `LEFT JOIN master_profiles` (display_name автора отзыва) и `JOIN tasks`; создание — `INSERT ... SELECT` с проверкой инвариантов в SQL (заказ `completed`, автор — назначенный исполнитель, получатель — `tasks.author_id`); `lockUserTx` (`FOR NO KEY UPDATE`) и `recalculateCustomerRatingTx` поддерживают порядок `users → master_profiles → tasks`; маппинг 23505/23503/23514 по имени констрейнта.

---

## 5. Транспортный слой — `internal/delivery/http` (Delivery)

- **`middleware/logger.go`**, **`middleware/auth.go`** (`Auth`, `OptionalAuth` с загрузкой актуальной роли из БД, `RequireRole`), **`json.go`** (`decodeJSON`: `http.MaxBytesReader` + `DisallowUnknownFields` + строгая проверка UTF-8 сырых байтов до декодирования — битые байты отклоняются с `400`, а не молча заменяются на U+FFFD).
- **`router.go` (`NewRouter`)**: публичные маршруты `/health`, `/api/v1/auth/*`, `GET /tasks`, `GET /masters`, `GET /masters/{id}`, `GET /master-services`, `GET /api/v1/users/{userId}/customer-reviews` (с `optAuthMW`), приватные маршруты с `authMW` (включая `GET /tasks/mine`, `GET /bids/mine`, отзывы о заказчиках и настройки аккаунта `/api/v1/account/*`), админские маршруты `/api/v1/admin/*` с `RequireRole(user.RoleAdmin)` и статика `web/` с `Cache-Control: no-cache`.
- **`auth_handler.go`**: `POST /auth/register/send-code` и `POST /auth/password-reset/send-code` (`cooldown_seconds`, `retry_after_seconds` при `429`, `502` при ошибке SMTP), `POST /auth/register` (`code`, `password_confirm`, `birth_date`, `email_verified_at`), `POST /auth/password-reset/confirm` (`email`, `code`, `new_password`, `new_password_confirm`), `/login`, `/refresh`, `/logout`, `GET /auth/me` (актуальный профиль из БД с полем `role`).
- **`account_handler.go`**: настройки аккаунта, `actorID` всегда из сессии (id из пути или тела не принимается): `PUT /api/v1/account/profile` (`name`, опциональная `birth_date` ISO ГГГГ-ММ-ДД), `POST /api/v1/account/password/send-code` (`cooldown_seconds`/`retry_after_seconds` при `429`), `POST /api/v1/account/password/confirm` (`code`, `new_password`, `new_password_confirm` — после смены отзываются все сессии), `POST/DELETE /api/v1/account/avatar` (multipart до 2 МБ; софт-гейт даты рождения в API помечен кодом `birth_date_required`).
- **`task_handler.go`**: `POST/GET /tasks`, `GET /tasks/mine` (`{items, total}` с `limit`/`offset`), `PUT/DELETE /tasks/{id}`, `POST /tasks/{id}/assign`, `/mark-completed`, `/complete`, `/cancel`, `POST /tasks/{id}/photos`, `DELETE /tasks/{id}/photos/{photoId}` (multipart-загрузка до 3 фото по 5 МБ, общий батч-маппинг `buildTaskListResponses`, раздача `/uploads/` без листинга директорий с `X-Content-Type-Options: nosniff`); `taskResponse` дополнен `customer_rating_avg`, `customer_reviews_count`, `my_customer_review` и `my_bid` (у текущего исполнителя уже есть отклик на этот заказ; батч `GetTaskIDsByMasterProfileID` по открытым заказам ленты); контакты заказа (`contact_phone`/`work_address`) в ответе видны только автору, назначенному исполнителю (с `in_progress`) и модераторам/админам.
- **`master_handler.go`**: `GET/PUT/DELETE /api/v1/master-profile/me` (`GET /me` при отсутствии анкеты возвращает `200 {profile: null, services: []}` — без 404-шума в UI), `GET /api/v1/master-profile/me/reviews`, `GET /api/v1/masters/{id}`, `GET /api/v1/master-services` (и alias `/masters`), `POST/PUT/DELETE /api/v1/master-services/{id}`.
- **`bid_handler.go`**: `POST/GET /api/v1/tasks/{id}/bids`, `GET /api/v1/bids/mine` (отклики с вложенным `taskResponse`, `{items, total}`).
- **`review_handler.go`**: `POST /api/v1/tasks/{id}/review`, `PUT/DELETE /api/v1/reviews/{id}`; `handleDomainError` покрывает и ошибки отзывов о заказчиках (400/403/404/409).
- **`customer_review_handler.go`** (методы `ReviewHandler`): `POST /api/v1/tasks/{id}/customer-review`, `PUT/DELETE /api/v1/customer-reviews/{id}`, `GET /api/v1/customer-profile/me/reviews`, публичный `GET /api/v1/users/{userId}/customer-reviews` — формат `{customer, reviews, total}`; имя автора — display_name исполнителя, не `users.name`.
- **`admin_handler.go`**: `GET /api/v1/admin/users`, `PATCH /api/v1/admin/users/{id}/role`.

---

## 6. Утилиты и инфраструктура (`pkg`, `migrations`, Docker)

- **`pkg/logger/logger.go`**, **`pkg/token/jwt.go`**, **`pkg/token/refresh.go`**, **`pkg/token/verification.go`**, **`pkg/mailer/smtp.go`** (`SMTPMailer` с общим `sendMail`, `STARTTLS` / TLS на порту `465`, таймаутами и защитой заголовков от инъекций для регистрации, сброса и смены пароля + `LogMailer` с логированием кодов в dev).
- **`migrations/`**:
  1–7. Базовые таблицы (`users`, `tasks`, `master_profiles`, `task_bids`, контакты, `refresh_tokens`).
  8. `000008_rework_masters_tasks_reviews.up.sql`: разделение на `master_profiles` и `master_services` (с переносом данных), замена `tasks.master_id` на `assigned_master_id`, перенос `task_bids → task_responses`, создание `master_reviews`.
  9. `000009_add_user_roles.up.sql`: ролевая модель (`role` в `users`).
  10. `000010_create_task_photos_table.up.sql`: фотографии объявлений (`task_photos`).
  11. `000011_add_email_verification.up.sql`: `email_verified_at` в `users` и таблица `email_verification_codes`.
  12. `000012_add_password_reset_purpose.up.sql`: колонка `purpose` (`register` / `password_reset`) и составной ключ `UNIQUE (email, purpose)` в `email_verification_codes`.
  13. `000013_add_customer_reviews.up.sql`: таблица `customer_reviews` (отзывы исполнителей о заказчиках, `UNIQUE(task_id)`, именованные CHECK на rating, длину комментария 2000 и запрет self), агрегаты `customer_rating_avg` / `customer_reviews_count` в `users`, индекс `task_responses (master_profile_id, created_at DESC)`, `NOT VALID` CHECK длины комментария на `master_reviews`.
  14. `000014_account_settings.up.sql`: `users.birth_date` (`DATE`, CHECK на возраст 14–100 полных лет) и `users.avatar_path` (относительный storage-ключ); из `master_profiles` удалены `display_name`/`avatar_url` (публичные имя и аватар берутся из `users`); purpose `password_change` в `email_verification_codes` (CHECK переименован в `ck_email_verification_codes_purpose`).
- **`docker-compose.yml`** (`postgres`, `migrate`, локальный SMTP-перехватчик `mailpit` на портах `1025`/`8025`), **`go.mod`**, **`.env`**, **`.gitignore`**. Контейнер `migrate` одноразовый: после добавления новой миграции повторный накат выполняется через `docker compose run --rm migrate` (`up -d` не перезапускает уже отработавший контейнер).
