import { createApplication, getFeed } from "../../api/index.js";
import { getPathname, navigate, withBase } from "../../core/router.js";
import { mountShell } from "../../ui/shell.js";
import { mountUpdateNote } from "../../ui/updates.js";
import {
  alert,
  chip,
  companyTone,
  emptyState,
  errorState,
  esc,
  formatSalary,
  gradeLabel,
  icon,
  initial,
  metaItem,
  previewState,
  scorePercent,
  scoreRing,
  scoreTone,
  skeletonLine,
  workFormatLabel,
} from "../../ui/components.js";

const PER_PAGE = 30;

export async function renderFeedPage(isCurrent) {
  const preview = previewState();
  const main = mountShell("feed", `${hero(null)}${feedSkeleton()}`);
  bindRetry(main);

  if (preview === "loading") return;

  if (preview === "empty") {
    main.innerHTML = `${hero(null)}${emptyState({
      title: "Подходящих вакансий пока нет",
      description: "Попробуйте изменить желаемую должность или добавить навыки в настройках.",
      action: `<a class="btn btn--primary btn--md" href="${withBase("/onboarding")}" data-link data-to="/onboarding">Настроить подбор</a>`,
    })}`;
    return;
  }

  if (preview === "error") {
    main.innerHTML = `${hero(null)}${errorState({
      title: "Не получилось загрузить ленту",
      message: "Проверьте подключение к интернету и попробуйте ещё раз.",
    })}`;
    bindRetry(main);
    return;
  }

  let feed;
  try {
    feed = await getFeed();
  } catch (error) {
    if (!isCurrent()) return;
    main.innerHTML = `${hero(null)}${errorState({
      title: "Не получилось загрузить ленту",
      message: error.message,
    })}`;
    bindRetry(main);
    return;
  }

  if (!isCurrent()) return;

  const simplified = preview === "simplified" || Boolean(feed.simplified);
  const items = feed.items ?? [];

  if (items.length === 0) {
    main.innerHTML = `${hero(feed)}${emptyState({
      title: "Подходящих вакансий пока нет",
      description: "Попробуйте изменить желаемую должность или добавить навыки в настройках.",
      action: `<a class="btn btn--primary btn--md" href="${withBase("/onboarding")}" data-link data-to="/onboarding">Настроить подбор</a>`,
    })}`;
    return;
  }

  const pages = Math.max(1, Math.ceil(items.length / PER_PAGE));
  const page = Math.min(currentPage(), pages);
  const pageItems = items.slice((page - 1) * PER_PAGE, page * PER_PAGE);

  main.innerHTML = `
    ${hero(feed)}
    <div class="update-slot" data-update-slot></div>
    ${simplified ? alert("warning", "Подбор упрощён: сервис подбора временно недоступен, поэтому вакансии подобраны только по навыкам и фильтрам - без смысловой близости.") : ""}
    <div class="feed-grid">
      ${pageItems.map((item, index) => vacancyCard(item, index)).join("")}
    </div>
    ${pagination(page, pages)}
  `;
  bindDraftTracking(main, pageItems);
  bindPagination(main);
  void mountUpdateNote(main.querySelector("[data-update-slot]"), isCurrent).then((fresh) => markFresh(main, fresh));
}

function markFresh(main, fresh) {
  if (fresh.size === 0) return;
  for (const card of main.querySelectorAll("[data-vacancy-id]")) {
    if (!fresh.has(Number(card.dataset.vacancyId))) continue;
    card.querySelector(".vacancy-card__heading")?.insertAdjacentHTML("afterbegin", '<span class="badge badge--brand vacancy-card__new">Новая</span>');
  }
}

function currentPage() {
  const page = Number.parseInt(new URLSearchParams(location.search).get("page") ?? "1", 10);
  return Number.isFinite(page) && page > 0 ? page : 1;
}

function pageHref(page) {
  const params = new URLSearchParams(location.search);
  if (page > 1) params.set("page", String(page));
  else params.delete("page");
  const query = params.toString();
  return `${getPathname()}${query ? `?${query}` : ""}`;
}

function pageNumbers(page, pages) {
  const wanted = new Set([1, pages, page - 1, page, page + 1]);
  const list = [...wanted].filter((n) => n >= 1 && n <= pages).sort((a, b) => a - b);
  const out = [];
  list.forEach((n, i) => {
    if (i > 0 && n - list[i - 1] > 1) out.push(null);
    out.push(n);
  });
  return out;
}

function pagination(page, pages) {
  if (pages <= 1) return "";
  const link = (n, label, extra = "") => {
    const to = pageHref(n);
    return `<a class="pagination__item ${extra}" href="${withBase(to)}" data-page-link data-to="${to}" aria-label="${esc(label)}">`;
  };
  const prev =
    page > 1
      ? `${link(page - 1, "Предыдущая страница", "pagination__item--nav")}${icon("back")}<span>Назад</span></a>`
      : `<span class="pagination__item pagination__item--nav is-disabled" aria-disabled="true">${icon("back")}<span>Назад</span></span>`;
  const next =
    page < pages
      ? `${link(page + 1, "Следующая страница", "pagination__item--nav")}<span>Вперёд</span>${icon("arrow")}</a>`
      : `<span class="pagination__item pagination__item--nav is-disabled" aria-disabled="true"><span>Вперёд</span>${icon("arrow")}</span>`;
  const numbers = pageNumbers(page, pages)
    .map((n) => {
      if (n === null) return `<span class="pagination__gap">...</span>`;
      if (n === page) return `<span class="pagination__item is-current" aria-current="page">${n}</span>`;
      return `${link(n, `Страница ${n}`)}${n}</a>`;
    })
    .join("");
  return `<nav class="pagination" aria-label="Страницы вакансий" data-testid="feed-pagination">
    ${prev}<div class="pagination__pages">${numbers}</div>${next}
  </nav>`;
}

