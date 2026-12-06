import { api } from "./api/httpClient.js";
import { store } from "./store/store.js";
import { renderTaskCard, renderTaskPreviewCard } from "./components/taskCard.js";
import { renderTaskDetailOverlay } from "./components/taskDetail.js";
import { renderMasterCard } from "./components/masterCard.js";
import { ModalManager, showToast } from "./components/modals.js";
import { CATEGORIES, CATEGORY_LABELS, renderCategoryOptions } from "./constants/categories.js";
import { escapeHtml, formatRating, pluralYears } from "./utils.js";

const modal = new ModalManager();
let lastOpenedProfileServices = [];
let isCheckingBidProfile = false;
// Восстановление модалки откликов после закрытия профиля, открытого из неё
let profileModalRestore = null;

api.setTokenProvider(() => store.state.token);
api.setTokenUpdatedHandler((accessToken, user) => {
  store.setSession(accessToken, user || store.state.user);
});
api.setUnauthorizedHandler(() => {
  if (store.state.token) {
    const wasRestrictedTab =
      store.state.activeTab === "cabinet" || store.state.activeTab === "admin";
    store.clearSession();
    modal.close();
    showToast("Сессия истекла, войдите заново", "info");
    if (wasRestrictedTab) {
      loadData();
    }
  }
});

function isModOrAdmin(user) {
  return Boolean(user && (user.role === "moderator" || user.role === "admin"));
}

function formatRoleBadge(role) {
  if (role === "admin") {
    return `<span class="role-badge role-admin">Администратор</span>`;
  }
  if (role === "moderator") {
    return `<span class="role-badge role-moderator">Модератор</span>`;
  }
  return `<span class="role-badge role-user">Пользователь</span>`;
}

function normalizePhone(raw, required = false) {
  const contactPhone = (raw || "").trim();
  if (!contactPhone) {
    if (required) {
      throw new Error("Укажите контактный телефон");
    }
    return "";
  }
  let cleaned = contactPhone.replace(/[\s()\-]/g, "");
  if (cleaned.startsWith("8") && cleaned.length === 11) {
    cleaned = "+7" + cleaned.slice(1);
  }
  if (!/^\+7\d{10}$/.test(cleaned)) {
    throw new Error("Некорректный номер телефона. Формат: +7XXXXXXXXXX");
  }
  return cleaned;
}

// Поиск задачи по спискам. Приоритет зависит от вкладки: на «Ленте» свежая копия
// приходит в state.tasks (обновляется на каждый loadData), в кабинете — в
// myTasks/myBids. Список другой вкладки — только fallback: его копия может быть
// протухшей (кабинет мог не перезагружаться после чужих изменений), и приоритет
// ей отдавать нельзя — иначе оверлей/действия работают с устаревшим статусом.
function findTask(taskId) {
  const id = Number(taskId);
  const inList = (list, pick = (item) => item) =>
    (list || []).map(pick).find((t) => t && t.id === id) || null;
  const candidates =
    store.state.activeTab === "tasks"
      ? [inList(store.state.tasks), inList(store.state.myTasks), inList(store.state.myBids, (b) => b.task)]
      : [inList(store.state.myTasks), inList(store.state.myBids, (b) => b.task), inList(store.state.tasks)];
  return candidates.find(Boolean) || null;
}

// Закрытие полноэкранной детальной карточки с возвратом фокуса на превью-карточку
function closeTaskDetail() {
  const taskId = store.state.openTaskDetailId;
  if (taskId == null) return;
  store.setState({ openTaskDetailId: null, openTaskDetailTask: null });
  document.querySelector(`.task-preview-card[data-task-id="${taskId}"]`)?.focus();
}

// Снапшот детальной карточки должен отражать свежий статус: после мутаций задача
// может покинуть выборку фильтра ленты (например, «Открытые» после отмены), и
// оверлей рисуется из снапшота. Бэкенд возвращает обновлённый taskResponse.
function syncTaskDetailSnapshot(taskResponse) {
  const openId = store.state.openTaskDetailId;
  if (openId != null && taskResponse && Number(taskResponse.id) === Number(openId)) {
    store.setState({ openTaskDetailTask: taskResponse }, { silent: true });
  }
}

// Синхронизация фото в снапшоте после удаления/загрузки из формы редактирования
function syncTaskDetailPhotos(taskId, { removedIds = [], addedPhotos = [] } = {}) {
  const openId = store.state.openTaskDetailId;
  const snapshot = store.state.openTaskDetailTask;
  if (openId == null || Number(openId) !== Number(taskId) || !snapshot) return;
  const remaining = (snapshot.photos || []).filter((p) => !removedIds.includes(p.id));
  store.setState(
    { openTaskDetailTask: { ...snapshot, photos: [...remaining, ...addedPhotos] } },
    { silent: true }
  );
}

// Отзывы в снапшоте: create/update возвращают review-объект, delete — нет,
// поэтому удаление матчим по id отзыва внутри снапшота
function syncTaskDetailReview(taskId, field, reviewResponse) {
  const openId = store.state.openTaskDetailId;
  const snapshot = store.state.openTaskDetailTask;
  if (openId == null || Number(openId) !== Number(taskId) || !snapshot) return;
  store.setState({ openTaskDetailTask: { ...snapshot, [field]: reviewResponse } }, { silent: true });
}

function clearTaskDetailReview(field, reviewId) {
  const snapshot = store.state.openTaskDetailTask;
  if (!snapshot || Number(snapshot[field]?.id) !== Number(reviewId)) return;
  store.setState({ openTaskDetailTask: { ...snapshot, [field]: null } }, { silent: true });
}

// Точечный патч снапшота для мутаций, ответ которых не является taskResponse
// (например, createBid: после отклика ставим my_bid, чтобы кнопка
// «Откликнуться» не мигала в оверлее до прихода свежей ленты)
function syncTaskDetailPatch(taskId, patch) {
  const openId = store.state.openTaskDetailId;
  const snapshot = store.state.openTaskDetailTask;
  if (openId == null || Number(openId) !== Number(taskId) || !snapshot) return;
  store.setState({ openTaskDetailTask: { ...snapshot, ...patch } }, { silent: true });
}

