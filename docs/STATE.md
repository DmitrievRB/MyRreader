# Текущее состояние проекта

- **Ветка / Статус:** `main` / Завершены этапы **1–15E**, аудит **QA-0 → QA-7** (`release-1.2`), **`ADR-012`** (**П1–П4**), **`release-1.3`** и **Этапы З1–З4** (кнопка «Значение» на базе `ru.wikipedia.org`: бэкенд и UI на ПК + Android-клиент, Room v5 и Compose UI).
- **Последняя проверка:** 2026-12-31 (Этап З4): `.\gradlew.bat :app:testDebugUnitTest --no-daemon --max-workers=1` (`165/165` PASS, 50 с, вкл. `WordMeaningControllerTest` 4/4) и `:app:assembleDebug --no-daemon --max-workers=1` (28 с) — **PASS**.

## Завершённые этапы
*(Детализация по каждому этапу вынесена в [CHANGELOG_STAGES.md](CHANGELOG_STAGES.md).)*

| Этап | Краткое содержание | Статус |
|---|---|---|
| Этап 1 | Локальная библиотека, парсеры `.fb2.zip`/`.fb2`/`.epub`, SQLite WAL, шрифты, цвета | Завершён |
| Этап 2A | Миграция SQLite v2, поглавный парсер, `/book-asset/`, `TextQuoteSelector`, переносы | Завершён |
| Этап 2B | Миграция v3 (`bookmarks`), книжный разворот, 5 пресетов, Zen, сноски, поиск | Завершён |
| Этап 3 | OAuth 2.0 (loopback + PKCE), `internal/gdrive`, автообновление токенов, мастер | Завершён |
| Этап 4 | Парсер `.po` Moon+ Reader, миграция v4, двухфазный `internal/sync/`, облачные карточки | Завершён |
| Этап 5 | Иконка/метаданные Windows, `winstate`, докачка Drive, кодировки FB2, портативный релиз | Завершён |
| Этап 6A | UI «Уютный кабинет архивариуса» (Вариант 3, ADR-007), правка метаданных, оверлей | Завершён |
| Этап 7 | OPDS 1.2 / Atom 1.0 (`internal/opds/`), миграция v5, прокси `/opds-cover`, браузер | Завершён |
| Этап 6B | Canvas 2D режимы (`SpreadRenderer`, `DeskRenderer`, `RibbonRenderer`), `PaginatorEngine` | Завершён |
| Доп. ПК | Панель Author.Today + фасетная навигация по тегам и жанрам в левой панели | Завершён |
| Этап 9A–9F | Android-клиент (Compose, Room WAL, WebView Canvas, FB2-парсер, Drive sync, R8 APK) | Завершён |
| Этап 8A–8D | Цитаты, закладки, теги-якоря (ПК + Android), событийный обмен через Drive (ADR-009) | Завершён |
| Этап 8E | Картотека на ПК (`cardfileView.js`), 4 вкладки, пасьянс 🟡/🟢/🔴, экспорт Markdown | Завершён |
| Этап 8F | Слой 2 «Осмысление» (`internal/reflection/`, LM Studio `/v1` + автономный Go-движок) | Завершён |
| Этап 10.0, 10A–10F | Подсистема «Английский в контексте»: ТЗ v2.0 + ADR-010, БД SQLite v8 / Room v3, проекция словаря, генератор ПК (LM Studio `/v1`), Canvas-вкрапления и гибридный `exposure`, проверка слов (hearing/deaf) и синхронизация Drive (ПК ↔ Android), Android UI + нативный офлайн-TTS (`AndroidTtsManager.kt`) | Завершён (вручную проверен) |
| Этап 11 (S0–S8) | Публичная мульти-транспортная синхронизация «Источник» (`ADR-011`, `yandex`, `yandex_webdav`, `gdrive` `drive.file`, `gdrive_legacy`, `direct` LAN Wi-Fi + QR/SAS/TLS pinning, `folder`, единый 4-шаговый мастер на ПК и Android, SQLite v9 / Room v4, презентация S8) | Завершён (вручную проверен) |
| Этап 12 | Нативный Kotlin ePub-движок на Android (`EpubParser.kt`, `EpubHtml.kt`, `BookParser.kt`, импорт, OPDS, синк, WebView-медиа) | Завершён |
| Этап 13 | Страховка git, флаги Gradle/Wails, `scripts/measure.ps1` + `docs/METRICS.md`, паспорт `docs/modules/sync.md`, архивация старых ТЗ | Завершён |
| Этап 14A | ПК: неблокирующий `OpenBook` с фоновым `SyncBookOnOpen` + защита от гонки + однопроходный `parser.FileHashes` | Завершён |
| Этап 14B | Android: вынос base64-текстур из `reader-engine.js` в `assets/reader/img/` (1,91 → 0,13 МБ) + флаг обслуживания в `BookImporter.kt` + `METRICS.md` | Завершён |
| Этап 15A | Android (`sync`): нарезка `DriveSyncSheet.kt` (129,4 → 32,5 КБ) + 7 файлов `SyncWizardStep*.kt` (5,2–19,3 КБ) без изменения логики и UI | Завершён |
| Этап 15B | ПК (`sync`): нарезка `syncModal.js` (100,7 → 11,6 КБ) + 10 модулей `syncModal*.js` (1,4–24,0 КБ) без изменения логики, DOM, классов и CSS | Завершён |
| Этап 15C | Android (`reader`): нарезка `ReaderPanels.kt` (107,3 → 5,6 КБ) + 8 файлов `Reader*.kt` (2,2–33,9 КБ) без изменения логики, тем и Compose | Завершён |
| Этап 15D | ПК (`library`, `ADR-007`): нарезка `libraryView.js` (111,9 → 16,2 КБ) + 7 модулей `library*.js` (5,5–27,0 КБ), DOM/CSS/PNG 0 byte diff | Завершён |
| Этап 15E | ПК / инфраструктура: ленивый `import()` для 5 модалок (`index` 572,68 → 352,62 кБ), `// ADR-00X:` метки (`main.go`, `db.go`, `ReaderAssetLoader.kt`), `.git/hooks/pre-commit` | Завершён |
| Этап QA-0 | Страховка git (`bundle` + `push`), `verify.ps1`, свежие сборки ПК и Android, `adb install -r` | Завершён |
| Этап QA-3+QA-4 | P0-1/P0-2/P0-3: кнопки/панель закладок и цитат Android, переход `ReaderJumpTarget`, relink по MD5/NFC, допосев закладок на транспорт, `TrySyncQuotes` | Завершён (ждёт UI-приёмки после разблокировки) |
| Этап QA-1+QA-2 | Аудит ядра/парсеров/БД (`library.db` 415/415, 4 `.epub`, хеши OK) и читалки/Canvas 2D; исправлены `QA1-1`..`QA1-6`, `QA2-1`..`QA2-3` (фоновый `openSyncJob` `17B`, `#`-сноски, URL шрифтов, санитизация, EPUB/FB2) | Завершён |
| Этап QA-5+QA-6+QA-7 | Аудит «Английского в контексте» + TTS (`QA5-1`..`QA5-2`), OPDS + Author.Today (`QA6-1`..`QA6-4`), финальный `verify.ps1` + Android-тесты PASS, свежие ПК `.zip` (`13,80 МБ`) + Android `.apk` (`5,46 МБ`), `adb install -r` OK, опубликован GitHub Release `release-1.2` | Завершён |
| Этап П1 | Ядро профилей (`ADR-012`): `internal/profiles`, разделение `data/shared/` + `data/profiles/<id>/`, автомиграция, `--profile`, `DirectSyncSecretsPath` | Завершён |
| Этап П2 | Мультипрофильный LAN (`ADR-012`): общий `directsync_secrets.dpapi` + миграция из `default`, `PairedClient.ProfileID`, роутинг `sync_hub/` с `HubCoordinator` на профиль, автозапуск LAN, фильтрация UI | Завершён |
| Этап П3 | Wails API профилей (`ADR-012`): `app_profiles.go` (CRUD + защита активного/последнего), `SwitchProfile` (winstate + остановка синков/LAN + WAL + перезапуск `--profile`), `ShareBookToProfile` (копия + дедупликация MD5/SHA-256), тесты | Завершён |
| Этап П4 | UI профилей (`ADR-012`): обёртки `wailsjs`/`api.js`, компактный переключатель в шапке (`ADR-007`), ленивая модалка управления (`profilesModal.js`, `index` 363,64 кБ), «Поделиться в профиль» (`ShareBookToProfile`) в `libraryBookModal.js`, тесты `profileLogic.test.mjs` | Завершён |
| Релиз `release-1.3` | Публичный релиз ПК (`MyRreader-portable-windows-amd64.zip`, 13,84 МБ) + Android (`MyRreader-android-v1.3.0.apk`, 5,46 МБ, `versionCode=4`), включает семейные профили (`ADR-012` П1–П4) и очистку модалки Author.Today | Завершён |
| Этап З1 | Бэкенд кнопки «Значение» на ПК: `internal/models/lookup.go`, миграция SQLite v10 (`word_lookup_cache`) + `lookup_repo.go`, клиент `internal/lookup/wiki.go` (`ru.wikipedia.org` summary + `en` `langlinks` + `list=search`, таймауты, TTL 30 дней, stale fallback), `app_lookup.go` (`LookupWord`) + `frontend/src/api.js` + `wailsjs` | Завершён |
| Этап З2 | UI кнопки «Значение» и карточки на ПК: кнопка `📖 Значение` в `quotePopover.js` (скрыта при >120 символах), `wordMeaningCard.js` + `wordMeaningLogic.js` + CSS в теме читалки (`resolveBookThemeColors`), все состояния, «Копировать», `BrowserOpenURL`, `Esc`/клик вне, защита от устаревшего ответа в `readerView.js`, 6 новых JS-тестов (`50/50`) | Завершён |
| Этап З3 | Android-клиент Википедии и Room v5: `WordLookupModels.kt`, `WordLookupCacheEntity` + `WordLookupCacheDao` + `MIGRATION_4_5` (`schemas/.../5.json`), `WikiLookupClient.kt` (`ru` REST summary + `en` `langlinks` + `ru` `list=search`, таймауты, TTL 30 дн. + stale fallback), `RoomWordLookupCacheStore`, `AppContainer`, 9 тестов `WikiLookupClientTest` + `Migration4To5Test` (`161/161`) | Завершён |
| Этап З4 | Android Compose UI кнопки «Значение» и карточки: `WikiLookupClient.normalizeQueryOrNull`/`isEligible`/`buildWikipediaSearchUrl`, кнопка `📖 Значение` в `SelectionActionBar` (`QuoteCaptureSheet.kt`), `WordMeaningBottomSheet` (`ReaderWordMeaningSheet.kt`) в теме читалки (`resolveReaderModalColors`), `ReaderController.lookupSelectionMeaning` с защитой от устаревшего ответа (`requestId`), `ReaderScreen.kt`, 4 теста `WordMeaningControllerTest` (`165/165` PASS + `assembleDebug`) | Завершён |

