# Bboard Frontend — Архитектура (Flat Design 2.0 & ES6+)

- **Стек:** Vanilla ES6+ Modules, HTML5, CSS3 Variables (Zero-Build SPA)
- **Раздача:** напрямую Go-сервером через `http.FileServer(http.Dir("web"))` на том же домене и порту (`:8080`), что исключает проблемы с CORS.
- **Архитектура:** Modular SPA + Unidirectional Data Flow (`Action → API → Store → Reactive UI`).

---

## Дерево фронтенда (`web/`)

```text
web/
├── index.html
├── css/
│   └── styles.css
└── js/
    ├── api/
    │   └── httpClient.js
    ├── constants/
    │   └── categories.js
    ├── store/
    │   └── store.js
    ├── components/
    │   ├── taskCard.js
    │   ├── taskDetail.js
    │   ├── masterCard.js
    │   └── modals.js
    ├── utils.js
    └── app.js
```

---

## 1. Каркас и стилизация

### `web/index.html`
- **Паттерн:** Application Shell (Каркас приложения).
- Единственная HTML-страница SPA, изолирующая разметку от бизнес-логики.
- Подключает SVG-favicon (`/favicon.svg` — устраняет 404 `/favicon.ico` в логах), `/css/styles.css` и точку входа `/js/app.js` (`type="module"`).
- Содержит вкладки навигации (`Лента заказов`, `Каталог исполнителей`, `Мой кабинет` для авторизованных и `Пользователи` только для `admin`), фильтры ленты (категория, город; селект статусов удалён — лента всегда запрашивает только открытые задачи, `status=open` шлётся фронтендом намеренно) и семантические контейнеры (`#navActions`, `#primaryCta`, `#contentGrid`, `#modalBackdrop`).

### `web/css/styles.css`
- **Паттерн:** Design Tokens (CSS Custom Properties) + BEM-like Component Classes.
- Реализует дизайн-систему **Flat Design 2.0** через CSS-переменные в `:root`.
- Определяет пастельные бейджи статусов (`.status-open`, `.status-in_progress`, `.status-pending_completion`, `.status-completed`, `.status-canceled`), сетку карточек (`.grid`), модальные окна (`.modal-backdrop`, `.modal-dialog`), уведомления (`.toast`), элементы форм авторизации и кодов подтверждения (`.email-code-row`, `.form-hint`, `.btn:disabled`, `.btn-link`, `.auth-aux-actions`, `.auth-stack-actions`), flip-карточки кабинета (`.cabinet-grid`, `.cabinet-flip`, `.cabinet-flip-inner`, `.cabinet-flip-face--front/--back`, `.cabinet-flip-icon`, `.cabinet-flip-title`, `.cabinet-flip-badges`, `.cabinet-flip-hint`, `.cabinet-flip-back-inner`, `.cabinet-header-actions`, `.service-item`, `.switch-row`), секции списков кабинета (`.cabinet-section`, `.cabinet-section-title`, `.cabinet-section-empty`, `.cabinet-task-item`), плашки откликов (`.bid-strip`, `.bid-strip-warning`), бейдж рейтинга заказчика (`.customer-rating-badge`) и публичного профиля/отзывов (`.profile-header`, `.profile-avatar`, `.rating-badge`, `.review-item`, `.review-header`, `.review-date`, `.review-task-meta`, `.review-task-title`, `.task-review-box`), секции настроек аккаунта (`.account-settings-section`, `.account-avatar-row`, `.avatar-preview`, `.account-upload-label`, `.account-avatar-actions`, `.age-badge`, `.pill-avatar`, `.review-avatar`, `.icon-btn`), спойлеры кабинета и настроек (`.cabinet-spoiler`, `.cabinet-spoiler-arrow`, `.cabinet-spoiler-label`, `.cabinet-spoiler-body`, `.account-settings-spoiler`), цветные панели и чипы групп статусов кабинета (`.cabinet-status-section`, `.cabinet-status--success/-warning/-neutral/-danger`, `.cabinet-status-chip--success/-warning/-neutral/-danger`), превью-карточки ленты и полноэкранная детальная карточка (`.task-preview-card`, `.task-preview-top`, `.task-preview-title`, `.task-preview-meta`, `.task-detail-overlay`, `.task-detail-back`, `.task-detail-card`, `.task-detail-photos`, `.task-detail-thumb`, `.task-detail-open` на `<body>` — блокировка прокрутки фона).