// --- Data Loaders ---
async function loadData() {
  const { activeTab, filters, user, adminSearch } = store.state;
  try {
    if (activeTab === "tasks") {
      const tasks = await api.listTasks(filters);
      store.setState({ tasks });
    } else if (activeTab === "masters") {
      const masters = await api.listMasterServices({ category: filters.category, city: filters.city });
      store.setState({ masters });
    } else if (activeTab === "cabinet") {
      if (!user) {
        store.setState({
          activeTab: "tasks",
          myProfile: null,
          myServices: [],
          myTasks: [],
          myTasksTotal: 0,
          myBids: [],
          myBidsTotal: 0,
        });
        return;
      }
      // Параллельная загрузка: профиль (404-толерантно), мои заказы и мои отклики.
      // Отзывы о заказчике грузятся лениво при раскрытии карточки/открытии модалки.
      const [profileRes, tasksRes, bidsRes] = await Promise.allSettled([
        api.getMyMasterProfile(),
        api.listMyTasks(),
        api.listMyBids(),
      ]);

      // За время запросов сессия могла сброситься — не пишем чужие данные в состояние
      if (!store.state.token) return;

      let myProfile = null;
      let myServices = [];
      if (profileRes.status === "fulfilled") {
        myProfile = profileRes.value.profile;
        myServices = profileRes.value.services || [];
      } else if (profileRes.reason?.status !== 404) {
        showToast(formatApiError(profileRes.reason), "error");
      }

      let myTasks = [];
      let myTasksTotal = 0;
      if (tasksRes.status === "fulfilled") {
        myTasks = tasksRes.value.items || [];
        myTasksTotal = tasksRes.value.total || 0;
      } else {
        showToast(formatApiError(tasksRes.reason), "error");
      }

      let myBids = [];
      let myBidsTotal = 0;
      if (bidsRes.status === "fulfilled") {
        myBids = bidsRes.value.items || [];
        myBidsTotal = bidsRes.value.total || 0;
      } else {
        showToast(formatApiError(bidsRes.reason), "error");
      }

      store.setState({
        myProfile,
        myServices,
        myTasks,
        myTasksTotal,
        myBids,
        myBidsTotal,
        myCustomerReviews: null, // сброс ленивой загрузки после любых изменений
      });
    } else if (activeTab === "admin") {
      if (!user || user.role !== "admin") {
        store.setState({ activeTab: "tasks", adminUsers: [] });
        return;
      }
      const users = await api.listAdminUsers({ search: adminSearch, limit: 50, offset: 0 });
      store.setState({ adminUsers: users });
    }
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

async function handleForbiddenSync(err) {
  if (err?.status !== 403 || !store.state.token) return;
  try {
    const meUser = await api.me();
    if (meUser && meUser.id && store.state.token) {
      store.setSession(store.state.token, meUser);
    }
  } catch {
    // Ошибка актуализации профиля не должна перекрывать исходную ошибку 403
  }
  try {
    await loadData();
  } catch {
    // Игнорируем сбой фонового обновления списка
  }
}

// --- UI Renderers ---
function renderNavbar(state) {
  const navActions = document.getElementById("navActions");
  const primaryCta = document.getElementById("primaryCta");
  const navTabCabinet = document.getElementById("navTabCabinet");
  const navTabAdmin = document.getElementById("navTabAdmin");
  const filtersBar = document.querySelector(".filters");

  if (navTabCabinet) {
    navTabCabinet.style.display = state.user ? "inline-block" : "none";
  }
  if (navTabAdmin) {
    navTabAdmin.style.display = state.user?.role === "admin" ? "inline-block" : "none";
  }

  document.querySelectorAll(".nav-tab").forEach((btn) => {
    btn.classList.toggle("active", btn.dataset.tab === state.activeTab);
  });

  const hideFilters = state.activeTab === "cabinet" || state.activeTab === "admin";
  if (filtersBar) {
    filtersBar.style.display = hideFilters ? "none" : "flex";
  }
  document.getElementById("filterStatus").style.display = state.activeTab === "tasks" ? "inline-block" : "none";

  if (state.user) {
    const rolePill = state.user.role && state.user.role !== "user" ? ` ${formatRoleBadge(state.user.role)}` : "";
    const pillAvatar = state.user.avatar_url
      ? `<img class="pill-avatar" src="${escapeHtml(state.user.avatar_url)}" alt="" />`
      : `<span class="pill-avatar pill-avatar-letter">${escapeHtml((state.user.name || "?").slice(0, 1).toUpperCase())}</span>`;
    navActions.innerHTML = `
      <span class="user-pill">${pillAvatar} ${escapeHtml(state.user.name)} (ID #${state.user.id})${rolePill}</span>
      <button class="icon-btn" id="btnAccountSettings" title="Настройки аккаунта" aria-label="Настройки аккаунта">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.08a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.08a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.08a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
        </svg>
      </button>
      <button class="btn btn-secondary btn-sm" id="btnLogout">Выйти</button>
    `;
    if (state.activeTab === "tasks") {
      primaryCta.innerHTML = `<button class="btn btn-primary" id="btnOpenCreateTask">+ Разместить заказ</button>`;
    } else if (state.activeTab === "masters") {
      primaryCta.innerHTML = `<button class="btn btn-primary" id="btnGoCabinet">Мой кабинет исполнителя</button>`;
    } else {
      primaryCta.innerHTML = "";
    }
  } else {
    navActions.innerHTML = `
      <button class="btn btn-secondary btn-sm" id="btnOpenLogin">Войти</button>
      <button class="btn btn-primary btn-sm" id="btnOpenRegister">Регистрация</button>
    `;
    primaryCta.innerHTML = `<span style="font-size:13px; color:var(--text-muted)">Войдите, чтобы создать заказ или анкету</span>`;
  }
}

// Рейтинг заказчика берём из любого его заказа (агрегат users приходит в каждом taskResponse)
function customerRatingAvgOf(state) {
  const withBadge = (state.myTasks || []).find((t) => t.customer_reviews_count > 0);
  return withBadge ? withBadge.customer_rating_avg : 0;
}

function customerReviewsCountOf(state) {
  const withBadge = (state.myTasks || []).find((t) => t.customer_reviews_count > 0);
  return withBadge ? withBadge.customer_reviews_count : 0;
}

function countMyBidsActive(state) {
  return (state.myBids || []).filter((b) => {
    const t = b.task;
    return t && (t.status === "in_progress" || t.status === "pending_completion") && t.is_assigned_to_me;
  }).length;
}

// Группа статусов кабинета; tone (success|warning|neutral|danger) задаёт цветную
// полупрозрачную панель и чип в заголовке, без tone — обычная секция
function cabinetSection(title, cardsHtml, emptyText, tone = "") {
  const heading = tone
    ? `<span class="tag cabinet-status-chip--${tone}">${escapeHtml(title)}</span>`
    : escapeHtml(title);
  const panelClass = tone ? ` cabinet-status-section cabinet-status--${tone}` : "";
  return `
    <div class="cabinet-section${panelClass}">
      <h4 class="cabinet-section-title">${heading}</h4>
      ${cardsHtml || `<p class="cabinet-section-empty">${escapeHtml(emptyText)}</p>`}
    </div>
  `;
}

// Спойлер кабинета: нативный details/summary; открытость хранится в state.cabinetSpoilers,
// чтобы переживать полные re-render'ы (как cabinetOpenCard для flip-карточек)
function cabinetSpoilerHtml(state, key, labelHtml, actionsHtml, contentHtml) {
  const isOpen = Boolean(state.cabinetSpoilers && state.cabinetSpoilers[key]);
  return `
    <details class="cabinet-spoiler" data-spoiler-key="${key}"${isOpen ? " open" : ""}>
      <summary>
        <span class="cabinet-spoiler-arrow" aria-hidden="true"></span>
        <span class="cabinet-spoiler-label" role="heading" aria-level="4">${labelHtml}</span>
        ${actionsHtml}
      </summary>
      <div class="cabinet-spoiler-body">${contentHtml}</div>
    </details>
  `;
}

// Плашка отклика под карточкой задачи в «Моих откликах»
function bidStripHtml(bid) {
  const priceText =
    bid.proposed_price !== undefined && bid.proposed_price !== null
      ? `${Number(bid.proposed_price).toLocaleString("ru-RU")} ₽`
      : "цена по договорённости";
  const commentText = bid.comment ? ` · ${escapeHtml(bid.comment)}` : "";
  return `<div class="bid-strip">Ваш отклик: ${escapeHtml(priceText)}${commentText}</div>`;
}

function renderMyBidsSections(state) {
  const bids = state.myBids || [];
  const groups = { active: [], waiting: [], completed: [], canceled: [] };

  for (const bid of bids) {
    const t = bid.task;
    if (!t) continue;
    if (t.status === "in_progress" || t.status === "pending_completion") {
      if (t.is_assigned_to_me) {
        groups.active.push({ bid, task: t, taken: false });
      } else {
        groups.waiting.push({ bid, task: t, taken: true });
      }
    } else if (t.status === "open") {
      groups.waiting.push({ bid, task: t, taken: false });
    } else if (t.status === "completed") {
      groups.completed.push({ bid, task: t, taken: false });
    } else if (t.status === "canceled") {
      groups.canceled.push({ bid, task: t, taken: false });
    }
  }

  const renderGroup = (entries) =>
    entries
      .map(
        ({ bid, task, taken }) => `
        <div class="cabinet-task-item">
          ${renderTaskCard(task, state.user, { hideBidButton: true })}
          ${bidStripHtml(bid)}
          ${taken ? `<div class="bid-strip bid-strip-warning">Исполнитель уже выбран</div>` : ""}
        </div>`
      )
      .join("");

  const truncateHtml = (shown, total) =>
    shown < total
      ? `<p class="cabinet-section-empty">Показаны последние ${shown} из ${total}</p>`
      : "";

  return `
    ${cabinetSection(`В работе (${groups.active.length})`, renderGroup(groups.active), "Нет заказов в работе", "success")}
    ${cabinetSection(`Ожидают ответа (${groups.waiting.length})`, renderGroup(groups.waiting), "Нет откликов, ожидающих решения заказчика", "warning")}
    ${cabinetSection(`Завершенные (${groups.completed.length})`, renderGroup(groups.completed), "Нет завершенных заказов", "neutral")}
    ${cabinetSection(`Отмененные (${groups.canceled.length})`, renderGroup(groups.canceled), "Нет отмененных заказов", "danger")}
    ${truncateHtml(bids.length, state.myBidsTotal || bids.length)}
  `;
}

function renderMyTasksSections(state) {
  const tasks = state.myTasks || [];
  const byStatus = (statuses) => tasks.filter((t) => statuses.includes(t.status));
  const cards = (list) =>
    list
      .map((t) => `<div class="cabinet-task-item">${renderTaskCard(t, state.user)}</div>`)
      .join("");

  const truncateHtml = (shown, total) =>
    shown < total
      ? `<p class="cabinet-section-empty">Показаны последние ${shown} из ${total}</p>`
      : "";

  return `
    ${cabinetSection(`В работе (${byStatus(["in_progress", "pending_completion"]).length})`, cards(byStatus(["in_progress", "pending_completion"])), "Нет заказов в работе", "success")}
    ${cabinetSection(`Открытые (${byStatus(["open"]).length})`, cards(byStatus(["open"])), "Нет открытых заказов", "warning")}
    ${cabinetSection(`Завершенные (${byStatus(["completed"]).length})`, cards(byStatus(["completed"])), "Нет завершенных заказов", "neutral")}
    ${cabinetSection(`Отмененные (${byStatus(["canceled"]).length})`, cards(byStatus(["canceled"])), "Нет отмененных заказов", "danger")}
    ${truncateHtml(tasks.length, state.myTasksTotal || tasks.length)}
  `;
}

// Flip-карточка кабинета: front — кнопка-превью (запускает переворот), back — полный контент.
// Обе стороны всегда в DOM: .is-flipped переключается напрямую в DOM (минуя re-render),
// а полный re-render восстанавливает классы из cabinetOpenCard.
function cabinetFlipCard(state, cardKey, title, icon, frontBadgesHtml, backHtml) {
  const isFlipped = state.cabinetOpenCard === cardKey;
  return `
    <section class="cabinet-flip ${isFlipped ? "is-flipped" : ""}" data-card-key="${cardKey}">
      <div class="cabinet-flip-inner">
        <button
          type="button"
          class="cabinet-flip-face cabinet-flip-face--front"
          data-action="toggle-cabinet-card"
          data-card-key="${cardKey}"
          aria-expanded="${isFlipped}"
        >
          <span class="cabinet-flip-icon" aria-hidden="true">${icon}</span>
          <span class="cabinet-flip-title">${escapeHtml(title)}</span>
          <span class="cabinet-flip-badges">${frontBadgesHtml}</span>
          <span class="cabinet-flip-hint">Нажмите, чтобы перевернуть</span>
        </button>
        <div class="cabinet-flip-face cabinet-flip-face--back">
          <div class="cabinet-flip-back-inner">
            <div class="cabinet-flip-back-actions">
              <button type="button" class="btn btn-secondary btn-sm" data-action="close-cabinet-card">← Назад</button>
            </div>
            ${backHtml}
          </div>
        </div>
      </div>
    </section>
  `;
}

function renderCabinet(state) {
  const p = state.myProfile;
  const services = state.myServices || [];
  const activeCount = services.filter((s) => s.is_active).length;
  const draft = state.profileDraft || {};
  const draftValue = (field, fallback = "") =>
    draft[field] !== undefined ? escapeHtml(draft[field]) : escapeHtml(fallback);

  const servicesHtml = !p
    ? `<p style="color:var(--text-secondary); font-size:14px;">Сначала сохраните профиль исполнителя, чтобы добавлять анкеты услуг (до 3 активных).</p>`
    : services.length
    ? services
        .map(
          (s) => `
          <div class="service-item">
            <div class="card-top" style="margin-bottom:8px;">
              <span class="tag">${CATEGORY_LABELS[s.category] || escapeHtml(s.category)}</span>
              <span class="tag ${s.is_active ? "status-open" : "status-canceled"}">
                ${s.is_active ? "Активна" : "Скрыта"}
              </span>
            </div>
            <div style="font-weight:600; margin-bottom:4px;">${escapeHtml(s.title)}</div>
            <div style="font-size:13px; color:var(--text-secondary); margin-bottom:8px;">
              ${escapeHtml(s.experience_description || "Описание не указано")}
            </div>
            <div style="display:flex; justify-content:space-between; align-items:center; gap:8px;">
              <strong>от ${Number(s.price).toLocaleString("ru-RU")} ₽</strong>
              <div style="display:flex; gap:8px;">
                <button class="btn btn-secondary btn-sm" data-action="edit-service" data-service-id="${s.id}">Редактировать</button>
                <button class="btn btn-danger-outline btn-sm" data-action="delete-service" data-service-id="${s.id}">Удалить</button>
              </div>
            </div>
          </div>`
        )
        .join("")
    : `<p style="color:var(--text-secondary); font-size:14px;">У вас пока нет анкет услуг. Добавьте первую!</p>`;

  const myReviewsButtonHtml = p
    ? `<button class="btn btn-secondary btn-sm" type="button" data-action="open-my-reviews">
         Отзывы заказчиков (${Number(p.reviews_count || 0)})
       </button>`
    : "";

  // Бейджи на лицевой стороне flip-карточек: только span-бейджи, без кнопок (они на обороте) —
  // вложенные кнопки/блочные элементы внутри front-<button> недопустимы по спецификации HTML
  const executorFrontBadgesHtml = p
    ? `<span class="tag rating-badge">${formatRating(p.rating_avg, p.reviews_count)} • Заказов: ${p.completed_orders_count}</span>
       <span class="tag">В работе ${countMyBidsActive(state)} · Откликов ${state.myBidsTotal || (state.myBids || []).length}</span>
       <span class="tag">Услуги ${activeCount} из 3</span>`
    : `<span class="tag">Не создан</span>`;

  const customerFrontBadgesHtml = `
    <span class="tag rating-badge">Заказчик: ${formatRating(customerRatingAvgOf(state), customerReviewsCountOf(state))}</span>
    <span class="tag">Заказов ${state.myTasksTotal || (state.myTasks || []).length}</span>
  `;

  const executorBodyHtml = `
    <div class="cabinet-header-actions">
      ${myReviewsButtonHtml}
    </div>
    <form id="cabinetProfileForm">
      <p class="form-hint" style="margin-bottom:10px;">
        Имя и аватар берутся из аккаунта — изменить их можно в настройках (⚙ рядом с именем в шапке).
      </p>
      <div class="form-group">
        <label>Город *</label>
        <input class="input" name="city" value="${draftValue("city", p?.city || "Астрахань")}" required />
      </div>
      <div class="form-group">
        <label>Район (необязательно)</label>
        <input class="input" name="district" placeholder="Например: Советский" value="${draftValue("district", p?.district || "")}" />
      </div>
      <div class="form-group">
        <label>Телефон для связи *</label>
        <input class="input" name="contact_phone" placeholder="+79991234567" value="${draftValue("contact_phone", p?.contact_phone || state.user?.phone || "")}" required />
      </div>
      <div class="form-group">
        <label>Telegram (необязательно)</label>
        <input class="input" name="telegram" placeholder="@username" value="${draftValue("telegram", p?.telegram || "")}" />
      </div>
      <div class="form-group">
        <label>О себе</label>
        <textarea class="textarea" name="about" rows="3" placeholder="Расскажите об опыте и подходе к работе">${draftValue("about", p?.about || "")}</textarea>
      </div>
      <label class="switch-row">
        <input type="checkbox" name="is_contacts_public" ${draft.is_contacts_public !== undefined ? (draft.is_contacts_public ? "checked" : "") : p ? (p.is_contacts_public ? "checked" : "") : "checked"} />
        <span>Показывать мои контакты всем пользователям (иначе видны только после назначения на заказ)</span>
      </label>
      <button class="btn btn-primary" style="width:100%" type="submit">
        ${p ? "Сохранить профиль" : "Создать профиль исполнителя"}
      </button>
      ${
        p
          ? `<button class="btn btn-danger-outline" style="width:100%; margin-top:10px;" type="button" id="btnDeleteMyProfile">
               Удалить анкету исполнителя
             </button>`
          : ""
      }
    </form>
    ${cabinetSpoilerHtml(
      state,
      "executorServices",
      `Мои анкеты и услуги (${activeCount} из 3)`,
      p
        ? `<button class="btn btn-primary btn-sm" id="btnAddService" ${activeCount >= 3 ? "disabled" : ""}>+ Добавить услугу</button>`
        : "",
      servicesHtml
    )}
    ${cabinetSpoilerHtml(state, "executorBids", `Мои отклики`, "", renderMyBidsSections(state))}
  `;

  const customerBodyHtml = `
    <div class="cabinet-header-actions">
      <button class="btn btn-secondary btn-sm" type="button" data-action="open-my-customer-reviews">
        Отзывы исполнителей (${customerReviewsCountOf(state)})
      </button>
    </div>
    ${cabinetSpoilerHtml(
      state,
      "customerTasks",
      `Мои заказы (${state.myTasksTotal || (state.myTasks || []).length})`,
      "",
      renderMyTasksSections(state)
    )}
  `;

  return `
    <div class="cabinet-grid ${state.cabinetOpenCard ? "has-open" : ""}">
      ${cabinetFlipCard(state, "executor", "Профиль исполнителя", "🧰", executorFrontBadgesHtml, executorBodyHtml)}
      ${cabinetFlipCard(state, "customer", "Профиль заказчика", "📋", customerFrontBadgesHtml, customerBodyHtml)}
    </div>
  `;
}

function renderAdminUsers(state) {
  const users = state.adminUsers || [];
  const rowsHtml = users.length
    ? users
        .map((u) => {
          const isSelf = state.user && u.id === state.user.id;
          const isAdminUser = u.role === "admin";
          let actionHtml = `<span style="color:var(--text-muted); font-size:12px;">Недоступно</span>`;
          if (!isSelf && !isAdminUser) {
            actionHtml =
              u.role === "moderator"
                ? `<button class="btn btn-danger-outline btn-sm" data-action="set-user-role" data-user-id="${u.id}" data-role="user">Снять модератора</button>`
                : `<button class="btn btn-primary btn-sm" data-action="set-user-role" data-user-id="${u.id}" data-role="moderator">Назначить модератором</button>`;
          }

          return `
            <tr>
              <td>#${u.id}</td>
              <td>${escapeHtml(u.name)}</td>
              <td>${escapeHtml(u.email)}</td>
              <td>${formatRoleBadge(u.role)}</td>
              <td>${actionHtml}</td>
            </tr>
          `;
        })
        .join("")
    : `<tr><td colspan="5" style="text-align:center; color:var(--text-secondary);">Пользователи не найдены</td></tr>`;

  return `
    <section class="admin-panel">
      <div class="cabinet-panel-header">
        <h3>Управление пользователями и ролями</h3>
      </div>
      <form id="adminSearchForm" class="admin-search-row">
        <input class="input" style="flex:1; min-width:220px;" name="search" placeholder="Поиск по имени или email..." value="${escapeHtml(state.adminSearch || "")}" />
        <button class="btn btn-secondary" type="submit">Найти</button>
      </form>
      <div style="overflow-x:auto;">
        <table class="admin-users-table">
          <thead>
            <tr>
              <th>ID</th>
              <th>Имя</th>
              <th>Email</th>
              <th>Роль</th>
              <th>Действия</th>
            </tr>
          </thead>
          <tbody>
            ${rowsHtml}
          </tbody>
        </table>
      </div>
    </section>
  `;
}

// --- Flip-карточки кабинета: прямые DOM-манипуляции (минуя re-render) ---

// Должно совпадать с длительностью transition у .cabinet-flip-inner в styles.css.
// transitionend не используем: при prefers-reduced-motion (transition: none) он не сработает
const FLIP_DURATION_MS = 500;

function prefersReducedMotion() {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

// Черновик формы профиля исполнителя снимаем с живого DOM (вызывать ДО любого re-render)
function saveProfileDraftFromForm() {
  const form = document.getElementById("cabinetProfileForm");
  if (!form) return store.state.profileDraft;
  const fd = new FormData(form);
  return {
    city: String(fd.get("city") || ""),
    district: String(fd.get("district") || ""),
    contact_phone: String(fd.get("contact_phone") || ""),
    telegram: String(fd.get("telegram") || ""),
    about: String(fd.get("about") || ""),
    is_contacts_public: fd.get("is_contacts_public") === "on",
  };
}

// Перевернуть карточку: классы напрямую, высоту inner анимируем к высоте оборота
function flipCardOpen(card) {
  const inner = card.querySelector(".cabinet-flip-inner");
  const back = card.querySelector(".cabinet-flip-face--back");
  const front = card.querySelector(".cabinet-flip-face--front");
  const grid = card.closest(".cabinet-grid");
  card.classList.add("is-flipped");
  front.setAttribute("aria-expanded", "true");
  if (grid) grid.classList.add("has-open");
  // auto → px не интерполируется: фиксируем текущую высоту, форсируем reflow
  // и только тогда задаём целевую (замеры после .is-flipped — на полной ширине)
  inner.style.height = `${inner.offsetHeight}px`;
  void inner.offsetHeight; // форсировать reflow
  inner.style.height = `${back.offsetHeight}px`;
}

// Вернуть карточку в превью; inline-высоту сбрасываем после завершения анимации
function flipCardClose(card) {
  const inner = card.querySelector(".cabinet-flip-inner");
  const front = card.querySelector(".cabinet-flip-face--front");
  const grid = card.closest(".cabinet-grid");
  // Сначала снимаем классы: возврат на полу-ширину перестраивает фронт,
  // поэтому целевую высоту меряем уже после (чтение offsetHeight форсирует layout)
  card.classList.remove("is-flipped");
  front.setAttribute("aria-expanded", "false");
  if (grid) grid.classList.remove("has-open");
  inner.style.height = `${front.offsetHeight}px`;
  window.setTimeout(() => {
    if (!card.classList.contains("is-flipped")) inner.style.height = "";
  }, FLIP_DURATION_MS);
}

// Пересчёт inline-высоты перевёрнутой карточки под текущий контент оборота (без анимации).
// Вызывается при resize окна и при раскрытии/закрытии спойлеров на обороте
function syncFlippedCardHeight() {
  const card = document.querySelector(".cabinet-flip.is-flipped");
  if (!card) return;
  const inner = card.querySelector(".cabinet-flip-inner");
  const back = card.querySelector(".cabinet-flip-face--back");
  inner.classList.add("no-anim");
  // toggle срабатывает асинхронно, и Chrome может применить скрытие контента закрытого
  // details лишь к следующему кадру, поэтому меряем в двух кадрах подряд; no-anim снимаем
  // ещё через кадр (как в restoreCabinetFlip — снятие в кадре смены высоты запускает анимацию)
  requestAnimationFrame(() => {
    inner.style.height = `${back.offsetHeight}px`;
    requestAnimationFrame(() => {
      inner.style.height = `${back.offsetHeight}px`;
      requestAnimationFrame(() => inner.classList.remove("no-anim"));
    });
  });
}

// При resize перевёрнутая карточка пересчитывает высоту оборота (особенно переход через 640px)
window.addEventListener("resize", syncFlippedCardHeight);

// Восстановление высоты перевёрнутой карточки после полного re-render
// (классы .is-flipped/.has-open и aria-expanded уже выставлены при рендере) — без анимации
function restoreCabinetFlip(state) {
  const openKey = state.cabinetOpenCard;
  if (!openKey) return;
  const card = document.querySelector(`.cabinet-flip[data-card-key="${openKey}"]`);
  if (!card) return;
  const inner = card.querySelector(".cabinet-flip-inner");
  const back = card.querySelector(".cabinet-flip-face--back");
  inner.classList.add("no-anim");
  // Высоту меряем после layout: полная ширина карточки уже применена рендером
  requestAnimationFrame(() => {
    inner.style.height = `${back.offsetHeight}px`;
    requestAnimationFrame(() => inner.classList.remove("no-anim"));
  });
}

function renderGrid(state) {
  const grid = document.getElementById("contentGrid");

  if (state.activeTab === "cabinet") {
    grid.innerHTML = renderCabinet(state);
    // Перевёрнутую карточку восстанавливаем без повтора анимации (классы уже из состояния)
    restoreCabinetFlip(state);
    // Спойлеры: toggle не всплывает, поэтому вешаем на каждый details после рендера.
    // В store пишем «тихо» (без re-render), высоту перевёрнутой карточки пересчитываем напрямую
    grid.querySelectorAll("details.cabinet-spoiler[data-spoiler-key]").forEach((spoiler) => {
      spoiler.addEventListener("toggle", () => {
        const key = spoiler.dataset.spoilerKey;
        store.setState(
          { cabinetSpoilers: { ...store.state.cabinetSpoilers, [key]: spoiler.open } },
          { silent: true }
        );
        syncFlippedCardHeight();
      });
    });
    const profileForm = document.getElementById("cabinetProfileForm");
    if (profileForm) {
      profileForm.addEventListener("submit", async (e) => {
        e.preventDefault();
        const fd = new FormData(e.target);
        let contactPhone = "";
        try {
          contactPhone = normalizePhone(fd.get("contact_phone"), true);
        } catch (validationErr) {
          showToast(validationErr.message, "error");
          return;
        }

        try {
          await api.upsertMyMasterProfile({
            city: fd.get("city"),
            district: (fd.get("district") || "").trim(),
            contact_phone: contactPhone,
            telegram: (fd.get("telegram") || "").trim(),
            about: fd.get("about"),
            is_contacts_public: fd.get("is_contacts_public") === "on",
          });
          showToast("Профиль исполнителя сохранён!", "success");
          store.setState({ profileDraft: null });
          loadData();
        } catch (err) {
          if (handleBirthDateGate(err)) {
            return;
          }
          showToast(formatApiError(err), "error");
        }
      });
    }
    return;
  }

  if (state.activeTab === "admin") {
    grid.innerHTML = renderAdminUsers(state);
    const searchForm = document.getElementById("adminSearchForm");
    if (searchForm) {
      searchForm.addEventListener("submit", (e) => {
        e.preventDefault();
        const fd = new FormData(e.target);
        store.setState({ adminSearch: (fd.get("search") || "").trim() });
        loadData();
      });
    }
    return;
  }

  if (state.activeTab === "tasks") {
    // Детальная карточка: только живая копия ленты или снапшот (после мутации
    // задача обычно покидает фильтр ленты). findTask здесь нельзя — его fallback
    // может вернуть протухшую копию из myTasks/myBids, и отменённый заказ
    // «воскреснет» в оверлее со старым статусом. Нет ни того, ни другого —
    // тихо сбрасываем, чтобы оверлей не завис над пустой лентой.
    let overlayHtml = "";
    if (state.openTaskDetailId != null) {
      const detailTask =
        (state.tasks || []).find((t) => t.id === Number(state.openTaskDetailId)) ||
        state.openTaskDetailTask;
      if (detailTask) {
        overlayHtml = renderTaskDetailOverlay(detailTask, state.user);
      } else {
        store.setState({ openTaskDetailId: null, openTaskDetailTask: null }, { silent: true });
      }
    }
    if (!state.tasks.length && !overlayHtml) {
      grid.innerHTML = `<div class="empty-state">Заказов по выбранным фильтрам пока нет</div>`;
      return;
    }
    // Превью рендерим и поверх пустого стейта: после отмены/завершения задача
    // может покинуть выборку фильтра, но оверлей обязан остаться со свежими данными
    const cardsHtml = state.tasks.length
      ? state.tasks.map((t) => renderTaskPreviewCard(t)).join("")
      : `<div class="empty-state">Заказов по выбранным фильтрам пока нет</div>`;
    grid.innerHTML = cardsHtml + overlayHtml;
    // Клик по фону (мимо карточки и кнопок) закрывает оверлей
    const detailOverlay = grid.querySelector(".task-detail-overlay");
    if (detailOverlay) {
      detailOverlay.addEventListener("click", (e) => {
        if (e.target === detailOverlay) {
          closeTaskDetail();
        }
      });
    }
  } else {
    if (!state.masters.length) {
      grid.innerHTML = `<div class="empty-state">Анкет услуг по выбранным фильтрам пока нет</div>`;
      return;
    }
    grid.innerHTML = state.masters.map((m) => renderMasterCard(m, state.user)).join("");
  }
}

// --- Хэш-роутинг вкладок: текущий вид переживает F5 и работает через кнопки назад/вперёд ---
const TAB_HASHES = {
  tasks: "#/tasks",
  masters: "#/masters",
  cabinet: "#/cabinet",
  admin: "#/admin",
};

function tabFromHash() {
  return Object.keys(TAB_HASHES).find((tab) => TAB_HASHES[tab] === location.hash) || null;
}

// Синхронизацию хэша включаем после восстановления вкладки из URL в initApp:
// иначе setSession при валидации сессии на F5 перезапишет #/cabinet на #/tasks
// до того, как вкладка будет прочитана из адресной строки
let hashSyncEnabled = false;

function syncTabHash(state) {
  if (!hashSyncEnabled) return;
  const expected = TAB_HASHES[state.activeTab];
  if (expected && location.hash !== expected) {
    location.hash = expected;
  }
}

window.addEventListener("hashchange", () => {
  const tab = tabFromHash();
  // Доступ проверяет loadData (кабинет/админ без прав редиректит на ленту)
  if (tab && tab !== store.state.activeTab) {
    store.setState({ activeTab: tab });
    loadData();
  }
});

store.subscribe((state) => {
  renderNavbar(state);
  renderGrid(state);
  // Пока открыта полноэкранная детальная карточка, фон не скроллится под фокусом;
  // класс снимается в тех же путих (logout, смена вкладки, сброс оверлея)
  document.body.classList.toggle(
    "task-detail-open",
    Boolean(document.querySelector(".task-detail-overlay"))
  );
  syncTabHash(state);
});

// Подтверждение действия кастомной модалкой вместо нативного confirm():
// согласовано со стилем приложения, не блокирует поток и тестируемо автотестами.
function confirmAction(message, { confirmText = "Подтвердить", danger = true } = {}) {
  return new Promise((resolve) => {
    modal.open(
      "Подтверждение действия",
      `
      <p style="font-size:14px; color:var(--text-secondary); margin-bottom:16px; line-height:1.5;">${escapeHtml(message)}</p>
      <div style="display:flex; gap:8px;">
        <button type="button" class="btn btn-secondary" id="confirmCancelBtn" style="flex:1;">Отмена</button>
        <button type="button" class="btn ${danger ? "btn-danger-outline" : "btn-primary"}" id="confirmOkBtn" style="flex:1;">${escapeHtml(confirmText)}</button>
      </div>
    `,
      { onClose: () => resolve(false) }
    );

    const finish = (result) => {
      modal.onCloseCallback = null; // чтобы close() не резолвил обещание ложью
      modal.close();
      resolve(result);
    };
    document.getElementById("confirmCancelBtn").addEventListener("click", () => finish(false));
    document.getElementById("confirmOkBtn").addEventListener("click", () => finish(true));
  });
}

// --- Modals & Forms ---
function formatApiError(err) {
  if (!err) return "Произошла ошибка. Попробуйте ещё раз";
  if (err.status === 429 && err.data?.retry_after_seconds) {
    return `Повторная отправка возможна через ${err.data.retry_after_seconds} сек.`;
  }

  const msg = String(err.message || "").toLowerCase();
  if (err.status === 502 || msg.includes("failed to send verification email")) {
    return "Не удалось отправить письмо. Попробуйте позже";
  }

  const messageMap = [
    // Auth & Users
    ["user with this email already exists", "Пользователь с таким email уже зарегистрирован"],
    ["user not found", "Пользователь с таким email не найден"],
    ["invalid email or password", "Неверный email или пароль"],
    ["invalid verification code", "Неверный код подтверждения"],
    ["verification code has expired", "Срок действия кода истёк. Запросите новый код"],
    ["verification code not found", "Код не найден. Запросите отправку кода на email"],
    ["verification code attempts exhausted", "Попытки ввода кода исчерпаны. Запросите новый код"],
    ["verification code requested too soon", "Повторная отправка кода пока недоступна. Подождите немного"],
    ["passwords do not match", "Пароли не совпадают"],
    ["password must be at least 8 characters long", "Пароль должен содержать минимум 8 символов"],
    ["invalid email format", "Введите корректный email"],
    ["email cannot be empty", "Укажите email"],
    ["user name cannot be empty", "Укажите имя"],

    // Аккаунт и настройки
    ["birth date is required", "Укажите дату рождения в настройках аккаунта"],
    ["birth date must correspond", "Дата рождения должна соответствовать возрасту от 14 до 100 лет"],
    ["user name must not exceed 100 characters", "Имя не может быть длиннее 100 символов"],
    ["avatar must not exceed 2 mb", "Аватар не должен превышать 2 МБ и 4096×4096 пикселей"],
    ["avatar file cannot be empty", "Файл аватара пуст"],
    ["avatar must be a valid jpeg or png image", "Аватар должен быть изображением JPEG или PNG"],

    // Bids
    [
      "active master profile and at least one active service are required to submit a response",
      "Чтобы откликнуться на заказ, создайте профиль исполнителя и добавьте хотя бы одну активную анкету услуги в разделе «Мой кабинет»",
    ],
    ["master has already submitted a response for this task", "Вы уже откликнулись на это объявление"],
    ["task author cannot submit a response on their own task", "Нельзя откликнуться на собственное объявление"],
    ["task is not open for new responses", "Объявление уже закрыто для новых откликов"],
    ["proposed price cannot be negative", "Предложенная цена не может быть отрицательной"],
    ["only task author can view responses for this task", "Просматривать отклики может только автор объявления"],

    // Tasks
    ["user is not allowed to modify this task", "У вас нет прав на это действие с объявлением"],
    ["invalid task status transition", "Действие недоступно для текущего статуса объявления"],
    ["task author cannot assign themselves as master", "Нельзя назначить самого себя исполнителем"],
    ["task not found", "Объявление не найдено"],

    // Masters & Services
    [
      "master profile is in use by active tasks",
      "Нельзя удалить анкету исполнителя, пока есть активные заказы в работе",
    ],
    [
      "master profile cannot be deleted because it is in use",
      "Нельзя удалить анкету исполнителя, пока есть активные заказы в работе",
    ],
    ["active service in this category already exists", "У вас уже есть активная анкета услуги в этой категории"],
    ["maximum 3 active services allowed per master profile", "Можно иметь не более 3 активных анкет услуг"],
    ["master profile not found", "Профиль исполнителя не найден"],
    ["user is not allowed to modify this master profile or service", "У вас нет прав на изменение этого профиля или услуги"],

    // Tasks — валидация
    ["task title cannot be empty", "Укажите заголовок объявления"],
    ["task title must be at least 5 characters long", "Заголовок должен содержать минимум 5 символов"],
    ["task description cannot be empty", "Укажите подробное описание"],
    ["task category cannot be empty", "Выберите категорию"],
    ["invalid task category", "Некорректная категория"],
    ["task budget cannot be negative", "Бюджет не может быть отрицательным"],
    ["district must not exceed 100 characters", "Название района не может быть длиннее 100 символов"],
    ["invalid phone format, expected +7XXXXXXXXXX", "Некорректный номер телефона. Формат: +7XXXXXXXXXX"],
    ["work address must not exceed 255 characters", "Адрес не может быть длиннее 255 символов"],
    ["cannot complete task without assigned master", "Нельзя завершить заказ без назначенного исполнителя"],
    ["maximum 3 photos allowed per task", "К заказу можно прикрепить не более 3 фотографий"],
    ["photo size exceeds 5 MB limit", "Фотография превышает лимит 5 МБ"],
    ["photo file cannot be empty", "Файл фотографии пуст"],
    ["unsupported photo format, allowed: jpg, png, webp", "Неподдерживаемый формат фото (JPG, PNG, WebP)"],

    // Masters — валидация
    ["master display name cannot be empty", "Укажите отображаемое имя"],
    ["master display name must not exceed 120 characters", "Отображаемое имя не может быть длиннее 120 символов"],
    ["city must not exceed 100 characters", "Название города не может быть длиннее 100 символов"],
    ["telegram must not exceed 100 characters", "Имя Telegram не может быть длиннее 100 символов"],
    ["avatar url must use http or https scheme", "Ссылка на аватар должна начинаться с http:// или https://"],
    ["service title cannot be empty", "Укажите заголовок услуги"],
    ["service title must be at least 5 characters long", "Заголовок услуги должен содержать минимум 5 символов"],
    ["service title must not exceed 200 characters", "Заголовок услуги не может быть длиннее 200 символов"],
    ["service category cannot be empty", "Выберите категорию услуги"],
    ["invalid service category", "Некорректная категория услуги"],
    ["service price cannot be negative", "Цена не может быть отрицательной"],
    ["master contact phone cannot be empty", "Укажите телефон для связи"],
    ["user already has a master profile", "Анкета исполнителя уже создана"],
    ["master service not found", "Анкета услуги не найдена"],

    // Reviews
    ["rating must be between 1 and 5", "Оценка должна быть от 1 до 5"],

    // Reviews (существующие)
    ["review already exists for this task", "Отзыв по этому заказу уже оставлен"],
    ["review can only be left for completed tasks", "Отзыв можно оставить только по завершённому заказу"],
    ["user is not allowed to create or modify this review", "У вас нет прав на создание или изменение этого отзыва"],

    // Customer reviews
    ["customer review already exists for this task", "Отзыв о заказчике по этому заказу уже оставлен"],
    ["customer review not found", "Отзыв о заказчике не найден"],
    ["customer not found", "Заказчик не найден"],
    ["executor cannot leave a customer review on their own task", "Нельзя оставить отзыв о заказчике на собственном заказе"],
    ["comment must not exceed 2000 characters", "Комментарий не может быть длиннее 2000 символов"],

    // RBAC
    ["forbidden: insufficient permissions", "Недостаточно прав для выполнения действия"],
  ];

  for (const [needle, localized] of messageMap) {
    if (msg.includes(needle)) {
      return localized;
    }
  }
  return err.message || "Не удалось выполнить запрос";
}

function setupEmailCodeSender({ emailInput, sendCodeBtn, statusEl, sendRequest, sentHintText }) {
  let cooldownSeconds = 0;
  let timerId = null;
  let isSendingCode = false;
  let lastSentEmail = "";

  const clearTimer = () => {
    if (timerId !== null) {
      clearInterval(timerId);
      timerId = null;
    }
  };

  const updateSendCodeBtn = () => {
    if (!sendCodeBtn.isConnected) return;
    if (isSendingCode) {
      sendCodeBtn.disabled = true;
      sendCodeBtn.textContent = "Отправка...";
    } else if (cooldownSeconds > 0) {
      sendCodeBtn.disabled = true;
      sendCodeBtn.textContent = `Повторить (${cooldownSeconds}с)`;
    } else {
      sendCodeBtn.disabled = false;
      sendCodeBtn.textContent = lastSentEmail ? "Отправить повторно" : "Отправить код";
    }
  };

  const startCooldown = (seconds) => {
    clearTimer();
    cooldownSeconds = Math.max(0, Number(seconds) || 0);
    updateSendCodeBtn();
    if (cooldownSeconds > 0) {
      timerId = setInterval(() => {
        cooldownSeconds -= 1;
        if (cooldownSeconds <= 0) {
          cooldownSeconds = 0;
          clearTimer();
        }
        updateSendCodeBtn();
      }, 1000);
    }
  };

  emailInput.addEventListener("input", () => {
    const currentEmail = emailInput.value.trim().toLowerCase();
    if (lastSentEmail && currentEmail !== lastSentEmail) {
      clearTimer();
      cooldownSeconds = 0;
      lastSentEmail = "";
      statusEl.textContent = "";
      statusEl.className = "form-hint";
      updateSendCodeBtn();
    }
  });

  sendCodeBtn.addEventListener("click", async () => {
    if (isSendingCode || cooldownSeconds > 0) return;
    const email = emailInput.value.trim();
    if (!email || !emailInput.checkValidity()) {
      showToast("Введите корректный email", "error");
      emailInput.focus();
      return;
    }

    isSendingCode = true;
    updateSendCodeBtn();
    try {
      const res = await sendRequest(email);
      lastSentEmail = email.toLowerCase();
      statusEl.textContent = sentHintText;
      statusEl.className = "form-hint success";
      startCooldown(res.cooldown_seconds || 120);
      showToast("Код подтверждения отправлен на почту", "success");
    } catch (err) {
      if (err.status === 429 && err.data?.retry_after_seconds) {
        lastSentEmail = email.toLowerCase();
        startCooldown(err.data.retry_after_seconds);
      }
      const friendlyMsg = formatApiError(err);
      statusEl.textContent = friendlyMsg;
      statusEl.className = "form-hint error";
      showToast(friendlyMsg, "error");
    } finally {
      isSendingCode = false;
      updateSendCodeBtn();
    }
  });

  return { clearTimer };
}

function openLoginModal(initialEmail = "") {
  let activeClearTimer = null;
  const clearActiveTimer = () => {
    if (typeof activeClearTimer === "function") {
      activeClearTimer();
      activeClearTimer = null;
    }
  };

  const renderLoginView = (emailPrefill = "") => {
    clearActiveTimer();
    modal.titleEl.textContent = "Вход в Bboard";
    modal.bodyEl.innerHTML = `
      <form id="loginForm">
        <div class="form-group">
          <label>Email</label>
          <input class="input" type="email" name="email" placeholder="name@example.com" value="${escapeHtml(emailPrefill)}" required />
        </div>
        <div class="form-group">
          <label>Пароль</label>
          <input class="input" type="password" name="password" placeholder="Введите пароль" required />
        </div>
        <div class="auth-aux-actions">
          <button class="btn-link" id="forgotPasswordBtn" type="button">Забыли пароль?</button>
        </div>
        <button class="btn btn-primary" style="width:100%" type="submit">Войти</button>
      </form>
    `;

    const form = document.getElementById("loginForm");
    const emailInput = form.querySelector('input[name="email"]');
    const submitBtn = form.querySelector('button[type="submit"]');
    let isSubmitting = false;

    document.getElementById("forgotPasswordBtn").addEventListener("click", () => {
      renderResetPasswordView(emailInput.value.trim());
    });

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (isSubmitting) return;
      const fd = new FormData(e.target);
      isSubmitting = true;
      submitBtn.disabled = true;
      try {
        const res = await api.login(fd.get("email"), fd.get("password"));
        store.setSession(res.access_token, res.user);
        modal.close();
        showToast(`Добро пожаловать, ${res.user.name}!`, "success");
        loadData();
      } catch (err) {
        showToast(formatApiError(err), "error");
      } finally {
        isSubmitting = false;
        if (submitBtn.isConnected) {
          submitBtn.disabled = false;
        }
      }
    });
  };

  const renderResetPasswordView = (emailPrefill = "") => {
    clearActiveTimer();
    modal.titleEl.textContent = "Восстановление пароля";
    modal.bodyEl.innerHTML = `
      <form id="resetPasswordForm">
        <div class="form-group">
          <label>Email</label>
          <div class="email-code-row">
            <input class="input" type="email" name="email" placeholder="name@example.com" value="${escapeHtml(emailPrefill)}" required />
            <button class="btn btn-secondary" id="sendResetCodeBtn" type="button">Отправить код</button>
          </div>
          <div id="resetCodeStatus" class="form-hint"></div>
        </div>
        <div class="form-group"><label>Код подтверждения из письма</label><input class="input" name="code" inputmode="numeric" maxlength="6" pattern="\\d{6}" placeholder="6 цифр" required /></div>
        <div class="form-group"><label>Новый пароль (от 8 символов)</label><input class="input" type="password" name="new_password" minlength="8" required /></div>
        <div class="form-group"><label>Подтверждение нового пароля</label><input class="input" type="password" name="new_password_confirm" minlength="8" required /></div>
        <div class="auth-stack-actions">
          <button class="btn btn-primary" style="width:100%" type="submit">Сменить пароль</button>
          <button class="btn btn-secondary" style="width:100%" id="backToLoginBtn" type="button">Вернуться ко входу</button>
        </div>
      </form>
    `;

    const form = document.getElementById("resetPasswordForm");
    const emailInput = form.querySelector('input[name="email"]');
    const sendCodeBtn = document.getElementById("sendResetCodeBtn");
    const statusEl = document.getElementById("resetCodeStatus");
    const submitBtn = form.querySelector('button[type="submit"]');
    let isSubmitting = false;

    const { clearTimer } = setupEmailCodeSender({
      emailInput,
      sendCodeBtn,
      statusEl,
      sendRequest: (email) => api.sendPasswordResetCode(email),
      sentHintText: "Если аккаунт с таким email существует, код отправлен на почту (действует 5 минут).",
    });
    activeClearTimer = clearTimer;

    document.getElementById("backToLoginBtn").addEventListener("click", () => {
      clearActiveTimer();
      renderLoginView(emailInput.value.trim());
    });

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (isSubmitting) return;
      const fd = new FormData(e.target);
      const payload = {
        email: String(fd.get("email") || "").trim(),
        code: String(fd.get("code") || "").trim(),
        new_password: String(fd.get("new_password") || ""),
        new_password_confirm: String(fd.get("new_password_confirm") || ""),
      };
      if (!payload.email || !emailInput.checkValidity()) {
        showToast("Введите корректный email", "error");
        return;
      }
      if (!/^\d{6}$/.test(payload.code)) {
        showToast("Введите 6-значный код подтверждения", "error");
        return;
      }
      if (payload.new_password.trim().length < 8) {
        showToast("Пароль должен содержать минимум 8 символов", "error");
        return;
      }
      if (payload.new_password !== payload.new_password_confirm) {
        showToast("Пароли не совпадают", "error");
        return;
      }

      isSubmitting = true;
      submitBtn.disabled = true;
      try {
        await api.confirmPasswordReset(payload);
        clearActiveTimer();
        showToast("Пароль успешно изменён! Войдите с новым паролем", "success");
        renderLoginView(payload.email);
      } catch (err) {
        showToast(formatApiError(err), "error");
      } finally {
        isSubmitting = false;
        if (submitBtn.isConnected) {
          submitBtn.disabled = false;
        }
      }
    });
  };

  modal.open("Вход в Bboard", "", { onClose: clearActiveTimer });
  renderLoginView(initialEmail);
}