function bindPagination(main) {
  main.querySelectorAll("[data-page-link]").forEach((link) => {
    link.addEventListener("click", (event) => {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      navigate(link.dataset.to);
      window.scrollTo({ top: 0, behavior: "smooth" });
    });
  });
}

function bindDraftTracking(main, items) {
  const ids = new Set(items.map((item) => String(item.vacancy.id)));
  const added = new Set();
  const track = (event) => {
    const link = event.target.closest(".vacancy-card a[data-to^='/vacancies/']");
    const id = link?.dataset.to.split("/").pop();
    if (!id || !ids.has(id) || added.has(id)) return;
    added.add(id);
    createApplication(Number(id)).catch((error) => {
      if (error.code !== "application_exists") {
        added.delete(id);
        console.warn("Не удалось добавить вакансию в черновики", error);
      }
    });
  };
  main.addEventListener("click", track, true);
  main.addEventListener("auxclick", track, true);
}

function hero(feed) {
  const items = feed?.items ?? [];
  const best = items.reduce((max, item) => Math.max(max, item.score ?? 0), 0);
  const strong = items.filter((item) => item.score >= 0.7).length;
  const total = Math.max(feed?.total ?? 0, items.length);
  const shownNote =
    total > items.length
      ? ` Показываем ${items.length} лучших из ${total}.`
      : items.length > PER_PAGE
        ? ` По ${PER_PAGE} на странице.`
        : "";

  return `<section class="page-hero">
    <div class="page-hero__text">
      <span class="eyebrow">${icon("sparkles")} Персональная подборка</span>
      <h1 class="page-title">Вакансии для вас</h1>
      <p class="page-subtitle">Собрали варианты по навыкам, уровню и условиям. Совпадение считаем по вашему профилю.${shownNote}</p>
    </div>
    <div class="page-hero__aside">
      <div class="hero-stats">
        <div class="hero-stat">
          <strong>${feed ? total : "-"}</strong>
          <span>подходящих вакансий</span>
        </div>
        <div class="hero-stat">
          <strong>${feed ? strong : "-"}</strong>
          <span>сильных совпадений</span>
        </div>
        <div class="hero-stat">
          <strong>${feed ? scorePercent(best) : "-"}</strong>
          <span>лучший матч</span>
        </div>
      </div>
    </div>
  </section>`;
}

function vacancyCard(item, index) {
  const { vacancy, score, explanation } = item;
  const tone = scoreTone(score);

  return `<article class="card vacancy-card" style="--i:${index}" data-vacancy-id="${vacancy.id}">
    <div class="vacancy-card__top">
      <div class="company-logo ${companyTone(vacancy.company)}">${esc(initial(vacancy.company))}</div>
      <div class="vacancy-card__heading">
        <h2 class="vacancy-card__title line-clamp-2">
          <a href="${withBase(`/vacancies/${vacancy.id}`)}" data-link data-to="/vacancies/${vacancy.id}">${esc(vacancy.title)}</a>
        </h2>
        <p class="vacancy-card__company">${esc(vacancy.company)}${vacancy.city ? ` <span class="dot"></span> ${esc(vacancy.city)}` : ""}</p>
      </div>
      ${scoreRing(score)}
    </div>

    <div class="vacancy-card__meta">
      ${metaItem("briefcase", formatSalary(vacancy), "meta-item--strong")}
      ${vacancy.work_format ? metaItem("clock", workFormatLabel(vacancy.work_format)) : ""}
      ${vacancy.grade ? metaItem("star", gradeLabel(vacancy.grade)) : ""}
    </div>

    <div class="vacancy-card__skills">
      ${vacancy.skills.slice(0, 5).map((skill) => chip(skill.name)).join("")}
    </div>

    <div class="vacancy-card__notes">
      ${
        explanation.matched_skills.length > 0
          ? `<span class="note note--match">${icon("check")} Совпало: ${esc(explanation.matched_skills.join(", "))}</span>`
          : ""
      }
      ${
        explanation.missing_skills.length > 0
          ? `<span class="note note--missing">${icon("x")} Не хватает: ${esc(explanation.missing_skills.join(", "))}</span>`
          : ""
      }
    </div>

    <a class="vacancy-card__cta vacancy-card__cta--${tone}" href="${withBase(`/vacancies/${vacancy.id}`)}" data-link data-to="/vacancies/${vacancy.id}">
      <span>Подробнее</span>${icon("arrow")}
    </a>
  </article>`;
}

function feedSkeleton() {
  return `<div class="feed-grid">
    ${Array.from({ length: 6 })
      .map(
        () => `<article class="card vacancy-card vacancy-card--skeleton">
          <div class="vacancy-card__top">
            <span class="skeleton skeleton--avatar"></span>
            <div class="vacancy-card__heading" style="flex:1">
              ${skeletonLine("72%", 18, "margin-bottom:8px")}
              ${skeletonLine("40%", 14)}
            </div>
          </div>
          <div style="margin-top:20px">${skeletonLine("100%", 14, "margin-bottom:10px")}${skeletonLine("65%", 14)}</div>
          <div class="vacancy-card__skills" style="margin-top:18px">
            ${skeletonLine("54px", 24)}${skeletonLine("72px", 24)}${skeletonLine("96px", 24)}
          </div>
          <div style="margin-top:22px">${skeletonLine("100%", 38)}</div>
        </article>`,
      )
      .join("")}
  </div>`;
}

function bindRetry(main) {
  main.querySelectorAll("[data-retry]").forEach((button) => {
    button.addEventListener("click", () => navigate(`${getPathname()}${location.search}`));
  });
}
