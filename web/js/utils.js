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

// pluralYears — русское склонение возраста: «1 год», «2 года», «5 лет».
export function pluralYears(age) {
  const mod10 = age % 10;
  const mod100 = age % 100;
  if (mod10 === 1 && mod100 !== 11) {
    return "год";
  }
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
    return "года";
  }
  return "лет";
}
