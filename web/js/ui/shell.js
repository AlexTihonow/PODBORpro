import { withBase } from "../core/router.js";
import { icon, logo } from "./components.js";

const NAV_ITEMS = [
  { id: "feed", to: "/feed", label: "Лента", icon: "feed" },
  { id: "applications", to: "/applications", label: "Отклики", icon: "board" },
  { id: "onboarding", to: "/onboarding", label: "Настройка", icon: "settings" },
];

export function mountShell(active, content) {
  const root = document.getElementById("root");
  root.innerHTML = `
    <div class="app">
      <header class="app-header">
        <div class="container header-inner">
          <div class="header-left">
            ${logo()}
            <nav class="app-nav" aria-label="Разделы приложения">
              ${NAV_ITEMS.map(
                (item) => `<a class="app-nav__link${active === item.id ? " app-nav__link--active" : ""}" href="${withBase(item.to)}" data-link data-to="${item.to}">
                  ${icon(item.icon, "app-nav__icon")}<span>${item.label}</span>
                </a>`,
              ).join("")}
            </nav>
          </div>
        </div>
      </header>
      <main class="container app-main" id="page">${content}</main>
    </div>
  `;

  return document.getElementById("page");
}

export function mountPublic(content) {
  const root = document.getElementById("root");
  root.innerHTML = content;
  return root;
}
