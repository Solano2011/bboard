import { CATEGORY_LABELS } from "../constants/categories.js";
import { escapeHtml, formatRating } from "../utils.js";

const STATUS_LABELS = {
  open: "Открыта",
  in_progress: "В работе",
  pending_completion: "Ожидает подтверждения",
  completed: "Выполнена",
  canceled: "Отменена",
};

export function renderTaskCard(task, currentUser, options = {}) {
  const isAuthor = Boolean(currentUser && currentUser.id === task.author_id);
  const isModeratorOrAdmin = Boolean(
    currentUser && (currentUser.role === "moderator" || currentUser.role === "admin")
  );
  const isGuest = !currentUser;

  let actionsHtml = "";

  if (task.status === "open") {
    if (isAuthor || isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-primary btn-sm" data-action="view-bids" data-task-id="${task.id}">
          ${isAuthor ? "Отклики и выбор исполнителя" : "Отклики"}
        </button>
        <button class="btn btn-secondary btn-sm" data-action="edit-task" data-task-id="${task.id}">
          Редактировать
        </button>
        <button class="btn btn-danger-outline btn-sm" data-action="cancel-task" data-task-id="${task.id}">
          Отменить
        </button>
        <button class="btn btn-danger-outline btn-sm" data-action="delete-task" data-task-id="${task.id}">
          Удалить
        </button>
      `;
    }
    // my_bid приходит с сервера: у текущего исполнителя уже есть отклик на этот заказ
    if (!isAuthor && !isGuest && !options.hideBidButton && !task.my_bid) {
      actionsHtml += `
        <button class="btn btn-primary btn-sm" data-action="open-bid" data-task-id="${task.id}" data-task-title="${escapeHtml(task.title)}">
          Откликнуться
        </button>
      `;
    }
  } else if (task.status === "in_progress") {
    if (task.is_assigned_to_me) {
      actionsHtml += `
        <button class="btn btn-success btn-sm" data-action="mark-completed" data-task-id="${task.id}">
          Отметить выполненным
        </button>
      `;
    }
    if (isAuthor) {
      actionsHtml += `
        <button class="btn btn-success btn-sm" data-action="complete-task" data-task-id="${task.id}">
          Завершить работу
        </button>
      `;
    }
    if (isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-secondary btn-sm" data-action="edit-task" data-task-id="${task.id}">
          Редактировать
        </button>
      `;
    }
    if (isAuthor || isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-danger-outline btn-sm" data-action="cancel-task" data-task-id="${task.id}">
          Отменить
        </button>
      `;
    }
    if (isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-danger-outline btn-sm" data-action="delete-task" data-task-id="${task.id}">
          Удалить
        </button>
      `;
    }
  } else if (task.status === "pending_completion") {
    if (isAuthor) {
      actionsHtml += `
        <button class="btn btn-success btn-sm" data-action="complete-task" data-task-id="${task.id}">
          Подтвердить выполнение
        </button>
      `;
    }
    if (isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-secondary btn-sm" data-action="edit-task" data-task-id="${task.id}">
          Редактировать
        </button>
      `;
    }
    if (isAuthor || isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-danger-outline btn-sm" data-action="cancel-task" data-task-id="${task.id}">
          Отменить
        </button>
      `;
    }
    if (isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-danger-outline btn-sm" data-action="delete-task" data-task-id="${task.id}">
          Удалить
        </button>
      `;
    }
  } else if (task.status === "completed") {
    if (isAuthor) {
      if (task.my_review) {
        actionsHtml += `
          <button class="btn btn-secondary btn-sm" data-action="edit-review" data-task-id="${task.id}">
            Редактировать отзыв
          </button>
          <button class="btn btn-danger-outline btn-sm" data-action="delete-review" data-review-id="${task.my_review.id}">
            Удалить отзыв
          </button>
        `;
      } else {
        actionsHtml += `
          <button class="btn btn-primary btn-sm" data-action="create-review" data-task-id="${task.id}">
            Оставить отзыв
          </button>
        `;
      }
    }
    if (task.is_assigned_to_me) {
      if (task.my_customer_review) {
        actionsHtml += `
          <button class="btn btn-secondary btn-sm" data-action="edit-customer-review" data-task-id="${task.id}">
            Редактировать отзыв о заказчике
          </button>
          <button class="btn btn-danger-outline btn-sm" data-action="delete-customer-review" data-review-id="${task.my_customer_review.id}">
            Удалить отзыв о заказчике
          </button>
        `;
      } else {
        actionsHtml += `
          <button class="btn btn-primary btn-sm" data-action="create-customer-review" data-task-id="${task.id}">
            Оставить отзыв о заказчике
          </button>
        `;
      }
    }
    if (isModeratorOrAdmin) {
      actionsHtml += `
        <button class="btn btn-danger-outline btn-sm" data-action="delete-task" data-task-id="${task.id}">
          Удалить
        </button>
      `;
    }
  } else if (task.status === "canceled" && isModeratorOrAdmin) {
    actionsHtml += `
      <button class="btn btn-danger-outline btn-sm" data-action="delete-task" data-task-id="${task.id}">
        Удалить
      </button>
    `;
  }

  // В детальном оверлее кнопка не нужна: там фото показываются инлайн-миниатюрами
  if (!options.hidePhotosButton && Array.isArray(task.photos) && task.photos.length > 0) {
    actionsHtml += `
      <button class="btn btn-secondary btn-sm" data-action="view-task-photos" data-task-id="${task.id}">
        📷 Посмотреть фото (${task.photos.length})
      </button>
    `;
  }

  if (task.assigned_master_id) {
    actionsHtml += `
      <button class="btn btn-secondary btn-sm" data-action="view-master-profile" data-master-profile-id="${task.assigned_master_id}">
        Профиль исполнителя
      </button>
    `;
  }

  let contactInfoHtml = "";
  if (task.contact_phone || task.work_address) {
    contactInfoHtml = `
      <div class="task-contacts" style="margin-top:10px; padding:8px 12px; background:var(--bg-secondary, #f8fafc); border:1px solid var(--border-color, #e2e8f0); border-radius:6px; font-size:13px;">
        <div style="font-weight:600; margin-bottom:4px; color:var(--text-main, #1e293b);">🔒 Контакты и адрес:</div>
        ${task.contact_phone ? `<div>📞 Телефон: <a href="tel:${escapeHtml(task.contact_phone)}">${escapeHtml(task.contact_phone)}</a></div>` : ""}
        ${task.work_address ? `<div>📍 Точный адрес: ${escapeHtml(task.work_address)}</div>` : ""}
      </div>
    `;
  }

  let reviewHtml = "";
  if (task.my_review) {
    reviewHtml = `
      <div class="task-review-box">
        <div><strong>Ваш отзыв:</strong> ★ ${Number(task.my_review.rating)}/5</div>
        ${task.my_review.comment ? `<div style="margin-top:4px;">${escapeHtml(task.my_review.comment)}</div>` : ""}
      </div>
    `;
  }

  let customerReviewHtml = "";
  if (task.my_customer_review) {
    // Исполнитель видит свой отзыв, заказчик («мои заказы») — отзыв о себе
    const customerReviewLabel = task.is_assigned_to_me
      ? "Ваш отзыв о заказчике:"
      : "Отзыв исполнителя о вас:";
    customerReviewHtml = `
      <div class="task-review-box">
        <div><strong>${customerReviewLabel}</strong> ★ ${Number(task.my_customer_review.rating)}/5</div>
        ${task.my_customer_review.comment ? `<div style="margin-top:4px;">${escapeHtml(task.my_customer_review.comment)}</div>` : ""}
      </div>
    `;
  }

  const locationText = task.district
    ? `${escapeHtml(task.city || "Город не указан")}, р-н ${escapeHtml(task.district)}`
    : escapeHtml(task.city || "Город не указан");

  // Публичный рейтинг заказчика; клик открывает список отзывов о нём
  const customerBadgeHtml = task.customer_reviews_count
    ? `<button type="button" class="tag rating-badge customer-rating-badge" data-action="view-customer-reviews" data-user-id="${task.author_id}" title="Показать отзывы о заказчике">
         Заказчик: ${escapeHtml(formatRating(task.customer_rating_avg, task.customer_reviews_count))}
       </button>`
    : "";

  return `
    <article class="card">
      <div>
        <div class="card-top">
          <span class="tag">${CATEGORY_LABELS[task.category] || escapeHtml(task.category)}</span>
          <span class="tag status-${escapeHtml(task.status)}">${STATUS_LABELS[task.status] || escapeHtml(task.status)}</span>
        </div>
        <h3 class="card-title">${escapeHtml(task.title)}</h3>
        <p class="card-desc">${escapeHtml(task.description)}</p>
        ${contactInfoHtml}
        ${reviewHtml}
        ${customerReviewHtml}
      </div>

      <div>
        <div class="card-meta">
          <span>📍 ${locationText} • ID #${task.id}</span>
          ${customerBadgeHtml}
          <span class="price">${Number(task.budget).toLocaleString("ru-RU")} ₽</span>
        </div>
        ${actionsHtml ? `<div class="card-actions">${actionsHtml}</div>` : ""}
      </div>
    </article>
  `;
}

// Компактная превью-карточка для ленты заказов: клик по всей карточке (мышью или
// Enter/Space — нативная семантика кнопки) открывает полноэкранную детальную
// карточку (taskDetail.js). Полную разметку с действиями см. renderTaskCard.
export function renderTaskPreviewCard(task) {
  const locationText = task.district
    ? `${escapeHtml(task.city || "Город не указан")}, р-н ${escapeHtml(task.district)}`
    : escapeHtml(task.city || "Город не указан");

  return `
    <button type="button" class="task-preview-card" data-action="open-task-detail" data-task-id="${task.id}">
      <span class="task-preview-top">
        <span class="tag">${CATEGORY_LABELS[task.category] || escapeHtml(task.category)}</span>
        <span class="tag status-${escapeHtml(task.status)}">${STATUS_LABELS[task.status] || escapeHtml(task.status)}</span>
      </span>
      <span class="task-preview-title" role="heading" aria-level="3">${escapeHtml(task.title)}</span>
      <span class="task-preview-meta">
        <span class="price">${Number(task.budget).toLocaleString("ru-RU")} ₽</span>
        <span>📍 ${locationText}</span>
      </span>
    </button>
  `;
}