function openRegisterModal() {
  let activeClearTimer = null;
  let isSubmitting = false;

  // Границы возраста 14–100 лет для input[type=date]; считаем в UTC,
  // чтобы совпадать с валидацией домена (time.Now().UTC()) на границе суток
  const now = new Date();
  const isoUtcDate = (yearOffset) => {
    const pad = (n) => String(n).padStart(2, "0");
    const d = new Date(Date.UTC(now.getUTCFullYear() + yearOffset, now.getUTCMonth(), now.getUTCDate()));
    return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
  };
  const minBirthDate = isoUtcDate(-100);
  const maxBirthDate = isoUtcDate(-14);

  modal.open(
    "Регистрация",
    `
    <form id="registerForm">
      <div class="form-group"><label>Имя</label><input class="input" name="name" required /></div>
      <div class="form-group">
        <label>Дата рождения * (от 14 до 100 лет)</label>
        <input class="input" type="date" name="birth_date" min="${minBirthDate}" max="${maxBirthDate}" required />
      </div>
      <div class="form-group">
        <label>Email</label>
        <div class="email-code-row">
          <input class="input" type="email" name="email" required />
          <button class="btn btn-secondary" id="sendRegisterCodeBtn" type="button">Отправить код</button>
        </div>
        <div id="registerCodeStatus" class="form-hint"></div>
      </div>
      <div class="form-group"><label>Код подтверждения из письма</label><input class="input" name="code" inputmode="numeric" maxlength="6" pattern="\\d{6}" placeholder="6 цифр" required /></div>
      <div class="form-group"><label>Пароль (от 8 символов)</label><input class="input" type="password" name="password" minlength="8" required /></div>
      <div class="form-group"><label>Подтверждение пароля</label><input class="input" type="password" name="password_confirm" minlength="8" required /></div>
      <button class="btn btn-primary" style="width:100%" type="submit">Создать аккаунт</button>
    </form>
  `,
    { onClose: () => activeClearTimer?.() }
  );

  const form = document.getElementById("registerForm");
  const emailInput = form.querySelector('input[name="email"]');
  const sendCodeBtn = document.getElementById("sendRegisterCodeBtn");
  const statusEl = document.getElementById("registerCodeStatus");
  const submitBtn = form.querySelector('button[type="submit"]');

  const { clearTimer } = setupEmailCodeSender({
    emailInput,
    sendCodeBtn,
    statusEl,
    sendRequest: (email) => api.sendRegisterCode(email),
    sentHintText: "Код отправлен на указанный email (действует 5 минут).",
  });
  activeClearTimer = clearTimer;

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (isSubmitting) return;
    const fd = new FormData(e.target);
    const payload = {
      name: String(fd.get("name") || "").trim(),
      email: String(fd.get("email") || "").trim(),
      birth_date: String(fd.get("birth_date") || "").trim(),
      code: String(fd.get("code") || "").trim(),
      password: String(fd.get("password") || ""),
      password_confirm: String(fd.get("password_confirm") || ""),
    };
    if (!payload.name) {
      showToast("Укажите имя", "error");
      return;
    }
    if (!payload.birth_date) {
      showToast("Укажите дату рождения", "error");
      return;
    }
    if (!/^\d{6}$/.test(payload.code)) {
      showToast("Введите 6-значный код подтверждения", "error");
      return;
    }
    if (payload.password.trim().length < 8) {
      showToast("Пароль должен содержать минимум 8 символов", "error");
      return;
    }
    if (payload.password !== payload.password_confirm) {
      showToast("Пароли не совпадают", "error");
      return;
    }

    isSubmitting = true;
    submitBtn.disabled = true;
    try {
      const res = await api.register(payload);
      clearTimer();
      store.setSession(res.access_token, res.user);
      modal.close();
      showToast("Аккаунт создан!", "success");
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    } finally {
      isSubmitting = false;
      if (submitBtn.isConnected) {
        submitBtn.disabled = false;
      }
    }
  });
}

