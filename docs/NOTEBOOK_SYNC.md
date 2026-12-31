# Notebook Sync — Источник (MyRreader)

- **Обновлено:** 2026-12-31 10:35
- **Ветка:** `main`
- **Последний коммит:** `29f929c` (2026-12-31 — feat(lookup): stage Z1 - Russian Wikipedia lookup backend, SQLite v10 cache, Wails API)

## 1. Краткий статус этапов и активный шаг
- **Статус:** `main` / Завершены этапы **1–15E**, аудит **QA-0 → QA-7** (`release-1.2`), **`ADR-012`** (**П1–П4**), **`release-1.3`** и **Этап З1–З2** (кнопка «Значение» на ПК: бэкенд `ru.wikipedia.org` + SQLite v10 + UI карточки).
- **Последняя проверка:** 2026-12-31 (Этап З2): `scripts/verify.ps1 -SkipAndroid` (`go vet` 0,3 с, `staticcheck` 0,4 с, `go test` 6,2 с — все пакеты PASS, `node --test` 50/50 0,7 с вкл. `quotePopover.test.mjs` и `wordMeaningCard.test.mjs`, `npm run build` 1,1 с — `72 modules`, `index` 371,17 кБ) — **PASS**.

| Этап | Кратко | Статус |
|---|---|---|
| Ранние (32) | См. подробную историю в `docs/CHANGELOG_STAGES.md` | Завершены |
| Этап П4 | UI профилей (`ADR-012`): обёртки `wailsjs`/`api.js`, компактный переключатель в шапке (`ADR-007`), ленивая модалка управления (`profilesModal.js`, `index` 363,64 кБ), «Поделиться в профиль» (`ShareBookToProfile`) в `libraryBookModal.js`, тесты `profileLogic.test.mjs` | Завершён |
| Релиз `release-1.3` | Публичный релиз ПК (`MyRreader-portable-windows-amd64.zip`, 13,84 МБ) + Android (`MyRreader-android-v1.3.0.apk`, 5,46 МБ, `versionCode=4`), включает семейные профили (`ADR-012` П1–П4) и очистку модалки Author.Today | Завершён |
| Этап З1 | Бэкенд кнопки «Значение» на ПК: `internal/models/lookup.go`, миграция SQLite v10 (`word_lookup_cache`) + `lookup_repo.go`, клиент `internal/lookup/wiki.go` (`ru.wikipedia.org` summary + `en` `langlinks` + `list=search`, таймауты, TTL 30 дней, stale fallback), `app_lookup.go` (`LookupWord`) + `frontend/src/api.js` + `wailsjs` | Завершён |
| Этап З2 | UI кнопки «Значение» и карточки на ПК: кнопка `📖 Значение` в `quotePopover.js` (скрыта при >120 символах), `wordMeaningCard.js` + `wordMeaningLogic.js` + CSS в теме читалки (`resolveBookThemeColors`), все состояния, «Копировать», `BrowserOpenURL`, `Esc`/клик вне, защита от устаревшего ответа в `readerView.js`, 6 новых JS-тестов (`50/50`) | Завершён |

## 2. Изменённые файлы и последние коммиты
### Рабочее дерево (`git status --short`, без `data/`)
```text
 M docs/CHANGELOG_STAGES.md
 M docs/STATE.md
 M frontend/src/components/quotePopover.js
 M frontend/src/components/quotePopover.test.mjs
 M frontend/src/components/readerView.js
 M frontend/src/styles/reader.css
 M internal/db/repository.go
?? app_relocate_test.go
?? frontend/src/components/wordMeaningCard.js
?? frontend/src/components/wordMeaningCard.test.mjs
?? frontend/src/components/wordMeaningLogic.js
```

### Последние 5 коммитов
- `29f929c` (2026-12-31) feat(lookup): stage Z1 - Russian Wikipedia lookup backend, SQLite v10 cache, Wails API
- `dac9696` (2026-12-28) release: подготовить релиз 1.3 (семейные профили ПК + Android v1.3.0)
- `5fa2664` (2026-12-28) refactor: удалить поиск на Флибусте из контекстного меню и модалки Author.Today
- `0482c09` (2026-12-28) docs: обновить README.md с иллюстрациями модулей и скриншотами ПК и Android
- `8fdeec1` (2026-12-28) Initial public release of Источник (MyRreader)