---

## 2. Слой клиентской логики (`web/js/`)

### `web/js/api/httpClient.js` (Слой транспорта)
- **Паттерн:** Facade + Token Provider Injection (Dependency Inversion).
- Единый адаптер поверх `Fetch API` для запросов к `/api/v1/*` с `credentials: "include"` для работы с `HttpOnly` cookie `refresh_token`.
- `ApiError` сохраняет HTTP-статус, сообщение и JSON-тело ответа (`data`), включая `retry_after_seconds` при `429`.
- Перехватывает `401 Unauthorized` (кроме `/auth/*`), выполняет одиночный запрос `POST /api/v1/auth/refresh` через общий промис `refreshPromise` (защита от race condition), обновляет `access_token` через `tokenUpdatedHandler` и повторяет исходный запрос; при отказе refresh вызывает `unauthorizedHandler`.
- Методы:
  - Авторизация: `login`, `sendRegisterCode`, `register`, `sendPasswordResetCode`, `confirmPasswordReset`, `logout`, `me`.
  - Настройки аккаунта: `updateAccountProfile`, `sendPasswordChangeCode`, `confirmPasswordChange`, `uploadAccountAvatar` (FormData), `deleteAccountAvatar`.
  - Заказы и отклики: `listTasks`, `createTask`, `updateTask`, `deleteTask`, `uploadTaskPhotos`, `deleteTaskPhoto` (поддержка `FormData` в `request`), `assignMaster(taskId, masterProfileId)`, `markTaskCompleted`, `completeTask`, `cancelTask`, `createBid`, `listTaskBids`.
  - Исполнители и услуги: `getMyMasterProfile`, `upsertMyMasterProfile`, `deleteMyMasterProfile`, `getMyReviews`, `getPublicMasterProfile`, `listMasterServices`, `createMasterService`, `updateMasterService`, `deleteMasterService`.
  - Мои заказы и отклики: `listMyTasks`, `listMyBids`.
  - Отзывы: `createReview`, `updateReview`, `deleteReview`.
  - Отзывы о заказчиках: `createCustomerReview`, `updateCustomerReview`, `deleteCustomerReview`, `getMyCustomerReviews`, `listCustomerReviews(userId)`.
  - Администрирование: `listAdminUsers`, `updateUserRole`.

### `web/js/utils.js` (Общие хелперы)
- Единые `escapeHtml`, `formatRating` и `pluralYears` (склонение возраста: «1 год», «2 года», «5 лет») для `app.js`, `taskCard.js` и `masterCard.js` (устраняет дублирование кода между компонентами).

### `web/js/constants/categories.js` (Справочник категорий)
- Единый источник истины для списка категорий (`CATEGORIES`), словаря названий (`CATEGORY_LABELS`) и генератора `<option>` (`renderCategoryOptions`).

### `web/js/store/store.js` (Слой состояния)
- **Паттерн:** Observer (Pub-Sub) + Singleton + Web Storage Persistence.
- Хранит сессию (`token`, `user`), активную вкладку (`tasks` | `masters` | `cabinet`), фильтры, `tasks`, `masters`, `myProfile`, `myServices`, `myTasks` (+ `myTasksTotal`), `myBids` (+ `myBidsTotal`), ленивые `myCustomerReviews` (`null` = не загружались), перевёрнутую flip-карточку кабинета `cabinetOpenCard` (`null` | `"executor"` | `"customer"`), раскрытые спойлеры кабинета `cabinetSpoilers`, детальную карточку ленты `openTaskDetailId` + снапшот `openTaskDetailTask` (переживает выход задачи из фильтра ленты) и черновик формы профиля `profileDraft`; `setState(patch, options)` поддерживает `silent` — обновление состояния без re-render (для прямых DOM-манипуляций flip-карточек).
- `clearSession()` очищает `localStorage`, сбрасывает всё перечисленное пользовательское состояние и переводит с вкладки `cabinet` на `tasks`.

