import { escapeHtml } from "../utils.js";
import { renderTaskCard } from "./taskCard.js";

// Полноэкранная детальная карточка заказа поверх превью-ленты: матовый фон с
// размытием, по центру — полная карточка (renderTaskCard) и инлайн-миниатюры фото.
// Клик по миниатюре открывает существующую галерею (data-action="view-task-photos"),
// отдельная кнопка «📷 Посмотреть фото» внутри карточки скрывается.
export function renderTaskDetailOverlay(task, currentUser) {
  const photosHtml =
    Array.isArray(task.photos) && task.photos.length > 0
      ? `
      <div class="task-detail-photos">
        ${task.photos
          .map(
            (p, idx) => `
            <button type="button" class="task-detail-thumb" data-action="view-task-photos" data-task-id="${task.id}" data-photo-idx="${idx}" title="Фото ${idx + 1} из ${task.photos.length}">
              <img src="${escapeHtml(p.url)}" alt="Миниатюра ${idx + 1}" />
            </button>`
          )
          .join("")}
      </div>
    `
      : "";

  return `
    <div class="task-detail-overlay" role="dialog" aria-modal="true" aria-label="${escapeHtml(task.title)}">
      <button type="button" class="btn btn-secondary btn-sm task-detail-back" id="taskDetailBackBtn" data-action="close-task-detail">
        ← Назад
      </button>
      <div class="task-detail-card">
        ${renderTaskCard(task, currentUser, { hidePhotosButton: true })}
        ${photosHtml}
      </div>
    </div>
  `;
}