// Обновить данные текущего пользователя в сессии (user-pill перерисуется подписчиком store)
function updateSessionUser(patch) {
  if (!store.state.user) return;
  store.setSession(store.state.token, { ...store.state.user, ...patch });
}

// Сжатие изображения в JPEG до maxDim×maxDim средствами canvas (без сторонних библиотек)
function compressImageToJpeg(file, maxDim = 512, quality = 0.85) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      URL.revokeObjectURL(url);
      const scale = Math.min(1, maxDim / Math.max(img.width, img.height));
      const width = Math.max(1, Math.round(img.width * scale));
      const height = Math.max(1, Math.round(img.height * scale));
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext("2d");
      ctx.fillStyle = "#ffffff";
      ctx.fillRect(0, 0, width, height); // PNG с прозрачностью -> белый фон
      ctx.drawImage(img, 0, 0, width, height);
      canvas.toBlob(
        (blob) => {
          if (!blob) {
            reject(new Error("Не удалось сжать изображение"));
            return;
          }
          resolve(new File([blob], "avatar.jpg", { type: "image/jpeg" }));
        },
        "image/jpeg",
        quality
      );
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error("Не удалось прочитать изображение"));
    };
    img.src = url;
  });
}

// Софт-гейт даты рождения: сервер помечает ошибку кодом birth_date_required
function handleBirthDateGate(err) {
  if (err?.data?.code !== "birth_date_required") {
    return false;
  }
  showToast("Укажите дату рождения в настройках аккаунта", "error");
  openAccountSettingsModal();
  return true;
}

