# Changelog

## [Unreleased]

## [0.29.2] - 2026-12-08

v0.29.2 = hotfix: кап токенов вывода AI (вердикты thinking-моделей больше не уходят за таймаут клиента 120s).

### Fixed
- **Кап токенов вывода AI (hotfix 29.2):** `internal/ai/openai.go` — запросы шлись без `max_tokens`; thinking-модель (qwen3.8-27b на Basalt :8091, прод с 08.12) «думает» 5–13k токенов на вердиктах с картинками → wall 83–263s > таймаут HTTP-клиента 120s → timeout+ретраи на письмах с 3+ картинками (доказательство: multiscan-матрица N=1/3/6/13: 82.9/240.6/263.4/147.4s; картинки дают лишь +4–5s). Новый env `MAILBRIDGE_AI_MAX_TOKENS` (default 4000; 0 = без капа): `max_tokens` в body `/v1/chat/completions`; худший случай ~80s < 120s даже с 13 картинками. Basalt уважает клиентский кап (проба: 300 → finish=length на 300). Ollama-клиент не тронут. Тесты: `TestOpenAIClient_MaxTokens` / `_MaxTokensDisabled`.

## [0.29.1] - 2026-11-25

v0.29.1 = hotfix vision: openai-клиент передаёт изображения (issue #87).

### Fixed
- **OpenAI-клиент передаёт изображения (hotfix 29.1, issue #87):** `internal/ai/openai.go` — `Generate()` принимал `images` и выбрасывал (`_ []string`); на `PROVIDER=openai` (прод со strata/llama.cpp с 2026-11-25) картинки из писем и PDF-сканы не доходили до модели → `image_note` пустел (замер: 26 писем с картинками, 0 `image_note`). Теперь при `images>0` user-сообщение — мультимодальный content `[{type:text},{type:image_url,"data:image/<mime>;base64,..."}]` (MIME из decoded-байтов, `http.DetectContentType`). Без картинок поведение не меняется (content = строка). Тесты RED→GREEN: `TestOpenAIClient_WithImages` / `WithoutImages`. Живая приёмка на dev :8081 (strata): письмо с PNG-вложением «VISION TEST 29.1» → вердикт `"image_note":"VISION TEST 29.1"` + созданная задача.

### Changed
- **Методология планирования — модель issue-контекста (2026-09-20, решение владельца):** `CONTRIBUTING.md` §«Уровни планирования»: GitHub Issue = живой контекст (обсуждение фичи + расследование бага); ROADMAP = индекс-запись + указатель на issue; PLAN создаётся из issue при команде «старт» (без дублирования); BACKLOG = захват. Пилот: **issue #81** — фича «По дате создания» (кандидат v0.29.0), ROADMAP-индекс-запись с указателем.
- **Lint-планка warning = ошибка (issue #75, шаг 0, 2026-09-20):** `frontend/package.json` lint → `eslint . --max-warnings=0` (ранее warning не блокировал ни локально, ни в CI — 4 warnings накопились). Чистка: 4 мёртвых `no-unused-vars` в тестах (`tests-e2e/bulk-actions.spec.js` — `rows`, `tests-e2e/due-date.spec.js` — `aiRow`, `tests/components/TaskTableDue.spec.js` — `idx`×2; ассершны уже по `data-testid`, строки — остаток рефакторинга). Доказано: `npm run lint` = 0 errors 0 warnings, `npm test` = 184/184. Кодовых ассершнов не задето.
- **e2e-прогон детерминирован (issue #75, шаг 1, 2026-09-20):** `frontend/playwright.config.js` — `fullyParallel: false`, `workers: 1` (+ комментарий с механизмом). Корень флейка — НЕ баг отдельного теста: все e2e бьют в один общий живой бэкенд/SQLite/WS под одним логином «admin», и при `workers>1` WS-события воркера B падали на открытую страницу воркера A → `fetchTasks()`/`loading=true`/`.p-datatable-mask` накрывала его ассершны (жертва прыгает от прогона к прогону: bulk / «B: Проект»). Доказано: `workers=1` → 45/45 стабильно (4 прогона подряд), `workers=2` → падение в каждом из 3. Критерий закрытия: `npm run e2e` (дефолтная команда) — 4/4 прогона = 45/45 passed в dev-окружении. Истинная параллельная изоляция (per-worker бэкенд/БД) — BACKLOG-кандидат, не блокирует курс.

## [0.29.0] - 2026-09-20

v0.29.0 = «По дате создания»: новый вариант сортировки и новый дефолт (issue #81, решения владельца 2026-09-20).

### Changed
- **Сортировка «По дате создания» — новый ДЕФОЛТ (шаг 29a, кандидат v0.29.0):** `GET /api/tasks` — `?sort=created` (`ORDER BY created_at DESC`, новые сверху) становится **дефолтом** (был `sort=due`); «По срокам» (`due`) и «По активности» (`updated`) остаются явными вариантами. Валидация `sort`: `""` / `due` / `updated` / `created` — ок (200), любое другое → **`400`** (как `?plan=`/`?due=`; молчаливый fallback скрывал бы typo-написание). UI: «По дате создания» — **первый пункт «Сортировки» и дефолт**; смена вкладки сбрасывает сортировку на «По дате создания». Тесты: Go `TestListTasks_ListSortCreatedDefault` + `TestListTasks_ListSortDueExplicit` (явный due, тик-брейкер v0.27.1 без срока = новые наверху сохранён) + `TestAPI_ListTasksSort` (RED→GREEN: 200 due/updated/created, 400 bogus/CREATED/asc); unit `tasks-tabs.spec.js` (сброс на created) + `DashboardTasksTab.spec.js` (mock); e2e `sort-created-29.spec.js` (3 теста: дефолт = новые сверху даже при просроченном сроке молодых, 400-on-junk, UI-первый пункт) + синка `due-filters-7d.spec.js` (7a-сценарий теперь с явным `?sort=due`). Доки: `docs/api.md` § query-параметры `sort`. **Прогон:** Go 76/76, vitest 184/184, golangci-lint 0 issues, eslint 0 warnings, e2e 48/48 (serial, workers:1).

## [0.28.0] - 2026-09-19 (в разработке)

v0.28.0 = «План»: scheduled_date + вкладка «План» + реорганизация вкладок (PLAN.md, решения владельца 2026-09-19).

### Added
- **План задачи `scheduled_date` (v0.28, шаг 28a — БД + API):** колонка `tasks.scheduled_date` (TEXT NULL, идемпотентная миграция + индекс `idx_tasks_scheduled_date`) — «когда делаю» (решение владельца: две независимые даты — `due_date` = обещание, `scheduled_date` = план; AI-инфраструктуры нет). API: `POST /api/tasks` принимает `scheduled_date`; `PATCH /api/tasks/{id}` — установка (строка) / снятие (`null`); валидация — те же правила, что `due_date` (канон `YYYY-MM-DD`, `400` на мусор: `DD.MM.YYYY`, `2026-02-31`, время); `tasks.list` отдаёт поле. Рефакторинг: `validDueDate` → `validTaskDate` (общий валидатор двух дат). Тесты: `TestScheduledDate_MigrationColumn`/`_CreateGet`/`_UpdateAndClear`/`_ListReturnsField` (RED→GREEN) + 3 API-теста (`UpdateTaskScheduledDate` вкл. «scheduled не трогает due», `RejectsBadFormat` 5 кейсов, `CreateTaskWithScheduledDate`). Доки: `docs/api.md`, `docs/data-model.md`.
- **Срез «План» `GET /api/tasks?plan=today|tomorrow|week` (v0.28, шаг 28b):** серверная логика — scheduled в окне (today = сегодня, tomorrow = завтра, week = 7 дней сегодня..+6) **+ в любом случае просроченные due** (`due_date < сегодня`, активные статусы `new`/`in_progress`/`backlog`; `completed`/`closed` — вне плана — решение владельца 2026-09-19: «совсем не видеть просроченные» отклонено). «Сегодня» — локальный день сервера (как `?due=`). Валидация `plan` → `400` на мусор. Тесты: `TestPlan_FilterByPlanBuckets` (все ветки: scheduled сегодня/неделя/вне, due просрочен в 3 активных статусах, excluded completed/closed, без дат, due=сегодня не просрочен, bogus не фильтрует) + `TestAPI_ListTasksPlan` (400 на `bogus`/`next`/`TODAY`, 200 на `today`/`tomorrow`/`week`, 200 без param). Доки: `docs/api.md` (§ query-параметры `plan`).
- **UI «План» (v0.28, шаг 28c):** детальная задача — поле «План» (DatePicker, установка → `PATCH {scheduled_date}`, снять → `null`; due не трогается — независимые поля); список задач — колонка «План» (тег с датой; тон другой, не «дедлайн»: план сегодня — `info`, дальше — `secondary`). Тесты: unit `TaskDetailScheduled.spec.js` (предзаполнение, PATCH scheduled_date, снятие, due не трогается) + `TaskTableScheduled.spec.js` (заголовки, теги, «—», тон info/secondary) + e2e `scheduled-date-28c.spec.js` (сценарии владельца: «due на неделю → scheduled сегодня клик-календарём», «due=сегодня → scheduled завтра, due остаётся как есть»). Доки: `docs/api.md`.
- **Переорганизация вкладок: «Статус» + «План» + селект (v0.28, шаг 28d):** 5 статусных вкладок (Все/Активные/Бэклог/Выполненные/Закрытые) → **вкладка «Статус» + селект** (Все/Активные/Бэклог/Выполненные/Закрытые = прежние наборы статусов) и **вкладка «План» + селект** (Сегодня/Завтра/Неделя = `?plan=today|tomorrow|week`, срез 28b). Порядок вкладок: **Лента → Статус → План → Проекты → Персоны** (решение владельца 2026-09-20). URL — source of truth: `?tab=<key>&status=<val>` (вкладка «Статус») / `?tab=plan&plan=<val>` (вкладка «План»); `?status=`/`?plan=` — только в своей вкладке, при смене вкладки другой параметр из URL убирается (старые `?tab=all|active|backlog|completed|closed` ломаются — миграции нет, решение владельца). Селект над списком задач виден только в своей вкладке; deep-link из Проектов/Персон/«Проект» в таблице задач теперь `?tab=status&status=active&…`. Тесты: RED→GREEN `tests/stores/tasks-tabs.spec.js` (стор `STATUS_FILTER`, `setStatusFilter`/`setPlanFilter`, fetch params) + `tests/views/DashboardTasksTab.spec.js` (5 вкладок, deep-link `?tab=status&status=active`/`?tab=plan&plan=today`, смена селекта, смена вкладки сбрасывает внешний параметр, fallback на «Статус» + «Все» при невалидном/старом `?tab=`/`?status=`/`?plan=`, «Создать задачу» в обеих вкладках); e2e — `auth.spec.js` (5 вкладок + both deep-links), `projects-to-tasks.spec.js`/`persons.spec.js`/`due-filters-7d.spec.js`/`websocket-reconnect.spec.js` переложены на новую схему. Доки: `docs/api.md` (§ UI).
- **Вкладки-дропдауны (v0.28, шаг 28e):** решение владельца 2026-09-20 (аналог Bootstrap «Tabs with dropdowns») — «Статус» и «План» стали **вкладками-дропдаунами**: таб — дропдаун-кнопка, клик открывает меню, выбор — вкладка активна и **таб показывает выбранный пункт**; отдельный селект-фильтр над списком **убран** (UI шага 28d откатился, API/URL-схема сохранена). Пункты: «Статус» — Все/Активные/Бэклог/Выполненные/Закрытые; «План» — **Все/Без плана**/Сегодня/Завтра/Неделя. API: + `?plan=none` (`scheduled_date IS NULL`, просроченные due в него не добавляются) и `?plan=all` (без фильтра); мусор — `400` как и раньше. Тесты: Go `TestPlan_FilterByPlanBuckets` (+ветка `none`), `TestAPI_ListTasksPlan` (`none`/`all` → 200); frontend `tasks-tabs.spec.js` (28e), `DashboardTasksTab.spec.js` (таб-лейбл = выбранный пункт, выбор пункта активирует вкладку, дефолты, «Создать задачу» в обеих), синка e2e (`auth.spec.js`, `projects-to-tasks.spec.js`, `persons.spec.js`, `due-filters-7d.spec.js`). Доки: `docs/api.md` (§ UI 28d/28e, § `?plan=`).

## [0.27.3] - 2026-09-19 (хотфикс)

Хотфикс от `v0.27.2` (последний релиз на GitHub — CONTRIBUTING §Хотфикс; заготовка-квитанция в `PLAN.md` — PR #68).

### Fixed
- **Тест-флейк «расцветка по due_date» 00:00–03:00 МСК:** `frontend/tests/components/TaskTableDue.spec.js` строил «сегодня» как UTC-дату (`new Date().toISOString().slice(0,10)`), а `dueClassOf` (`src/utils/due-date.js`) считает ЛОКАЛЬНЫЙ день → тест падал каждое утро 00:00–03:00 МСК (обнаружено 2026-09-19 в окне; в CI на UTC не проявляется). Фикс: «сегодня» = `todayKey()` того же модуля — один источник «сегодня» и в компоненте, и в тесте; доказано: старый код падает в МСК-окне, новый — зелёный в МСК и UTC. Тест-баг, поведение UI не менялось.

### Added
- **Цитата (quote) из письма в AI-саммари (хотфикс v0.27.3):** модель генерирует `quote` (дословные 1–3 строки из письма) и кладёт в `verdict_json` саммари-комментария с 15.09 (`internal/ai/orchestrator.go`), но UI нигде не рендерил (решение 15.09 убрало quote из `ai_verdict`; рендер в саммари не был сделан). Изменение (только фронтенд `CommentList.vue`; бэкенд/API/данные/промпт без изменений — данные уже в `verdict_json`): в комментарии-саммари (`isAIUserSummary()`) между бейджем «AI-саммари» и body — блок: подпись «Затронуто в письме» + quote (левая рамка, italic — по мотивам CSS markdown-blockquote). Источник — свой `verdict_json.quote`; fallback — `ai_verdict`-дубль того же `inbox_item_id` (правило дубля владельца: показывается ОДИН раз). Edge-cases: legacy `author='user'` / `quote:""` / нет `verdict_json` / malformed JSON → блока нет (try/catch, без логов); `ai_verdict`-комментарии quote не несут; body и экспорт MD/TXT не трогались. Иерархия (решение владельца 18.09): саммари → цитата дословно → «Оригинал письма» под спойлером. Тесты: 8 новых кейсов в `frontend/tests/components/CommentList.spec.js` (RED→GREEN: позитив, страховка ai_verdict, fallback дубля, пусто×4, legacy-регрессия v0.27.2).

## [0.27.2] - 2026-09-18 (хотфикс)

Хотфикс от `v0.27.1` (последний релиз на GitHub — CONTRIBUTING §Хотфикс; заготовка-квитанция в `PLAN.md` — PR #66).

### Fixed
- **Detail «Оригинал письма» + бейдж «AI-саммари» на комментариях-саммари после 15.09 (хотфикс v0.27.2):** фича v0.23 (шаг 5) показывала их по `author === 'user'` (`CommentList.vue`), а в коммите `7f65a3a` (15.09) бэкенд перешёл на реальный автор (`senderLabel`, `internal/ai/verdicts.go`) — все саммари с 15.09 не совпадали с гейтом и теряли detail + бейдж. Фикс (только фронтенд, данные/API без изменений): единый предикат «входящий саммари письма» `kind='user_comment' && direction='in' && inbox_item_id` — закрывает legacy `author='user'` + новый формат; `ai_verdict` исключён по `kind` (у него тоже `direction=in` + `inbox_item_id` — ложный гейт пойман тестом-страховкой). Тесты: 4 новых кейса в `frontend/tests/components/CommentList.spec.js` (RED→GREEN), 145/145 PASS.

## [0.27.1] - 2026-09-18 (хотфикс)

Хотфикс от `v0.27.0` (последний релиз на GitHub — правило CONTRIBUTING §Хотфикс, исправлено PR #62 после инцидента v0.25.1).

### Fixed
- **Сортировка «По срокам» (`?sort=due`, default) — группы без срока (хотфикс v0.27.1):** в режиме «По срокам» у задач без срока наверху стояли СТАРЕЙШИЕ записи (тайбрейкер `id ASC`). Изменение: тайбрейкер — `created_at DESC`, `id DESC` — **последние созданные — наверху**; приоритет «задачи со сроком просроченные — выше» и `?due=` фильтры не затронуты. Реализация: `ORDER BY t.due_date IS NULL ASC, t.due_date ASC, t.created_at DESC, t.id DESC` (`internal/store/sqlite/sqlite.go`); тест `TestDueDate_ListSortNoDueByCreatedDesc` (RED→GREEN).
- Процесс: первая попытка хотфикса (PR #61) отрезана от «тега в проде» v0.25.0 и закрыта — номер `v0.25.1` задним числом против правил; исправление правил — PR #62 (CONTRIBUTING.md: версия режется от последнего релиза на GitHub, прод-деплой к версионированию не относится).

### Docs
- `docs/api.md` — `sort=due`: тайбрейкер «без срока» — `created_at DESC`; `internal/store/store.go` — комментарий `Sort`; `PLAN.md` — квитанция хотфикса.

## [0.27.0] - 2026-09-18

v0.27.0 = шаг 8 «Версия в UI» (РЕЖИМ A; решения владельца 2026-09-18 зафиксированы в PLAN.md + ROADMAP.md — PR #59).

### Added
- **`GET /api/version` (шаг 8):** публичный эндпоинт — без `Authorization` (без общий auth-middleware в проекте; «публичный» = хендлер без проверки токена). JSON `{version, commit, built}` — строки «как есть» из `internal/version` (ldflags): dev-значения `dev`/`unknown` не подавляются (решение владельца 2026-09-18 — в dev видно реальную сборку). Метод ≠ GET → `405`. Тесты: `TestVersion_Endpoint` + `TestVersion_Payload` (`internal/web/version_test.go`).
- **Версия в шапке Dashboard (шаг 8):** бейдж «v<версия>» рядом строкой «● Онлайн/Офлайн» (`.header-right`); commit + time сборки (UTC) — в tooltip (`title`). Запрос на `onMounted`, ошибка/отсутствие `version` в ответе — бейдж скрыт (шапка не ломается). Тесты: `frontend/tests/views/DashboardVersionBadge.spec.js` (4 кейса, вкл. dev/null/error).
- **`make run-dev` вшивает ldflags (шаг 8):** `go run $(LDFLAGS)` — dev-сборка берёт версию/commit из Makefile (VERSION/COMMIT), а не из Git-тегов (так делает `make build`); в dev теперь видна реальная версионная метка.
- **E2E (шаг 8):** `tests-e2e/version-header.spec.js` — `GET /api/version` без auth = 200 + JSON `{version, commit, built}`; бейдж в `.header-right` с текстом `v<версия>` и tooltip (commit+built).

### Docs
- `docs/api.md` — раздел «Версия (v0.27)» (`GET /api/version` — публичный, JSON, 405).
- `ROADMAP.md` — «Версия в UI» → реализован (v0.27.0).
- `CONTRIBUTING.md` — § 8: зафиксировано (владелец, 2026-09-18).

## [0.26.0] - 2026-09-17

v0.26.0 = шаг 7d (Due date: вкладка «Все» + сортировки + фильтры по срокам, РЕЖИМ A).

### Added
- **Вкладка «Все» (шаг 7d):** задачи любого статуса — `?statuses=` не посылается, бек-энд отдаёт любой. `setTab` в store задаёт дефолт-сортировку: «Все» → `updated` (активность); статусные вкладки → `due` (по срокам). UI — `DashboardView` + `TabBar` (кнопка «Все» в начале ряда вкладок). Тесты: `tests/views/DashboardTasksTab.spec.js` (setTab mock, tab count 8, fetchTasks assertion).
- **Селектор «Сортировка» (шаг 7d):** PrimeVue `Select` в `FilterBar` — «По срокам» (`sort=due`) / «По активности» (`sort=updated`). Дефолт по вкладке (см. выше). API — `?sort=` уже есть из 7a (внесение в UI + дефолт-связка с вкладкой).
- **Фильтры по срокам (шаг 7d):** серверный параметр `?due=` + 7 опций (PrimeVue `Select` в `FilterBar`): «Просроченные» / «Сегодня» / «Завтра» / «7 дней» / «30 дней» / «Без срока» / «Срок на подтверждении». Значения: `overdue` / `today` / `tomorrow` / `7d` / `30d` / `none` / `due_pending`. Валидация на API-уровне (`internal/web/api.go:359` — неизвестное значение → `400` + JSON error). В `store.TaskFilter.Due` (interface) + sqlite: WHERE-clause для каждого значения. `store.AddTaskComment` — бампит `tasks.updated_at` (вклад активности — для сортировки «по активности»). T-тесты: `TestDueDate_FilterByDueBuckets` (`internal/store/sqlite/sqlite_test.go:744` — 7 значений), `TestAddTaskComment_BumpsUpdatedAt` (`:819`). e2e: `due-filters-7d.spec.js` (вкладка «Все» + «по активности», вкладка «Активные» + «по срокам», сравнение просроченных/ближайших).

### Docs
- `docs/api.md` — `?due=` (7 значений + 400). `docs/data-model.md` — `updated_at` бампит в `AddTaskComment`.

## [0.25.0] - 2026-09-17

v0.25.0 = шаги 7a + 7b + 7c + фикс календаря (PR #46) + х...[truncated]

### Added
- **AI-предложение срока (v0.25, шаг 7b, РЕЖИМ A):** AI извлекает явно обозначенные сроки из письма («до 18.09», «нужно до…»; нет — `null`, никогда не выдумывать) и **предлагает** — не применяет: `ai_due_date` + `due_ai_pending=1` (решает человек в UI, шаг 7c). Схема вердикта: `due_date` в new (`task.due_date`) и update (`updates.due_date`) + правило «явный срок / null / для completed — нет» + «Дата письма» в контексте (для относительных дат «до пятницы»). Канон `YYYY-MM-DD` — нормализация (`normalizeDueDate`: время срубается; «скоро»/мусор/пусто → предложение не создаётся). **`ai_due_date` хранится ВСЕГДА** (база ошибок AI: попал/упустил/заврался); **ручной срок — приоритетен**: `due_date`/`due_source='manual'` AI не перезаписывает (предложение лишь рядом, pending). Флаг `MAILBRIDGE_AI_AUTO_APPLY_DUE` (default `false` — ждать подтверждения; `true` = применить сразу: `due_date` + `due_source='ai'`, pending=0) — `config.go` + `config.example.env`; `SetAutoApplyDue` у оркестратора (wired из `main.go`). Store: `SetTaskDueAIPending` (interface + sqlite: `ai_due_date` + `due_ai_pending`, `null`-колонки идемпотентны); `UpdateTask` whitelist + `ai_due_date`/`due_ai_pending`. T-тесты: `internal/ai/step7b_duedate_test.go` (new: предложение/дефолт, авто-принятие, null, мусор, время; update-путь; `step7b_manual_test.go` — manual-сроки не трогает) — 8 сценариев + config-тест флага (default false + override). Тесты без LLM (реальный sqlite `:memory:`, паттерн шага 5).
- **Срок задачи (v0.25, шаг 7a, РЕЖИМ A):** канон онтология v0.5.2 §7.5 — срок = `due_date`, ДАТА `YYYY-MM-DD` (без времени). Миграция: 4 колонки `tasks.due_date` / `ai_due_date` / `due_source` / `due_ai_pending` (AI-колонки — инфраструктура для шага 7b, пока только в схеме; тип `TEXT`: тип `DATE` даёт SQLite-аффинити, и драйвер `mattn/go-sqlite3` перекодирует при чтении `YYYY-MM-DD` в RFC3339 — caught тестами). API: `GET /api/tasks` сериализует `due_date`; `PATCH /api/tasks/{id}` принимает `due_date` (установить = строка `YYYY-MM-DD`; снять = `null`/пустая) — валидация формата И календарных дней (реджект `2026-02-31`, `2026-13-01`, `DD.MM.YYYY`, RFC3339) → `400`; ручная установка пишет `due_source='manual'`. `POST /api/tasks` (ручное создание) принимает `due_date`. `GET /api/tasks?sort=due` (default: ASC, NULL-сроки в конец — просроченные выше) / `?sort=updated` (новые сверху); неизвестное значение → `400`. Отложено: фильтры по срокам (`due_from`/`due_to`) — шаг 7d. **Не входит в 7a:** UI/визуал (бейдж, расцветка, сортировка во фронте). Тесты: store (создание/чтение/обновление/сброс срока), web `api_duedate_test.go` (create + set/unset, 400 на неканонический формат, `due_source=manual`).

### Docs
- `docs/api.md` — `due_date` в PATCH/POST/GET + `?sort`; `docs/data-model.md` — 4 новые колонки + примечание про `TEXT`.

## [0.24.0] - 2026-09-15

### Fixed
- **persons identity (шаг 6-F, hotfix шага 6):** `person_identities.value` хранил сырой RFC822-хедер `Имя <email` (без закрывающей `>`; prod: 53/53 строки `inbox_items.from_contact` в этой форме) — 32/45 identity были отрывками, 36 персон безымянными. Разбор RFC822-отправителя (`ParseFromHeader`: name/email/display, edge: quoted-имя, bare email, legacy-форма без `>`, multi-address) — email в identity = единственный чистый адрес; `EnsurePersonFromIncoming(name, email)` — авто-заполнение `persons.name` из `from_name` + эвристика «машина» (no-reply/noreply/postfix/mailer/… → `org='машина'`); idempotent self-heal мусорной identity при повторном проходе; legacy-колонки (`from_contact`/`tasks.assignee`/`comments.author`) намеренно не троганы (решение владельца). Тесты: unit extractor+store+adapter+processor, e2e persons.spec.js G/H.
- **Fix (входит в 0.24.0):** `ListTasks` SELECT не перечислял `t.requestor_id`/`t.assignee_id` (фильтр `?requestor_id=`/`?assignee_id=` работал, но строки сериализовались с `requestor_id:null`) — добавлены обе колонки + scan в `sql.NullString` → `*PersonID`.

### Added
- **Ручное подтверждение персоны (v0.24, шаг 6-G):** кнопка «Подтвердить» на строке списка «Персоны» (для не-архивной `confirmed=false`) + в профиле персоны → `PUT /api/persons/{id}` **полным payload** `{name, org, is_internal, archived, confirmed:true}` (UpdatePerson — full-overwrite: частичный payload затёр бы имя/архив — защита на стороне store `confirmPerson`); тег-статус «подтверждена»/«не подтверждена» обновляется из ответа без доп. GET; toast успех/ошибка. Авто-подтверждение и «отмена подтверждения» — не включены (B-2, по данным наблюдения B-1). Бекенд без изменений (эндпоинт уже принимает `confirmed`). Тесты: `tests/stores/persons.spec.js` (4 сценария: полный payload, сохранение полей, локальный апдейт list/selected, сохранность при ошибке), e2e `persons.spec.js` I (клик → тег исчез + API `confirmed=true` + имя/орган не потеряны).
- **Персоны (v0.24, шаг 6, режим A):** справочник `persons` (id UUID, name, org, is_internal, confirmed, archived) + `person_identities` (person_id, kind, value, is_primary); Postgres-совместимая схема (TEXT/BIGINT/TIMESTAMP, без AUTOINCREMENT/FTS5, `ON CONFLICT DO NOTHING`, booleans `CHECK IN (0,1)`). API `/api/persons*`: CRUD, identities (primary email), `/api/persons-suggest` (fast-path + fuzzy) и `/api/persons-merge` `{target_id, source_id}` (source → archived, задачи reassigned на target). `tasks.requestor_id`/`tasks.assignee_id` (UUID) + `task_comments.person_id`; авто-создание персоны при первом контакте (`confirmed=false`, до подтверждения — email, не имя) и авто-назначение assignee при закрытии (`autoAssignLastConfirmer`, manual wins; best-effort). Backfill: `tasks.assignee` → `persons` + `tasks.requestor_id`. UI: вкладка «Персоны» (список + поиск + детали + identities + архив), selects «Заказчик»/«Исполнитель» в карточке задачи, колонки «Заказчик»/«Исполнитель» в таблице задач, фильтры по ролям + deep-link `?requestor_id=<uuid>` из «К задачам». Тесты: unit (fast-path/fuzzy/reject/merge/auto-assign-on-close), web `persons_test.go`, e2e `tests-e2e/persons.spec.js` (создание через UI, primary_email, связывание/отвязание ролей, deep-link + фильтр, merge).

## [0.23.0] - 2026-09-15

### Added
- **История статусов задачи (v0.23, шаг 2):** таблица `task_status_history` (task_id, from_status NULL при создании, to_status, by, created_at); единственный путь смены статуса — `Store.SetTaskStatus` (транзакция: UPDATE + строка истории при реальном переходе); пишут UI/workflow-кнопки (`by` из JWT) и AI-вердикты (`by=ai`); `GET /api/tasks/{id}/history` (хронология, `[]` если нет переходов); старые переходы не восстанавливаются
- **Копирование любого комментария (v0.23, шаг 3):** у каждого комментария в карточке задачи (reply/report/user_comment/ai_verdict) — две кнопки: «Копировать» (чистый текст: MD-символы `**`/`##`/`` ` `` сняты, переносы сохранены) и «MD» (дословно, с символами Markdown); скопированный текст вставляется в почтовый клиент / протокол совещаний (в Outlook MD с цветом/фоном искажается — поэтому по умолчанию чистый текст). Рендерер Markdown в карточке — отдельным шагом (3b)
- **Автолинкинг ссылок в теле комментария (v0.23, шаг 3):** голые URL (`https://…`) в комментариях отображаются как кликабельные ссылки, открывающиеся в **новой вкладке** (`target="_blank" rel="noopener"`); обычный текст вокруг остаётся текстом, переносы сохранены; без `v-html` (XSS-чисто: текст — text-ноды, ссылки — `<a>`). Поведение как в почтовых клиентах/Slack. Вложения не затронуты (у них свои `<a>`).
- **Markdown в карточке комментария (v0.23, шаг 3b):** комментарии с MD-синтаксисом (заголовки `##`, **жирный**, списки, task-lists `- [ ]`, `код`, `---`, цитаты, `[текст](url)`) рендерятся как форматированный HTML — `marked` (GFM, `target=_blank rel=noopener` на всех `<a>`) + `DOMPurify` (allowlist: `<script>`/`on*`/`javascript:` не проходят; только безопасный `<input type=checkbox disabled>`). Обычные (без MD) комментарии — прежний текст-рендер `linkify()` без `v-html` (нет XSS-поверхности); копирование (шаг 3) работает с обоих вариантов. Детектор MD + автолинкинг голых URL покрывают и plain-комментарии.
- **Bulk actions (v0.23, шаг 4):** массовые действия по задачам — checkbox per-row + «выбрать все на странице»; плавающая панель (появляется при ≥1 выбранном): «К статусу…» (5 статусов) и «К проекту…» (существующие проекты, ленивая подгрузка), применение — одним `PATCH /api/tasks {ids, changes:{status?,project?}}` (200 `{count, changed, statuses, errors}`; пустые ids/неизвестный статус → 400, неизвестный проект → 404; дубли ID дедуплятся; смена статуса — через `SetTaskStatus`, т.е. строка в `task_status_history` с `by=юзер`); WS — **одно** событие `batch_update` на всю операцию (не N × `task_updated`); UX: после bulk-действия **остаться на листе** (не прыжок на детальку). Тесты: `internal/web/bulk_tasks_test.go` (10 сценариев), `internal/store/sqlite/bulk_tasks_test.go`, e2e `tests-e2e/bulk-actions.spec.js` (2 задачи → «К В работе» → PATCH 200 `count:2`, чекбоксы сброшены, страница та же, строки истории на обеих), `tests/components/TaskTable.spec.js`.
- **Голые URL → ссылки (шаг 3, часть):** уже описано выше (автолинкинг).

### Changed
- **Формат AI-вердиктов (v0.23, шаг 5):** решение владельца по задаче 378 (правка 14.09 + уточнение 15.09): **AI-вердикт (`ai_verdict`) = ТОЛЬКО текст саммари** — убраны: спойлер «Оригинал письма», quote «Затронуто в письме» (из `verdict_json`), блок вложений письма («Там останется только вердикт», финальный фикс 15.09). **Спойлер «Оригинал письма» остался в саммари-комментариях `user` — и показывает ТОЛЬКО НОВУЮ ЧАСТЬ письма** (`newMessagePartOf`: diff с предыдущим письмом треда + отсечение подписи/«Кому:»/«Просьба при ответе…») + ссылка «Вся переписка — в ленте Inbox»; превью «Оригинальное письмо» в карточке задачи — та же новая часть. Проверено на реальных письмах (задача 378): письмо #474: 34 596 зн → **32 зн**; #473: 33 161 → **95 зн**. Хранение и цепочки (`threads`) не тронуты. Вложения у legacy AI-саммари `author='user'` (комментарий несёт письмо) — показываются как прежде. Тесты: vitest 119/119 (вкл. «AI-вердикт без вложений» и «legacy user с вложениями»), lint clean, Go green, e2e 26/26.

### Removed
- `frontend/src/utils/latest-message.js` (заменён `new-message-part.js` в шаге 5).

### v0.22.x fixes (hotfix-этап, без промежуточной версии)

#### Fixed
- Надёжность WebSocket (симптом: «данные приходят не сразу, пришлaл письмо заново»): реконнект с backoff 3с/10с/30с, форс-реконнект при возврате вкладки из фона и из bfcache; после восстановления соединения экраны (Дашборд, Задача, Лента) перетягивают данные БЕЗ F5; индикатор связи = подтверждение сервера (фрейм `connected` после auth), а не просто open сокета
- Вложения терялись при ручном создании задачи из письма: `POST /api/inbox/{id}/task` (`CreateTaskFromInbox`) и AI update/complete-пути (`completed_by`/`updated_by`) больше не создают задачу без вложений — `CopyInboxAttachmentsToTask` (идемпотентно, `INSERT OR IGNORE`); backfill исторических потерь — `data-fix/v0.22.1-backfill-task-attachments.sql` (запустить на проде при деплое)

## [0.22.0] - 2026-08-30

**Проекты → Модули → Задачи, Approve, Срез Plane (ADR-0001).** Plane/webhook из системы удалены целиком.

### Added
- Иерархия **Проекты → Модули → Задачи** (API/UI: `epics`, «Модули»): таблицы `projects`/`epics` (UNIQUE `name`, `UNIQUE(project_id, number)`), `tasks.epic_id` (nullable, `ON DELETE SET NULL`); задача без модуля допустима
- API проектов: список (`archived=`/`search=`), CRUD, SOFT-archive (`DELETE`) + `unarchive`, «в задачи» (`GET /api/projects/{id}/tasks`); WS `project_updated/archived/unarchived`
- API модулей: CRUD, прогресс (`done/total/pct`), привязка/отвязка задач (`POST|DELETE /api/epics/{id}/tasks/{taskId}`); WS `epic_*`
- UI: вкладка «Проекты» (ProjectsView), панель модулей (EpicPanel, Bar-прогресс), фильтр «Проект»/«Модуль», колонка «Модуль» в задачах, поле «Модуль» в форме задачи, кнопка «К задачам»; URL — source of truth (`?tab=`, deep-link `?project=`)
- Ручное создание задач: `POST /api/tasks` (диалог; archived-проект → `400`)
- AI: контекст проектов **из SQLite** в промпт + fallback-проект `MAILBRIDGE_DEFAULT_PROJECT` (проект «Входящие» из AI не создаётся)
- «Одна модель в памяти»: system-prompt (`MAILBRIDGE_AI_SYSTEM_FILE`/`_PROMPT`) и `MAILBRIDGE_AI_TEMPERATURE` из конфига (вынесено из Modelfile)
- **Approve (черновики ответов)**: `task_comments.approved` — флаг **комментария** (не статус задачи); `PATCH /api/comments/{id}/approve` — admin-only, idempotent, WS `comment_approved`; комментарии с `kind`: `user_comment` (входящие) / `report` (внутренний отчёт) / `reply` (черновик ответа)
- UI Approve: бейджи «Отчёт»/«Ответ пользователю», кнопка «Ответ утвердить» (в CommentList; в ReplyForm её нет — дубль/мисклик исключён); e2e: hermes отчитался → admin утверждает → бейдж «Утверждено»
- Агентский юзер `hermes` — включается при заданном `MAILBRIDGE_AGENT_PASS` (иначе login → 401)
- E2E-инфраструктура: Playwright + `e2e:seed` (идемпотентный: проекты + модуль + задачи, устойчив к prod→dev-копии БД) + прогон A–D «проект ↔ задачи» (7/7) + approve-сценарий (11/11)
- Юнит-тесты фронтенда: vitest + happy-dom + @vue/test-utils (53/53)

### Changed
- Конфиг: `MAILBRIDGE_LISTEN` (порт HTTP) вместо `MAILBRIDGE_WEBHOOK_LISTEN`; секция «HTTP» в `config.example.env`
- `task_comments.kind`: `system` заменён семантикой `report|reply` (ai_verdict для входящих сохранён)
- E2E: `approve.spec` читает `MAILBRIDGE_AGENT_PASS` из `configs/config.env` (env-переменная опциональна) — тесты проходят в любом shell
- Доки: `docs/api.md` (проекты/модули, approve, WS — по фактическому контракту), `docs/data-model.md` (таблицы + связи v0.22), `docs/ARCHITECTURE.md` (иерархия, API, env), `AGENTS.md` — инварианты v0.22.0

### Fixed
- PrimeVue 5: `Select`/filter слал объект (change-объект) в значения — фильтры «Проект», диалоги «Модуль», `kind` в reply (400 «комментарий не создавался») — `optionValue`/`event.value`
- FilterBar: Promise-баг; после F5 user терялся (в памяти) — admin-only кнопки невидимы → restore `user` с `/auth/me`
- Epics: backfill `description`/`status` при миграции, `epic.description` на создании
- WS-сообщение: «восстанавлизован» → «восстановлен»
- e2e: устойчивость сидов к копированию БД prod→dev

### Removed
- Пакеты `internal/plane/`, `internal/webhook/` и все зависимости от них
- Конфиг: `MAILBRIDGE_PLANE_BASE_URL`, `MAILBRIDGE_PLANE_API_KEY`, `MAILBRIDGE_WEBHOOK_SECRET`; обязательными при запуске остаются только IMAP/SMTP (см. `config.example.env`)
- Метрика `mailbridge_plane_available` и health-check `plane`
- Таблица `reply_log` (на старых БД — идемпотентный `DROP` в миграции), `SaveReplyLog`/`ReplyExists`, `plane_issue_id`
- Отправка e-mail пользователю из mailbridge — **не идёт** (`reply` — только черновик комментария; ADR-0001)

### Security
- Auth: два юзера — `admin` (`MAILBRIDGE_AUTH_USER/PASS`, дефолт `admin/admin` — **обязательно** сменить в production) и `hermes` (агент; `MAILBRIDGE_AGENT_PASS` обязателен для активации)
- Approve — права только у admin (агент — `403`)

## [0.21.2] - 2026-08-26

### Added
- Подкоманда `./build/mailbridge version` — печатает вшитую версию и выходит без загрузки конфига

### Fixed
- Release-воркфлоу: проверка версии бинарника (сравнение с тегом); `make version` без `v`-префикса в `VERSION`

## [0.21.1] - 2026-08-26

### Added
- Workflow `Release` (`.github/workflows/release.yml`): тег `v*` автоматически собирает бинарник и публикует GitHub Release

### Fixed
- gofmt: `ics.go` (`s[i+1]`) и выравнивание комментариев в `ics_real_test.go` — CI Lint зелёный

### Changed
- Правила веток/CI/релизов в CONTRIBUTING.md/AGENTS.md/operations.md: PR-only, green CI обязателен, релизы минорные до v1

## [0.21.0] - 2026-08-26

### Fixed
- Приглашения Exchange-календаря (text/calendar) больше не теряются: событие извлекается
  в секцию `[СОБЫТИЕ]` и попадает в текст письма для AI (issue #1, docs/issues/1.md);
  парсер iCalendar поддерживает unfolding строк (RFC 5545 §3.1) — ранее реальные
  Exchange-писма давали обрезанный ORGANIZER и потерянных ATTENDEE.

## [0.20.2] - 2026-08-26

### Added
- Токены темы (`--mb-*` CSS custom properties) в `global.css`: светлая палитра slate, тёмная — neutral zinc (без сизового оттенка)
- Персистентность темы: `.dark` применяется до роутинга и сохраняется после F5
- Линтер фронтенда: ESLint 9 (flat config, vue3 + prettier) + Prettier; `npm run lint` в CI

### Fixed
- Тёмная тема: устранён «синеватый» фон (slate в dark-режиме вместо нейтрального zinc)
- Мелкие линт-правки в FilterBar/StatusBadge/TaskTable/TaskDetailView

## [0.20.1] - 2026-08-25

### Fixed
- Порядок секций в промпте — история цепочки до вложений
- Лимиты на размер извлекаемого текста из вложений

## [0.20.0] - 2026-08-24

### Added
- Цепочки писем: AI видит контекст thread'а
- Комментарии с kind=ai_verdict, inbox_item_id, verdict_json
- Привязка вложений к комментариям
- API для вложений комментариев

### Fixed
- Очистка JSON от BOM
- Пагинация входящих (perPage)

## [0.19.1] - 2026-08-23

### Added
- Извлечение текста из HTML-писем через goquery

## [0.19.0] - 2026-08-23

### Added
- Лента входящих (inbox_items)
- AI-очередь с retry
- Content-addressable storage для вложений
- Тёмная тема
- Production-сборка с embed фронтенда