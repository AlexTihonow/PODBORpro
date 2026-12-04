// Прокси для GitHub Pages: Z.AI не отвечает браузеру на CORS-проверку,
// поэтому сайт отправляет промт сюда, а Worker сам ходит в Z.AI с ключом.
// Деплой: Cloudflare Workers, переменная ZAI_API_KEY (секрет).

const ZAI_URL = "https://api.z.ai/api/paas/v4/chat/completions";
const MODEL = "glm-4.7-flash";
// Бесплатная модель часто отвечает "перегружено" (код 1305), примерно 1 из 8 запросов
// проходит. Поэтому повторяем запросы, пока не уложимся в отведённое время.
const BUDGET_MS = 50000;
const PAUSE_MS = 1500;
const MAX_PROMPT = 12000;

function allowedOrigin(origin) {
  if (!origin) return null;
  try {
    const { hostname, protocol } = new URL(origin);
    if (protocol === "https:" && hostname === "alextihonow.github.io") return origin;
    if (hostname === "localhost" || hostname === "127.0.0.1") return origin;
  } catch {}
  return null;
}

function reply(status, body, origin) {
  const headers = { "Content-Type": "application/json; charset=utf-8", Vary: "Origin" };
  if (origin) {
    headers["Access-Control-Allow-Origin"] = origin;
    headers["Access-Control-Allow-Methods"] = "POST, OPTIONS";
    headers["Access-Control-Allow-Headers"] = "Content-Type";
    headers["Access-Control-Max-Age"] = "86400";
  }
  return new Response(body === null ? null : JSON.stringify(body), { status, headers });
}

async function callZai(key, prompt) {
  return fetch(ZAI_URL, {
    method: "POST",
    headers: { Authorization: `Bearer ${key}`, "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify({
      model: MODEL,
      messages: [{ role: "user", content: prompt }],
      temperature: 0.7,
      max_tokens: 1200,
      stream: false,
      thinking: { type: "disabled" },
    }),
  });
}

export default {
  async fetch(request, env) {
    const origin = allowedOrigin(request.headers.get("Origin"));
    if (request.method === "OPTIONS") return reply(origin ? 204 : 403, null, origin);
    if (request.method !== "POST") return reply(405, { error: "Только POST" }, origin);
    if (!origin) return reply(403, { error: "Запрос не с сайта ПОДБОРпро" }, null);

    const body = await request.json().catch(() => null);
    const prompt = typeof body?.prompt === "string" ? body.prompt.trim() : "";
    if (!prompt || prompt.length > MAX_PROMPT) return reply(400, { error: "Пустой или слишком длинный промт" }, origin);

    const keys = [env.ZAI_API_KEY, env.ZAI_API_KEY_2].filter(Boolean);
    let last = { status: 502, error: "Модель не ответила, попробуйте ещё раз." };
    const deadline = Date.now() + BUDGET_MS;
    for (let attempt = 0; Date.now() < deadline; attempt++) {
      const key = keys[attempt % keys.length];
      if (attempt > 0) await new Promise((r) => setTimeout(r, PAUSE_MS));
      let res;
      try {
        res = await callZai(key, prompt);
      } catch {
        continue;
      }
      const data = await res.json().catch(() => ({}));
      const content = String(data?.choices?.[0]?.message?.content ?? "").trim();
      if (res.ok && content) return reply(200, { cover_letter: content }, origin);
      const overloaded = res.status === 429 || data?.error?.code === "1305";
      last = overloaded
        ? { status: 429, error: "Модель сейчас перегружена, попробуйте через минуту." }
        : { status: 502, error: data?.error?.message || `Модель вернула ошибку ${res.status}` };
      if (!overloaded && res.status !== 401) break;
    }
    return reply(last.status, { error: last.error }, origin);
  },
};
