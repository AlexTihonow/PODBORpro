import { renderApplicationsPage } from "./pages/applications/page.js";
import { renderDevPage } from "./pages/dev/page.js";
import { renderFeedPage } from "./pages/feed/page.js";
import { renderCoverLetterPage } from "./pages/letter/generate.js";
import { renderLetterPage } from "./pages/letter/page.js";
import { renderNotFoundPage } from "./pages/not-found/page.js";
import { renderOnboardingPage } from "./pages/onboarding/page.js";
import { renderVacancyPage } from "./pages/vacancy/page.js";
import { getMe } from "./api/index.js";
import { ensureSession } from "./core/guest.js";
import { getPathname, navigate, subscribe } from "./core/router.js";
import { getProfile, onAccessTokenCleared, setProfile, setStoredUser } from "./core/session.js";

const APP_ROOTS = new Set(["feed", "vacancies", "onboarding", "letters", "applications"]);

let renderSequence = 0;

function normalize(pathname) {
  return pathname.replace(/\/+$/, "") || "/";
}

async function route() {
  const renderId = ++renderSequence;
  const isCurrent = () => renderId === renderSequence;

  const path = normalize(getPathname());
  const segments = path.split("/").filter(Boolean);

  window.scrollTo({ top: 0, left: 0, behavior: "instant" });

  // Старые ссылки на вход и регистрацию ведут в ленту.
  if (path === "/" || path === "/login" || path === "/register") {
    navigate("/feed");
    return;
  }

  if (path === "/dev/components") {
    document.title = "Компоненты - ПОДБОРпро";
    renderDevPage();
    return;
  }

  if (APP_ROOTS.has(segments[0])) {
    if (segments[0] === "feed") {
      document.title = "Лента - ПОДБОРпро";
      void renderFeedPage(isCurrent);
      return;
    }

    if (segments[0] === "vacancies" && segments[1] && segments[2] === "letter") {
      document.title = "Письмо к вакансии - ПОДБОРпро";
      void renderCoverLetterPage(Number(segments[1]), isCurrent);
      return;
    }

    if (segments[0] === "vacancies" && segments[1]) {
      document.title = "Вакансия - ПОДБОРпро";
      void renderVacancyPage(Number(segments[1]), isCurrent);
      return;
    }

    if (segments[0] === "onboarding") {
      document.title = "Настройка - ПОДБОРпро";
      renderOnboardingPage();
      return;
    }

    if (segments[0] === "letters" && segments[1]) {
      document.title = "Письмо - ПОДБОРпро";
      void renderLetterPage(Number(segments[1]), isCurrent);
      return;
    }

    if (segments[0] === "applications") {
      document.title = "Отклики - ПОДБОРпро";
      void renderApplicationsPage(isCurrent);
      return;
    }
  }

  document.title = "Не найдено - ПОДБОРпро";
  renderNotFoundPage();
}

subscribe(route);

for (const type of ["dragover", "drop"]) {
  window.addEventListener(type, (event) => {
    if (event.dataTransfer?.types && Array.prototype.indexOf.call(event.dataTransfer.types, "Files") !== -1) {
      event.preventDefault();
    }
  });
}

// Токен истёк или отозван: тихо входим заново и перерисовываем текущую страницу.
onAccessTokenCleared(() => {
  ensureSession()
    .then(route)
    .catch(() => {});
});

async function refreshMe() {
  try {
    const me = await getMe();
    setStoredUser({ id: me.id, username: me.username, full_name: me.full_name, is_admin: me.is_admin });
    const tags = getProfile()?.tags;
    setProfile(tags ? { ...me.profile, tags } : me.profile);
  } catch {}
}

async function boot() {
  let created = false;
  try {
    created = await ensureSession();
  } catch {}
  const profile = getProfile();
  const emptyProfile = (profile?.resume_status ?? "none") === "none" && !profile?.target_title;
  if (created && emptyProfile) {
    // Новый посетитель с пустым профилем: сначала настройка.
    const path = normalize(getPathname());
    if (path === "/" || path === "/feed") {
      navigate("/onboarding");
      return;
    }
  }
  if (!created) void refreshMe();
  route();
}

void boot();
