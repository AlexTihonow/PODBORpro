
import { esc, icon } from "./components.js";

const UPDATES_URL = "data/updates.json";
const SEEN_KEY = "podbor.updates.seen";
const POLL_MS = 5 * 60 * 1000;
const TAGS_SHOWN = 6;

let knownAt = null;
let watching = false;

export async function loadUpdates() {
  try {
    const response = await fetch(`${UPDATES_URL}?t=${Date.now()}`, { cache: "no-store" });
    if (!response.ok) return [];
    const data = await response.json();
    return Array.isArray(data?.items) ? data.items : [];
  } catch {
    return [];
  }
}

function seenAt() {
  try {
    return localStorage.getItem(SEEN_KEY);
  } catch {
    return null;
  }
}

function markSeen(at) {
  try {
    localStorage.setItem(SEEN_KEY, at);
  } catch {}
}

export function plural(n, [one, few, many]) {
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 === 1 && mod100 !== 11) return one;
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few;
  return many;
}

const VACANCIES = ["вакансия", "вакансии", "вакансий"];

function when(at) {
  const date = new Date(at);
  if (Number.isNaN(date.getTime())) return "";
  const time = date.toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" });
  const today = new Date();
  if (date.toDateString() === today.toDateString()) return `сегодня в ${time}`;
  const yesterday = new Date(today);
  yesterday.setDate(today.getDate() - 1);
  if (date.toDateString() === yesterday.toDateString()) return `вчера в ${time}`;
  return `${date.toLocaleDateString("ru-RU", { day: "numeric", month: "long" })} в ${time}`;
}

export function headline(update) {
  const added = update.added ?? 0;
  return `Добавлено ${added} ${plural(added, ["новая вакансия", "новые вакансии", "новых вакансий"])}`;
}

function tagChips(update) {
  const tags = update.tags ?? [];
  const chips = tags
    .slice(0, TAGS_SHOWN)
    .map((tag) => `<span class="update-tag">${esc(tag.label)}<b>${tag.count}</b></span>`);
  if (tags.length > TAGS_SHOWN) chips.push(`<span class="update-tag update-tag--more">ещё ${tags.length - TAGS_SHOWN}</span>`);
  if (update.untagged > 0) chips.push(`<span class="update-tag update-tag--muted">без тега<b>${update.untagged}</b></span>`);
  return chips.join("");
}

function details(update) {
  const parts = [];
  if (update.removed > 0) parts.push(`убрано старых: ${update.removed}`);
  if (update.total) parts.push(`всего в каталоге: ${update.total} ${plural(update.total, VACANCIES)}`);
  return parts.join(" | ");
}

function noteHtml(update) {
  const meta = details(update);
  return `<section class="update-note" role="status" data-update-note data-testid="catalog-update">
    <span class="update-note__icon">${icon("sparkles")}</span>
    <div class="update-note__body">
      <p class="update-note__title">${esc(headline(update))}<span class="update-note__when">${esc(when(update.at))}</span></p>
      <div class="update-note__tags">${tagChips(update)}</div>
      ${meta ? `<p class="update-note__meta">${esc(meta)}</p>` : ""}
    </div>
    <button class="update-note__close" type="button" aria-label="Скрыть" data-update-close>${icon("x")}</button>
  </section>`;
}

export async function mountUpdateNote(container, isCurrent = () => true) {
  const updates = await loadUpdates();
  if (!isCurrent()) return new Set();
  const latest = updates.find((u) => (u.added ?? 0) > 0);
  knownAt ??= updates[0]?.at ?? null;
  startWatch();
  if (!latest) return new Set();

  const fresh = new Set(latest.ids ?? []);
  if (latest.at === seenAt()) return fresh;

  container.insertAdjacentHTML("afterbegin", noteHtml(latest));
  const note = container.querySelector("[data-update-note]");
  note.querySelector("[data-update-close]").addEventListener("click", () => {
    markSeen(latest.at);
    note.remove();
  });
  return fresh;
}

function toastHtml(update) {
  const tags = (update.tags ?? [])
    .slice(0, 3)
    .map((tag) => `${tag.label} - ${tag.count}`)
    .join(", ");
  return `<div class="update-toast" role="status" aria-live="polite" data-update-toast>
    <span class="update-toast__icon">${icon("sparkles")}</span>
    <div class="update-toast__body">
      <p class="update-toast__title">${esc(headline(update))}</p>
      ${tags ? `<p class="update-toast__tags">${esc(tags)}</p>` : ""}
    </div>
    <div class="update-toast__actions">
      <button class="btn btn--primary btn--sm" type="button" data-update-reload>${icon("refresh")}<span>Обновить ленту</span></button>
      <button class="update-note__close" type="button" aria-label="Скрыть" data-update-dismiss>${icon("x")}</button>
    </div>
  </div>`;
}

function showToast(update) {
  document.querySelector("[data-update-toast]")?.remove();
  document.body.insertAdjacentHTML("beforeend", toastHtml(update));
  const toast = document.querySelector("[data-update-toast]");
  toast.querySelector("[data-update-reload]").addEventListener("click", () => location.reload());
  toast.querySelector("[data-update-dismiss]").addEventListener("click", () => toast.remove());
}

async function check() {
  const updates = await loadUpdates();
  const latest = updates[0];
  if (!latest || latest.at === knownAt) return;
  knownAt = latest.at;
  if ((latest.added ?? 0) > 0) showToast(latest);
}

function startWatch() {
  if (watching) return;
  watching = true;
  setInterval(() => {
    if (document.visibilityState === "visible") void check();
  }, POLL_MS);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") void check();
  });
}
