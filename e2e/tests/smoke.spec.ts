import { expect, test } from "@playwright/test";

const realServer = Boolean(process.env.BASE_URL);

test("Главная открывает приложение без входа", async ({ page }) => {
  await page.goto("/");
  await expect(page).toHaveURL(/.*\/(feed|onboarding)/);
  await expect(page.locator(".app-header")).toBeVisible();
});

test("Старые ссылки на вход и регистрацию ведут в приложение", async ({ page }) => {
  for (const path of ["/login", "/register"]) {
    await page.goto(path);
    await expect(page).toHaveURL(/.*\/(feed|onboarding)/);
  }
});

test("В шапке нет имени пользователя и кнопки выхода", async ({ page }) => {
  await page.goto("/feed");
  await expect(page.locator(".app-header")).toBeVisible();
  await expect(page.locator(".user-pill")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Выйти" })).toHaveCount(0);
});

test("Гостевой аккаунт создаётся один раз и сохраняется после перезагрузки", async ({ page }) => {
  await page.goto("/feed");
  await expect(page.locator(".app-header")).toBeVisible();
  const guest = await page.evaluate(() => localStorage.getItem("podbor.guest"));
  expect(guest).toMatch(/"username":"guest_[0-9a-f]{12}"/);

  await page.evaluate(() => localStorage.removeItem("podbor.access_token"));
  await page.reload();
  await expect(page.locator(".app-header")).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem("podbor.guest"))).toBe(guest);
  expect(await page.evaluate(() => localStorage.getItem("podbor.access_token"))).toBeTruthy();
});

test("Несуществующая страница показывает 'Не найдено'", async ({ page }) => {
  await page.goto("/nichego");
  await expect(page.getByTestId("not-found-title")).toContainText("Не найдено");
});

test("Лента демо показывает собранные вакансии", async ({ page }) => {
  test.skip(realServer, "только для статического демо");
  await page.goto("/feed");
  await expect(page.locator(".vacancy-card").first()).toBeVisible();
});

test("Сервер жив", async ({ request }) => {
  test.skip(!realServer, "нужен настоящий сервер: BASE_URL");
  const response = await request.get("/api/v1/health");
  expect(response.status()).toBe(200);
  expect((await response.json()).status).toBe("ok");
});
