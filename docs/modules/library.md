# Паспорт отсека `library` — Библиотека ПК («Уютный кабинет архивариуса»)

> Паспорт отсека. Читать вместо обхода всего репозитория при задачах по библиотеке ПК.

## 1. Границы
- **ПК (Go):**
  - `app_library.go` — Wails-методы каталога, импорта, обложек, правки метаданных и запуска фоновой синхронизации при открытии книги.
  - `internal/db/` — хранение `books`, `remote_books`, метаданных обогащения и настроек.
  - `internal/opds/`, `internal/authortoday/` — источники каталогов и прокси обложек `/opds-cover`, `/at-cover`.
- **ПК (UI):** `frontend/src/components/libraryView.js` *(оболочка 16,2 КБ)* + `libraryHeader.js` (14,5 КБ), `librarySidebar.js` (27,0 КБ), `libraryShelf.js` (8,3 КБ), `libraryBookModal.js` (17,1 КБ), `libraryFilters.js` (14,3 КБ), `libraryUtils.js` (11,8 КБ), `librarySyncBanner.js` (5,5 КБ) *(нарезано в Этапе 15D)*; канонизация/иерархия в `frontend/src/libraryCatalog.js`; стили в `frontend/src/styles/library.css`, `archivist.css`.

## 2. Контракты и ADR
- **`ADR-007`** — визуал и вёрстка стартовой библиотеки («Уютный кабинет архивариуса», Вариант 3) заморожены: DOM, классы, атрибуты и CSS не менять без отдельного согласованного решения.
- **`ADR-004`** — обложки и ассеты раздаются через локальный сервер (`/covers/`).
- **`ADR-010`** — на карточке книги и в модалке «О книге» отображается статус sidecar-слоя «Английский в контексте» (`state.bookLayers`).

## 3. Узкие команды проверки
```powershell
cd frontend
node --test
npm run build
```
- **Финальная проверка перед коммитом:** `powershell -ExecutionPolicy Bypass -File scripts\verify.ps1 -SkipAndroid`

## 4. Не читать без прямой нужды
- `frontend/src/reader/`, `frontend/src/components/readerView.js`, `frontend/src/components/syncModal*.js`
- `internal/parser/`, `internal/hyphen/`, `internal/sync/`, `internal/reflection/`
- `android/`
