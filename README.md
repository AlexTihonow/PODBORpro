# PODBORpro

Поиск работы по-умному: лента подходящих вакансий, отклики и сопроводительные письма.

**Демо:** https://alextihonow.github.io/PODBORpro/

В демо собраны настоящие вакансии с hh.ru, размеченные правилами. Сервера на GitHub Pages нет: вход, профиль, письма и отклики работают в браузере, а вакансии берутся из файла `web/data/vacancies.json`.

## Из чего состоит

| Папка | Что внутри | Стек |
|---|---|---|
| `web/` | Клиент: HTML, CSS, ES-модули без сборки | JavaScript |
| `scraper/` | Сборщик вакансий: links -> fetch -> tag -> push -> export; разметка правилами (`internal/rules`) | Go |
| `ml/` | Исследование RuBERT: скрипты метрик и датасеты | Python |
| `server/` | REST-интерфейс `/api/v1`, раздаёт и клиента | Go, PostgreSQL |
| `e2e/` | Сквозные тесты | Playwright |
| `docs/` | Документация по разделам | - |

### Клиент `web/`

```
web/
  index.html
  css/                стили по разделам: base, controls, feedback, layout, feed, vacancy, ...
  data/               vacancies.json - каталог для демо, создаётся сборщиком
  js/
    app.js            маршруты
    core/             router.js, session.js
    ui/               components.js, shell.js
    api/              HTTP-клиент и выбор режима
    demo/             демо-режим: каталог, расчёт ленты, вход, письма, отклики
    pages/<страница>/ applications, auth, dev, feed, letter, not-found, onboarding, vacancy
```

### Документация `docs/`

```
docs/
  architecture/       схема базы, вопросы по модели данных
  ml/                 история модели (Laya), отчёт по модели
  scraper/            устройство сборщика, заметки по hh.ru, инструкция
  testing/            план тестирования, шаблон приёмки
  plan/               план завершения, диаграммы и исходники PDF
```

### Исследовательские данные `ml/research/datasets/`

Выборки вакансий hh.ru, на которых сравнивались модели.

Демо-режим включается сам на `github.io`, при открытии файла и на любом порту, кроме 8080. Принудительно: `?stubs=1` или `?stubs=0`.

### Клиент вместе с сервером и базой

Сервер на `:8080` сам раздаёт клиента и работает с PostgreSQL: регистрация, вход и профиль (`/api/v1/auth/*`, `/api/v1/me`) сохраняются в базе.

Резюме (PDF или DOCX) загружается на шаге онбординга в `POST /api/v1/portfolio/resume`, хранится в таблице `resumes` и разбирается правилами без нейросети (`server/internal/resume`): имя, желаемая должность, уровень, город, зарплата, формат работы и навыки - по встроенному словарю и навыкам из каталога вакансий. Найденное подставляется в онбординг; имя записывается в профиль, если своё не указано (по умолчанию "Соискатель"). Скан без текстового слоя прочитать нельзя - статус `failed`.

```bash
docker compose up -d db                       # PostgreSQL на localhost:5433
cd server && DATABASE_URL=postgres://podbor:podbor@localhost:5433/podbor?sslmode=disable go run ./cmd/server
```

Открыть http://localhost:8080. Для правки клиента без перезапуска сервера есть dev-сервер `node web/dev-server.mjs` (порт 5173): если Go-сервер отвечает на `localhost:8080`, он сам проксирует `/api` на него и регистрация сохраняется в базе; если нет - включается демо-режим. `DEMO=1` - всегда демо (так запускаются e2e-тесты). Другой адрес сервера:

```bash
API_URL=http://localhost:8080 PORT=5175 node web/dev-server.mjs
```

`JWT_SECRET` (32+ символа) берётся из `.env` в корне репозитория.

## Разметка вакансий

Вакансии размечаются только правилами, без модели и без отдельного сервиса: пакет `scraper/internal/rules` вызывается на этапе `tag` прямо из сборщика.

