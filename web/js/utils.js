export function escapeHtml(str) {
  return String(str ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

export function formatRating(ratingAvg, reviewsCount) {
  if (!reviewsCount) {
    return "Нет отзывов";
  }
  return `★ ${Number(ratingAvg).toFixed(1)} (${reviewsCount})`;
}
