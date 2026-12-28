# Источник (MyRreader)

Кроссплатформенная читалка электронных книг (`.fb2.zip`, `.fb2`, `.epub`) для **Windows** и **Android** с двусторонней синхронизацией библиотеки, позиций чтения (совместимо с **Moon+ Reader** `.po`), цитат, закладок и языкового слоя через **Google Drive API**.

- **ПК (Windows):** Go + Wails v2 (WebView2) + vanilla HTML/CSS/JS (Vite 7) + pure-Go SQLite (`modernc.org/sqlite`, без CGO).
- **Android:** Kotlin + Jetpack Compose + Room (SQLite WAL) + WebView с общим Canvas-движком чтения (`frontend/src/reader`, собирается Vite в IIFE-бандл).

## Возможности
- **Библиотека:** оформление «Уютный кабинет архивариуса» (Вариант 3, ADR-007), импорт и Drag-and-Drop (`.fb2.zip`, `.fb2`, `.epub`), дедупликация по SHA-256 и MD5, ресайз обложек, серии, фасетная навигация по тегам и жанрам.
- **Читалка (общий Canvas 2D движок):** режимы *Книжный разворот*, *Стол* и *Лента*, русские переносы (Кнут–Лян), всплывающие сноски FB2, поиск по тексту, выделение цитат и тегов-якорей, Zen-режим (`Z`/`F11`), произвольные цвета и пользовательские пресеты, загрузка локальных шрифтов (`.ttf`, `.otf`, `.woff2`).
- **Синхронизация через Google Drive:** OAuth 2.0 (loopback `127.0.0.1` + PKCE), двухфазный конвейер библиотеки и `.po`-позиций Moon+ Reader, параллельная докачка и загрузка с ретраями, оффлайн-очередь, локальные бэкапы `.po`, событийный обмен цитатами и языковым слоем.
- **Сетевые каталоги:** встроенный клиент OPDS 1.2 / Atom 1.0 (прокси обложек `/opds-cover`, Basic Auth строго в пределах хоста каталога) и панель Author.Today.
- **Картотека и Слой 2 «Осмысление»:** выделения, цитаты, закладки, теги-якоря, пасьянс повторения (🟡/🟢/🔴), экспорт в Markdown, осмысление заметок через локальную LM Studio (`/v1`) или автономный Go-движок.
- **«Английский в контексте»:** вкрапления и подсказки на Canvas, гибридный трекинг экспозиций, проверка слов (hearing/deaf), синхронизация через `.myreader_vocab/` в Google Drive и нативный офлайн-TTS на Android (`AndroidTtsManager`).
- **Портативность:** все пользовательские данные ПК (`library.db`, `books/`, `covers/`, `fonts/`, `po_backups/`, токены) хранятся в папке `data/` рядом с `MyRreader.exe`.

## Разработка и проверка
*(В PowerShell убедитесь, что `go`, `wails` и `node`/`npm` доступны в `PATH`; для Android задайте `JAVA_HOME` на JDK 17.)*
- Dev-режим ПК: `wails dev`
- Все проверки одной командой (`go vet`, `go test`, `node --test`, `npm run build`, `:app:testDebugUnitTest`):
  ```powershell
  powershell -ExecutionPolicy Bypass -File scripts\verify.ps1
  ```
  Поддерживаются флаги `-SkipAndroid` и `-SkipFrontendBuild`.

## Сборка релиза
- **Windows** (портативный комплект + опциональный NSIS-установщик при наличии `makensis`):
  ```powershell
  powershell -ExecutionPolicy Bypass -File scripts\package-windows.ps1
  ```
- **Android** (APK через Gradle):
  ```powershell
  powershell -ExecutionPolicy Bypass -File scripts\package-android.ps1
  ```

## Документация
- [docs/STATE.md](docs/STATE.md) — текущее состояние, последняя проверка и следующая задача.
- [docs/DECISIONS.md](docs/DECISIONS.md) — реестр архитектурных решений (ADR).
- [docs/USER_GUIDE_ENGLISH_IN_CONTEXT.md](docs/USER_GUIDE_ENGLISH_IN_CONTEXT.md) — руководство по подсистеме «Английский в контексте».

## Лицензия
Проект распространяется под лицензией [MIT](LICENSE).
