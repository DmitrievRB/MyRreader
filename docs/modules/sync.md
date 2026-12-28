# Паспорт отсека `sync` — Синхронизация («Источник»)

> Пилотный паспорт отсека. Читать вместо обхода всего репозитория при задачах по синхронизации.

## 1. Границы
- **ПК (Go):**
  - `internal/sync/` — движок (`engine.go`), сопоставление книг (`match.go`), кодек `.po` (`po.go`), обмен цитат (`quotes_sync.go`), обмен словаря (`language_sync.go`), `remote_state.go`, профили (`profile.go`), `probe.go`.
  - `internal/gdrive/` — Google Drive (`drive.file` и `gdrive_legacy`).
  - `internal/yandex/` — Яндекс.Диск (REST + WebDAV).
  - `internal/directsync/` — прямой обмен по LAN Wi-Fi (QR/SAS/TLS pinning).
  - `app_sync.go` — Wails-фасад синхронизации (плюс вызов `SyncBookOnOpen` из `app_library.go`).
- **ПК (UI):** `frontend/src/components/syncModal.js` *(оболочка 11,6 КБ)* + `syncModalState.js`, `syncModalFormat.js`, `syncModalStep1Choose.js`, `syncModalStep2Connect.js`, `syncModalStep2Yandex.js`, `syncModalStep2Direct.js`, `syncModalStep2Google.js`, `syncModalStep3Probe.js`, `syncModalStep4Manage.js`, `syncModalDriveBrowser.js` *(нарезано в Этапе 15B)*; чистая стейт-машина в `syncWizardState.js` (+ `syncWizardState.test.mjs`).
- **Android (Kotlin):**
  - `android/app/src/main/java/com/myreader/app/sync/` (`SyncEngine.kt`, `QuotesSyncEngine.kt`, `LanguageSyncEngine.kt`, `BookMatcher.kt`, `MoonPoCodec.kt`, `GoogleDriveClient.kt`, `GoogleDriveAuthGis.kt`, `SyncCredentialStore.kt`, `DriveCredentialStore.kt`, `SyncModels.kt`, `SyncWizardState.kt`, `SyncWorker.kt`).
  - `android/app/src/main/java/com/myreader/app/sync/DriveSyncSheet.kt` *(оболочка 32,5 КБ)* + `SyncWizardStep1Choose.kt`, `SyncWizardStep2Direct.kt`, `SyncWizardStep2Yandex.kt`, `SyncWizardStep2Google.kt`, `SyncWizardStep3Probe.kt`, `SyncWizardStep4Manage.kt`, `SyncWizardStep4LegacyDrive.kt` *(нарезано в Этапе 15A)*.

## 2. Контракты и ADR
- **`ADR-006`** — двойной ключ идентификации книг `SHA-256` + `MD5` (не менять формат/логику хешей без миграции и тестов).
- **`ADR-009`** — событийный обмен цитат и тегов через `.myreader_quotes/` (идемпотентность, сохранение обратной совместимости JSON).
- **`ADR-011`** — строгая изоляция транспортов «Источник» (`yandex`, `yandex_webdav`, `gdrive`, `gdrive_legacy`, `direct`, `folder`); пакет `internal/sync` не должен напрямую импортировать `internal/gdrive` (контролируется `internal/sync/no_gdrive_import_test.go`).
- **Таблицы БД:** `remote_state`, `sync_queue`, `quote_sync_queue`, настройки профилей синхронизации.
- **Golden-контракт Go ↔ Kotlin:** `internal/sync/po_golden_test.go` ↔ `MoonPoCodec.kt` (паритет парсинга/записи `.po` Moon+ Reader).
- **Обратная совместимость:** не внедрять gzip для JSON-пакетов синхронизации без явной версионности и поддержки старых Android-клиентов.

## 3. Узкие команды проверки
- **ПК (быстрые тесты отсека):**
  ```powershell
  go test -count=1 ./internal/sync/... ./internal/gdrive/... ./internal/yandex/... ./internal/directsync/...
  ```
- **Android (быстрые тесты отсека):**
  ```powershell
  $env:JAVA_HOME = "$env:USERPROFILE\AndroidTools\jdk-17"
  $env:PATH = "$env:JAVA_HOME\bin;$env:PATH"
  Set-Location android
  .\gradlew.bat :app:testDebugUnitTest --tests "*Sync*" --tests "*BookMatcher*" --no-daemon --max-workers=1 --console=plain
  ```
- **Финальная проверка перед коммитом:** `powershell -ExecutionPolicy Bypass -File scripts\verify.ps1` (или `-SkipAndroid` для правок только на ПК).

## 4. Не читать без прямой нужды
- `internal/parser/`, `internal/hyphen/`, `internal/bookcache/`, `internal/opds/`, `internal/authortoday/`, `internal/reflection/`, `internal/langlayer/`
- `frontend/src/reader/`, `frontend/src/components/libraryView.js`, `frontend/src/components/cardfileView.js`
- `android/app/src/main/java/com/myreader/app/parser/`, `reader/`, `opds/`