### `web/js/components/` (Слой представления)
- **`taskCard.js` (`renderTaskCard`, `renderTaskPreviewCard`)**:
  - В ленте заказов используется компактная **`renderTaskPreviewCard`** — нативная кнопка-превью (категория, статус, название ≤2 строк, цена, город/район); клик/Enter открывает полноэкранную детальную карточку (`taskDetail.js`), полная разметка действий остаётся в `renderTaskCard`.
  - Опция `hidePhotosButton` скрывает кнопку «📷 Посмотреть фото» (в детальном оверлее фото показываются инлайн-миниатюрами).
  - Поддерживает статус `pending_completion` («Ожидает подтверждения»).
  - Отображает кнопки действий по роли: «Отклики и выбор исполнителя» / «Редактировать» / «Отменить» для автора (`open`), «Откликнуться» для других пользователей (`open`, скрывается опцией `hideBidButton`), «Отметить выполненным» для назначенного исполнителя (`in_progress`), «Завершить работу» / «Подтвердить выполнение» для автора, а также блок отзыва (`my_review`) и кнопки «Оставить отзыв» / «Редактировать отзыв» / «Удалить отзыв» после завершения заказа.
  - Для назначенного исполнителя на `completed` — кнопки и бокс отзыва о заказчике (`my_customer_review`).
  - Бейдж «Заказчик: ★ …» открывает публичную модалку отзывов о заказчике (`view-customer-reviews`).
  - При наличии `assigned_master_id` добавляет кнопку «Профиль исполнителя».
- **`taskDetail.js` (`renderTaskDetailOverlay`)**:
  - Полноэкранная детальная карточка заказа поверх превью-ленты (`role="dialog"`, `aria-modal="true"`): матовый фон с размытием, кнопка «← Назад» (забирает первичный фокус), внутри — полная `renderTaskCard` и инлайн-миниатюры фотографий (клик открывает существующую галерею `openTaskPhotosModal` на нажатой миниатюре).
- **`masterCard.js` (`renderMasterCard`, `formatRating`)**:
  - Рендерит карточку услуги каталога (`ServiceCatalogItem`): категория, рейтинг (`★ 5.0 (3)` или `Нет отзывов`), заголовок, опыт, имя исполнителя (с возрастом `master_age` через `pluralYears`, если задан), счётчик выполненных заказов, город/район, цену и кнопку «Профиль исполнителя».
- **`modals.js` (`ModalManager` & `showToast`)**:
  - Управляет `#modalBackdrop` (включая опциональный коллбэк `onClose` для освобождения `ObjectURL`; вызывается с флагом `replaced=true`, если модалку заменила другая, а не закрыли) и всплывающими уведомлениями.

