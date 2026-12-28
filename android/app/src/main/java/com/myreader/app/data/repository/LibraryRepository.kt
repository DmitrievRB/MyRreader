package com.myreader.app.data.repository

import androidx.room.withTransaction
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.BookmarkEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.db.PresetEntity
import com.myreader.app.data.db.QuoteSyncQueueEntity
import com.myreader.app.data.db.ReadingHistoryEntity
import com.myreader.app.data.db.RemoteBookEntity
import com.myreader.app.data.db.SettingEntity
import com.myreader.app.data.db.SyncEventEntity
import com.myreader.app.data.db.SyncQueueEntity
import com.myreader.app.data.model.AppearanceSettings
import com.myreader.app.data.model.LanguageSettings
import com.myreader.app.data.model.SyncPreferences
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.model.defaultPresets
import com.myreader.app.data.storage.AppStorage
import kotlinx.coroutines.flow.Flow
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.charset.StandardCharsets
import java.util.Locale
import java.util.UUID

@Serializable
data class PresetBackupEntry(
    val slot: Int,
    val name: String,
    val settingsJson: String,
    val updatedAt: Long = 0L,
)

@Serializable
data class AppSettingsBackup(
    val appearanceSettings: AppearanceSettings? = null,
    val presets: List<PresetBackupEntry> = emptyList(),
    val syncPreferences: SyncPreferences? = null,
    val opdsCatalogsJson: String = "",
    val updatedAtMs: Long = 0L,
)