## Следующая задача в очереди
- **Текущая задача:** **Ручная UI-приёмка фичи «Значение» (ПК + Android) и профилей (`ADR-012`)** (при необходимости — полный прогон `scripts\verify.ps1` и сборка релиза).
- **Файлы в фокусе:** `android/app/src/main/java/com/myreader/app/reader/ReaderWordMeaningSheet.kt`, `android/app/src/main/java/com/myreader/app/reader/ReaderController.kt`, `android/app/src/main/java/com/myreader/app/reader/ReaderScreen.kt`, `frontend/src/components/wordMeaningCard.js`.
- **Критерий готовности:** Проверены на устройстве/ПК сценарии выделения слова (`standard`, `disambiguation`, `fromCache`, `not_found`, офлайн-ошибка + «Повторить», >120 символов), тема карточки, «Копировать» и «Открыть в Википедии».
- **Отложено в бэклог:** полное удаление `bookmarks` (оставить только цитаты с якорями `TextQuoteSelector` на ПК и Android).

## Актуальные грабли / Окружение
- Единая проверка: `powershell -ExecutionPolicy Bypass -File scripts\verify.ps1` (`-SkipAndroid`, `-SkipFrontendBuild`). Актуальные метрики прогонов — в поле «Последняя проверка» выше.
- Пост-аудит завершён (19.12): мусор удалён, закрыта утечка Basic Auth OPDS (ПК + Android), добавлен `scripts/verify.ps1` с `staticcheck` (исправлены `SA4011` в `lmstudio_ensure.go` и 2 `U1000`), обновлены `README.md`, `frontend/jsconfig.json`, golden-тесты Go ↔ Kotlin, `app.go` разрезан на 6 файлов, текстуры ПК (13,37 → 2,51 МБ) и 2 тяжёлых Android-ресурса (1,55 → 0,17 МБ) пережаты в WebP. На решение пользователя: ручная чистка `data/backups_*`.
- `go`, `wails`, `node`/`npm` отсутствуют в дефолтном PATH шелла — добавлять `C:\Program Files\Go\bin;$env:USERPROFILE\go\bin;C:\Program Files\nodejs`.
- Для Gradle-сборки Android задавать `JAVA_HOME=$env:USERPROFILE\AndroidTools\jdk-17` и добавлять `$env:JAVA_HOME\bin` в `PATH`; при ошибке песочницы `Access is denied` (exit code 5) сразу запускать с `BypassSandbox: true`. В `scripts\verify.ps1` и `scripts\package-android.ps1` уже прописаны `--no-daemon --max-workers=1` для предотвращения фоновых daemon и OOM при сборке.
- Room `MigrationTestHelper` под Robolectric читает `schemas/` только из `sourceSets.debug.assets` (настроено в `android/app/build.gradle.kts`, вне `release`-APK); Robolectric-тесты миграций должны иметь `@Config(application = Application::class)`.
- Для команд `git` на Windows указывать `-c safe.directory=D:/BackUp/Project/MyRreader`.
- `makensis` (NSIS) в системе не установлен — `scripts/package-windows.ps1` собирает портативный релиз и пропускает NSIS-инсталлятор.
- Не запускать Gradle параллельно с Go/Wails-сборкой (нехватка нативной памяти Windows в Kotlin daemon); в песочнице для `staticcheck` задавать `$env:LOCALAPPDATA = $env:TEMP`.
- Папки `data/backups_*` и `data/preview_*` исключены из поиска и чтения агентом (не удалять без спроса пользователя).