// Модалка «Настройки аккаунта»: аватар-файл, имя + дата рождения, смена пароля по email-коду
function openAccountSettingsModal() {
  if (!store.state.user) return;
  let activeClearTimer = null;

  const renderAvatarSection = () => {
    const section = document.getElementById("accountAvatarSection");
    if (!section) return;
    const u = store.state.user || {};
    section.innerHTML = `
      <h4>Аватар</h4>
      <div class="account-avatar-row">
        ${
          u.avatar_url
            ? `<img class="avatar-preview" src="${escapeHtml(u.avatar_url)}" alt="Аватар" />`
            : `<div class="avatar-preview">${escapeHtml((u.name || "?").slice(0, 1).toUpperCase())}</div>`
        }
        <div class="account-avatar-actions">
          <label class="btn btn-secondary btn-sm account-upload-label">
            Выбрать файл
            <input type="file" id="avatarFileInput" accept="image/*" hidden />
          </label>
          ${u.avatar_url ? `<button type="button" class="btn btn-danger-outline btn-sm" id="btnDeleteAvatar">Удалить аватар</button>` : ""}
        </div>
      </div>
      <div id="avatarStatus" class="form-hint"></div>
    `;

    const avatarInput = document.getElementById("avatarFileInput");
    const avatarStatus = document.getElementById("avatarStatus");
    avatarInput?.addEventListener("change", async () => {
      const file = avatarInput.files && avatarInput.files[0];
      if (!file) return;
      if (!file.type.startsWith("image/")) {
        showToast("Выберите файл изображения", "error");
        return;
      }
      avatarStatus.textContent = "Сжимаем изображение...";
      avatarStatus.className = "form-hint";
      try {
        const jpegFile = await compressImageToJpeg(file);
        avatarStatus.textContent = "Загружаем аватар...";
        const res = await api.uploadAccountAvatar(jpegFile);
        updateSessionUser({ avatar_url: res.avatar_url });
        avatarStatus.textContent = "";
        showToast("Аватар обновлён", "success");
        renderAvatarSection();
      } catch (err) {
        avatarStatus.textContent = "";
        showToast(formatApiError(err), "error");
      }
    });

    document.getElementById("btnDeleteAvatar")?.addEventListener("click", async () => {
      try {
        await api.deleteAccountAvatar();
        updateSessionUser({ avatar_url: "" });
        showToast("Аватар удалён", "success");
        renderAvatarSection();
      } catch (err) {
        showToast(formatApiError(err), "error");
      }
    });
  };

  // Границы возраста 14–100 лет для input[type=date]; считаем в UTC,
  // чтобы совпадать с валидацией домена (time.Now().UTC()) на границе суток
  const now = new Date();
  const isoUtcDate = (yearOffset) => {
    const pad = (n) => String(n).padStart(2, "0");
    const d = new Date(Date.UTC(now.getUTCFullYear() + yearOffset, now.getUTCMonth(), now.getUTCDate()));
    return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
  };
  const minBirthDate = isoUtcDate(-100);
  const maxBirthDate = isoUtcDate(-14);
  const u = store.state.user;

  modal.open(
    "Настройки аккаунта",
    `
    <section class="account-settings-section" id="accountAvatarSection"></section>

    <section class="account-settings-section">
      <h4>Имя и дата рождения</h4>
      <form id="accountProfileForm">
        <div class="form-group">
          <label>Имя *</label>
          <input class="input" name="name" value="${escapeHtml(u.name || "")}" maxlength="100" required />
        </div>
        <div class="form-group">
          <label>Дата рождения * (от 14 до 100 лет)</label>
          <input class="input" type="date" name="birth_date" min="${minBirthDate}" max="${maxBirthDate}"
            value="${escapeHtml(u.birth_date || "")}" required />
        </div>
        <button class="btn btn-primary" style="width:100%" type="submit">Сохранить</button>
      </form>
    </section>

    <section class="account-settings-section">
      <details class="cabinet-spoiler account-settings-spoiler">
        <summary>
          <span class="cabinet-spoiler-arrow" aria-hidden="true"></span>
          <span class="cabinet-spoiler-label" role="heading" aria-level="4">Смена пароля</span>
        </summary>
        <form id="accountPasswordForm">
          <div class="form-group">
            <label>Email</label>
            <div class="email-code-row">
              <input class="input" type="email" name="email" value="${escapeHtml(u.email || "")}" readonly tabindex="-1" />
              <button class="btn btn-secondary" id="sendPasswordCodeBtn" type="button">Отправить код</button>
            </div>
            <div id="passwordCodeStatus" class="form-hint"></div>
          </div>
          <div class="form-group"><label>Код из письма</label><input class="input" name="code" inputmode="numeric" maxlength="6" pattern="\\d{6}" placeholder="6 цифр" required /></div>
          <div class="form-group"><label>Новый пароль (от 8 символов)</label><input class="input" type="password" name="new_password" minlength="8" required /></div>
          <div class="form-group"><label>Подтверждение пароля</label><input class="input" type="password" name="new_password_confirm" minlength="8" required /></div>
          <button class="btn btn-primary" style="width:100%" type="submit">Сменить пароль</button>
        </form>
      </details>
    </section>
  `,
    { onClose: () => activeClearTimer?.() }
  );

  renderAvatarSection();

  const profileForm = document.getElementById("accountProfileForm");
  profileForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const name = String(fd.get("name") || "").trim();
    const birthDate = String(fd.get("birth_date") || "").trim();
    if (!name) {
      showToast("Укажите имя", "error");
      return;
    }
    if (!birthDate) {
      showToast("Укажите дату рождения", "error");
      return;
    }
    const submitBtn = profileForm.querySelector('button[type="submit"]');
    submitBtn.disabled = true;
    try {
      const updated = await api.updateAccountProfile({ name, birth_date: birthDate });
      updateSessionUser(updated);
      showToast("Профиль аккаунта сохранён", "success");
    } catch (err) {
      showToast(formatApiError(err), "error");
    } finally {
      if (submitBtn.isConnected) {
        submitBtn.disabled = false;
      }
    }
  });

  const passwordForm = document.getElementById("accountPasswordForm");
  const emailInput = passwordForm.querySelector('input[name="email"]');
  const sendCodeBtn = document.getElementById("sendPasswordCodeBtn");
  const statusEl = document.getElementById("passwordCodeStatus");
  const { clearTimer } = setupEmailCodeSender({
    emailInput,
    sendCodeBtn,
    statusEl,
    sendRequest: () => api.sendPasswordChangeCode(),
    sentHintText: "Код отправлен на ваш email (действует 5 минут).",
  });
  activeClearTimer = clearTimer;

  passwordForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const code = String(fd.get("code") || "").trim();
    const newPassword = String(fd.get("new_password") || "");
    const newPasswordConfirm = String(fd.get("new_password_confirm") || "");
    if (!/^\d{6}$/.test(code)) {
      showToast("Введите 6-значный код подтверждения", "error");
      return;
    }
    if (newPassword.trim().length < 8) {
      showToast("Пароль должен содержать минимум 8 символов", "error");
      return;
    }
    if (newPassword !== newPasswordConfirm) {
      showToast("Пароли не совпадают", "error");
      return;
    }

    const submitBtn = passwordForm.querySelector('button[type="submit"]');
    submitBtn.disabled = true;
    try {
      await api.confirmPasswordChange({ code, new_password: newPassword, new_password_confirm: newPasswordConfirm });
      clearTimer();
      modal.close();
      // Все сессии отозваны сервером — локальную тоже сбрасываем
      store.clearSession();
      showToast("Пароль изменён. Войдите с новым паролем", "success");
      openLoginModal();
    } catch (err) {
      showToast(formatApiError(err), "error");
    } finally {
      if (submitBtn.isConnected) {
        submitBtn.disabled = false;
      }
    }
  });
}

const MAX_TASK_PHOTOS = 3;
const MAX_TASK_PHOTO_BYTES = 5 * 1024 * 1024;
const ALLOWED_PHOTO_TYPES = new Set(["image/jpeg", "image/png", "image/webp"]);

function openTaskFormModal(existingTask = null) {
  const isEdit = Boolean(existingTask);
  const existingPhotos =
    isEdit && Array.isArray(existingTask.photos) ? [...existingTask.photos] : [];
  const markedForDeleteIds = new Set();
  const pendingFiles = []; // { file, objectUrl }

  const cleanupObjectUrls = () => {
    while (pendingFiles.length > 0) {
      const item = pendingFiles.pop();
      if (item?.objectUrl) {
        URL.revokeObjectURL(item.objectUrl);
      }
    }
  };

  modal.open(
    isEdit ? "Редактировать объявление" : "Новое объявление заказчика",
    `
    <form id="taskForm">
      <div class="form-group"><label>Заголовок</label><input class="input" name="title" placeholder="Например: Выкопать яму под септик" value="${isEdit ? escapeHtml(existingTask.title) : ""}" required /></div>
      <div class="form-group">
        <label>Категория</label>
        <select class="input" name="category">
          ${renderCategoryOptions(false, isEdit ? existingTask.category : "")}
        </select>
      </div>
      <div class="form-group"><label>Город</label><input class="input" name="city" value="${isEdit ? escapeHtml(existingTask.city || "") : "Астрахань"}" required /></div>
      <div class="form-group"><label>Район (необязательно)</label><input class="input" name="district" placeholder="Например: Советский" value="${isEdit ? escapeHtml(existingTask.district || "") : ""}" /></div>
      <div class="form-group">
        <label>Контактный телефон (необязательно)</label>
        <input class="input" name="contact_phone" placeholder="+79991234567" value="${isEdit ? escapeHtml(existingTask.contact_phone || "") : ""}" />
      </div>
      <div class="form-group">
        <label>Точный адрес (необязательно)</label>
        <input class="input" name="work_address" placeholder="Улица, дом, квартира" value="${isEdit ? escapeHtml(existingTask.work_address || "") : ""}" />
        <small style="color:var(--text-muted); font-size:12px; display:block; margin-top:4px;">
          Адрес и телефон увидит только выбранный исполнитель
        </small>
      </div>
      <div class="form-group"><label>Бюджет (₽)</label><input class="input" type="number" name="budget" value="${isEdit ? Number(existingTask.budget) : 3000}" min="0" required /></div>
      <div class="form-group"><label>Подробное описание</label><textarea class="textarea" name="description" rows="3" required>${isEdit ? escapeHtml(existingTask.description) : ""}</textarea></div>
      <div class="form-group">
        <label>Фотографии (<span id="taskPhotosCount">0</span> из ${MAX_TASK_PHOTOS})</label>
        <div class="photo-upload-box">
          <input class="input" type="file" id="taskPhotosInput" accept="image/jpeg,image/png,image/webp" multiple />
          <small style="color:var(--text-muted); font-size:12px; display:block; margin-top:4px;">
            До 3 фото (JPG, PNG, WebP, до 5 МБ каждое)
          </small>
          <div id="taskPhotoPreviews" class="photo-preview-grid"></div>
        </div>
      </div>
      <button class="btn btn-primary" style="width:100%" type="submit">${isEdit ? "Сохранить изменения" : "Опубликовать"}</button>
    </form>
  `,
    { onClose: cleanupObjectUrls }
  );

  const previewsContainer = document.getElementById("taskPhotoPreviews");
  const countEl = document.getElementById("taskPhotosCount");
  const fileInput = document.getElementById("taskPhotosInput");

  const getActiveExisting = () =>
    existingPhotos.filter((p) => !markedForDeleteIds.has(p.id));

  const renderPhotoPreviews = () => {
    const activeExisting = getActiveExisting();
    const total = activeExisting.length + pendingFiles.length;
    if (countEl) {
      countEl.textContent = String(total);
    }
    if (fileInput) {
      fileInput.disabled = total >= MAX_TASK_PHOTOS;
    }
    if (!previewsContainer) return;

    const existingHtml = activeExisting
      .map(
        (p) => `
        <div class="photo-preview-item">
          <img src="${escapeHtml(p.url)}" alt="Фото объявления" />
          <button type="button" class="photo-remove-btn" data-remove-existing-photo="${p.id}" title="Удалить фото">×</button>
        </div>`
      )
      .join("");

    const pendingHtml = pendingFiles
      .map(
        (item, idx) => `
        <div class="photo-preview-item">
          <img src="${escapeHtml(item.objectUrl)}" alt="Новое фото" />
          <button type="button" class="photo-remove-btn" data-remove-pending-photo="${idx}" title="Убрать фото">×</button>
        </div>`
      )
      .join("");

    previewsContainer.innerHTML = existingHtml + pendingHtml;
  };

  renderPhotoPreviews();

  if (fileInput) {
    fileInput.addEventListener("change", () => {
      const selected = Array.from(fileInput.files || []);
      fileInput.value = "";
      if (!selected.length) return;

      for (const file of selected) {
        const currentTotal = getActiveExisting().length + pendingFiles.length;
        if (currentTotal >= MAX_TASK_PHOTOS) {
          showToast(`Можно прикрепить не более ${MAX_TASK_PHOTOS} фотографий`, "error");
          break;
        }
        if (!ALLOWED_PHOTO_TYPES.has(file.type)) {
          showToast(`Неподдерживаемый формат файла "${file.name}". Разрешены JPG, PNG, WebP`, "error");
          continue;
        }
        if (file.size <= 0 || file.size > MAX_TASK_PHOTO_BYTES) {
          showToast(`Файл "${file.name}" превышает 5 МБ или пуст`, "error");
          continue;
        }
        pendingFiles.push({
          file,
          objectUrl: URL.createObjectURL(file),
        });
      }
      renderPhotoPreviews();
    });
  }

  if (previewsContainer) {
    previewsContainer.addEventListener("click", (e) => {
      const existingBtn = e.target.closest("[data-remove-existing-photo]");
      if (existingBtn) {
        markedForDeleteIds.add(Number(existingBtn.dataset.removeExistingPhoto));
        renderPhotoPreviews();
        return;
      }
      const pendingBtn = e.target.closest("[data-remove-pending-photo]");
      if (pendingBtn) {
        const idx = Number(pendingBtn.dataset.removePendingPhoto);
        const [removed] = pendingFiles.splice(idx, 1);
        if (removed?.objectUrl) {
          URL.revokeObjectURL(removed.objectUrl);
        }
        renderPhotoPreviews();
      }
    });
  }

  const taskFormEl = document.getElementById("taskForm");
  const submitBtn = taskFormEl?.querySelector('button[type="submit"]');
  const defaultSubmitText = submitBtn?.textContent || "";
  let isSubmitting = false;

  taskFormEl.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (isSubmitting) return;

    const fd = new FormData(e.target);

    let contactPhone = "";
    try {
      contactPhone = normalizePhone(fd.get("contact_phone"), false);
    } catch (validationErr) {
      showToast(validationErr.message, "error");
      return;
    }

    const payload = {
      title: fd.get("title"),
      category: fd.get("category"),
      city: fd.get("city"),
      district: (fd.get("district") || "").trim(),
      contact_phone: contactPhone,
      work_address: (fd.get("work_address") || "").trim(),
      budget: Number(fd.get("budget")),
      description: fd.get("description"),
    };

    isSubmitting = true;
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = "Сохранение...";
    }

    try {
      if (isEdit) {
        const updated = await api.updateTask(existingTask.id, payload);
        syncTaskDetailSnapshot(updated);
        const deletedIds = [];
        let uploadedPhotos = [];
        try {
          for (const photoId of markedForDeleteIds) {
            await api.deleteTaskPhoto(existingTask.id, photoId);
            deletedIds.push(photoId);
          }
          if (pendingFiles.length > 0) {
            uploadedPhotos = await api.uploadTaskPhotos(
              existingTask.id,
              pendingFiles.map((item) => item.file)
            );
          }
          showToast("Объявление обновлено!", "success");
        } catch (photoErr) {
          // Частичный успех фиксируем в снапшоте best-effort: что успело
          // удалиться — удалено; при падении загрузки новых фото не добавляем
          syncTaskDetailPhotos(existingTask.id, {
            removedIds: deletedIds,
            addedPhotos: uploadedPhotos,
          });
          if (photoErr?.status === 403) {
            modal.close();
            await handleForbiddenSync(photoErr);
          } else {
            if (deletedIds.length) {
              await loadData();
            }
            modal.close();
            if (!deletedIds.length) {
              loadData();
            }
          }
          showToast(`Объявление сохранено, но ошибка с фото: ${formatApiError(photoErr)}`, "error");
          return;
        }
        // Фото в снапшоте детальной карточки держим актуальными
        syncTaskDetailPhotos(existingTask.id, {
          removedIds: deletedIds,
          addedPhotos: uploadedPhotos,
        });
      } else {
        const created = await api.createTask(payload);
        if (pendingFiles.length > 0) {
          try {
            await api.uploadTaskPhotos(
              created.id,
              pendingFiles.map((item) => item.file)
            );
            showToast("Объявление и фотографии опубликованы!", "success");
          } catch (uploadErr) {
            showToast(
              `Объявление создано, но фото не загрузились: ${formatApiError(uploadErr)}. Их можно добавить через редактирование.`,
              "error"
            );
            modal.close();
            loadData();
            return;
          }
        } else {
          showToast("Объявление опубликовано!", "success");
        }
      }
      modal.close();
      loadData();
    } catch (err) {
      if (isEdit && err?.status === 403) {
        modal.close();
        await handleForbiddenSync(err);
      }
      if (handleBirthDateGate(err)) {
        return;
      }
      showToast(formatApiError(err), "error");
    } finally {
      isSubmitting = false;
      if (submitBtn) {
        submitBtn.disabled = false;
        submitBtn.textContent = defaultSubmitText;
      }
    }
  });
}