class LibraryRepository(
    private val db: MyReaderDatabase,
    private val json: Json = defaultJson,
    private val storage: AppStorage? = null,
) {
    private val bookDao = db.bookDao()
    private val historyDao = db.readingHistoryDao()
    private val bookmarkDao = db.bookmarkDao()
    private val settingsDao = db.settingsDao()
    private val syncDao = db.syncDao()
    private val quoteDao = db.quoteDao()
    private val languageDao = db.languageDao()

    fun observeBooks(): Flow<List<BookEntity>> = bookDao.observeAll()

    fun observeBookCount(): Flow<Int> = bookDao.observeCount()

    fun observePresets(): Flow<List<PresetEntity>> = settingsDao.observePresets()

    fun observeBookmarks(bookId: Long): Flow<List<BookmarkEntity>> = bookmarkDao.observeForBook(bookId)

    fun observeAllBookmarks(): Flow<List<BookmarkEntity>> = bookmarkDao.observeAll()

    fun observeRecentSyncEvents(limit: Int = 20): Flow<List<SyncEventEntity>> =
        syncDao.observeRecentEvents(limit)

    fun observeRemoteBooks(): Flow<List<RemoteBookEntity>> = syncDao.observeRemoteBooks()

    fun observePendingSyncQueue(): Flow<List<SyncQueueEntity>> = syncDao.observePendingQueue()

    suspend fun ensureDefaultPresets() {
        if (settingsDao.getPresetCount() > 0) return
        val now = System.currentTimeMillis()
        defaultPresets().forEach { seed ->
            settingsDao.upsertPreset(
                PresetEntity(
                    slot = seed.slot,
                    name = seed.name,
                    settingsJson = json.encodeToString(seed.settings),
                    updatedAt = now,
                )
            )
        }
    }

    suspend fun upsertBook(book: BookEntity): Long {
        return if (book.id == 0L) {
            bookDao.insert(book)
        } else {
            bookDao.update(book)
            book.id
        }
    }

    suspend fun getAllBooks(): List<BookEntity> = bookDao.getAll()

    suspend fun getBookById(id: Long): BookEntity? = bookDao.getById(id)

    suspend fun findByFileHash(hash: String): BookEntity? = bookDao.findByFileHash(hash)

    suspend fun findByFileMd5(md5: String): BookEntity? = bookDao.findByFileMd5(md5)

    suspend fun findByDriveFileId(driveFileId: String): BookEntity? = bookDao.findByDriveFileId(driveFileId)

    suspend fun findByFilename(filename: String): BookEntity? = bookDao.findByFilename(filename)

    suspend fun updateBookDriveFileId(bookId: Long, driveFileId: String) =
        bookDao.updateDriveFileId(bookId, driveFileId)

    suspend fun updateBookPoMeta(bookId: Long, poFileId: String, poSplitIdx: Int) =
        bookDao.updatePoMeta(bookId, poFileId, poSplitIdx)

    suspend fun clearBookSyncPoState(bookId: Long) =
        bookDao.clearSyncPoState(bookId)

    suspend fun updateBookCatalogMetadata(bookId: Long, tagsRuJson: String, descriptionRu: String) =
        bookDao.updateCatalogMetadata(bookId, tagsRuJson, descriptionRu)

    suspend fun deleteBook(id: Long) = bookDao.deleteById(id)

    /**
     * Merges duplicate `books` rows sharing the same non-empty `file_hash` or `file_path`.
     * Keeps the canonical row with highest `last_opened_at` / `progress_percent` / `sync_timestamp_ms`
     * (lowest `id` on tie), migrates dependent records, deletes duplicates, and cleans orphan covers.
     */
    suspend fun deduplicateBooks(targetStorage: AppStorage? = storage): Int {
        data class DedupOutcome(
            val removedCount: Int,
            val candidateCoverDeletes: Set<String>,
            val survivingBooks: List<BookEntity>,
        )

        val outcome = db.withTransaction {
            val allBooks = bookDao.getAll()
            if (allBooks.size <= 1) {
                return@withTransaction DedupOutcome(0, emptySet(), allBooks)
            }

            val parent = IntArray(allBooks.size) { it }
            fun find(x: Int): Int {
                var cur = x
                while (parent[cur] != cur) {
                    parent[cur] = parent[parent[cur]]
                    cur = parent[cur]
                }
                return cur
            }
            fun union(a: Int, b: Int) {
                val ra = find(a)
                val rb = find(b)
                if (ra != rb) parent[rb] = ra
            }

            val byHash = mutableMapOf<String, Int>()
            val byPath = mutableMapOf<String, Int>()
            allBooks.forEachIndexed { idx, book ->
                val hashKey = book.fileHash.trim().lowercase(Locale.ROOT)
                if (hashKey.isNotEmpty()) {
                    byHash.putIfAbsent(hashKey, idx)?.let { union(it, idx) }
                }
                val pathKey = book.filePath.trim()
                if (pathKey.isNotEmpty()) {
                    byPath.putIfAbsent(pathKey, idx)?.let { union(it, idx) }
                }
            }

            val clusters = allBooks.indices.groupBy { find(it) }.values
            val canonicalComparator = compareByDescending<BookEntity> { it.lastOpenedAt }
                .thenByDescending { it.progressPercent }
                .thenByDescending { it.syncTimestampMs }
                .thenBy { it.id }

            var removed = 0
            val coverCandidates = mutableSetOf<String>()
            val surviving = mutableListOf<BookEntity>()

            for (indices in clusters) {
                val cluster = indices.map { allBooks[it] }
                if (cluster.size == 1) {
                    surviving.add(cluster[0])
                    continue
                }
                val sorted = cluster.sortedWith(canonicalComparator)
                var canonical = sorted.first()
                val duplicates = sorted.drop(1)

                val canonicalCoverUsable = canonical.coverPath.isNotBlank() &&
                    File(canonical.coverPath).let { it.isFile && it.length() > 0L }
                if (!canonicalCoverUsable) {
                    val fallbackCover = duplicates
                        .map { it.coverPath.trim() }
                        .firstOrNull { p -> p.isNotEmpty() && File(p).let { it.isFile && it.length() > 0L } }
                    if (fallbackCover != null) {
                        canonical = canonical.copy(coverPath = fallbackCover)
                    }
                }
                if (canonical.fileHash.isBlank()) {
                    duplicates.firstOrNull { it.fileHash.isNotBlank() }?.let {
                        canonical = canonical.copy(fileHash = it.fileHash)
                    }
                }
                if (canonical.fileMd5.isBlank()) {
                    duplicates.firstOrNull { it.fileMd5.isNotBlank() }?.let {
                        canonical = canonical.copy(fileMd5 = it.fileMd5)
                    }
                }
                if (canonical.driveFileId.isBlank()) {
                    duplicates.firstOrNull { it.driveFileId.isNotBlank() }?.let {
                        canonical = canonical.copy(driveFileId = it.driveFileId)
                    }
                }
                if (canonical.poFileId.isBlank()) {
                    duplicates.firstOrNull { it.poFileId.isNotBlank() }?.let {
                        canonical = canonical.copy(poFileId = it.poFileId, poSplitIdx = it.poSplitIdx)
                    }
                }
                if (canonical.descriptionRu.isBlank()) {
                    duplicates.firstOrNull { it.descriptionRu.isNotBlank() }?.let {
                        canonical = canonical.copy(descriptionRu = it.descriptionRu)
                    }
                }
                if (canonical.tagsRuJson.isBlank() || canonical.tagsRuJson == "[]") {
                    duplicates.firstOrNull { it.tagsRuJson.isNotBlank() && it.tagsRuJson != "[]" }?.let {
                        canonical = canonical.copy(tagsRuJson = it.tagsRuJson)
                    }
                }
                if (canonical != sorted.first()) {
                    bookDao.update(canonical)
                }

                val canonicalActions = syncDao.getQueueForBook(canonical.id).map { it.action }.toMutableSet()
                for (dup in duplicates) {
                    if (dup.coverPath.isNotBlank() && dup.coverPath != canonical.coverPath) {
                        coverCandidates.add(dup.coverPath)
                    }
                    bookmarkDao.reassignBook(dup.id, canonical.id)
                    historyDao.reassignBook(dup.id, canonical.id)
                    quoteDao.reassignQuotesBook(dup.id, canonical.id)
                    quoteDao.reassignTagAnchorsBook(dup.id, canonical.id)
                    languageDao.reassignBookLayersBook(dup.id, canonical.id)
                    for (item in syncDao.getQueueForBook(dup.id)) {
                        if (item.action in canonicalActions) {
                            syncDao.deleteQueueItem(item.id)
                        } else {
                            syncDao.reassignQueueItemBook(item.id, canonical.id)
                            canonicalActions.add(item.action)
                        }
                    }
                    bookDao.deleteById(dup.id)
                    removed++
                }
                surviving.add(canonical)
            }

            DedupOutcome(removed, coverCandidates, surviving)
        }

        val remainingIds = outcome.survivingBooks.map { it.id }.toSet()
        val remainingCoverPaths = outcome.survivingBooks
            .mapNotNull { it.coverPath.trim().takeIf(String::isNotEmpty)?.let(::canonicalPathSafe) }
            .toSet()

        for (coverPath in outcome.candidateCoverDeletes) {
            val canon = canonicalPathSafe(coverPath)
            if (canon !in remainingCoverPaths) {
                runCatching { File(coverPath).delete() }
            }
        }

        targetStorage?.let { st ->
            cleanOrphanCoversInDir(st.coversDir, remainingIds, remainingCoverPaths)
            if (st.hasSeparateLegacyCoversDir()) {
                cleanOrphanCoversInDir(st.legacyCoversDir, remainingIds, remainingCoverPaths)
            }
        }

        return outcome.removedCount
    }

    /**
     * Migrates surviving books' cover files into private `targetStorage.coversDir`,
     * updates `cover_path` in DB, and removes the legacy public `<rootDir>/covers/` directory.
     */
    suspend fun migrateCoversToPrivateStorage(targetStorage: AppStorage? = storage): Int {
        val st = targetStorage ?: return 0
        val privateCoversDir = st.coversDir
        if (!privateCoversDir.exists()) privateCoversDir.mkdirs()

        val legacyDir = st.legacyCoversDir.takeIf { st.hasSeparateLegacyCoversDir() && it.exists() }
        val books = bookDao.getAll()
        var migrated = 0
        var allCopied = true

        for (book in books) {
            val targetFile = st.coverFile(book.id)
            val targetCanon = canonicalPathSafe(targetFile.path)
            val currentPath = book.coverPath.trim()
            val currentFile = currentPath.takeIf { it.isNotEmpty() }?.let(::File)

            if (currentFile != null && canonicalPathSafe(currentFile.path) == targetCanon &&
                targetFile.isFile && targetFile.length() > 0L
            ) {
                continue
            }

            if (targetFile.isFile && targetFile.length() > 0L) {
                if (currentPath != targetFile.absolutePath) {
                    bookDao.updateCoverPath(book.id, targetFile.absolutePath)
                    migrated++
                }
                continue
            }

            val sourceFile = listOfNotNull(
                currentFile,
                currentFile?.name?.let { File(privateCoversDir, it) },
                legacyDir?.let { File(it, targetFile.name) },
                legacyDir?.let { ld -> currentFile?.name?.let { File(ld, it) } },
            ).firstOrNull { it.isFile && it.length() > 0L }

            if (sourceFile != null) {
                val copied = runCatching {
                    st.writeAtomically(targetFile) { out ->
                        sourceFile.inputStream().use { it.copyTo(out) }
                    }
                }.isSuccess
                if (copied) {
                    bookDao.updateCoverPath(book.id, targetFile.absolutePath)
                    migrated++
                } else {
                    allCopied = false
                }
            } else if (legacyDir != null && currentFile != null && isInsideDir(currentFile, legacyDir)) {
                bookDao.updateCoverPath(book.id, "")
            }
        }

        if (legacyDir != null && legacyDir.exists() && allCopied) {
            runCatching { legacyDir.deleteRecursively() }
        }

        if (migrated > 0) {
            val refreshed = bookDao.getAll()
            val remainingIds = refreshed.map { it.id }.toSet()
            val remainingPaths = refreshed
                .mapNotNull { it.coverPath.trim().takeIf(String::isNotEmpty)?.let(::canonicalPathSafe) }
                .toSet()
            cleanOrphanCoversInDir(privateCoversDir, remainingIds, remainingPaths)
        }
        return migrated
    }

    private fun cleanOrphanCoversInDir(
        dir: File,
        remainingIds: Set<Long>,
        remainingCoverPaths: Set<String>,
    ) {
        if (!dir.exists() || !dir.isDirectory) return
        val regex = Regex("^book_(\\d+)\\.jpg$", RegexOption.IGNORE_CASE)
        dir.listFiles()?.forEach { file ->
            if (!file.isFile) return@forEach
            val match = regex.matchEntire(file.name) ?: return@forEach
            val id = match.groupValues[1].toLongOrNull() ?: return@forEach
            if (id !in remainingIds && canonicalPathSafe(file.path) !in remainingCoverPaths) {
                runCatching { file.delete() }
            }
        }
    }

    private fun canonicalPathSafe(path: String): String {
        val f = File(path)
        return runCatching { f.canonicalPath }.getOrElse { f.absolutePath }
    }

    private fun isInsideDir(file: File, dir: File): Boolean {
        val fPath = canonicalPathSafe(file.path)
        val dPath = canonicalPathSafe(dir.path).trimEnd(File.separatorChar) + File.separator
        return fPath.startsWith(dPath)
    }

    suspend fun applySyncedProgress(
        bookId: Long,
        chapterIdx: Int,
        charOffset: Int,
        selector: TextQuoteSelector,
        progressPercent: Double,
        syncTimestampMs: Long,
        poFileId: String,
        poSplitIdx: Int,
        historySource: String = "moon_sync",
    ) {
        val effectiveTs = if (syncTimestampMs > 0L) syncTimestampMs else System.currentTimeMillis()
        val anchorJson = if (selector.anchor.isNotEmpty()) json.encodeToString(selector) else ""
        db.withTransaction {
            val prev = bookDao.getById(bookId) ?: return@withTransaction
            val now = System.currentTimeMillis()
            if (prev.syncTimestampMs > 0L || prev.progressPercent > 0.0 || prev.chapterIdx > 0 || prev.charOffset > 0) {
                historyDao.insert(
                    ReadingHistoryEntity(
                        bookId = bookId,
                        chapterIdx = prev.chapterIdx,
                        charOffset = prev.charOffset,
                        textAnchorJson = prev.textAnchorJson,
                        progressPercent = prev.progressPercent,
                        source = "before_sync",
                        recordedAt = now,
                    )
                )
            }
            val newLastOpened = maxOf(prev.lastOpenedAt, effectiveTs)
            bookDao.applySyncedProgress(
                bookId = bookId,
                chapterIdx = chapterIdx,
                charOffset = charOffset,
                textAnchorJson = anchorJson,
                progressPercent = progressPercent,
                syncTimestampMs = effectiveTs,
                poFileId = poFileId,
                poSplitIdx = poSplitIdx,
                lastOpenedAt = newLastOpened,
            )
            historyDao.insert(
                ReadingHistoryEntity(
                    bookId = bookId,
                    chapterIdx = chapterIdx,
                    charOffset = charOffset,
                    textAnchorJson = anchorJson,
                    progressPercent = progressPercent,
                    source = historySource,
                    recordedAt = now + 1L,
                )
            )
            historyDao.trimToLimit(bookId, MAX_HISTORY_PER_BOOK)
        }
    }

    suspend fun updateReadingProgress(
        bookId: Long,
        chapterIdx: Int,
        charOffset: Int,
        selector: TextQuoteSelector,
        progressPercent: Double,
        source: String = "local",
        timestampMs: Long = System.currentTimeMillis(),
        recordHistory: Boolean = true,
    ) {
        val anchorJson = json.encodeToString(selector)
        db.withTransaction {
            bookDao.updateProgress(
                bookId = bookId,
                chapterIdx = chapterIdx,
                charOffset = charOffset,
                textAnchorJson = anchorJson,
                progressPercent = progressPercent,
                syncTimestampMs = timestampMs,
                lastOpenedAt = timestampMs,
            )
            if (recordHistory) {
                historyDao.insert(
                    ReadingHistoryEntity(
                        bookId = bookId,
                        chapterIdx = chapterIdx,
                        charOffset = charOffset,
                        textAnchorJson = anchorJson,
                        progressPercent = progressPercent,
                        source = source,
                        recordedAt = timestampMs,
                    )
                )
                historyDao.trimToLimit(bookId, MAX_HISTORY_PER_BOOK)
            }
        }
    }

    suspend fun getReadingHistory(bookId: Long): List<ReadingHistoryEntity> =
        historyDao.getForBook(bookId)

    suspend fun addBookmark(
        bookId: Long,
        chapterIdx: Int,
        charOffset: Int,
        selector: TextQuoteSelector,
        excerpt: String,
        note: String = "",
        progressPercent: Double,
        nowMs: Long = System.currentTimeMillis(),
    ): Long {
        val syncId = UUID.randomUUID().toString()
        val anchorJson = json.encodeToString(selector)
        return db.withTransaction {
            val id = bookmarkDao.insert(
                BookmarkEntity(
                    syncId = syncId,
                    bookId = bookId,
                    chapterIdx = chapterIdx,
                    charOffset = charOffset,
                    textAnchorJson = anchorJson,
                    excerpt = excerpt,
                    note = note,
                    progressPercent = progressPercent,
                    createdAt = nowMs,
                    updatedAt = nowMs,
                )
            )
            enqueueQuoteSyncQueueTx(
                entityType = "quote",
                entityUuid = syncId,
                action = "upsert",
                payloadJson = org.json.JSONObject().apply {
                    put("uuid", syncId)
                    put("kind", "bookmark")
                    put("bookId", bookId)
                    put("updatedAt", nowMs)
                }.toString(),
                nowMs = nowMs,
            )
            id
        }
    }

    suspend fun getBookmarks(bookId: Long): List<BookmarkEntity> = bookmarkDao.getForBook(bookId)

    suspend fun getAllBookmarks(): List<BookmarkEntity> = bookmarkDao.getAll()

    suspend fun getBookmarkBySyncId(syncId: String): BookmarkEntity? = bookmarkDao.findBySyncId(syncId)

    suspend fun upsertSyncedBookmark(bookmark: BookmarkEntity) {
        val existing = bookmarkDao.findBySyncId(bookmark.syncId)
        if (existing == null) {
            bookmarkDao.insert(bookmark)
        } else if (bookmark.updatedAt > existing.updatedAt) {
            bookmarkDao.update(
                existing.copy(
                    bookId = bookmark.bookId,
                    chapterIdx = bookmark.chapterIdx,
                    charOffset = bookmark.charOffset,
                    textAnchorJson = bookmark.textAnchorJson,
                    excerpt = bookmark.excerpt,
                    note = bookmark.note,
                    progressPercent = bookmark.progressPercent,
                    updatedAt = bookmark.updatedAt,
                )
            )
        }
    }

    suspend fun deleteBookmark(bookmarkId: Long) {
        val nowMs = System.currentTimeMillis()
        var deletedSyncId = ""
        db.withTransaction {
            val existing = bookmarkDao.getById(bookmarkId)
            bookmarkDao.deleteById(bookmarkId)
            if (existing != null && existing.syncId.isNotBlank()) {
                deletedSyncId = existing.syncId
                enqueueQuoteSyncQueueTx(
                    entityType = "quote",
                    entityUuid = existing.syncId,
                    action = "delete",
                    payloadJson = org.json.JSONObject().apply {
                        put("uuid", existing.syncId)
                        put("kind", "bookmark")
                        put("deletedAt", nowMs)
                        put("updatedAt", nowMs)
                    }.toString(),
                    nowMs = nowMs,
                )
            }
        }
        if (deletedSyncId.isNotBlank()) {
            recordDeletedBookmarkSyncId(deletedSyncId, nowMs)
        }
    }

    suspend fun getOrCreateQuoteDeviceId(prefix: String = "android"): String {
        val existing = settingsDao.getValue(KEY_QUOTE_SYNC_DEVICE_ID)?.trim().orEmpty()
        if (existing.isNotEmpty()) return existing
        val generated = "${prefix.ifBlank { "android" }}-${UUID.randomUUID().toString().replace("-", "").take(8)}"
        settingsDao.putSetting(SettingEntity(key = KEY_QUOTE_SYNC_DEVICE_ID, value = generated))
        return generated
    }

    private suspend fun enqueueQuoteSyncQueueTx(
        entityType: String,
        entityUuid: String,
        action: String,
        payloadJson: String,
        nowMs: Long,
    ) {
        val existing = quoteDao.findQueueItem(entityType, entityUuid)
        if (existing != null) {
            quoteDao.upsertQueueItem(
                existing.copy(
                    action = action,
                    payloadJson = payloadJson,
                    updatedAt = nowMs,
                )
            )
        } else {
            quoteDao.upsertQueueItem(
                QuoteSyncQueueEntity(
                    entityType = entityType,
                    entityUuid = entityUuid,
                    action = action,
                    payloadJson = payloadJson,
                    attempts = 0,
                    lastError = "",
                    createdAt = nowMs,
                    updatedAt = nowMs,
                )
            )
        }
    }

    suspend fun deleteBookmarkBySyncId(syncId: String) {
        bookmarkDao.deleteBySyncId(syncId)
    }

    suspend fun getDeletedBookmarkTombstones(): Map<String, Long> {
        val raw = settingsDao.getValue(KEY_BOOKMARK_TOMBSTONES) ?: return emptyMap()
        return runCatching { json.decodeFromString<Map<String, Long>>(raw) }
            .getOrElse { emptyMap() }
    }

    suspend fun saveDeletedBookmarkTombstones(tombstones: Map<String, Long>) {
        // Retain up to 500 newest tombstones to avoid unbounded growth
        val trimmed = if (tombstones.size > 500) {
            tombstones.entries.sortedByDescending { it.value }.take(500).associate { it.key to it.value }
        } else {
            tombstones
        }
        settingsDao.putSetting(
            SettingEntity(
                key = KEY_BOOKMARK_TOMBSTONES,
                value = json.encodeToString(trimmed),
            )
        )
    }

    suspend fun recordDeletedBookmarkSyncId(syncId: String, deletedAtMs: Long = System.currentTimeMillis()) {
        val current = getDeletedBookmarkTombstones().toMutableMap()
        val prev = current[syncId] ?: 0L
        if (deletedAtMs >= prev) {
            current[syncId] = deletedAtMs
            saveDeletedBookmarkTombstones(current)
        }
    }

    suspend fun getAppearanceSettings(): AppearanceSettings {
        val raw = settingsDao.getValue(KEY_APPEARANCE) ?: return AppearanceSettings()
        return runCatching { json.decodeFromString<AppearanceSettings>(raw) }
            .getOrElse { AppearanceSettings() }
    }

    suspend fun getLanguageSettings(): LanguageSettings {
        val raw = settingsDao.getValue(KEY_LANGUAGE_SETTINGS) ?: return LanguageSettings()
        return runCatching { json.decodeFromString<LanguageSettings>(raw).normalized() }
            .getOrElse { LanguageSettings() }
    }

    suspend fun saveLanguageSettings(settings: LanguageSettings) {
        val normalized = settings.normalized()
        settingsDao.putSetting(
            SettingEntity(
                key = KEY_LANGUAGE_SETTINGS,
                value = json.encodeToString(normalized),
            )
        )
    }

    suspend fun saveAppearanceSettings(settings: AppearanceSettings) {
        settingsDao.putSetting(
            SettingEntity(
                key = KEY_APPEARANCE,
                value = json.encodeToString(settings),
            )
        )
        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_SETTINGS_MODIFIED, value = "1"))
        writeSettingsBackup()
    }

    suspend fun getPresets(): List<PresetEntity> = settingsDao.getPresets()

    suspend fun savePreset(slot: Int, name: String, settings: AppearanceSettings) {
        val existing = settingsDao.getPresets().firstOrNull { it.slot == slot }
        settingsDao.upsertPreset(
            PresetEntity(
                id = existing?.id ?: 0L,
                slot = slot,
                name = name,
                settingsJson = json.encodeToString(settings),
                updatedAt = System.currentTimeMillis(),
            )
        )
        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_SETTINGS_MODIFIED, value = "1"))
        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_PRESETS_MODIFIED, value = "1"))
        writeSettingsBackup()
    }

    suspend fun deletePreset(slot: Int) {
        settingsDao.deletePresetBySlot(slot)
        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_SETTINGS_MODIFIED, value = "1"))
        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_PRESETS_MODIFIED, value = "1"))
        writeSettingsBackup()
    }

    suspend fun getSyncPreferences(): SyncPreferences {
        val raw = settingsDao.getValue(KEY_SYNC_PREFERENCES) ?: return SyncPreferences()
        val parsed = runCatching { json.decodeFromString<SyncPreferences>(raw) }
            .getOrElse { SyncPreferences() }
        val safeMode = when (parsed.autoDownloadMode) {
            "po_only", "all", "manual" -> parsed.autoDownloadMode
            else -> "po_only"
        }
        return parsed.copy(autoDownloadMode = safeMode)
    }

    suspend fun saveSyncPreferences(prefs: SyncPreferences) {
        val safeMode = when (prefs.autoDownloadMode) {
            "po_only", "all", "manual" -> prefs.autoDownloadMode
            else -> "po_only"
        }
        settingsDao.putSetting(
            SettingEntity(
                key = KEY_SYNC_PREFERENCES,
                value = json.encodeToString(prefs.copy(autoDownloadMode = safeMode)),
            )
        )
        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_SETTINGS_MODIFIED, value = "1"))
        writeSettingsBackup()
    }

    suspend fun enqueueSync(
        action: String,
        bookId: Long,
        payloadJson: String = "",
        lastError: String = "",
        nowMs: Long = System.currentTimeMillis(),
    ) {
        db.withTransaction {
            val existing = syncDao.findQueueItem(action, bookId)
            if (existing == null) {
                syncDao.upsertQueueItem(
                    SyncQueueEntity(
                        action = action,
                        bookId = bookId,
                        payloadJson = payloadJson,
                        attempts = 1,
                        lastError = lastError,
                        createdAt = nowMs,
                        updatedAt = nowMs,
                    )
                )
            } else {
                syncDao.updateQueueItem(
                    existing.copy(
                        payloadJson = payloadJson,
                        attempts = existing.attempts + 1,
                        lastError = lastError,
                        updatedAt = nowMs,
                    )
                )
            }
        }
    }

    suspend fun getPendingSyncQueue(): List<SyncQueueEntity> = syncDao.getPendingQueue()

    suspend fun markSyncQueueFailure(id: Long, errMsg: String, nowMs: Long = System.currentTimeMillis()) =
        syncDao.markQueueFailure(id, errMsg, nowMs)

    suspend fun removeSyncQueueItem(id: Long) = syncDao.deleteQueueItem(id)

    suspend fun logSyncEvent(
        message: String,
        level: String = "info",
        kind: String = "sync",
        bookTitle: String = "",
        nowMs: Long = System.currentTimeMillis(),
    ): Long {
        val id = syncDao.insertEvent(
            SyncEventEntity(
                level = level.ifBlank { "info" },
                kind = kind.ifBlank { "sync" },
                bookTitle = bookTitle,
                message = message,
                createdAt = nowMs,
            )
        )
        syncDao.trimEvents(MAX_SYNC_EVENTS)
        return id
    }

    suspend fun upsertRemoteBooks(items: List<RemoteBookEntity>) {
        syncDao.upsertRemoteBooks(items)
    }

    suspend fun replaceRemoteBooks(items: List<RemoteBookEntity>) {
        db.withTransaction {
            syncDao.clearRemoteBooks()
            if (items.isNotEmpty()) {
                syncDao.upsertRemoteBooks(items)
            }
        }
    }

    suspend fun getRemoteBooks(): List<RemoteBookEntity> = syncDao.getRemoteBooks()

    suspend fun deleteRemoteBook(driveFileId: String) = syncDao.deleteRemoteBook(driveFileId)

    suspend fun getSettingValue(key: String): String? = settingsDao.getValue(key)

    suspend fun saveSettingValue(key: String, value: String) {
        settingsDao.putSetting(SettingEntity(key = key, value = value))
        if (key == KEY_OPDS_CATALOGS) {
            settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_SETTINGS_MODIFIED, value = "1"))
            writeSettingsBackup()
        }
    }

    suspend fun restoreSettingsBackupIfNeeded(): Boolean {
        val st = storage ?: return false
        val backupFile = File(st.rootDir, SETTINGS_BACKUP_FILE)
        val hasModifiedFlag = settingsDao.getValue(KEY_LOCAL_SETTINGS_MODIFIED) != null
        val hasAppearance = settingsDao.getValue(KEY_APPEARANCE) != null
        val hasPresetsModifiedFlag = settingsDao.getValue(KEY_LOCAL_PRESETS_MODIFIED) != null

        if (backupFile.exists()) {
            val backup = runCatching {
                val raw = backupFile.readText(StandardCharsets.UTF_8)
                json.decodeFromString(AppSettingsBackup.serializer(), raw)
            }.getOrNull()

            if (backup != null && !hasModifiedFlag && !hasAppearance) {
                db.withTransaction {
                    backup.appearanceSettings?.let { appearance ->
                        settingsDao.putSetting(
                            SettingEntity(
                                key = KEY_APPEARANCE,
                                value = json.encodeToString(appearance),
                            )
                        )
                    }
                    if (backup.presets.isNotEmpty()) {
                        backup.presets.forEach { preset ->
                            settingsDao.deletePresetBySlot(preset.slot)
                            settingsDao.upsertPreset(
                                PresetEntity(
                                    slot = preset.slot,
                                    name = preset.name,
                                    settingsJson = preset.settingsJson,
                                    updatedAt = preset.updatedAt,
                                )
                            )
                        }
                        settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_PRESETS_MODIFIED, value = "1"))
                    }
                    backup.syncPreferences?.let { prefs ->
                        settingsDao.putSetting(
                            SettingEntity(
                                key = KEY_SYNC_PREFERENCES,
                                value = json.encodeToString(prefs),
                            )
                        )
                    }
                    if (backup.opdsCatalogsJson.isNotBlank()) {
                        settingsDao.putSetting(
                            SettingEntity(
                                key = KEY_OPDS_CATALOGS,
                                value = backup.opdsCatalogsJson,
                            )
                        )
                    }
                    settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_SETTINGS_MODIFIED, value = "1"))
                }
                return true
            }

            if (backup != null && backup.presets.isNotEmpty() && settingsDao.getPresetCount() == 0 && !hasPresetsModifiedFlag) {
                db.withTransaction {
                    backup.presets.forEach { preset ->
                        settingsDao.deletePresetBySlot(preset.slot)
                        settingsDao.upsertPreset(
                            PresetEntity(
                                slot = preset.slot,
                                name = preset.name,
                                settingsJson = preset.settingsJson,
                                updatedAt = preset.updatedAt,
                            )
                        )
                    }
                    settingsDao.putSetting(SettingEntity(key = KEY_LOCAL_PRESETS_MODIFIED, value = "1"))
                }
                return true
            }
        }

        if (!backupFile.exists()) {
            val hasAnySettings = hasAppearance ||
                settingsDao.getValue(KEY_SYNC_PREFERENCES) != null ||
                settingsDao.getValue(KEY_OPDS_CATALOGS) != null ||
                settingsDao.getPresetCount() > 0
            if (hasAnySettings) {
                writeSettingsBackup()
            }
        }
        return false
    }

    private suspend fun writeSettingsBackup() {
        val st = storage ?: return
        runCatching {
            val backupFile = File(st.rootDir, SETTINGS_BACKUP_FILE)
            val appearanceRaw = settingsDao.getValue(KEY_APPEARANCE)
            val appearance = appearanceRaw?.let {
                runCatching { json.decodeFromString<AppearanceSettings>(it) }.getOrNull()
            }
            val syncRaw = settingsDao.getValue(KEY_SYNC_PREFERENCES)
            val syncPrefs = syncRaw?.let {
                runCatching { json.decodeFromString<SyncPreferences>(it) }.getOrNull()
            }
            var presets = settingsDao.getPresets().map {
                PresetBackupEntry(
                    slot = it.slot,
                    name = it.name,
                    settingsJson = it.settingsJson,
                    updatedAt = it.updatedAt,
                )
            }
            if (presets.isEmpty() && settingsDao.getValue(KEY_LOCAL_PRESETS_MODIFIED) == null && backupFile.exists()) {
                val existingPresets = runCatching {
                    val raw = backupFile.readText(StandardCharsets.UTF_8)
                    json.decodeFromString(AppSettingsBackup.serializer(), raw).presets
                }.getOrNull().orEmpty()
                if (existingPresets.isNotEmpty()) {
                    presets = existingPresets
                }
            }
            val opdsRaw = settingsDao.getValue(KEY_OPDS_CATALOGS) ?: ""
            val backup = AppSettingsBackup(
                appearanceSettings = appearance,
                presets = presets,
                syncPreferences = syncPrefs,
                opdsCatalogsJson = opdsRaw,
                updatedAtMs = System.currentTimeMillis(),
            )
            val encoded = json.encodeToString(AppSettingsBackup.serializer(), backup)
                .toByteArray(StandardCharsets.UTF_8)
            st.writeAtomically(backupFile) { it.write(encoded) }
        }
    }

    companion object {
        const val KEY_APPEARANCE = "appearance_settings"
        const val KEY_LANGUAGE_SETTINGS = "language_layer_settings"
        const val KEY_SYNC_PREFERENCES = "sync_preferences"
        const val KEY_BOOKMARK_TOMBSTONES = "deleted_bookmark_sync_ids"
        const val KEY_QUOTE_SYNC_DEVICE_ID = "quote_sync_device_id"
        const val KEY_OPDS_CATALOGS = "opds_catalogs"
        const val KEY_LOCAL_SETTINGS_MODIFIED = "local_settings_modified"
        const val KEY_LOCAL_PRESETS_MODIFIED = "local_presets_modified"
        const val KEY_LIBRARY_MAINTENANCE_VERSION = "library_maintenance_version"
        const val SETTINGS_BACKUP_FILE = "app_settings_backup.json"
        const val MAX_HISTORY_PER_BOOK = 10
        const val MAX_SYNC_EVENTS = 50

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
        }
    }
}