### Топ-изменения за последние коммиты (без `data/`)
```text
README.md                                   | 297 ++++++++++++++++++---
android/app/build.gradle.kts                |   4 +-
app.go                                      |  47 +++-
app_lookup.go                               |  24 ++
app_lookup_test.go                          |  67 +++++
docs/CHANGELOG_STAGES.md                    |   2 +-
docs/NOTEBOOK_SYNC.md                       |  60 ++++-
docs/STATE.md                               |  14 +-
docs/images/ecosystem_pc_android.png        | Bin 0 -> 1222883 bytes
docs/images/english_in_context_showcase.png | Bin 0 -> 1009835 bytes
docs/images/hero_banner.png                 | Bin 0 -> 1892946 bytes
docs/images/profiles_home_station.png       | Bin 0 -> 847308 bytes
docs/images/quotes_pipeline.png             | Bin 0 -> 1142289 bytes
docs/images/sync_architecture.png           | Bin 0 -> 1351297 bytes
frontend/src/api.js                         |   2 +
... и ещё 14
```

## 3. Файлы в фокусе и критичные инварианты
- **Файлы в фокусе:** `android/app/src/main/java/com/myreader/app/data/`, `android/app/src/main/java/com/myreader/app/reader/`, `android/app/build.gradle.kts`, `android/app/schemas/`.

### Инварианты и запреты (из `GEMINI.md`)
- Никакого CGO: только `modernc.org/sqlite` (имя драйвера `"sqlite"`).
- Пользовательские данные хранить только в `data/` рядом с бинарником (`library.db`, `books/`, `fonts/`, `covers/`); никогда не коммитить `data/` и `*.exe`.
- В `main.go` сохранять добавление `wails.localhost` в `WAILS_DEV_ALLOWED_HOSTS` и не включать `DisableWebViewDrop: true` при `EnableFileDrop: true`.
- Никаких жёстких фиксированных тем — произвольный выбор цветов фона/текста и пользовательские пресеты.
- Утверждённый UI библиотеки («Уютный кабинет архивариуса», Вариант 3 — шапка с центрированным меню и золотой иконкой Drive, левая кожаная панель «Читательский уголок» с плашкой встык и 9-slice тиснёными рамками, стеллаж с 3D-полками) заморожен (ADR-007): не переделывать и не ломать его на последующих этапах, новый функционал встраивать строго в существующие слоты и в той же эстетике.
- Запрещено переписывать замороженные модули и утверждённый UI (`ADR-001`..`ADR-009`) без явной задачи.
- Папки `data/backups_*` и `data/preview_*` строго исключены из поиска и чтения агентом (сами файлы в `data/` не удалять без спроса пользователя).
- Не хранить фрагменты кода, временные задачи, даты и логи внутри `GEMINI.md`.