function openTaskPhotosModal(taskId, fallbackTask = null, startIndex = 0) {
  // fallbackTask: задача из снапшота детальной карточки, когда она покинула
  // списки после мутации (например, отмена при фильтре «Открытые»)
  const task = findTask(taskId) || fallbackTask;
  if (!task || !Array.isArray(task.photos) || task.photos.length === 0) {
    return;
  }

  const photos = task.photos;
  const requestedIndex = Number(startIndex) || 0;
  let currentIndex = Math.max(0, Math.min(requestedIndex, photos.length - 1));

  const renderGallery = () => {
    const active = photos[currentIndex];
    const controlsHtml =
      photos.length > 1
        ? `
          <div class="gallery-controls">
            <button type="button" class="btn btn-secondary btn-sm" id="galleryPrevBtn">← Предыдущее</button>
            <span style="font-size:13px; color:var(--text-secondary);">Фото ${currentIndex + 1} из ${photos.length}</span>
            <button type="button" class="btn btn-secondary btn-sm" id="galleryNextBtn">Следующее →</button>
          </div>
          <div class="gallery-thumbs">
            ${photos
              .map(
                (p, idx) => `
                <button type="button" class="gallery-thumb${idx === currentIndex ? " active" : ""}" data-gallery-idx="${idx}">
                  <img src="${escapeHtml(p.url)}" alt="Миниатюра ${idx + 1}" />
                </button>`
              )
              .join("")}
          </div>
        `
        : `<div style="margin-top:8px; font-size:13px; color:var(--text-secondary);">Фото 1 из 1</div>`;

    modal.open(
      task.title,
      `
      <div class="gallery-stage">
        <img class="gallery-img" src="${escapeHtml(active.url)}" alt="${escapeHtml(task.title)}" />
        ${controlsHtml}
      </div>
    `
    );

    const prevBtn = document.getElementById("galleryPrevBtn");
    const nextBtn = document.getElementById("galleryNextBtn");
    if (prevBtn) {
      prevBtn.addEventListener("click", () => {
        currentIndex = (currentIndex - 1 + photos.length) % photos.length;
        renderGallery();
      });
    }
    if (nextBtn) {
      nextBtn.addEventListener("click", () => {
        currentIndex = (currentIndex + 1) % photos.length;
        renderGallery();
      });
    }
    document.querySelectorAll("[data-gallery-idx]").forEach((thumbBtn) => {
      thumbBtn.addEventListener("click", () => {
        currentIndex = Number(thumbBtn.dataset.galleryIdx);
        renderGallery();
      });
    });
  };

  renderGallery();
}

function openServiceFormModal(existingService = null, { isModeration = false, onSuccess = null } = {}) {
  const isEdit = Boolean(existingService);
  const takenCategories = isModeration
    ? new Set()
    : new Set(
        (store.state.myServices || [])
          .filter((s) => s.is_active && (!isEdit || s.id !== existingService.id))
          .map((s) => s.category)
      );

  const selectedCategory = isEdit
    ? existingService.category
    : CATEGORIES.find((c) => !takenCategories.has(c.value))?.value || "";

  const categoryOptionsHtml = CATEGORIES.map(({ value, label }) => {
    const isTaken = takenCategories.has(value);
    const isSelected = value === selectedCategory;
    const isDisabled = isTaken && !(isEdit && isSelected);
    return `<option value="${value}"${isSelected ? " selected" : ""}${isDisabled ? " disabled" : ""}>${label}${isTaken ? " (уже есть активная)" : ""}</option>`;
  }).join("");

  modal.open(
    isEdit ? "Редактировать анкету услуги" : "Новая анкета услуги",
    `
    <form id="serviceForm">
      <div class="form-group">
        <label>Категория *</label>
        <select class="input" name="category" required>
          ${categoryOptionsHtml}
        </select>
      </div>
      <div class="form-group">
        <label>Заголовок услуги *</label>
        <input class="input" name="title" placeholder="Например: Электромонтаж под ключ" value="${isEdit ? escapeHtml(existingService.title) : ""}" required />
      </div>
      <div class="form-group">
        <label>Минимальная цена / ставка (₽) *</label>
        <input class="input" type="number" name="price" value="${isEdit ? Number(existingService.price) : 1500}" min="0" required />
      </div>
      <div class="form-group">
        <label>Описание опыта в этой сфере</label>
        <textarea class="textarea" name="experience_description" rows="3" placeholder="Опыт работы, инструмент, гарантия...">${isEdit ? escapeHtml(existingService.experience_description || "") : ""}</textarea>
      </div>
      ${
        isEdit
          ? `<label class="switch-row">
               <input type="checkbox" name="is_active" ${existingService.is_active ? "checked" : ""} />
               <span>Анкета активна и видна в каталоге</span>
             </label>`
          : ""
      }
      <button class="btn btn-primary" style="width:100%" type="submit">${isEdit ? "Сохранить изменения" : "Создать услугу"}</button>
    </form>
  `
  );

  document.getElementById("serviceForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);

    const payload = {
      category: fd.get("category"),
      title: fd.get("title"),
      price: Number(fd.get("price")),
      experience_description: fd.get("experience_description") || "",
    };
    if (isEdit) {
      payload.is_active = fd.get("is_active") === "on";
    }

    try {
      if (isEdit) {
        await api.updateMasterService(existingService.id, payload);
        showToast("Анкета услуги обновлена!", "success");
      } else {
        await api.createMasterService(payload);
        showToast("Анкета услуги добавлена!", "success");
      }
      if (onSuccess) {
        await onSuccess();
      } else {
        modal.close();
      }
      loadData();
    } catch (err) {
      if (isModeration && err?.status === 403) {
        modal.close();
        await handleForbiddenSync(err);
      }
      showToast(formatApiError(err), "error");
    }
  });
}

