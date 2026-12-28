package com.myreader.app.sync

import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.BookmarkEntity
import com.myreader.app.data.db.RemoteBookEntity
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import com.myreader.app.library.CatalogMetadataHelper
import com.myreader.app.parser.BookParser
import com.myreader.app.parser.FileHasher
import com.myreader.app.reader.BookSessionManager
import com.myreader.app.sync.transport.RemoteFile
import com.myreader.app.sync.transport.RemoteStateStore
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.SyncTransport
import com.myreader.app.sync.transport.TransportException
import com.myreader.app.sync.transport.TransportPath
import com.myreader.app.sync.transport.putBytes
import com.myreader.app.sync.transport.putFile
import com.myreader.app.sync.transport.readAllBytes
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.charset.StandardCharsets
import java.util.Locale
import kotlin.math.abs

/**
 * Multi-contour library, `.po` position, quote, and language synchronization engine
 * operating strictly over [SyncTransport] without direct provider API dependencies.
 */
class SyncEngine(
    private val transport: SyncTransport,
    private val repository: LibraryRepository,
    private val storage: AppStorage,
    private val bookImporter: BookImporter,
    private val sessionManager: BookSessionManager? = null,
    private val json: Json = LibraryRepository.defaultJson,
    private val quotesRepository: QuotesRepository? = null,
    private val quotesDeviceIdOverride: String? = null,
    private val languageRepository: LanguageRepository? = null,
    private val languageDeviceIdOverride: String? = null,
    private val booksRoot: String = "",
    private val isConnected: () -> Boolean = { true },
    private val hasBooksRoot: () -> Boolean = { true },
    private val remoteStateStore: RemoteStateStore? = null,
    private val booksRootProvider: () -> String = { booksRoot },
) {
    private val syncMutex = Mutex()
    private val quotesSyncEngine: QuotesSyncEngine? = quotesRepository?.let { qRepo ->
        QuotesSyncEngine(
            transport = transport,
            libraryRepository = repository,
            quotesRepository = qRepo,
            booksRoot = booksRoot,
            isConnected = { isConnected() && hasBooksRoot() },
            deviceIdOverride = quotesDeviceIdOverride,
            booksRootProvider = booksRootProvider,
        )
    }
    private val languageSyncEngine: LanguageSyncEngine? = languageRepository?.let { lRepo ->
        LanguageSyncEngine(
            transport = transport,
            libraryRepository = repository,
            languageRepository = lRepo,
            storage = storage,
            booksRoot = booksRoot,
            isConnected = { isConnected() && hasBooksRoot() },
            remoteStateStore = remoteStateStore,
            deviceIdOverride = languageDeviceIdOverride,
            booksRootProvider = booksRootProvider,
        )
    }

    private data class RemoteEntry(
        val remote: RemoteFile,
        val driveFile: DriveFile,
    )

    private val _progress = MutableStateFlow(SyncProgressState())
    val progress: StateFlow<SyncProgressState> = _progress.asStateFlow()

    fun dismissProgressBanner() {
        _progress.value = SyncProgressState()
    }

    private fun rootPath(rel: String): String = TransportPath.joinPath(booksRootProvider(), rel)

    private suspend fun toRemoteEntry(rf: RemoteFile): RemoteEntry {
        val pid = remoteStateStore?.getProviderId(transport.id, rf.path)?.takeIf { it.isNotBlank() } ?: rf.path
        val df = DriveFile(
            id = pid,
            name = rf.name,
            size = rf.size,
            md5Checksum = rf.md5,
            modifiedMs = rf.modTimeMs,
            isFolder = rf.isDir,
        )
        return RemoteEntry(remote = rf, driveFile = df)
    }

    suspend fun syncAll(
        trigger: String = "manual",
        includeHeavy: Boolean = true,
    ): SyncSummary = withContext(Dispatchers.IO) {
        if (!isConnected()) {
            throw DriveNotConnectedException()
        }

        syncMutex.lock()
        try {
            val prefs = repository.getSyncPreferences()
            val rootAvailable = hasBooksRoot()
            val errors = mutableListOf<String>()
            var downloaded = 0
            var uploaded = 0
            var linked = 0
            var remoteOnlyCount = 0
            var positionsPulled = 0
            var positionsPushed = 0
            var bookmarksSynced = 0
            var quotesPulled = 0
            var quotesPushed = 0
            var layersPulled = 0
            var vocabPulled = 0
            var vocabPushed = 0

            emitProgress(
                visible = true,
                phase = "library",
                title = "Фаза 1 · Сверка книжной полки и облака…",
                detail = "Проверка оффлайн-очереди и каталога книг",
                progress = 12,
            )

            // Step 0: Flush pending offline queue first
            val (queueFlushed, queueErrs) = flushQueueLocked(rootAvailable, includeHeavy)
            errors.addAll(queueErrs)

            // Resolve positions (.po) folder: <booksRoot>/.myreader_positions
            var poEntries: List<RemoteEntry> = emptyList()
            val poDir = rootPath(POSITIONS_SUBFOLDER_NAME)
            if (rootAvailable) {
                runCatching { listPositionsEntries(poDir) }
                    .onSuccess { poEntries = it }
                    .onFailure { err ->
                        errors.add("папка позиций (.po): ${err.message}")
                        repository.logSyncEvent(
                            message = "Не удалось прочитать папку позиций (.po): ${err.message}",
                            level = "warn",
                            kind = "library",
                        )
                    }
            }

            val (poByBookLower, poById) = indexPoEntries(poEntries)

            var envelopeEntry: RemoteEntry? = null
            var remoteEnvelope: MyReaderSyncEnvelope? = null

            // Phase 1: Library synchronization
            if (rootAvailable) {
                val rootListing = try {
                    transport.list(booksRootProvider())
                } catch (ce: CancellationException) {
                    throw ce
                } catch (err: Throwable) {
                    emitProgress(
                        visible = true,
                        phase = "error",
                        title = "Ошибка сверки Библиотеки",
                        detail = err.message ?: "Не удалось прочитать папку книг",
                        progress = 100,
                    )
                    repository.logSyncEvent(
                        message = "Ошибка чтения папки книг: ${err.message}",
                        level = "error",
                        kind = "library",
                    )
                    throw err
                }

                val remoteEntries = rootListing.map { toRemoteEntry(it) }
                val remoteEntryById = remoteEntries.associateBy { it.driveFile.id }
                val remoteDriveFiles = remoteEntries.map { it.driveFile }

                envelopeEntry = remoteEntries.firstOrNull {
                    !it.remote.isDir && it.remote.name == SYNC_ENVELOPE_FILENAME
                }

                val localBooks = repository.getAllBooks()
                val localBooksById = localBooks.associateBy { it.id }
                val matches = BookMatcher.reconcileBooks(localBooks, remoteDriveFiles)

                data class DownloadItem(val entry: RemoteEntry, val poEntry: RemoteEntry?)
                val remoteOnly = mutableListOf<RemoteBookEntity>()
                val toDownload = mutableListOf<DownloadItem>()
                val toUploadIds = mutableListOf<Long>()

                for (m in matches) {
                    when (m.matchedBy) {
                        BookMatcher.MatchKind.DRIVE_ID,
                        BookMatcher.MatchKind.MD5,
                        BookMatcher.MatchKind.FILENAME -> {
                            val matchedEntry = m.remoteFile?.let { remoteEntryById[it.id] }
                            if (m.needsLink && m.localBookId > 0L && m.remoteFile != null) {
                                repository.updateBookDriveFileId(m.localBookId, m.remoteFile.id)
                                linked++
                            }
                            if (matchedEntry != null) {
                                remoteStateStore?.upsertRemoteFile(
                                    transport.id,
                                    matchedEntry.remote,
                                    providerIdOverride = matchedEntry.driveFile.id,
                                )
                            }
                            val localBook = localBooksById[m.localBookId]
                            if (localBook != null && matchedEntry != null && includeHeavy) {
                                val localFile = localBook.filePath.takeIf { it.isNotBlank() }?.let(::File)
                                if (
                                    (localFile == null || !isLocalFileReadable(localFile)) &&
                                    BookMatcher.isAndroidImportableBookFile(matchedEntry.remote.name)
                                ) {
                                    val poEntry = poByBookLower[matchedEntry.remote.name.lowercase(Locale.ROOT)]
                                    val hasPo = poEntry != null
                                    val shouldRestore = prefs.autoDownloadMode == "all" ||
                                        (prefs.autoDownloadMode == "po_only" && hasPo)
                                    if (shouldRestore) {
                                        toDownload.add(DownloadItem(entry = matchedEntry, poEntry = poEntry))
                                    }
                                }
                            }
                        }
                        BookMatcher.MatchKind.FILENAME_CONFLICT -> {
                            repository.logSyncEvent(
                                message = "Конфликт версий по имени файла «${m.localFilename}» (разный MD5)",
                                level = "warn",
                                kind = "library",
                                bookTitle = m.localTitle,
                            )
                        }
                        BookMatcher.MatchKind.LOCAL_ONLY -> {
                            if (includeHeavy && prefs.autoUploadLocalBooks && m.localBookId > 0L) {
                                toUploadIds.add(m.localBookId)
                            }
                        }
                        BookMatcher.MatchKind.REMOTE_ONLY -> {
                            val rf = m.remoteFile ?: continue
                            val entry = remoteEntryById[rf.id] ?: continue
                            val poEntry = poByBookLower[rf.name.lowercase(Locale.ROOT)]
                            val hasPo = poEntry != null
                            val canImport = BookMatcher.isAndroidImportableBookFile(rf.name)
                            val shouldAutoDownload = includeHeavy && canImport && (
                                prefs.autoDownloadMode == "all" ||
                                    (prefs.autoDownloadMode == "po_only" && hasPo)
                                )
                            if (shouldAutoDownload) {
                                toDownload.add(DownloadItem(entry = entry, poEntry = poEntry))
                            } else {
                                var poTs = 0L
                                var poPct = 0.0
                                if (poEntry != null) {
                                    runCatching {
                                        val raw = transport.readAllBytes(poEntry.remote.path, MAX_PO_BYTES).first
                                        val parsed = MoonPoCodec.parsePo(raw)
                                        poTs = parsed.timestampMs
                                        poPct = parsed.percent
                                    }
                                }
                                remoteOnly.add(
                                    RemoteBookEntity(
                                        driveFileId = rf.id,
                                        name = rf.name,
                                        size = rf.size,
                                        md5Checksum = rf.md5Checksum,
                                        modifiedMs = rf.modifiedMs,
                                        poFileId = poEntry?.driveFile?.id.orEmpty(),
                                        poTimestampMs = poTs,
                                        poPercent = poPct,
                                        updatedAt = System.currentTimeMillis(),
                                    )
                                )
                            }
                        }
                    }
                }

                val remoteBookCount = remoteDriveFiles.count {
                    !it.isFolder && !it.trashed && BookMatcher.isSupportedDriveBookFile(it.name)
                }

                // Upload local-only books (heavy contour)
                if (toUploadIds.isNotEmpty()) {
                    toUploadIds.forEachIndexed { idx, bookId ->
                        val book = repository.getBookById(bookId)
                        if (book == null || book.filePath.isBlank()) return@forEachIndexed
                        val localFile = File(book.filePath)
                        if (!localFile.exists()) return@forEachIndexed
                        if (!isLocalFileReadable(localFile)) {
                            repository.logSyncEvent(
                                message = "Нет доступа на чтение файла «${book.filename}». Проверьте разрешение «Доступ ко всем файлам» в настройках Android.",
                                level = "warn",
                                kind = "upload",
                                bookTitle = book.title,
                            )
                            return@forEachIndexed
                        }

                        emitProgress(
                            visible = true,
                            phase = "library",
                            title = "Фаза 1 · Выгрузка книг в облако…",
                            detail = "На диске: $remoteBookCount · ${idx + 1} / ${toUploadIds.size} · ${book.title}",
                            progress = 20 + ((idx + 1) * 15 / toUploadIds.size.coerceAtLeast(1)),
                        )

                        runCatching {
                            uploadLocalBookFile(book, localFile)
                        }.onSuccess {
                            uploaded++
                            repository.logSyncEvent(
                                message = "Книга «${book.filename}» выгружена в хранилище",
                                level = "info",
                                kind = "upload",
                                bookTitle = book.title,
                            )
                        }.onFailure { err ->
                            errors.add("выгрузка ${book.filename}: ${err.message}")
                            repository.enqueueSync("upload_book", book.id, lastError = err.message.orEmpty())
                            repository.logSyncEvent(
                                message = "Выгрузка поставлена в оффлайн-очередь: ${err.message}",
                                level = "warn",
                                kind = "queue",
                                bookTitle = book.title,
                            )
                        }
                    }
                }

                // Download missing books (heavy contour)
                if (toDownload.isNotEmpty()) {
                    toDownload.forEachIndexed { idx, item ->
                        val entry = item.entry
                        emitProgress(
                            visible = true,
                            phase = "library",
                            title = "Фаза 1 · Загрузка книг из облака…",
                            detail = "На диске: $remoteBookCount · ${idx + 1} / ${toDownload.size} · ${entry.remote.name}",
                            progress = 35 + ((idx + 1) * 35 / toDownload.size.coerceAtLeast(1)),
                        )

                        runCatching {
                            downloadAndImportRemoteFile(entry)
                        }.onSuccess {
                            downloaded++
                        }.onFailure { err ->
                            errors.add("скачивание ${entry.remote.name}: ${err.message}")
                            repository.logSyncEvent(
                                message = "Не удалось скачать книгу: ${err.message}",
                                level = "warn",
                                kind = "download",
                                bookTitle = entry.remote.name,
                            )
                            remoteOnly.add(
                                RemoteBookEntity(
                                    driveFileId = entry.driveFile.id,
                                    name = entry.remote.name,
                                    size = entry.remote.size,
                                    md5Checksum = entry.remote.md5,
                                    modifiedMs = entry.remote.modTimeMs,
                                    poFileId = item.poEntry?.driveFile?.id.orEmpty(),
                                    updatedAt = System.currentTimeMillis(),
                                )
                            )
                        }
                    }
                }

                repository.replaceRemoteBooks(remoteOnly)
                remoteOnlyCount = remoteOnly.size

                runCatching {
                    syncLibraryCatalog(remoteEntries)
                }.onFailure { err ->
                    errors.add("каталог тегов: ${err.message}")
                    repository.logSyncEvent(
                        message = "Ошибка синхронизации тегов: ${err.message}",
                        level = "warn",
                        kind = "catalog",
                    )
                }
            }

            // Load sidecar envelope if available
            if (rootAvailable && envelopeEntry != null) {
                remoteEnvelope = downloadEnvelope(envelopeEntry)
            }

            // Phase 2: Position synchronization (.po) + sidecar TextQuoteSelector & bookmarks
            if (rootAvailable) {
                emitProgress(
                    visible = true,
                    phase = "positions",
                    title = "Фаза 2 · Сверка закладок и позиций (.po)…",
                    detail = "Поиск последней активной книги и точных якорей",
                    progress = 75,
                )

                val localBooks = repository.getAllBooks()
                val poRaw = hashMapOf<String, ByteArray>()
                val poParsed = hashMapOf<String, MoonPoCodec.PoPosition>()

                for (pe in poEntries) {
                    runCatching {
                        val raw = transport.readAllBytes(pe.remote.path, MAX_PO_BYTES).first
                        val parsed = MoonPoCodec.parsePo(raw)
                        poRaw[pe.driveFile.id] = raw
                        poParsed[pe.driveFile.id] = parsed
                    }
                }

                var winnerTs = 0L
                var winnerPoEntry: RemoteEntry? = null
                var winnerBook: BookEntity? = null

                for (pe in poEntries) {
                    val parsed = poParsed[pe.driveFile.id] ?: continue
                    if (winnerPoEntry == null || parsed.timestampMs > winnerTs) {
                        winnerTs = parsed.timestampMs
                        winnerPoEntry = pe
                        winnerBook = findBookForPoEntry(pe, localBooks)
                    }
                }

                for (b in localBooks) {
                    val pe = findMatchingPoEntry(b, poById, poByBookLower)
                    if (pe == null) {
                        val (wasSynced, syncedAtMs, legacyOnly) = wasPoSyncedRemotely(b)
                        if (wasSynced) {
                            val skip = if (legacyOnly) {
                                winnerPoEntry == null || b.syncTimestampMs <= winnerTs
                            } else {
                                syncedAtMs == 0L || b.syncTimestampMs <= syncedAtMs + 2_000L
                            }
                            if (skip) {
                                // Previously synced .po was deleted remotely and book was not re-read since.
                                continue
                            }
                        }
                    }
                    if (hasReadingProgress(b) && b.syncTimestampMs > winnerTs) {
                        winnerTs = b.syncTimestampMs
                        winnerBook = b
                        winnerPoEntry = pe
                    }
                }

                var keepPoId = ""
                var winnerBookId = 0L

                if (winnerBook != null) {
                    winnerBookId = winnerBook.id
                    if (winnerPoEntry != null) {
                        keepPoId = winnerPoEntry.driveFile.id
                        val res = runCatching {
                            reconcileBookPo(winnerBook, winnerPoEntry, remoteEnvelope)
                        }
                        res.onSuccess { (pulled, pushed) ->
                            if (pulled) positionsPulled++
                            if (pushed) positionsPushed++
                        }.onFailure { err ->
                            if (winnerBook.syncTimestampMs > 0L && hasReadingProgress(winnerBook) && isLikelyPushError(err)) {
                                repository.enqueueSync("push_po", winnerBook.id, lastError = err.message.orEmpty())
                            }
                            errors.add("${winnerBook.title}: ${err.message}")
                            repository.logSyncEvent(
                                message = "Ошибка сверки .po: ${err.message}",
                                level = "warn",
                                kind = "position",
                                bookTitle = winnerBook.title,
                            )
                        }
                    } else if (winnerBook.syncTimestampMs > 0L && hasReadingProgress(winnerBook)) {
                        runCatching {
                            transport.ensureDir(poDir)
                            createRemotePoResult(poDir, winnerBook)
                        }.onSuccess { created ->
                            keepPoId = created.driveFile.id
                            positionsPushed++
                        }.onFailure { err ->
                            errors.add("создание .po ${winnerBook.title}: ${err.message}")
                            repository.enqueueSync("push_po", winnerBook.id, lastError = err.message.orEmpty())
                            repository.logSyncEvent(
                                message = "Позиция поставлена в оффлайн-очередь: ${err.message}",
                                level = "warn",
                                kind = "queue",
                                bookTitle = winnerBook.title,
                            )
                        }
                    }
                } else if (winnerPoEntry != null) {
                    keepPoId = winnerPoEntry.driveFile.id
                }

                if (keepPoId.isNotBlank()) {
                    pruneOtherRemotePoFiles(poEntries, keepPoId, poRaw)
                }
                clearOtherBooksSyncState(winnerBookId, localBooks)
            }

            // Reconcile sidecar TextQuoteSelector anchors + bookmarks across devices
            if (rootAvailable) {
                runCatching {
                    syncSidecarEnvelope(remoteEnvelope)
                }.onSuccess { (anchorsUpdated, bmsSynced) ->
                    positionsPulled += anchorsUpdated
                    bookmarksSynced += bmsSynced
                }.onFailure { err ->
                    errors.add("синхронизация якорей/закладок: ${err.message}")
                }
            }

            // Phase 3: Event-driven quotes, bookmarks, and tags sync via <booksRoot>/.myreader_quotes/
            if (rootAvailable && quotesSyncEngine != null) {
                runCatching {
                    quotesSyncEngine.syncQuotes()
                }.onSuccess { qRes ->
                    quotesPulled += qRes.quotesPulled
                    quotesPushed += qRes.quotesPushed
                    errors.addAll(qRes.errors)
                }.onFailure { err ->
                    errors.add("синхронизация цитат: ${err.message}")
                }
            }

            // Phase 4: English-in-Context layers (heavy, read-only) & vocabulary event batches (fast)
            if (rootAvailable && languageSyncEngine != null) {
                runCatching {
                    languageSyncEngine.syncLanguage(includeLayers = includeHeavy)
                }.onSuccess { lRes ->
                    layersPulled += lRes.layersPulled
                    vocabPulled += lRes.vocabPulled
                    vocabPushed += lRes.vocabPushed
                    errors.addAll(lRes.errors)
                }.onFailure { err ->
                    errors.add("синхронизация языкового слоя: ${err.message}")
                }
            }

            val queueRemaining = repository.getPendingSyncQueue().size +
                (quotesRepository?.getPendingSyncQueue()?.size ?: 0) +
                (languageRepository?.getPendingVocabSyncQueue()?.size ?: 0)
            val summary = SyncSummary(
                downloaded = downloaded,
                uploaded = uploaded,
                linked = linked,
                remoteOnlyCount = remoteOnlyCount,
                positionsPulled = positionsPulled,
                positionsPushed = positionsPushed,
                bookmarksSynced = bookmarksSynced,
                quotesPulled = quotesPulled,
                quotesPushed = quotesPushed,
                layersPulled = layersPulled,
                vocabPulled = vocabPulled,
                vocabPushed = vocabPushed,
                queueFlushed = queueFlushed,
                queueRemaining = queueRemaining,
                errors = errors,
                finishedAtMs = System.currentTimeMillis(),
            )

            if (downloaded > 0 || uploaded > 0 || positionsPulled > 0 || positionsPushed > 0 || bookmarksSynced > 0 || quotesPulled > 0 || quotesPushed > 0 || layersPulled > 0 || vocabPulled > 0 || vocabPushed > 0 || queueFlushed > 0) {
                repository.logSyncEvent(
                    message = "Синхронизация ($trigger): ↓$downloaded кн., ↑$uploaded кн., ↙$positionsPulled поз., ↗$positionsPushed поз., ★$bookmarksSynced закл., ❝↙$quotesPulled ↗$quotesPushed, EN ↙$layersPulled/$vocabPulled ↗$vocabPushed",
                    level = "info",
                    kind = "sync",
                )
            }

            val quotesSuffix = if (quotesPulled > 0 || quotesPushed > 0) " · ❝↙$quotesPulled ↗$quotesPushed" else ""
            val langSuffix = if (layersPulled > 0 || vocabPulled > 0 || vocabPushed > 0) " · EN ↙$layersPulled/$vocabPulled ↗$vocabPushed" else ""
            val queueSuffix = if (queueRemaining > 0) " · В очереди: $queueRemaining" else ""
            val errSuffix = if (errors.isNotEmpty()) " · Ошибок: ${errors.size}" else ""
            val doneTitle = if (queueRemaining > 0 || errors.isNotEmpty()) {
                "Архив сверен с замечаниями"
            } else {
                "Архив сверен · Библиотека актуальна"
            }
            emitProgress(
                visible = true,
                phase = "done",
                title = doneTitle,
                detail = "↓$downloaded · ↑$uploaded · ↙$positionsPulled ↗$positionsPushed · ★$bookmarksSynced$quotesSuffix$langSuffix$queueSuffix$errSuffix",
                progress = 100,
            )

            summary
        } finally {
            syncMutex.unlock()
        }
    }

    /**
     * Fast single-book check on book open: checks remote `.po` and sidecar `TextQuoteSelector`.
     */
    suspend fun syncBookOnOpen(bookId: Long): BookEntity? = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext null
        val book = repository.getBookById(bookId) ?: return@withContext null
        val rootAvailable = hasBooksRoot()

        var updated = false
        val envelope = if (rootAvailable) {
            runCatching { findAndDownloadEnvelope() }.getOrNull()
        } else null

        if (rootAvailable) {
            val poMatch = runCatching {
                val poEntries = listPositionsEntries(rootPath(POSITIONS_SUBFOLDER_NAME))
                val (poByBookLower, poById) = indexPoEntries(poEntries)
                findMatchingPoEntry(book, poById, poByBookLower)
            }.getOrNull()

            if (poMatch != null) {
                val (pulled, _) = reconcileBookPo(book, poMatch, envelope)
                if (pulled) updated = true
            }
        }

        if (!updated && envelope != null) {
            val latestBook = repository.getBookById(bookId) ?: book
            val remoteAnchor = findMatchingAnchor(latestBook, envelope.positions)
            if (remoteAnchor != null && remoteAnchor.syncTimestampMs > latestBook.syncTimestampMs) {
                repository.applySyncedProgress(
                    bookId = latestBook.id,
                    chapterIdx = remoteAnchor.chapterIdx,
                    charOffset = remoteAnchor.charOffset,
                    selector = remoteAnchor.textAnchor,
                    progressPercent = remoteAnchor.progressPercent,
                    syncTimestampMs = remoteAnchor.syncTimestampMs,
                    poFileId = latestBook.poFileId,
                    poSplitIdx = latestBook.poSplitIdx,
                    historySource = "myreader_sync",
                )
                updated = true
            }
        }

        if (updated) repository.getBookById(bookId) else null
    }

    /**
     * Pushes book file (if unlinked & autoUpload enabled & [includeHeavy]) and latest `.po` + sidecar anchor.
     */
    suspend fun syncBookOnClose(bookId: Long, includeHeavy: Boolean = true): Boolean = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext true
        val rootAvailable = hasBooksRoot()
        val book = repository.getBookById(bookId) ?: return@withContext true
        val prefs = repository.getSyncPreferences()

        if (!syncMutex.tryLock()) {
            if (rootAvailable && book.driveFileId.isBlank() && prefs.autoUploadLocalBooks && book.filePath.isNotBlank()) {
                repository.enqueueSync("upload_book", book.id, lastError = "отложено до завершения активной синхронизации")
            }
            if (rootAvailable && hasReadingProgress(book)) {
                repository.enqueueSync("push_po", book.id, lastError = "отложено до завершения активной синхронизации")
            }
            return@withContext false
        }

        var queuedOffline = false
        try {
            if (rootAvailable && book.driveFileId.isBlank() && prefs.autoUploadLocalBooks && book.filePath.isNotBlank()) {
                if (includeHeavy) {
                    runCatching {
                        uploadLocalBookWithDedup(book)
                    }.onFailure { err ->
                        repository.enqueueSync("upload_book", book.id, lastError = err.message.orEmpty())
                        repository.logSyncEvent(
                            message = "Выгрузка книги отложена в очередь: ${err.message}",
                            level = "warn",
                            kind = "queue",
                            bookTitle = book.title,
                        )
                        queuedOffline = true
                    }
                } else {
                    repository.enqueueSync("upload_book", book.id, lastError = "ожидание Wi-Fi")
                    queuedOffline = true
                }
            }

            if (rootAvailable && hasReadingProgress(book)) {
                val latestBook = repository.getBookById(bookId) ?: book
                runCatching {
                    pushBookPosition(latestBook)
                }.onSuccess {
                    repository.logSyncEvent(
                        message = "Позиция выгружена: гл. ${latestBook.chapterIdx + 1}, ${String.format(Locale.US, "%.1f", latestBook.progressPercent)}%",
                        level = "info",
                        kind = "position",
                        bookTitle = latestBook.title,
                    )
                }.onFailure { err ->
                    repository.enqueueSync("push_po", latestBook.id, lastError = err.message.orEmpty())
                    repository.logSyncEvent(
                        message = "Позиция сохранена в оффлайн-очередь: ${err.message}",
                        level = "warn",
                        kind = "queue",
                        bookTitle = latestBook.title,
                    )
                    queuedOffline = true
                }
            }

            if (rootAvailable) {
                runCatching {
                    val env = findAndDownloadEnvelope()
                    syncSidecarEnvelope(env)
                }
            }

            if (rootAvailable && quotesSyncEngine != null) {
                runCatching {
                    val qRes = quotesSyncEngine.syncQuotes()
                    if (qRes.errors.isNotEmpty() || (quotesRepository?.getPendingSyncQueue()?.isNotEmpty() == true)) {
                        queuedOffline = true
                    }
                }.onFailure {
                    queuedOffline = true
                }
            }

            if (rootAvailable && languageSyncEngine != null) {
                runCatching {
                    val lRes = languageSyncEngine.syncLanguage(includeLayers = includeHeavy)
                    if (lRes.errors.isNotEmpty() || (languageRepository?.getPendingVocabSyncQueue()?.isNotEmpty() == true)) {
                        queuedOffline = true
                    }
                }.onFailure {
                    queuedOffline = true
                }
            }
        } finally {
            syncMutex.unlock()
        }

        !queuedOffline
    }

    suspend fun syncQuotesOnly(): QuotesSyncResult = withContext(Dispatchers.IO) {
        val engine = quotesSyncEngine ?: return@withContext QuotesSyncResult()
        if (!isConnected() || !hasBooksRoot()) {
            return@withContext QuotesSyncResult()
        }
        syncMutex.lock()
        try {
            engine.syncQuotes()
        } finally {
            syncMutex.unlock()
        }
    }

    suspend fun syncLanguageOnly(includeLayers: Boolean = true): LanguageSyncResult = withContext(Dispatchers.IO) {
        val engine = languageSyncEngine ?: return@withContext LanguageSyncResult()
        if (!isConnected() || !hasBooksRoot()) {
            return@withContext LanguageSyncResult()
        }
        syncMutex.lock()
        try {
            engine.syncLanguage(includeLayers = includeLayers)
        } finally {
            syncMutex.unlock()
        }
    }

    suspend fun downloadRemoteBook(remoteIdOrPath: String): Long = withContext(Dispatchers.IO) {
        if (!isConnected()) throw DriveNotConnectedException()

        emitProgress(
            visible = true,
            phase = "library",
            title = "Загрузка книги из облака…",
            detail = "Подготовка файла",
            progress = 40,
        )

        val remoteEntity = repository.getRemoteBooks().firstOrNull { it.driveFileId == remoteIdOrPath }
        val stateByPid = remoteStateStore?.getByProviderId(transport.id, remoteIdOrPath)
        val candidateRelPath = when {
            stateByPid != null -> stateByPid.path
            remoteEntity != null && remoteEntity.name.isNotBlank() -> rootPath(remoteEntity.name)
            else -> remoteIdOrPath
        }
        val entry = runCatching {
            toRemoteEntry(transport.stat(candidateRelPath))
        }.getOrElse {
            val fallbackName = remoteEntity?.name?.ifBlank { File(candidateRelPath).name } ?: "$remoteIdOrPath.fb2.zip"
            val rf = RemoteFile(
                path = candidateRelPath,
                name = fallbackName,
                size = remoteEntity?.size ?: 0L,
                md5 = remoteEntity?.md5Checksum.orEmpty(),
                modTimeMs = remoteEntity?.modifiedMs ?: 0L,
            )
            RemoteEntry(
                remote = rf,
                driveFile = DriveFile(
                    id = remoteIdOrPath,
                    name = rf.name,
                    size = rf.size,
                    md5Checksum = rf.md5,
                    modifiedMs = rf.modTimeMs,
                ),
            )
        }

        if (!BookMatcher.isAndroidImportableBookFile(entry.remote.name)) {
            emitProgress(
                visible = true,
                phase = "error",
                title = "Неподдерживаемый формат на Android",
                detail = "Книга «${entry.remote.name}» имеет неподдерживаемый формат (поддерживаются .fb2, .fb2.zip и .epub).",
                progress = 100,
            )
            throw IllegalArgumentException("На Android поддерживаются только .fb2, .fb2.zip и .epub (${entry.remote.name})")
        }

        val bookId = try {
            downloadAndImportRemoteFile(entry)
        } catch (err: Throwable) {
            emitProgress(
                visible = true,
                phase = "error",
                title = "Ошибка загрузки книги",
                detail = err.message ?: "Не удалось загрузить файл",
                progress = 100,
            )
            throw err
        }

        repository.deleteRemoteBook(remoteIdOrPath)

        emitProgress(
            visible = true,
            phase = "positions",
            title = "Проверка позиции (.po)…",
            detail = entry.remote.name,
            progress = 85,
        )
        runCatching { syncBookOnOpen(bookId) }

        emitProgress(
            visible = true,
            phase = "done",
            title = "Книга добавлена на полку",
            detail = entry.remote.name,
            progress = 100,
        )
        bookId
    }

    suspend fun uploadLocalBook(bookId: Long) = withContext(Dispatchers.IO) {
        if (!isConnected()) throw DriveNotConnectedException()
        if (!hasBooksRoot()) throw IllegalStateException("Не выбрана папка с книгами в хранилище")
        val book = repository.getBookById(bookId) ?: throw IllegalArgumentException("Книга не найдена")
        uploadLocalBookWithDedup(book)
    }

    private suspend fun flushQueueLocked(rootAvailable: Boolean, includeHeavy: Boolean): Pair<Int, List<String>> {
        val items = repository.getPendingSyncQueue()
        if (items.isEmpty()) return 0 to emptyList()

        var cachedBooksEntries: List<RemoteEntry>? = null
        var cachedPoEntries: MutableList<RemoteEntry>? = null
        val poDir = rootPath(POSITIONS_SUBFOLDER_NAME)
        var flushed = 0
        val errs = mutableListOf<String>()

        items.forEachIndexed { idx, item ->
            val book = repository.getBookById(item.bookId)
            if (book == null) {
                repository.removeSyncQueueItem(item.id)
                return@forEachIndexed
            }
            emitProgress(
                visible = true,
                phase = "library",
                title = "Фаза 1 · Разбор оффлайн-очереди…",
                detail = "${idx + 1} / ${items.size} · ${book.title}",
                progress = 13 + (idx * 7 / items.size.coerceAtLeast(1)),
            )

            val result: Result<Unit> = when (item.action) {
                "upload_book" -> {
                    if (!rootAvailable || !includeHeavy) return@forEachIndexed
                    runCatching {
                        val entries = cachedBooksEntries ?: transport.list(booksRootProvider()).map { toRemoteEntry(it) }.also {
                            cachedBooksEntries = it
                        }
                        val uploadedNew = uploadLocalBookWithListedDedup(book, entries)
                        if (uploadedNew != null) {
                            cachedBooksEntries = entries + uploadedNew
                        }
                    }
                }
                "push_po" -> {
                    if (!rootAvailable) return@forEachIndexed
                    runCatching {
                        if (cachedPoEntries == null) {
                            transport.ensureDir(poDir)
                            cachedPoEntries = listPositionsEntries(poDir).toMutableList()
                        }
                        val created = pushBookPositionWithListed(poDir, cachedPoEntries!!, book)
                        if (created != null) {
                            cachedPoEntries!!.add(created)
                        }
                    }
                }
                else -> {
                    repository.removeSyncQueueItem(item.id)
                    return@forEachIndexed
                }
            }

            result.onSuccess {
                repository.removeSyncQueueItem(item.id)
                flushed++
                repository.logSyncEvent(
                    message = "Выполнена отложенная задача (${item.action})",
                    level = "info",
                    kind = "queue",
                    bookTitle = book.title,
                )
            }.onFailure { err ->
                if (err is CancellationException) throw err
                repository.markSyncQueueFailure(item.id, err.message.orEmpty())
                errs.add("очередь (${item.action} ${book.title}): ${err.message}")
            }
        }
        return flushed to errs
    }

    private suspend fun listPositionsEntries(poDir: String): List<RemoteEntry> {
        val children = try {
            transport.list(poDir)
        } catch (_: TransportException.NotFound) {
            return emptyList()
        }
        return children
            .filter { !it.isDir && MoonPoCodec.isMoonPoFile(it.name) }
            .map { toRemoteEntry(it) }
    }

    private suspend fun reconcileBookPo(
        book: BookEntity,
        poEntry: RemoteEntry,
        envelope: MyReaderSyncEnvelope?,
    ): Pair<Boolean, Boolean> {
        val rawPo = transport.readAllBytes(poEntry.remote.path, MAX_PO_BYTES).first
        val po = MoonPoCodec.parsePo(rawPo)

        if (po.timestampMs > book.syncTimestampMs) {
            backupPoLocally(book.filename, rawPo, "pull")

            val (chapters, totalChars) = loadBookChapterSummaries(book)
            val resolved = MoonPoCodec.resolvePoPosition(po, chapters, totalChars)

            val sidecarAnchor = envelope?.let { findMatchingAnchor(book, it.positions) }
            val useSidecarSelector = sidecarAnchor != null &&
                sidecarAnchor.textAnchor.anchor.isNotEmpty() &&
                (abs(sidecarAnchor.syncTimestampMs - po.timestampMs) <= 2_000L ||
                    (sidecarAnchor.chapterIdx == resolved.chapterIdx &&
                        abs(sidecarAnchor.progressPercent - resolved.progressPercent) <= 1.0))

            val selector = if (useSidecarSelector) sidecarAnchor!!.textAnchor else TextQuoteSelector()

            repository.applySyncedProgress(
                bookId = book.id,
                chapterIdx = resolved.chapterIdx,
                charOffset = resolved.charOffset,
                selector = selector,
                progressPercent = resolved.progressPercent,
                syncTimestampMs = po.timestampMs,
                poFileId = poEntry.driveFile.id,
                poSplitIdx = po.splitIndex,
                historySource = "moon_sync",
            )
            remoteStateStore?.upsertRemoteFile(transport.id, poEntry.remote, providerIdOverride = poEntry.driveFile.id)

            var msg = String.format(
                Locale.US,
                "Позиция из облака (.po): гл. %d, %.1f%%",
                resolved.chapterIdx + 1,
                resolved.progressPercent,
            )
            if (resolved.usedPercentFallback) {
                msg += String.format(
                    Locale.US,
                    " (сверка по %%, расхождение %.1f%% > 3%%)",
                    resolved.divergencePercent,
                )
            }
            repository.logSyncEvent(
                message = msg,
                level = "info",
                kind = "position",
                bookTitle = book.title,
            )
            return true to false
        }

        if (book.syncTimestampMs > po.timestampMs && hasReadingProgress(book)) {
            backupPoLocally(book.filename, rawPo, "before_push")
            val payload = MoonPoCodec.formatPo(
                MoonPoCodec.PoPosition(
                    timestampMs = book.syncTimestampMs,
                    chapter = book.chapterIdx,
                    splitIndex = po.splitIndex,
                    charOffset = book.charOffset,
                    percent = book.progressPercent,
                )
            )
            val updated = transport.putBytes(poEntry.remote.path, payload)
            val updatedEntry = toRemoteEntry(updated)
            remoteStateStore?.upsertRemoteFile(transport.id, updatedEntry.remote, providerIdOverride = updatedEntry.driveFile.id)
            repository.updateBookPoMeta(book.id, updatedEntry.driveFile.id, po.splitIndex)
            repository.logSyncEvent(
                message = String.format(
                    Locale.US,
                    "Обновлён .po в хранилище: гл. %d, %.1f%%",
                    book.chapterIdx + 1,
                    book.progressPercent,
                ),
                level = "info",
                kind = "position",
                bookTitle = book.title,
            )
            return false to true
        }

        if (book.poFileId != poEntry.driveFile.id || book.poSplitIdx != po.splitIndex) {
            repository.updateBookPoMeta(book.id, poEntry.driveFile.id, po.splitIndex)
        }
        return false to false
    }

    private suspend fun pushBookPosition(book: BookEntity) {
        val poDir = rootPath(POSITIONS_SUBFOLDER_NAME)
        transport.ensureDir(poDir)
        val poEntries = listPositionsEntries(poDir)
        pushBookPositionWithListed(poDir, poEntries, book)
    }

    private suspend fun pushBookPositionWithListed(
        poDir: String,
        poEntries: List<RemoteEntry>,
        book: BookEntity,
    ): RemoteEntry? {
        val (poByBookLower, poById) = indexPoEntries(poEntries)
        val existingPo = findMatchingPoEntry(book, poById, poByBookLower)
        if (existingPo != null) {
            var splitIdx = book.poSplitIdx
            runCatching {
                val rawPo = transport.readAllBytes(existingPo.remote.path, MAX_PO_BYTES).first
                backupPoLocally(book.filename, rawPo, "before_push")
                val parsed = MoonPoCodec.parsePo(rawPo)
                if (splitIdx == 0) splitIdx = parsed.splitIndex
            }
            val ts = if (book.syncTimestampMs > 0L) book.syncTimestampMs else System.currentTimeMillis()
            val payload = MoonPoCodec.formatPo(
                MoonPoCodec.PoPosition(
                    timestampMs = ts,
                    chapter = book.chapterIdx,
                    splitIndex = splitIdx,
                    charOffset = book.charOffset,
                    percent = book.progressPercent,
                )
            )
            val updated = transport.putBytes(existingPo.remote.path, payload)
            val updatedEntry = toRemoteEntry(updated)
            remoteStateStore?.upsertRemoteFile(transport.id, updatedEntry.remote, providerIdOverride = updatedEntry.driveFile.id)
            repository.updateBookPoMeta(book.id, updatedEntry.driveFile.id, splitIdx)
            repository.logSyncEvent(
                message = String.format(
                    Locale.US,
                    "Позиция отправлена в .po: гл. %d, %.1f%%",
                    book.chapterIdx + 1,
                    book.progressPercent,
                ),
                level = "info",
                kind = "position",
                bookTitle = book.title,
            )
            pruneOtherRemotePoFiles(poEntries, updatedEntry.driveFile.id, null)
            clearOtherBooksSyncState(book.id, null)
            return null
        }

        val created = createRemotePoResult(poDir, book)
        pruneOtherRemotePoFiles(poEntries, created.driveFile.id, null)
        clearOtherBooksSyncState(book.id, null)
        return created
    }

    private suspend fun createRemotePoResult(poDir: String, book: BookEntity): RemoteEntry {
        val poName = MoonPoCodec.poFilenameForBook(book.filename)
        require(poName.isNotEmpty()) { "Пустое имя файла книги для .po" }
        val ts = if (book.syncTimestampMs > 0L) book.syncTimestampMs else System.currentTimeMillis()
        val payload = MoonPoCodec.formatPo(
            MoonPoCodec.PoPosition(
                timestampMs = ts,
                chapter = book.chapterIdx,
                splitIndex = book.poSplitIdx,
                charOffset = book.charOffset,
                percent = book.progressPercent,
            )
        )
        val poPath = TransportPath.joinPath(poDir, poName)
        val created = transport.putBytes(poPath, payload)
        val entry = toRemoteEntry(created)
        remoteStateStore?.upsertRemoteFile(transport.id, entry.remote, providerIdOverride = entry.driveFile.id)
        repository.updateBookPoMeta(book.id, entry.driveFile.id, book.poSplitIdx)
        repository.logSyncEvent(
            message = String.format(
                Locale.US,
                "Создан .po в хранилище: гл. %d, %.1f%%",
                book.chapterIdx + 1,
                book.progressPercent,
            ),
            level = "info",
            kind = "position",
            bookTitle = book.title,
        )
        return entry
    }

    private suspend fun pruneOtherRemotePoFiles(
        poEntries: List<RemoteEntry>,
        keepPoId: String,
        rawCache: Map<String, ByteArray>?,
    ) {
        if (poEntries.isEmpty() || keepPoId.isBlank()) return
        for (pe in poEntries) {
            if (pe.driveFile.id.isBlank() || pe.driveFile.id == keepPoId) continue
            val bookName = pe.remote.name.removeSuffix(".po")
            val cached = rawCache?.get(pe.driveFile.id)
            if (cached != null && cached.isNotEmpty()) {
                backupPoLocally(bookName, cached, "prune")
            } else {
                runCatching {
                    val dl = transport.readAllBytes(pe.remote.path, MAX_PO_BYTES).first
                    if (dl.isNotEmpty()) backupPoLocally(bookName, dl, "prune")
                }
            }
            runCatching {
                transport.delete(pe.remote.path)
                remoteStateStore?.deleteProviderId(transport.id, pe.remote.path)
            }
                .onSuccess {
                    repository.logSyncEvent(
                        message = "Удалён устаревший .po (оставлена только последняя читаемая книга)",
                        level = "info",
                        kind = "position",
                        bookTitle = pe.remote.name,
                    )
                }
                .onFailure { err ->
                    repository.logSyncEvent(
                        message = "Не удалось удалить устаревший .po: ${err.message}",
                        level = "warn",
                        kind = "position",
                        bookTitle = pe.remote.name,
                    )
                }
        }
    }

    private suspend fun clearOtherBooksSyncState(keepBookId: Long, books: List<BookEntity>?) {
        val list = books ?: repository.getAllBooks()
        for (b in list) {
            if (b.id == keepBookId) continue
            if (b.poFileId.isNotBlank() || b.syncTimestampMs > 0L) {
                repository.clearBookSyncPoState(b.id)
            }
        }
    }

    private suspend fun downloadAndImportRemoteFile(entry: RemoteEntry): Long {
        val safeKey = sanitizeFilename(entry.driveFile.id.ifBlank { entry.remote.name })
        val tmpDir = File(storage.mediaCacheDir, "sync_tmp_$safeKey")
        if (!tmpDir.exists()) tmpDir.mkdirs()
        val safeName = File(entry.remote.name.trim()).name.ifEmpty { "$safeKey.fb2.zip" }
        val tmpFile = File(tmpDir, safeName)
        return try {
            transport.open(entry.remote.path) { input, _ ->
                storage.writeAtomically(tmpFile) { out ->
                    input.copyTo(out, bufferSize = 32 * 1024)
                }
            }
            val bookId = bookImporter.importDownloadedBook(tmpFile, safeName)
            val imported = repository.getBookById(bookId)
            if (imported != null && imported.driveFileId != entry.driveFile.id) {
                repository.updateBookDriveFileId(bookId, entry.driveFile.id)
            }
            remoteStateStore?.upsertRemoteFile(transport.id, entry.remote, providerIdOverride = entry.driveFile.id)
            runCatching { quotesRepository?.relinkOrphanQuotesAndAnchors() }
            runCatching { languageRepository?.relinkOrphanBookLayers() }
            repository.logSyncEvent(
                message = "Скачана из хранилища: $safeName",
                level = "info",
                kind = "download",
                bookTitle = imported?.title ?: safeName,
            )
            bookId
        } finally {
            tmpDir.deleteRecursively()
        }
    }

    private suspend fun uploadLocalBookFile(book: BookEntity, localFile: File): RemoteEntry {
        val remoteName = book.filename.trim().ifEmpty { localFile.name }
        val targetPath = rootPath(remoteName)
        val uploaded = transport.putFile(targetPath, localFile)
        val entry = toRemoteEntry(uploaded)
        remoteStateStore?.upsertRemoteFile(transport.id, entry.remote, providerIdOverride = entry.driveFile.id)
        repository.updateBookDriveFileId(book.id, entry.driveFile.id)
        return entry
    }

    private suspend fun uploadLocalBookWithDedup(book: BookEntity) {
        val remoteEntries = runCatching { transport.list(booksRootProvider()).map { toRemoteEntry(it) } }.getOrDefault(emptyList())
        uploadLocalBookWithListedDedup(book, remoteEntries)
    }

    private suspend fun uploadLocalBookWithListedDedup(
        book: BookEntity,
        remoteEntries: List<RemoteEntry>,
    ): RemoteEntry? {
        for (entry in remoteEntries) {
            val rf = entry.driveFile
            if (rf.isFolder || rf.trashed) continue
            if (book.driveFileId.isNotBlank() && rf.id == book.driveFileId) {
                return null
            }
            if (book.fileMd5.isNotBlank() && rf.md5Checksum.isNotBlank() && book.fileMd5.equals(rf.md5Checksum, ignoreCase = true)) {
                repository.updateBookDriveFileId(book.id, rf.id)
                remoteStateStore?.upsertRemoteFile(transport.id, entry.remote, providerIdOverride = rf.id)
                return null
            }
            if (rf.name.equals(book.filename, ignoreCase = true)) {
                repository.updateBookDriveFileId(book.id, rf.id)
                remoteStateStore?.upsertRemoteFile(transport.id, entry.remote, providerIdOverride = rf.id)
                return null
            }
        }
        val localFile = File(book.filePath)
        if (!localFile.exists()) return null
        if (!isLocalFileReadable(localFile)) {
            repository.logSyncEvent(
                message = "Нет доступа на чтение файла «${book.filename}». Проверьте разрешение «Доступ ко всем файлам» в настройках Android.",
                level = "warn",
                kind = "upload",
                bookTitle = book.title,
            )
            return null
        }
        val uploaded = uploadLocalBookFile(book, localFile)
        repository.logSyncEvent(
            message = "Выгружена в хранилище: ${book.filename}",
            level = "info",
            kind = "upload",
            bookTitle = book.title,
        )
        return uploaded
    }

    private fun isLocalFileReadable(file: File): Boolean {
        if (!file.isFile || file.length() <= 0L) return false
        return runCatching { file.inputStream().use { true } }.getOrDefault(false)
    }

    private suspend fun findAndDownloadEnvelope(): MyReaderSyncEnvelope? {
        val children = transport.list(booksRootProvider())
        val rf = children.firstOrNull { !it.isDir && it.name == SYNC_ENVELOPE_FILENAME } ?: return null
        return downloadEnvelope(toRemoteEntry(rf))
    }

    private suspend fun downloadEnvelope(entry: RemoteEntry): MyReaderSyncEnvelope? {
        return runCatching {
            val raw = transport.readAllBytes(entry.remote.path, MAX_ENVELOPE_BYTES).first
            json.decodeFromString(MyReaderSyncEnvelope.serializer(), String(raw, StandardCharsets.UTF_8))
        }.getOrNull()
    }

    private suspend fun syncSidecarEnvelope(
        remoteEnvelope: MyReaderSyncEnvelope?,
    ): Pair<Int, Int> {
        val localBooks = repository.getAllBooks()
        val localBookmarks = repository.getAllBookmarks()
        val tombstones = repository.getDeletedBookmarkTombstones().toMutableMap()

        val remotePositions = remoteEnvelope?.positions.orEmpty()
        val remoteBookmarks = remoteEnvelope?.bookmarks.orEmpty()

        val bookById = localBooks.associateBy { it.id }
        val mergedPositions = LinkedHashMap<String, SyncedBookAnchor>()

        fun keyForBook(md5: String, filename: String): String =
            md5.trim().lowercase(Locale.ROOT).ifEmpty { filename.trim().lowercase(Locale.ROOT) }

        remotePositions.forEach { rp ->
            val k = keyForBook(rp.fileMd5, rp.filename)
            if (k.isNotEmpty()) mergedPositions[k] = rp
        }

        var localAnchorsUpdated = 0
        var envelopeDirty = remoteEnvelope == null

        for (book in localBooks) {
            val k = keyForBook(book.fileMd5, book.filename)
            if (k.isEmpty()) continue
            val localSelector = parseSelector(book.textAnchorJson)
            val remote = mergedPositions[k]
            if (remote != null && remote.syncTimestampMs > book.syncTimestampMs && remote.textAnchor.anchor.isNotEmpty()) {
                repository.applySyncedProgress(
                    bookId = book.id,
                    chapterIdx = remote.chapterIdx,
                    charOffset = remote.charOffset,
                    selector = remote.textAnchor,
                    progressPercent = remote.progressPercent,
                    syncTimestampMs = remote.syncTimestampMs,
                    poFileId = book.poFileId,
                    poSplitIdx = book.poSplitIdx,
                    historySource = "myreader_sync",
                )
                localAnchorsUpdated++
            } else if (localSelector.anchor.isNotEmpty() && hasReadingProgress(book)) {
                val localTs = if (book.syncTimestampMs > 0L) book.syncTimestampMs else book.lastOpenedAt
                val shouldPush = remote == null ||
                    localTs > remote.syncTimestampMs ||
                    (localTs == remote.syncTimestampMs && remote.textAnchor.anchor.isEmpty())
                if (shouldPush) {
                    mergedPositions[k] = SyncedBookAnchor(
                        fileMd5 = book.fileMd5.lowercase(Locale.ROOT),
                        filename = book.filename,
                        syncTimestampMs = localTs,
                        chapterIdx = book.chapterIdx,
                        charOffset = book.charOffset,
                        progressPercent = book.progressPercent,
                        textAnchor = localSelector,
                    )
                    envelopeDirty = true
                }
            }
        }

        val mergedBookmarks = LinkedHashMap<String, SyncedBookmark>()
        remoteBookmarks.forEach { rb ->
            if (rb.syncId.isNotBlank()) mergedBookmarks[rb.syncId] = rb
        }

        var bookmarksSynced = 0
        val localBySyncId = localBookmarks.associateBy { it.syncId }

        for (bm in localBookmarks) {
            val book = bookById[bm.bookId] ?: continue
            val existingRemote = mergedBookmarks[bm.syncId]
            if (existingRemote != null && existingRemote.deletedAt >= bm.updatedAt && existingRemote.deletedAt > 0L) {
                repository.deleteBookmarkBySyncId(bm.syncId)
                tombstones[bm.syncId] = existingRemote.deletedAt
                bookmarksSynced++
                continue
            }
            if (existingRemote == null || bm.updatedAt > existingRemote.updatedAt) {
                mergedBookmarks[bm.syncId] = SyncedBookmark(
                    syncId = bm.syncId,
                    bookMd5 = book.fileMd5.lowercase(Locale.ROOT),
                    bookFilename = book.filename,
                    chapterIdx = bm.chapterIdx,
                    charOffset = bm.charOffset,
                    textAnchor = parseSelector(bm.textAnchorJson),
                    excerpt = bm.excerpt,
                    note = bm.note,
                    progressPercent = bm.progressPercent,
                    createdAt = bm.createdAt,
                    updatedAt = bm.updatedAt,
                    deletedAt = 0L,
                )
                envelopeDirty = true
                bookmarksSynced++
            }
        }

        for ((syncId, deletedAt) in tombstones) {
            val remoteBm = mergedBookmarks[syncId]
            if (remoteBm != null && deletedAt >= remoteBm.updatedAt && remoteBm.deletedAt < deletedAt) {
                mergedBookmarks[syncId] = remoteBm.copy(deletedAt = deletedAt, updatedAt = deletedAt)
                envelopeDirty = true
            }
        }

        for (rb in mergedBookmarks.values) {
            if (rb.deletedAt > 0L) {
                tombstones[rb.syncId] = maxOf(tombstones[rb.syncId] ?: 0L, rb.deletedAt)
                if (localBySyncId.containsKey(rb.syncId)) {
                    repository.deleteBookmarkBySyncId(rb.syncId)
                    bookmarksSynced++
                }
                continue
            }
            val targetBook = findLocalBookForBookmark(rb, localBooks) ?: continue
            val localExisting = localBySyncId[rb.syncId]
            if (localExisting == null || rb.updatedAt > localExisting.updatedAt) {
                repository.upsertSyncedBookmark(
                    BookmarkEntity(
                        syncId = rb.syncId,
                        bookId = targetBook.id,
                        chapterIdx = rb.chapterIdx,
                        charOffset = rb.charOffset,
                        textAnchorJson = if (rb.textAnchor.anchor.isNotEmpty()) json.encodeToString(rb.textAnchor) else "",
                        excerpt = rb.excerpt,
                        note = rb.note,
                        progressPercent = rb.progressPercent,
                        createdAt = rb.createdAt.takeIf { it > 0L } ?: rb.updatedAt,
                        updatedAt = rb.updatedAt,
                    )
                )
                bookmarksSynced++
            }
        }

        repository.saveDeletedBookmarkTombstones(tombstones)

        if (envelopeDirty && (mergedPositions.isNotEmpty() || mergedBookmarks.isNotEmpty())) {
            val nextEnvelope = MyReaderSyncEnvelope(
                schemaVersion = 1,
                updatedAtMs = System.currentTimeMillis(),
                positions = mergedPositions.values
                    .sortedByDescending { it.syncTimestampMs }
                    .take(MAX_ENVELOPE_POSITIONS),
                bookmarks = mergedBookmarks.values
                    .sortedByDescending { it.updatedAt }
                    .take(MAX_ENVELOPE_BOOKMARKS),
            )
            val raw = json.encodeToString(MyReaderSyncEnvelope.serializer(), nextEnvelope)
                .toByteArray(StandardCharsets.UTF_8)
            transport.putBytes(rootPath(SYNC_ENVELOPE_FILENAME), raw)
        }

        return localAnchorsUpdated to bookmarksSynced
    }

    private fun parseSelector(rawJson: String): TextQuoteSelector {
        if (rawJson.isBlank()) return TextQuoteSelector()
        return runCatching { json.decodeFromString(TextQuoteSelector.serializer(), rawJson) }
            .getOrElse { TextQuoteSelector() }
    }

    private fun findMatchingAnchor(book: BookEntity, anchors: List<SyncedBookAnchor>): SyncedBookAnchor? {
        if (book.fileMd5.isNotBlank()) {
            anchors.firstOrNull { it.fileMd5.equals(book.fileMd5, ignoreCase = true) }?.let { return it }
        }
        if (book.filename.isNotBlank()) {
            anchors.firstOrNull { it.filename.equals(book.filename, ignoreCase = true) }?.let { return it }
        }
        return null
    }

    private fun findLocalBookForBookmark(rb: SyncedBookmark, books: List<BookEntity>): BookEntity? {
        if (rb.bookMd5.isNotBlank()) {
            books.firstOrNull { it.fileMd5.equals(rb.bookMd5, ignoreCase = true) }?.let { return it }
        }
        if (rb.bookFilename.isNotBlank()) {
            books.firstOrNull { it.filename.equals(rb.bookFilename, ignoreCase = true) }?.let { return it }
        }
        return null
    }

    private fun loadBookChapterSummaries(book: BookEntity): Pair<List<MoonPoCodec.ChapterSummary>, Int> {
        val cached = sessionManager?.getCachedBook(book.id)
        if (cached != null) {
            return MoonPoCodec.toChapterSummaries(cached.chapters) to cached.totalChars
        }
        val file = File(book.filePath)
        if (!file.exists()) return emptyList<MoonPoCodec.ChapterSummary>() to 0
        return runCatching {
            val parsed = BookParser.parseFile(file)
            MoonPoCodec.toChapterSummaries(parsed.chapters) to parsed.totalChars
        }.getOrElse { emptyList<MoonPoCodec.ChapterSummary>() to 0 }
    }

    private fun backupPoLocally(bookFilename: String, raw: ByteArray, label: String) {
        if (raw.isEmpty()) return
        val dir = storage.poBackupsDir
        if (!dir.exists() && !dir.mkdirs()) return
        val safe = sanitizeFilename(bookFilename).ifEmpty { "book" }
        val file = File(dir, "${safe}_${System.currentTimeMillis()}_$label.po")
        runCatching { storage.writeAtomically(file) { it.write(raw) } }

        val prefix = "${safe}_"
        val matches = dir.listFiles { f ->
            f.isFile && f.name.startsWith(prefix) && f.name.endsWith(".po")
        }?.sortedBy { it.name }.orEmpty()

        if (matches.size > MAX_PO_BACKUPS_PER_BOOK) {
            for (i in 0 until (matches.size - MAX_PO_BACKUPS_PER_BOOK)) {
                matches[i].delete()
            }
        }
    }

    private fun indexPoEntries(entries: List<RemoteEntry>): Pair<Map<String, RemoteEntry>, Map<String, RemoteEntry>> {
        val byBookLower = hashMapOf<String, RemoteEntry>()
        val byId = hashMapOf<String, RemoteEntry>()
        for (e in entries) {
            val f = e.driveFile
            if (f.isFolder || f.trashed || !MoonPoCodec.isMoonPoFile(f.name)) continue
            if (f.id.isNotBlank()) byId[f.id] = e
            val bookName = MoonPoCodec.bookFilenameFromPo(f.name)
            if (bookName.isNotBlank()) {
                val key = bookName.lowercase(Locale.ROOT)
                val prev = byBookLower[key]
                if (prev == null || f.modifiedMs > prev.driveFile.modifiedMs) {
                    byBookLower[key] = e
                }
            }
        }
        return byBookLower to byId
    }

    private fun findMatchingPoEntry(
        book: BookEntity,
        byId: Map<String, RemoteEntry>,
        byBookLower: Map<String, RemoteEntry>,
    ): RemoteEntry? {
        if (book.poFileId.isNotBlank()) {
            byId[book.poFileId]?.let { return it }
        }
        val key = book.filename.trim().lowercase(Locale.ROOT)
        if (key.isNotEmpty()) {
            byBookLower[key]?.let { return it }
        }
        if (book.filePath.isNotBlank()) {
            val baseKey = File(book.filePath).name.lowercase(Locale.ROOT)
            byBookLower[baseKey]?.let { return it }
        }
        return null
    }

    private fun findBookForPoEntry(pe: RemoteEntry, books: List<BookEntity>): BookEntity? {
        val pid = pe.driveFile.id
        if (pid.isNotBlank()) {
            books.firstOrNull { it.poFileId == pid }?.let { return it }
        }
        val targetLower = pe.remote.name.trim().lowercase(Locale.ROOT)
        if (targetLower.isEmpty()) return null
        return books.firstOrNull {
            it.filename.isNotBlank() && MoonPoCodec.poFilenameForBook(it.filename).equals(targetLower, ignoreCase = true)
        }
    }

    private suspend fun wasPoSyncedRemotely(book: BookEntity): Triple<Boolean, Long, Boolean> {
        val poName = MoonPoCodec.poFilenameForBook(book.filename)
        if (poName.isNotEmpty()) {
            val poRelPath = rootPath("$POSITIONS_SUBFOLDER_NAME/$poName")
            val entry = remoteStateStore?.get(transport.id, poRelPath)
            if (entry != null) {
                return Triple(true, entry.syncedAt * 1000L, false)
            }
        }
        if (transport.id == SyncProfileStore.TRANSPORT_GDRIVE_LEGACY && book.poFileId.isNotBlank()) {
            return Triple(true, 0L, true)
        }
        return Triple(false, 0L, false)
    }

    private fun hasReadingProgress(book: BookEntity): Boolean =
        book.progressPercent > 0.0 || book.chapterIdx > 0 || book.charOffset > 0

    private fun sanitizeFilename(name: String): String {
        val base = File(name.trim()).name
        return base.replace(Regex("[/\\\\:*?\"<>|]"), "_")
    }

    private fun isLikelyPushError(err: Throwable): Boolean {
        val msg = err.message.orEmpty().lowercase(Locale.ROOT)
        return !msg.contains("пустой .po") && !msg.contains("некорректный")
    }

    private suspend fun syncLibraryCatalog(remoteEntries: List<RemoteEntry>) {
        val catalogEntry = remoteEntries.firstOrNull {
            !it.remote.isDir && it.remote.name.equals(LIBRARY_CATALOG_FILENAME, ignoreCase = true)
        }
        val localCatalogFile = File(storage.booksDir, LIBRARY_CATALOG_FILENAME)

        if (catalogEntry != null) {
            val localMd5 = if (localCatalogFile.exists()) {
                runCatching { FileHasher.compute(localCatalogFile).md5 }.getOrDefault("")
            } else {
                ""
            }
            if (!localCatalogFile.exists() ||
                catalogEntry.remote.md5.isBlank() ||
                !localMd5.equals(catalogEntry.remote.md5, ignoreCase = true)
            ) {
                val raw = transport.readAllBytes(catalogEntry.remote.path, MAX_CATALOG_BYTES).first
                val parsed = CatalogMetadataHelper.parseCatalogJson(raw)
                if (parsed.isNotEmpty() || !localCatalogFile.exists()) {
                    storage.writeAtomically(localCatalogFile) { out -> out.write(raw) }
                }
            }
        }

        if (!localCatalogFile.exists()) {
            repository.logSyncEvent(
                message = "Файл тегов library_catalog.json не найден в папке Books",
                level = "info",
                kind = "catalog",
            )
            return
        }
        val catalogMap = CatalogMetadataHelper.parseCatalogJson(localCatalogFile.readBytes())
        if (catalogMap.isEmpty()) return

        var updatedCount = 0
        for (book in repository.getAllBooks()) {
            val meta = CatalogMetadataHelper.findMetaForBook(catalogMap, book.filename, book.title) ?: continue
            val tagsJson = CatalogMetadataHelper.serializeTagsJson(meta.tags)
            val desc = meta.descriptionRu
            val tagsChanged = tagsJson != book.tagsRuJson
            val descChanged = desc.isNotBlank() && desc != book.descriptionRu
            if (tagsChanged || descChanged) {
                repository.updateBookCatalogMetadata(book.id, tagsJson, desc)
                updatedCount++
            }
        }

        if (updatedCount > 0) {
            repository.logSyncEvent(
                message = "Обновлены теги каталога для $updatedCount кн.",
                level = "info",
                kind = "catalog",
            )
        }
    }

    private fun emitProgress(
        visible: Boolean,
        phase: String,
        title: String,
        detail: String,
        progress: Int,
    ) {
        _progress.value = SyncProgressState(
            visible = visible,
            phase = phase,
            title = title,
            detail = detail,
            progress = progress.coerceIn(0, 100),
        )
    }

    companion object {
        const val MAX_PO_BYTES = 128L * 1024L
        const val MAX_CATALOG_BYTES = 16L * 1024L * 1024L
        const val MAX_ENVELOPE_BYTES = 2L * 1024L * 1024L
        const val MAX_PO_BACKUPS_PER_BOOK = 10
        const val MAX_ENVELOPE_POSITIONS = 200
        const val MAX_ENVELOPE_BOOKMARKS = 1000
        const val PO_MIME_TYPE = "text/plain; charset=utf-8"
        const val BOOK_MIME_TYPE = "application/octet-stream"
        const val JSON_MIME_TYPE = "application/json; charset=utf-8"
        const val LIBRARY_CATALOG_FILENAME = "library_catalog.json"
        const val SYNC_ENVELOPE_FILENAME = "myreader_sync_state.json"
        const val POSITIONS_SUBFOLDER_NAME = ".myreader_positions"
    }
}