### Реестр решений (из `docs/DECISIONS.md`)
- **ADR-001** (Базовый стек и хранение): Go + Wails v2 + vanilla JS + pure-Go SQLite (`modernc.org/sqlite`), данные в `data/` рядом с бинарником.
- **ADR-002** (Windows WebView2 (dev и DnD)): Добавлять `wails.localhost` в `WAILS_DEV_ALLOWED_HOSTS`; при `EnableFileDrop` не ставить `DisableWebViewDrop`.
- **ADR-003** (Гибридный якорь и защита `.po`): Внутри MyRreader использовать `TextQuoteSelector`; для текущего обмена позициями ПК ↔ Android в `Books/.myreader_positions/` временно сохранён `.po` (`chapter_idx` + fallback на `progress_percent` и бэкап `.po`).
- **ADR-004** (Поглавная подгрузка и медиа-кэш): Отдавать главы по одной из RAM-кэша, внутренние картинки через `/book-asset/`, обложки ресайзить до ~360px.
- **ADR-005** (Типографика и режимы чтения): 2 колонки через горизонтальную пагинацию, русские переносы в Go (`&shy;`) + CSS, пресеты вместо фиксированных тем.
- **ADR-006** (Надёжность БД и Drive-дедупликация): Версионные миграции (`PRAGMA user_version`), WAL + `synchronous=NORMAL`, двойной ключ `file_hash` (SHA-256) + `file_md5`.
- **ADR-007** (Заморозка UI библиотеки (Вариант 3)): Утверждённый визуал библиотеки («Уютный кабинет архивариуса», Вариант 3) заморожен; новый функционал встраивается в существующие слоты без ломки вёрстки.
- **ADR-008** (Android-клиент MyReader (стек и архитектура)): Kotlin + Compose + Room + WorkManager + Drive API; переиспользование JS/Canvas-движка читалки в WebView; потоковый парсер FB2/FB2.ZIP на Kotlin.
- **ADR-009** (Цитаты, закладки и «Осмысление» (Этап 8)): Единый сценарий захвата с обязательным тегом; событийные JSON-пакеты в Drive (`Books/.myreader_quotes/`); Слой 2 на ПК (автономный Go-движок + опциональный модель-агностичный LM Studio `/v1`).
- **ADR-010** («Английский в контексте» (Этап 10)): Sidecar-слой `<file_hash>.layer.json` (генерация только на ПК через LM Studio с Go-префильтром; fallback = очередь `queued`), Event-Sourced прогресс в `Books/.myreader_vocab/` с детерминированной проекцией, приоритет слоёв на Canvas и нативный офлайн-TTS на Android.
- **ADR-011** (Мульти-транспортная синхронизация «Источник» (Этап 11)): Единый потоковый контракт `Transport` (`io.ReadSeeker` / `bodyProvider` + `Move`), таблица `remote_state`, hub-модель `direct` + `HubCoordinator`, DPAPI в `data/sync_secrets.dpapi`, zero-dependency HTTP на Android и ограничения `drive.file`.
- **ADR-012** (Домашняя станция с профилями и мультипрофильный LAN): Изоляция профилей по папкам `data/profiles/<id>/` + общий кэш `data/shared/` (`fonts`, `layers`, `directsync` TLS + `directsync_secrets.dpapi`); переключение через перезапуск `--profile`; мультипрофильный LAN-хаб без изменений Android; без PIN.

## 4. Следующий шаг / открытые вопросы
- **Критерий готовности:** В Android-клиенте реализован и покрыт unit/Robolectric-тестами клиент `ru.wikipedia.org` и Room-кэш `word_lookup_cache` (TTL 30 дней + stale fallback), `./gradlew :app:testDebugUnitTest --no-daemon --max-workers=1` — PASS.

### Открытые вопросы и актуальные ограничения
- Пост-аудит завершён (19.12): мусор удалён, закрыта утечка Basic Auth OPDS (ПК + Android), добавлен `scripts/verify.ps1` с `staticcheck` (исправлены `SA4011` в `lmstudio_ensure.go` и 2 `U1000`), обновлены `README.md`, `frontend/jsconfig.json`, golden-тесты Go ↔ Kotlin, `app.go` разрезан на 6 файлов, текстуры ПК (13,37 → 2,51 МБ) и 2 тяжёлых Android-ресурса (1,55 → 0,17 МБ) пережаты в WebP. На решение пользователя: ручная чистка `data/backups_*`.
- Папки `data/backups_*` и `data/preview_*` исключены из поиска и чтения агентом (не удалять без спроса пользователя).
- Единая проверка: `powershell -ExecutionPolicy Bypass -File scripts\verify.ps1` (`-SkipAndroid`, `-SkipFrontendBuild`). Актуальные метрики прогонов — в поле «Последняя проверка» выше.
- `go`, `wails`, `node`/`npm` отсутствуют в дефолтном PATH шелла — добавлять `C:\Program Files\Go\bin;$env:USERPROFILE\go\bin;C:\Program Files\nodejs`.
- Для Gradle-сборки Android задавать `JAVA_HOME=$env:USERPROFILE\AndroidTools\jdk-17` и добавлять `$env:JAVA_HOME\bin` в `PATH`; при ошибке песочницы `Access is denied` (exit code 5) сразу запускать с `BypassSandbox: true`. В `scripts\verify.ps1` и `scripts\package-android.ps1` уже прописаны `--no-daemon --max-workers=1` для предотвращения фоновых daemon и OOM при сборке.
- Room `MigrationTestHelper` под Robolectric читает `schemas/` только из `sourceSets.debug.assets` (настроено в `android/app/build.gradle.kts`, вне `release`-APK); Robolectric-тесты миграций должны иметь `@Config(application = Application::class)`.
