import { createReadStream, existsSync, readFileSync, statSync } from "node:fs";
import { createServer, request as httpRequest } from "node:http";
import { request as httpsRequest } from "node:https";
import { extname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(fileURLToPath(new URL(".", import.meta.url)));
const port = Number(process.env.PORT || 5173);
// Связь с базой идёт через Go-сервер: dev-сервер проксирует /api на него, и
// регистрация, вход и профиль сохраняются в PostgreSQL.
//   API_URL=http://host:port — свой адрес Go-сервера (всегда проксировать);
//   без API_URL — http://localhost:8080, если он отвечает на /api/v1/health,
//   иначе демо-режим (заглушки в браузере);
//   DEMO=1 — всегда демо-режим (так запускают e2e-тесты).
const forceDemo = ["1", "true", "yes"].includes(String(process.env.DEMO ?? "").toLowerCase());
const explicitApi = Boolean(process.env.API_URL);
const apiUrl = forceDemo ? null : new URL(process.env.API_URL || "http://localhost:8080");
let apiLive = explicitApi;

function checkApi() {
  if (!apiUrl || explicitApi) return Promise.resolve(apiLive);
  return fetch(new URL("/api/v1/health", apiUrl), { signal: AbortSignal.timeout(1500) })
    .then((res) => res.ok)
    .catch(() => false)
    .then((live) => {
      if (live !== apiLive) console.log(live ? `API → ${apiUrl.origin} (база подключена)` : "API недоступен — демо-режим");
      apiLive = live;
      return live;
    });
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".ico": "image/x-icon",
};

function proxy(request, response) {
  const target = new URL(request.url ?? "/", apiUrl);
  const send = target.protocol === "https:" ? httpsRequest : httpRequest;
  const upstream = send(
    target,
    { method: request.method, headers: { ...request.headers, host: target.host } },
    (res) => {
      response.writeHead(res.statusCode ?? 502, res.headers);
      res.pipe(response);
    },
  );
  upstream.on("error", (error) => {
    console.error(`API ${request.method} ${request.url}: ${error.message}`);
    if (response.headersSent) {
      response.destroy();
      return;
    }
    response.writeHead(502, { "Content-Type": "application/json; charset=utf-8" });
    response.end(JSON.stringify({ error: { code: "bad_gateway", message: `Сервер API недоступен (${apiUrl.origin})` } }));
  });
  request.pipe(upstream);
}

async function sendIndex(response, file) {
  await checkApi();
  let html = readFileSync(file, "utf8");
  if (apiLive) {
    html = html.replace("<head>", `<head>\n    <script>window.PODBOR_CONFIG = { useStubs: false };</script>`);
  }
  response.writeHead(200, { "Content-Type": MIME[".html"], "Cache-Control": "no-store" });
  response.end(html);
}

const server = createServer((request, response) => {
  const url = new URL(request.url ?? "/", "http://localhost");
  const pathname = decodeURIComponent(url.pathname);

  if (apiUrl && (apiLive || explicitApi) && (pathname === "/api" || pathname.startsWith("/api/"))) {
    proxy(request, response);
    return;
  }

  let file = resolve(root, `.${pathname === "/" ? "/index.html" : pathname}`);
  if (!file.startsWith(root)) {
    response.writeHead(403).end("Forbidden");
    return;
  }

  if (!existsSync(file) || !statSync(file).isFile()) {
    if (extname(pathname)) {
      response.writeHead(404).end("Not found");
      return;
    }
    file = join(root, "index.html");
  }

  if (file === join(root, "index.html")) {
    void sendIndex(response, file);
    return;
  }

  response.writeHead(200, {
    "Content-Type": MIME[extname(file)] ?? "application/octet-stream",
    "Cache-Control": "no-store",
  });
  createReadStream(file).pipe(response);
});

server.listen(port, async () => {
  await checkApi();
  const mode = apiLive ? `API → ${apiUrl.origin}, база подключена` : forceDemo ? "демо-режим (DEMO=1)" : `демо-режим: ${apiUrl.origin} не отвечает`;
  console.log(`ПОДБОРпро: http://localhost:${port} (${mode})`);
});