| Ответ | Откуда |
|---|---|
| Формат работы | поле сайта `work_format_raw`; если его нет - `null` |
| Английский | правила по тексту и навыкам: уровень назван - требуется; упомянут без уровня - скорее требуется (уверенность 0.6) |
| Грейд | название вакансии, если в нём ровно один уровень; иначе нижняя граница опыта с сайта (уверенность 0.6); иначе `null` |
| Направление | движок правил: нормализация текста (`normalize.go`), словарь понятий (`lexicon.go`), баллы по названию, навыкам и тексту, проход по дереву (`tree.go`) сверху вниз, несколько тегов, отсев не-IT. Там, где ветки спорят, тег останавливается на текущем уровне (`stopped: low_confidence`) |

Без тега или без грейда вакансия помечается `needs_review`. В `tagged_with` пишется версия правил (`rules.Version`); вакансии, размеченные другой версией, этап `tag` размечает заново.

## Обновить данные демо

Каждый час сборщик запускается в GitHub Actions (`.github/workflows/scrape.yml`): собирает новые вакансии, размечает их и, если каталог изменился, коммитит `web/data/vacancies.json` в `main` и пересобирает Pages. Вручную: Actions -> scrape -> Run workflow.

Локально:

```bash
cd scraper
go run ./cmd/scraper all -limit 200
```

Команда собирает ссылки, скачивает страницы, размечает их правилами и пишет каталог в `web/data/vacancies.json`. Инструкция только по сбору вакансий, без разметки, для Windows и macOS (в том числе если hh.ru закрыл доступ): [docs/scraper/how-to-scrape.md](docs/scraper/how-to-scrape.md). Если `PODBOR_URL` не задан, отправка на сервер пропускается. Отдельные этапы:

```bash
go run ./cmd/scraper tag
```

```bash
go run ./cmd/scraper export
```

После этого закоммитьте `web/data/vacancies.json`: при пуше в `main` демо на Pages обновится само.

## Запуск клиента

```bash
node web/dev-server.mjs
```

Клиент откроется на http://localhost:5173 в демо-режиме.

## Запуск всей системы

Нужен [Docker Desktop](https://www.docker.com/products/docker-desktop/).

```bash
docker compose up -d --build --wait
```

Открыть http://localhost:8080. Проверить сервер:

```bash
curl http://localhost:8080/api/v1/health
```

Остановить: `docker compose down`, вместе с базой: `docker compose down -v`. На общем сервере задайте `JWT_SECRET` в файле `.env`.

## Сопроводительные письма (Z.AI)

Письмо к вакансии составляет сервер: `POST /api/v1/vacancies/{id}/cover-letter` вызывает Z.AI (модель `glm-4.7-flash`) и возвращает `{"cover_letter": "..."}`. Письмо не сохраняется. В клиенте - кнопка "Составить письмо" на странице вакансии.

Ключ вписывается в файл `.env` в корне репозитория (он в `.gitignore`, в Git и в Docker-образ не попадает):

```env
ZAI_API_KEY=ваш_ключ
```

Если файла нет: `cp .env.example .env`. Файл читают и `docker compose`, и `make run` / `go run` (явно заданные переменные окружения важнее файла). Без ключа сервер работает, а составление писем отвечает 503. Остальные настройки - в `.env.example`.

Проверка с настоящим API (вручную, тратит квоту):

```bash
cd server && ZAI_SMOKE=1 go test -run TestSmokeRealZAI -v ./internal/coverletter/
```

## Тесты

```bash
cd scraper && go test ./...
```

```bash
cd server && make test
```

Сквозные тесты сами поднимают демо на порту 5173:

```bash
cd e2e && npm ci && npx playwright install chromium && npx playwright test
```

Чтобы прогнать их на настоящем сервере, задайте `BASE_URL=http://localhost:8080`.

## GitHub Pages

Каждый пуш в `main` публикует папку `web/` (`.github/workflows/pages.yml`). Один раз включите Pages в репозитории: **Settings -> Pages -> Source: GitHub Actions**.