### `web/js/app.js` (Контроллер приложения)
- **Паттерн:** Mediator + Event Delegation.
- Последовательная инициализация `initApp()`: дожидается `validateSessionOnStartup()` (актуализация профиля и роли через `api.me()`) до первичной загрузки `loadData()`.
- Реализует вход и восстановление пароля (`openLoginModal` с переключением на сброс пароля по email-коду) и регистрацию с подтверждением email (`openRegisterModal`) через общие хелперы `setupEmailCodeSender` (120-секундный таймер с синхронизацией по `429`, сбросом при смене email/переключении экрана и очисткой при закрытии) и единый локализатор `formatApiError`, синхронизацию прав при `403` (`handleForbiddenSync`), подтверждение отмены заказа и упреждающую проверку активной анкеты перед откликом (`openBidModal`), вкладку **«Мой кабинет»** (`renderCabinet`: профиль исполнителя с удалением `deleteMyMasterProfile`, кнопка «Мои отзывы (N)» и `openMyReviewsModal`, блок услуг `X из 3` с блокировкой занятых категорий), вкладку **«Пользователи»** (`renderAdminUsers` для `admin`: поиск и назначение/снятие модераторов), загрузку/удаление до 3 фотографий в форме объявления (`openTaskFormModal`), скрытую галерею фотографий (`openTaskPhotosModal`), расширенные действия модерации на заказах, услугах и отзывах, публичную модалку профиля исполнителя (`openMasterProfileModal`) с единым компонентом `renderReviewItem` (параметризуется `deleteAction`/`authorFallbackLabel`/`reopenUserId`), модалку откликов (`openViewBidsModal`) и модалку отзывов (`openReviewFormModal`); «Мой кабинет» переработан в две flip-карточки 50/50 (обе в превью по умолчанию — включая вход через «Мой кабинет»/«Оформить отклик»; клик → 3D-переворот `rotateY`, перевёрнутая занимает всю ширину контейнера, вторая скрывается, «← Назад» возвращает превью; переворот выполняется напрямую в DOM через `classList` + `setState({ silent: true })`, любой полный re-render восстанавливает перевёрнутое состояние из `cabinetOpenCard` без повторной анимации; `visibility` + `transition-delay` выводят скрытую сторону из tab-порядка; `prefers-reduced-motion` отключает анимацию; черновик формы профиля в `profileDraft` сохраняется при закрытии флипа и перерендерах): исполнитель — форма профиля, анкеты услуг и «Мои отклики» в 4 секциях по статусу задачи (плашки `.bid-strip`, бейдж «Исполнитель уже выбран», «Показаны последние N из M»), заказчик — заказы по статусам с полным набором действий и кнопкой «Мои отзывы»; ленивая загрузка `myCustomerReviews` (silent `setState` — без re-render кабинета), модалки `openCustomerReviewFormModal` / `openMyCustomerReviewsModal` / `openCustomerReviewsModal` (у модератора — удаление отзыва), общий поиск задачи `findTask` (приоритет списка по активной вкладке: на «Ленте» свежая копия из `tasks`, в кабинете — из `myTasks`/`myBids`; список другой вкладки — только fallback из-за риска протухшей копии), параллельная загрузка кабинета через `Promise.allSettled` с проверкой токена перед `setState`; хэш-роутинг вкладок (`#/tasks`, `#/masters`, `#/cabinet`, `#/admin` — текущий вид переживает F5 и кнопки назад/вперёд, доступ проверяет `loadData`); подтверждения действий через кастомную модалку `confirmAction` (нативные `confirm()` убраны, при отмене модалки профиля/отзывов переоткрываются); `formatApiError` покрывает все доменные ошибки (валидация задач, анкет, услуг, фото, оценки); UX-заглушка отправленного отклика заменена серверным флагом `my_bid` в `taskResponse` (батч `GetTaskIDsByMasterProfileID`): кнопка «Откликнуться» корректно скрыта и после F5; назначение исполнителя подтверждается `confirmAction` (при отмене модалка откликов переоткрывается); закрытие модалки профиля, открытой из «Откликов», возвращает к списку откликов (`profileModalRestore` + контракт `onClose(replaced)`); кнопки отзывов в кабинете переименованы во избежание путаницы: «Отзывы заказчиков (N)» (карточка исполнителя) и «Отзывы исполнителей (N)» (карточка заказчика); модалка «Настройки аккаунта» (`openAccountSettingsModal`, кнопка `btnAccountSettings` в кабинете): аватар с клиентским сжатием в JPEG ≤512×512 через canvas (`compressImageToJpeg`, quality 0.85) с превью и удалением, имя и дата рождения (возраст 14–100), смена пароля по email-коду с таймером повторной отправки (после подтверждения `clearSession` и возврат на вход — сервер отзывает все сессии); софт-гейт даты рождения `handleBirthDateGate` по коду ошибки `birth_date_required` (toast + автовызов модалки настроек при отклике, публикации заказа и сохранении анкеты); лента заказов рендерится превью-карточками с полноэкранной детальной карточкой (`open-task-detail`: задача ищется только в живой ленте `tasks` или берётся снапшот `openTaskDetailTask`, после мутаций снапшот синхронизируется ответами API — `syncTaskDetailSnapshot` (обновление/завершение/отмена/назначение), `syncTaskDetailPhotos` (фото), `syncTaskDetailReview`/`clearTaskDetailReview` (отзывы), `syncTaskDetailPatch` (`my_bid` после отклика); закрытие — «← Назад», Esc или клик по фону с возвратом фокуса на превью-карточку, Tab зацикливается внутри оверлея (при открытой модалке не перехватывается), фон под оверлеем не скроллится — `body.task-detail-open`); секции кабинета «Мои анкеты и услуги», «Мои отклики» и «Мои заказы» свёрнуты в спойлеры (нативные `details/summary`, открытость хранится в `cabinetSpoilers` и переживает re-render, toggle ловится после рендера через silent `setState`, `syncFlippedCardHeight` пересчитывает высоту перевёрнутой flip-карточки, кнопка «+ Добавить услугу» в `summary` гасит нативный toggle через `preventDefault`), группы статусов получили цветные панели `cabinet-status--success/warning/neutral/danger`; в модалке настроек форма смены пароля свёрнута в спойлер `account-settings-spoiler`.