async function openMasterProfileModal(profileId) {
  try {
    const data = await api.getPublicMasterProfile(profileId);
    const p = data.profile;
    const services = data.services || [];
    const reviews = data.reviews || [];
    lastOpenedProfileServices = services;

    const modAccess = isModOrAdmin(store.state.user);

    const avatarHtml = p.avatar_url
      ? `<img class="profile-avatar" src="${escapeHtml(p.avatar_url)}" alt="${escapeHtml(p.display_name)}" />`
      : `<div class="profile-avatar">${escapeHtml((p.display_name || "М").slice(0, 1).toUpperCase())}</div>`;

    const contactsHtml = data.contacts_visible
      ? `
        <div class="task-contacts" style="margin-bottom:14px; padding:10px 12px; background:var(--bg-subtle, #f8fafc); border:1px solid var(--border, #e2e8f0); border-radius:8px; font-size:13px;">
          <div><strong>Контакты исполнителя:</strong></div>
          ${p.contact_phone ? `<div>📞 <a href="tel:${escapeHtml(p.contact_phone)}">${escapeHtml(p.contact_phone)}</a></div>` : ""}
          ${p.telegram ? `<div>✈️ Telegram: ${escapeHtml(p.telegram)}</div>` : ""}
        </div>
      `
      : `
        <div class="task-contacts" style="margin-bottom:14px; padding:10px 12px; background:var(--bg-subtle, #f8fafc); border:1px solid var(--border, #e2e8f0); border-radius:8px; font-size:13px; color:var(--text-secondary);">
          🔒 Контакты скрыты владельцем и откроются после назначения на заказ
        </div>
      `;

    const servicesHtml = services.length
      ? services
          .map(
            (s) => `
          <div class="service-item">
            <div class="card-top" style="margin-bottom:6px;">
              <span class="tag">${CATEGORY_LABELS[s.category] || escapeHtml(s.category)}</span>
              <strong>от ${Number(s.price).toLocaleString("ru-RU")} ₽</strong>
            </div>
            <div style="font-weight:600; margin-bottom:4px;">${escapeHtml(s.title)}</div>
            <div style="font-size:13px; color:var(--text-secondary); margin-bottom:8px;">${escapeHtml(s.experience_description || "")}</div>
            ${
              modAccess
                ? `<div style="display:flex; gap:8px;">
                     <button class="btn btn-secondary btn-sm" data-action="edit-profile-service" data-service-id="${s.id}" data-profile-id="${profileId}">Редактировать</button>
                     <button class="btn btn-danger-outline btn-sm" data-action="delete-profile-service" data-service-id="${s.id}" data-profile-id="${profileId}">Удалить</button>
                   </div>`
                : ""
            }
          </div>`
          )
          .join("")
      : `<p style="font-size:13px; color:var(--text-secondary);">Активных услуг пока нет.</p>`;

    const reviewsHtml = reviews.length
      ? reviews
          .map((rev) => renderReviewItem(rev, { showDeleteBtn: modAccess, profileId }))
          .join("")
      : `<p style="font-size:13px; color:var(--text-secondary);">Отзывов пока нет.</p>`;

    modal.open(
      "Профиль исполнителя",
      `
      <div class="profile-header">
        ${avatarHtml}
        <div>
          <h3 style="margin:0 0 4px;">${escapeHtml(p.display_name)}${p.age != null ? ` <span class="tag age-badge">${p.age} ${pluralYears(p.age)}</span>` : ""}</h3>
          <div style="font-size:13px; color:var(--text-secondary);">
            📍 ${escapeHtml(p.city || "Город не указан")}${p.district ? `, р-н ${escapeHtml(p.district)}` : ""}
          </div>
        </div>
      </div>

      <div class="profile-stats">
        <span class="tag rating-badge">${formatRating(p.rating_avg, p.reviews_count)}</span>
        <span class="tag status-completed">Выполнено заказов: ${Number(p.completed_orders_count || 0)}</span>
      </div>

      ${p.about ? `<p style="font-size:14px; color:var(--text-secondary); margin-bottom:14px;">${escapeHtml(p.about)}</p>` : ""}
      ${contactsHtml}

      <h4 style="margin:14px 0 8px;">Услуги исполнителя</h4>
      ${servicesHtml}

      <h4 style="margin:14px 0 8px;">Отзывы заказчиков (${reviews.length})</h4>
      ${reviewsHtml}
    `,
      {
        // Закрытие профиля (не замена другой модалкой) возвращает к контексту
        // открытия — например, к списку откликов, из которого профиль открыли
        onClose: (replaced) => {
          if (replaced) return;
          const restore = profileModalRestore;
          profileModalRestore = null;
          restore?.();
        },
      }
    );
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

function formatReviewDate(rev) {
  const created = rev?.created_at ? new Date(rev.created_at) : null;
  const updated = rev?.updated_at ? new Date(rev.updated_at) : null;
  const hasCreated = Boolean(created && !Number.isNaN(created.getTime()));
  const hasUpdated = Boolean(updated && !Number.isNaN(updated.getTime()));
  if (!hasCreated) return "";

  const formatted = created.toLocaleString("ru-RU", {
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
  const isEdited = hasUpdated && updated.getTime() > created.getTime() + 1000;
  return isEdited ? `${formatted} (изменён)` : formatted;
}

function renderReviewItem(
  rev,
  {
    showDeleteBtn = false,
    profileId = null,
    authorFallbackLabel = "Заказчик",
    deleteAction = "delete-review",
    reopenUserId = null,
  } = {}
) {
  const authorName = escapeHtml(rev.author_name || `${authorFallbackLabel} #${rev.author_user_id}`);
  const authorAvatar = rev.avatar_url
    ? `<img class="review-avatar" src="${escapeHtml(rev.avatar_url)}" alt="" />`
    : `<div class="review-avatar">${escapeHtml((rev.author_name || "?").slice(0, 1).toUpperCase())}</div>`;
  const taskTitle = escapeHtml(rev.task_title || `Заказ #${rev.task_id}`);
  const categoryLabel = rev.task_category
    ? CATEGORY_LABELS[rev.task_category] || escapeHtml(rev.task_category)
    : "";
  const dateText = formatReviewDate(rev);

  return `
    <div class="review-item">
      <div class="review-header">
        <div class="review-author">
          ${authorAvatar}
          <div>
            <strong>${authorName}</strong>
            ${dateText ? `<div class="review-date">${escapeHtml(dateText)}</div>` : ""}
          </div>
        </div>
        <span class="tag rating-badge">★ ${Number(rev.rating)}/5</span>
      </div>
      <div class="review-task-meta">
        ${categoryLabel ? `<span class="tag">${categoryLabel}</span>` : ""}
        <span>За работу: <span class="review-task-title">${taskTitle}</span></span>
      </div>
      ${rev.comment ? `<div style="font-size:13px; color:var(--text-secondary); margin-bottom:${showDeleteBtn ? "8px" : "0"};">${escapeHtml(rev.comment)}</div>` : ""}
      ${
        showDeleteBtn
          ? `<button class="btn btn-danger-outline btn-sm" type="button"
               data-action="${escapeHtml(deleteAction)}"
               data-review-id="${rev.id}"
               ${profileId ? `data-profile-id="${escapeHtml(String(profileId))}"` : ""}
               ${reopenUserId ? `data-reopen-user-id="${escapeHtml(String(reopenUserId))}"` : ""}>
               Удалить отзыв
             </button>`
          : ""
      }
    </div>
  `;
}

async function openMyReviewsModal() {
  try {
    const reviews = await api.getMyReviews();
    const list = Array.isArray(reviews) ? reviews : [];
    const reviewsHtml = list.length
      ? list.map((rev) => renderReviewItem(rev)).join("")
      : `<p style="font-size:14px; color:var(--text-secondary);">У вас пока нет отзывов.</p>`;

    modal.open(
      `Отзывы заказчиков (${list.length})`,
      `<div class="reviews-modal-list">${reviewsHtml}</div>`
    );
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

async function openBidModal(taskId, taskTitle, triggerBtn = null) {
  if (isCheckingBidProfile) return;
  isCheckingBidProfile = true;
  if (triggerBtn) {
    triggerBtn.disabled = true;
  }

  let hasActiveService = false;
  try {
    const res = await api.getMyMasterProfile();
    const profile = res?.profile || null;
    const services = Array.isArray(res?.services) ? res.services : [];
    store.setState({ myProfile: profile, myServices: services });
    hasActiveService = Boolean(profile && services.some((s) => s.is_active));
  } catch (err) {
    if (err.status === 404) {
      store.setState({ myProfile: null, myServices: [] });
      hasActiveService = false;
    } else {
      showToast(formatApiError(err), "error");
      return;
    }
  } finally {
    isCheckingBidProfile = false;
    if (triggerBtn && triggerBtn.isConnected) {
      triggerBtn.disabled = false;
    }
  }

  if (!hasActiveService) {
    modal.open(
      "Нужна анкета исполнителя",
      `
      <p style="font-size:14px; color:var(--text-secondary); margin-bottom:16px; line-height:1.5;">
        Чтобы откликнуться на заказ, создайте профиль исполнителя и добавьте хотя бы одну активную анкету услуги в разделе «Мой кабинет».
      </p>
      <button type="button" class="btn btn-primary" id="btnGoCabinetFromBid" style="width:100%">
        Перейти в Мой кабинет
      </button>
    `
    );
    document.getElementById("btnGoCabinetFromBid")?.addEventListener("click", () => {
      modal.close();
      store.setState({ activeTab: "cabinet" });
      loadData();
    });
    return;
  }

  modal.open(
    `Отклик на: ${taskTitle}`,
    `
    <form id="bidForm">
      <div class="form-group"><label>Ваша цена (₽, необязательно)</label><input class="input" type="number" name="proposed_price" placeholder="Например: 2500" min="0" /></div>
      <div class="form-group"><label>Комментарий заказчику (необязательно)</label><textarea class="textarea" name="comment" rows="3" placeholder="Опишите сроки и наличие инструмента..."></textarea></div>
      <button class="btn btn-primary" style="width:100%" type="submit">Отправить отклик</button>
    </form>
  `
  );

  const bidFormEl = document.getElementById("bidForm");
  const bidSubmitBtn = bidFormEl?.querySelector('button[type="submit"]');
  const defaultBidBtnText = bidSubmitBtn?.textContent || "Отправить отклик";
  let isSubmittingBid = false;

  bidFormEl.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (isSubmittingBid) return;
    const fd = new FormData(e.target);
    const rawPrice = (fd.get("proposed_price") || "").trim();

    isSubmittingBid = true;
    if (bidSubmitBtn) {
      bidSubmitBtn.disabled = true;
      bidSubmitBtn.textContent = "Отправка...";
    }

    try {
      await api.createBid(taskId, {
        proposed_price: rawPrice !== "" ? Number(rawPrice) : null,
        comment: (fd.get("comment") || "").trim(),
      });
      syncTaskDetailPatch(taskId, { my_bid: true });
      modal.close();
      showToast("Отклик отправлен заказчику!", "success");
      loadData(); // обновит ленту: task.my_bid=true скроет кнопку «Откликнуться»
    } catch (err) {
      if (handleBirthDateGate(err)) {
        return;
      }
      showToast(formatApiError(err), "error");
    } finally {
      isSubmittingBid = false;
      if (bidSubmitBtn && bidSubmitBtn.isConnected) {
        bidSubmitBtn.disabled = false;
        bidSubmitBtn.textContent = defaultBidBtnText;
      }
    }
  });
}

async function openViewBidsModal(taskId) {
  try {
    const bids = await api.listTaskBids(taskId);
    const task = findTask(taskId);
    const canAssign = Boolean(
      task && store.state.user && task.author_id === store.state.user.id && task.status === "open"
    );

    const listHtml = bids.length
      ? bids
          .map(
            (b) => `
          <div class="bid-item">
            <div class="bid-item-header">
              <span><strong>${escapeHtml(b.master_display_name || `Исполнитель #${b.master_profile_id}`)}</strong></span>
              <span>${b.proposed_price !== undefined && b.proposed_price !== null ? `${Number(b.proposed_price).toLocaleString("ru-RU")} ₽` : "Цена по договорённости"}</span>
            </div>
            <div style="font-size:12px; color:var(--text-secondary); margin-bottom:6px;">
              ${formatRating(b.master_rating_avg, b.master_reviews_count)} • Выполнено заказов: ${Number(b.master_completed_orders_count || 0)}
            </div>
            ${b.comment ? `<p style="font-size:14px; color:var(--text-secondary); margin-bottom:10px;">${escapeHtml(b.comment)}</p>` : ""}
            <div style="display:flex; gap:8px; flex-wrap:wrap;">
              <button class="btn btn-secondary btn-sm" data-action="view-master-profile" data-master-profile-id="${b.master_profile_id}" data-reopen-bids="${taskId}">
                Профиль исполнителя
              </button>
              ${
                canAssign
                  ? `<button class="btn btn-primary btn-sm" data-assign-task="${taskId}" data-assign-master="${b.master_profile_id}">
                       Выбрать исполнителя
                     </button>`
                  : ""
              }
            </div>
          </div>`
          )
          .join("")
      : `<p style="color:var(--text-secondary)">Пока никто из исполнителей не откликнулся на это объявление.</p>`;

    modal.open(`Отклики на задачу #${taskId}`, listHtml);

    document.querySelectorAll("[data-assign-master]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        // Значимое действие — подтверждаем, как остальные деструктивные/необратимые
        const taskTitle = findTask(btn.dataset.assignTask)?.title || `#${btn.dataset.assignTask}`;
        const approved = await confirmAction(
          `Назначить исполнителем на заказ «${taskTitle}»? Отменить назначение будет нельзя.`,
          { confirmText: "Назначить", danger: false }
        );
        // confirmAction заменяет модалку откликов — возвращаем её после отмены
        if (!approved) {
          await openViewBidsModal(btn.dataset.assignTask);
          return;
        }
        try {
          const updated = await api.assignMaster(btn.dataset.assignTask, btn.dataset.assignMaster);
          syncTaskDetailSnapshot(updated);
          modal.close();
          showToast("Исполнитель назначен! Задача переведена в статус «В работе».", "success");
          loadData();
        } catch (err) {
          showToast(formatApiError(err), "error");
        }
      });
    });
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

function openReviewFormModal(taskId, existingReview = null) {
  const isEdit = Boolean(existingReview);
  const currentRating = isEdit ? Number(existingReview.rating) : 5;
  const ratingOptions = [5, 4, 3, 2, 1]
    .map((val) => `<option value="${val}"${val === currentRating ? " selected" : ""}>${"★".repeat(val)} (${val})</option>`)
    .join("");

  modal.open(
    isEdit ? "Редактировать отзыв" : "Оставить отзыв об исполнителе",
    `
    <form id="reviewForm">
      <div class="form-group">
        <label>Оценка *</label>
        <select class="input" name="rating" required>
          ${ratingOptions}
        </select>
      </div>
      <div class="form-group">
        <label>Комментарий</label>
        <textarea class="textarea" name="comment" rows="3" maxlength="2000" placeholder="Поделитесь впечатлением о выполненной работе">${isEdit ? escapeHtml(existingReview.comment || "") : ""}</textarea>
      </div>
      <button class="btn btn-primary" style="width:100%" type="submit">${isEdit ? "Сохранить отзыв" : "Опубликовать отзыв"}</button>
    </form>
  `
  );

  document.getElementById("reviewForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const payload = {
      rating: Number(fd.get("rating")),
      comment: (fd.get("comment") || "").trim(),
    };

    try {
      if (isEdit) {
        const updated = await api.updateReview(existingReview.id, payload);
        syncTaskDetailReview(taskId, "my_review", updated);
        showToast("Отзыв обновлён!", "success");
      } else {
        const created = await api.createReview(taskId, payload);
        syncTaskDetailReview(taskId, "my_review", created);
        showToast("Отзыв опубликован!", "success");
      }
      modal.close();
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    }
  });
}

async function loadMyCustomerReviews() {
  try {
    const data = await api.getMyCustomerReviews();
    // Данные нужны только модалкам — обновляем стор «тихо», чтобы не ломать анимацию флипа
    store.setState({ myCustomerReviews: data }, { silent: true });
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

function openCustomerReviewFormModal(taskId, existingReview = null) {
  const isEdit = Boolean(existingReview);
  const currentRating = isEdit ? Number(existingReview.rating) : 5;
  const ratingOptions = [5, 4, 3, 2, 1]
    .map((val) => `<option value="${val}"${val === currentRating ? " selected" : ""}>${"★".repeat(val)} (${val})</option>`)
    .join("");

  modal.open(
    isEdit ? "Редактировать отзыв о заказчике" : "Оставить отзыв о заказчике",
    `
    <form id="customerReviewForm">
      <div class="form-group">
        <label>Оценка *</label>
        <select class="input" name="rating" required>
          ${ratingOptions}
        </select>
      </div>
      <div class="form-group">
        <label>Комментарий</label>
        <textarea class="textarea" name="comment" rows="3" maxlength="2000" placeholder="Поделитесь впечатлением о заказчике">${isEdit ? escapeHtml(existingReview.comment || "") : ""}</textarea>
      </div>
      <button class="btn btn-primary" style="width:100%" type="submit">${isEdit ? "Сохранить отзыв" : "Опубликовать отзыв"}</button>
    </form>
  `
  );

  document.getElementById("customerReviewForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const payload = {
      rating: Number(fd.get("rating")),
      comment: (fd.get("comment") || "").trim(),
    };

    try {
      if (isEdit) {
        const updated = await api.updateCustomerReview(existingReview.id, payload);
        syncTaskDetailReview(taskId, "my_customer_review", updated);
        showToast("Отзыв о заказчике обновлён!", "success");
      } else {
        const created = await api.createCustomerReview(taskId, payload);
        syncTaskDetailReview(taskId, "my_customer_review", created);
        showToast("Отзыв о заказчике опубликован!", "success");
      }
      modal.close();
      store.setState({ myCustomerReviews: null });
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    }
  });
}

async function openMyCustomerReviewsModal() {
  try {
    if (!store.state.myCustomerReviews) {
      await loadMyCustomerReviews();
    }
    const data = store.state.myCustomerReviews;
    const reviews = Array.isArray(data?.reviews) ? data.reviews : [];
    const reviewsHtml = reviews.length
      ? reviews
          .map((rev) =>
            renderReviewItem(rev, {
              authorFallbackLabel: "Исполнитель",
              deleteAction: "delete-customer-review",
            })
          )
          .join("")
      : `<p style="font-size:14px; color:var(--text-secondary);">О вас пока нет отзывов от исполнителей.</p>`;

    modal.open(
      `Отзывы исполнителей (${reviews.length})`,
      `<div class="reviews-modal-list">${reviewsHtml}</div>`
    );
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

// Публичная модалка «Отзывы о заказчике» (доступна и гостям)
async function openCustomerReviewsModal(userId) {
  try {
    const data = await api.listCustomerReviews(userId);
    const reviews = Array.isArray(data?.reviews) ? data.reviews : [];
    const customer = data?.customer || {};
    const modAccess = isModOrAdmin(store.state.user);

    const reviewsHtml = reviews.length
      ? reviews
          .map((rev) =>
            renderReviewItem(rev, {
              authorFallbackLabel: "Исполнитель",
              deleteAction: "delete-customer-review",
              showDeleteBtn: modAccess,
              reopenUserId: userId,
            })
          )
          .join("")
      : `<p style="font-size:13px; color:var(--text-secondary);">Отзывов о заказчике пока нет.</p>`;

    const customerAvatarHtml = customer.avatar_url
      ? `<img class="profile-avatar" src="${escapeHtml(customer.avatar_url)}" alt="" />`
      : `<div class="profile-avatar">${escapeHtml((customer.name || "?").slice(0, 1).toUpperCase())}</div>`;

    modal.open(
      `Отзывы о заказчике ${customer.name ? escapeHtml(customer.name) : `#${userId}`}`,
      `
      <div class="profile-header">
        ${customerAvatarHtml}
        <div>
          <h3 style="margin:0 0 2px; font-size:16px;">${customer.name ? escapeHtml(customer.name) : `Заказчик #${userId}`}</h3>
          <span class="tag rating-badge">${escapeHtml(formatRating(customer.customer_rating_avg, customer.customer_reviews_count))}</span>
        </div>
      </div>
      <div class="reviews-modal-list">${reviewsHtml}</div>
    `
    );
  } catch (err) {
    showToast(formatApiError(err), "error");
  }
}

// --- Global Event Delegation ---
document.addEventListener("click", async (e) => {
  const target = e.target.closest("button");
  if (!target) return;

  if (target.dataset.tab) {
    store.setState({ activeTab: target.dataset.tab });
    loadData();
  } else if (target.id === "btnOpenLogin") {
    openLoginModal();
  } else if (target.id === "btnOpenRegister") {
    openRegisterModal();
  } else if (target.id === "btnAccountSettings") {
    openAccountSettingsModal();
  } else if (target.id === "btnLogout") {
    try {
      await api.logout();
    } catch {
      // Локальную сессию сбрасываем даже при сетевой ошибке
    } finally {
      store.clearSession();
      showToast("Вы вышли из аккаунта");
      loadData();
    }
  } else if (target.id === "btnOpenCreateTask") {
    openTaskFormModal();
  } else if (target.id === "btnGoCabinet") {
    store.setState({ activeTab: "cabinet" });
    loadData();
  } else if (target.id === "btnAddService") {
    // Кнопка живёт в <summary> спойлера: отменяем нативный toggle, чтобы клик не сворачивал его
    e.preventDefault();
    openServiceFormModal();
  } else if (target.id === "btnDeleteMyProfile") {
    if (!(await confirmAction("Вы уверены, что хотите удалить свою анкету исполнителя?", { confirmText: "Удалить" }))) {
      return;
    }
    try {
      await api.deleteMyMasterProfile();
      showToast("Анкета исполнителя удалена", "success");
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    }
  } else if (target.id === "btnApplyFilters") {
    store.setState({
      filters: {
        category: document.getElementById("filterCategory").value,
        city: document.getElementById("filterCity").value,
        status: document.getElementById("filterStatus").value,
      },
    });
    loadData();
  } else if (target.dataset.action === "view-master-profile") {
    // Из модалки откликов: закрытие профиля вернёт список откликов
    profileModalRestore = target.dataset.reopenBids
      ? () => openViewBidsModal(target.dataset.reopenBids)
      : null;
    openMasterProfileModal(target.dataset.masterProfileId);
  } else if (target.dataset.action === "open-my-reviews") {
    openMyReviewsModal();
  } else if (target.dataset.action === "toggle-cabinet-card") {
    const card = target.closest(".cabinet-flip");
    if (!card) return;
    const cardKey = target.dataset.cardKey;
    // Переворот делаем напрямую в DOM; setState «тихий», иначе полный re-render сломает CSS-анимацию
    flipCardOpen(card);
    store.setState({ cabinetOpenCard: cardKey }, { silent: true });
    if (cardKey === "customer" && store.state.myCustomerReviews === null) {
      loadMyCustomerReviews();
    }
    card.scrollIntoView({ behavior: prefersReducedMotion() ? "auto" : "smooth", block: "start" });
  } else if (target.dataset.action === "close-cabinet-card") {
    const card = target.closest(".cabinet-flip");
    if (!card) return;
    // Перед закрытием фиксируем введённый черновик формы (для будущих перерендеров)
    const profileDraft = saveProfileDraftFromForm();
    flipCardClose(card);
    store.setState({ cabinetOpenCard: null, profileDraft }, { silent: true });
  } else if (target.dataset.action === "open-my-customer-reviews") {
    openMyCustomerReviewsModal();
  } else if (target.dataset.action === "view-customer-reviews") {
    openCustomerReviewsModal(target.dataset.userId);
  } else if (target.dataset.action === "create-customer-review") {
    openCustomerReviewFormModal(Number(target.dataset.taskId));
  } else if (target.dataset.action === "edit-customer-review") {
    const task = findTask(target.dataset.taskId);
    if (task?.my_customer_review) {
      openCustomerReviewFormModal(task.id, task.my_customer_review);
    }
  } else if (target.dataset.action === "delete-customer-review") {
    const reopenUserId = target.dataset.reopenUserId;
    const approved = await confirmAction("Удалить этот отзыв о заказчике?", { confirmText: "Удалить" });
    if (reopenUserId) {
      await openCustomerReviewsModal(reopenUserId); // возвращаем модалку отзывов и после отмены
    }
    if (!approved) {
      return;
    }
    try {
      await api.deleteCustomerReview(target.dataset.reviewId);
      clearTaskDetailReview("my_customer_review", target.dataset.reviewId);
      showToast("Отзыв о заказчике удалён");
      store.setState({ myCustomerReviews: null });
      if (reopenUserId) {
        await openCustomerReviewsModal(reopenUserId);
      }
      loadData();
    } catch (err) {
      if (err?.status === 403) {
        modal.close();
        await handleForbiddenSync(err);
      }
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "edit-service") {
    const svcId = Number(target.dataset.serviceId);
    const svc = (store.state.myServices || []).find((item) => item.id === svcId);
    if (svc) {
      openServiceFormModal(svc);
    }
  } else if (target.dataset.action === "delete-service") {
    if (!(await confirmAction("Удалить эту анкету услуги?", { confirmText: "Удалить" }))) {
      return;
    }
    try {
      await api.deleteMasterService(target.dataset.serviceId);
      showToast("Анкета услуги удалена", "success");
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "edit-any-service") {
    const svcId = Number(target.dataset.serviceId);
    const svc = (store.state.masters || []).find((item) => item.id === svcId);
    if (svc) {
      openServiceFormModal(svc, { isModeration: true });
    }
  } else if (target.dataset.action === "delete-any-service") {
    if (!(await confirmAction("Удалить эту анкету услуги исполнителя?", { confirmText: "Удалить" }))) {
      return;
    }
    try {
      await api.deleteMasterService(target.dataset.serviceId);
      showToast("Анкета услуги удалена", "success");
      loadData();
    } catch (err) {
      await handleForbiddenSync(err);
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "edit-profile-service") {
    const svcId = Number(target.dataset.serviceId);
    const profileId = target.dataset.profileId;
    const svc = lastOpenedProfileServices.find((item) => item.id === svcId);
    if (svc) {
      openServiceFormModal(svc, {
        isModeration: true,
        onSuccess: async () => {
          await openMasterProfileModal(profileId);
        },
      });
    }
  } else if (target.dataset.action === "delete-profile-service") {
    const profileId = target.dataset.profileId;
    const approved = await confirmAction("Удалить эту анкету услуги исполнителя?", { confirmText: "Удалить" });
    if (!approved) {
      await openMasterProfileModal(profileId); // возвращаем модалку профиля и после отмены
      return;
    }
    try {
      await api.deleteMasterService(target.dataset.serviceId);
      showToast("Анкета услуги удалена", "success");
      await openMasterProfileModal(profileId);
      loadData();
    } catch (err) {
      if (err?.status === 403) {
        modal.close();
        await handleForbiddenSync(err);
      }
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "open-task-detail") {
    const taskId = Number(target.dataset.taskId);
    const task = findTask(taskId);
    if (!task) return;
    store.setState({ openTaskDetailId: taskId, openTaskDetailTask: task });
    // setState синхронно перерисовывает grid — кнопка «← Назад» уже в DOM
    document.getElementById("taskDetailBackBtn")?.focus();
  } else if (target.dataset.action === "close-task-detail") {
    closeTaskDetail();
  } else if (target.dataset.action === "view-task-photos") {
    // Миниатюра детальной карточки: если задача покинула списки, фото берём из
    // снапшота; data-photo-idx открывает галерею на нажатой миниатюре
    const photoTaskId = Number(target.dataset.taskId);
    const fromSnapshot =
      store.state.openTaskDetailId != null && photoTaskId === Number(store.state.openTaskDetailId)
        ? store.state.openTaskDetailTask
        : null;
    openTaskPhotosModal(photoTaskId, fromSnapshot, target.dataset.photoIdx);
  } else if (target.dataset.action === "open-bid") {
    openBidModal(target.dataset.taskId, target.dataset.taskTitle, target);
  } else if (target.dataset.action === "view-bids") {
    openViewBidsModal(target.dataset.taskId);
  } else if (target.dataset.action === "edit-task") {
    const taskId = Number(target.dataset.taskId);
    const task = findTask(taskId);
    if (task) {
      openTaskFormModal(task);
    }
  } else if (target.dataset.action === "delete-task") {
    const taskId = Number(target.dataset.taskId);
    const task = findTask(taskId);
    const isModDelete = task && store.state.user && task.author_id !== store.state.user.id;
    const msg = isModDelete
      ? "Вы удаляете чужое объявление как модератор. Это действие необратимо. Продолжить?"
      : "Вы уверены, что хотите удалить это объявление?";
    if (!(await confirmAction(msg, { confirmText: "Удалить" }))) {
      return;
    }
    try {
      await api.deleteTask(taskId);
      // Удалённый заказ не существует — детальная карточка закрывается (п.4.3 ТЗ)
      if (Number(store.state.openTaskDetailId) === taskId) {
        closeTaskDetail();
      }
      showToast("Объявление удалено", "success");
      loadData();
    } catch (err) {
      await handleForbiddenSync(err);
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "mark-completed") {
    try {
      const updated = await api.markTaskCompleted(target.dataset.taskId);
      syncTaskDetailSnapshot(updated);
      showToast("Задача отмечена выполненной! Ожидается подтверждение заказчика.", "success");
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "complete-task") {
    try {
      const updated = await api.completeTask(target.dataset.taskId);
      syncTaskDetailSnapshot(updated);
      showToast("Задача успешно завершена!", "success");
      loadData();
    } catch (err) {
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "cancel-task") {
    const taskId = Number(target.dataset.taskId);
    const task = findTask(taskId);
    const isModCancel = task && store.state.user && task.author_id !== store.state.user.id;
    const confirmMsg = isModCancel
      ? "Вы отменяете чужое объявление как модератор. Продолжить?"
      : "Вы уверены, что хотите отменить это объявление?";
    if (!(await confirmAction(confirmMsg, { confirmText: "Отменить заказ" }))) {
      return;
    }
    try {
      const updated = await api.cancelTask(taskId);
      syncTaskDetailSnapshot(updated);
      showToast("Задача отменена");
      loadData();
    } catch (err) {
      await handleForbiddenSync(err);
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "create-review") {
    openReviewFormModal(Number(target.dataset.taskId));
  } else if (target.dataset.action === "edit-review") {
    const taskId = Number(target.dataset.taskId);
    const task = findTask(taskId);
    if (task?.my_review) {
      openReviewFormModal(taskId, task.my_review);
    }
  } else if (target.dataset.action === "delete-review") {
    const profileId = target.dataset.profileId;
    const approved = await confirmAction("Удалить этот отзыв?", { confirmText: "Удалить" });
    if (profileId) {
      await openMasterProfileModal(profileId); // возвращаем модалку профиля и после отмены
    }
    if (!approved) {
      return;
    }
    try {
      await api.deleteReview(target.dataset.reviewId);
      clearTaskDetailReview("my_review", target.dataset.reviewId);
      showToast("Отзыв удалён");
      if (profileId) {
        await openMasterProfileModal(profileId);
      }
      loadData();
    } catch (err) {
      if (err?.status === 403) {
        if (profileId) {
          modal.close();
        }
        await handleForbiddenSync(err);
      }
      showToast(formatApiError(err), "error");
    }
  } else if (target.dataset.action === "set-user-role") {
    const userId = target.dataset.userId;
    const role = target.dataset.role;
    const confirmText =
      role === "moderator"
        ? "Назначить этого пользователя модератором?"
        : "Снять права модератора с этого пользователя?";
    if (!(await confirmAction(confirmText, { confirmText: "Сохранить", danger: false }))) {
      return;
    }
    try {
      await api.updateUserRole(userId, role);
      showToast("Роль пользователя обновлена", "success");
      loadData();
    } catch (err) {
      await handleForbiddenSync(err);
      showToast(formatApiError(err), "error");
    }
  }
});

// Esc закрывает детальную карточку, Tab не выпускает фокус из оверлея
// (честный aria-modal: фон недоступен с клавиатуры). При открытой модалке
// оверлей не трогаем — модалка лежит поверх, и работать надо было бы с ней.
document.addEventListener("keydown", (e) => {
  const overlay = document.querySelector(".task-detail-overlay");
  if (!overlay) return;
  const modalOpen = !document.getElementById("modalBackdrop").classList.contains("hidden");
  if (modalOpen) return;
  if (e.key === "Escape") {
    closeTaskDetail();
    return;
  }
  if (e.key !== "Tab") return;
  const focusables = Array.from(
    overlay.querySelectorAll("button, [href], input, select, textarea, [tabindex]:not([tabindex='-1'])")
  ).filter((el) => !el.disabled && el.offsetParent !== null);
  if (!focusables.length) return;
  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  const inside = overlay.contains(document.activeElement);
  if (e.shiftKey && (!inside || document.activeElement === first)) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && (!inside || document.activeElement === last)) {
    e.preventDefault();
    first.focus();
  }
});

const filterCategorySelect = document.getElementById("filterCategory");
if (filterCategorySelect) {
  filterCategorySelect.innerHTML = renderCategoryOptions(true);
}

async function validateSessionOnStartup() {
  if (!store.state.token) return;
  try {
    const meUser = await api.me();
    if (meUser && meUser.id) {
      store.setSession(store.state.token, meUser);
    }
  } catch {
    // При протухшем refresh_token сессия уже сброшена в unauthorizedHandler
  }
}

// Initial render & fetch
(async function initApp() {
  renderNavbar(store.state);
  await validateSessionOnStartup();
  // Восстанавливаем вкладку из URL (#/cabinet и т.п.); доступ проверит loadData
  const initialTab = tabFromHash();
  if (initialTab && initialTab !== store.state.activeTab) {
    store.setState({ activeTab: initialTab });
  }
  hashSyncEnabled = true;
  await loadData();
})();
