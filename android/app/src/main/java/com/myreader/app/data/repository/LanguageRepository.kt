package com.myreader.app.data.repository

import androidx.room.withTransaction
import com.myreader.app.data.db.BookLayerEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.db.VocabEventEntity
import com.myreader.app.data.db.VocabSyncQueueEntity
import com.myreader.app.data.db.VocabWordEntity
import com.myreader.app.data.model.BookLayerStatus
import com.myreader.app.data.model.LanguageConstants
import com.myreader.app.data.model.RecordVocabEventInput
import com.myreader.app.data.model.RecordVocabEventResult
import com.myreader.app.data.model.VocabEventRecord
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.normalizeFileHash
import com.myreader.app.data.model.normalizeVocabLemma
import com.myreader.app.data.model.projectVocabWord
import com.myreader.app.data.model.toRecord
import kotlinx.coroutines.flow.Flow
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.util.Locale
import java.util.UUID

class LanguageRepository(
    private val db: MyReaderDatabase,
    private val json: Json = LibraryRepository.defaultJson,
) {
    private val languageDao = db.languageDao()

    fun observeAllBookLayers(): Flow<List<BookLayerEntity>> = languageDao.observeAllBookLayers()

    suspend fun getAllBookLayers(): List<BookLayerEntity> = languageDao.getAllBookLayers()

    suspend fun getBookLayerById(id: Long): BookLayerEntity? = languageDao.getBookLayerById(id)

    suspend fun getBookLayerByBookId(bookId: Long): BookLayerEntity? = languageDao.getBookLayerByBookId(bookId)

    suspend fun getBookLayerByFileHash(fileHash: String): BookLayerEntity? {
        val norm = normalizeFileHash(fileHash)
        if (norm.isEmpty()) return null
        return languageDao.getBookLayerByFileHash(norm)
    }

    suspend fun getBookLayersByStatus(status: String): List<BookLayerEntity> =
        languageDao.getBookLayersByStatus(status.trim())

    suspend fun upsertBookLayer(layer: BookLayerEntity): BookLayerEntity {
        val status = layer.status.trim().ifEmpty { BookLayerStatus.QUEUED }
        require(BookLayerStatus.isValid(status)) { "Invalid book layer status: $status" }

        val layerId = layer.layerId.trim()
        val fileHash = normalizeFileHash(layer.fileHash)
        val fileMd5 = normalizeFileHash(layer.fileMd5)
        val filename = layer.filename.trim()
        val format = layer.format.trim().lowercase(Locale.ROOT)
        val schemaVersion = if (layer.schemaVersion > 0) layer.schemaVersion else LanguageConstants.BOOK_LAYER_SCHEMA_VERSION
        val normalizedBookId = layer.bookId?.takeIf { it > 0L }

        return db.withTransaction {
            val existing = (if (fileHash.isNotEmpty()) languageDao.getBookLayerByFileHash(fileHash) else null)
                ?: (if (layerId.isNotEmpty()) languageDao.getBookLayerByLayerId(layerId) else null)
                ?: (if (normalizedBookId != null) languageDao.getBookLayerByBookId(normalizedBookId) else null)

            val now = System.currentTimeMillis()
            val updatedAt = if (layer.updatedAt > 0L) layer.updatedAt else now

            if (existing != null) {
                val updated = existing.copy(
                    bookId = normalizedBookId,
                    layerId = layerId,
                    schemaVersion = schemaVersion,
                    status = status,
                    fileHash = fileHash,
                    fileMd5 = fileMd5,
                    filename = filename,
                    format = format,
                    localPath = layer.localPath.trim(),
                    driveFileId = layer.driveFileId.trim(),
                    generatorEngine = layer.generatorEngine.trim(),
                    generatorModel = layer.generatorModel.trim(),
                    entriesCount = layer.entriesCount,
                    errorMessage = layer.errorMessage,
                    updatedAt = updatedAt,
                )
                languageDao.updateBookLayer(updated)
                updated
            } else {
                val createdAt = if (layer.createdAt > 0L) layer.createdAt else now
                val toInsert = layer.copy(
                    id = 0L,
                    bookId = normalizedBookId,
                    layerId = layerId,
                    schemaVersion = schemaVersion,
                    status = status,
                    fileHash = fileHash,
                    fileMd5 = fileMd5,
                    filename = filename,
                    format = format,
                    localPath = layer.localPath.trim(),
                    driveFileId = layer.driveFileId.trim(),
                    generatorEngine = layer.generatorEngine.trim(),
                    generatorModel = layer.generatorModel.trim(),
                    createdAt = createdAt,
                    updatedAt = updatedAt,
                )
                val id = languageDao.insertBookLayer(toInsert)
                toInsert.copy(id = id)
            }
        }
    }

    suspend fun updateBookLayerStatus(id: Long, status: String, errorMessage: String = "") {
        require(BookLayerStatus.isValid(status)) { "Invalid book layer status: $status" }
        languageDao.updateBookLayerStatus(id, status, errorMessage, System.currentTimeMillis())
    }

    /**
     * Attaches orphan book layers (`book_id IS NULL`) to local books strictly following:
     * `file_hash -> file_md5 -> filename`.
     */
    suspend fun relinkOrphanBookLayers(): Int {
        return db.withTransaction {
            val now = System.currentTimeMillis()
            var linked = 0
            for (layer in languageDao.getOrphanBookLayers()) {
                // EPUB layers remain deferred on Android without attempting to link or open.
                if (layer.format.equals("epub", ignoreCase = true)) continue
                val bookId = findLocalBookIdTx(layer.fileHash, layer.fileMd5, layer.filename) ?: continue
                languageDao.linkBookLayerToBook(layer.id, bookId, now)
                linked++
            }
            linked
        }
    }

    private suspend fun findLocalBookIdTx(fileHash: String, fileMd5: String, filename: String): Long? {
        val h = normalizeFileHash(fileHash)
        if (h.isNotEmpty()) {
            languageDao.findBookIdByFileHash(h)?.let { return it }
        }
        val m = normalizeFileHash(fileMd5)
        if (m.isNotEmpty()) {
            languageDao.findBookIdByFileMd5(m)?.let { return it }
        }
        val fn = filename.trim()
        if (fn.isNotEmpty()) {
            languageDao.findBookIdByFilename(fn)?.let { return it }
        }
        return null
    }

    fun observeAllVocabWords(): Flow<List<VocabWordEntity>> = languageDao.observeAllVocabWords()

    suspend fun getAllVocabWords(): List<VocabWordEntity> = languageDao.getAllVocabWords()

    suspend fun getVocabWord(lemma: String): VocabWordEntity? {
        val norm = normalizeVocabLemma(lemma)
        if (norm.isEmpty()) return null
        return languageDao.getVocabWord(norm)
    }

    suspend fun getVocabEventsForLemma(lemma: String): List<VocabEventEntity> {
        val norm = normalizeVocabLemma(lemma)
        if (norm.isEmpty()) return emptyList()
        return languageDao.getVocabEventsForLemma(norm)
    }

    /**
     * Selects 3..5 silent words with an open exposure cycle that have been exposed in
     * the completed reading window of [bookFileHash].
     * Mirrors Go `Repository.SelectSilentWordsForCheck`.
     */
    suspend fun selectSilentWordsForCheck(
        bookFileHash: String,
        windowEntryIds: Collection<String>,
        windowLemmas: Collection<String>,
        minCount: Int = LanguageConstants.WORD_CHECK_MIN_ITEMS,
        maxCount: Int = LanguageConstants.WORD_CHECK_MAX_ITEMS,
    ): List<VocabWordEntity> {
        val normHash = normalizeFileHash(bookFileHash)
        if (normHash.isEmpty()) return emptyList()
        val effMax = if (maxCount <= 0) LanguageConstants.WORD_CHECK_MAX_ITEMS else maxCount
        val effMin = if (minCount < 0) LanguageConstants.WORD_CHECK_MIN_ITEMS else minCount.coerceAtMost(effMax)

        val cleanEntries = windowEntryIds.map { it.trim() }.filter { it.isNotEmpty() }.toSet()
        val cleanLemmas = windowLemmas.map { normalizeVocabLemma(it) }.filter { it.isNotEmpty() }.toSet()
        if (cleanEntries.isEmpty() && cleanLemmas.isEmpty()) return emptyList()

        val exposedLemmas = languageDao.getExposedPairsForBook(normHash)
            .filter { row ->
                val normEntry = row.entryId.trim()
                cleanEntries.isEmpty() || normEntry in cleanEntries
            }
            .map { normalizeVocabLemma(it.lemma) }
            .toSet()

        if (exposedLemmas.isEmpty()) return emptyList()

        val candidates = languageDao.getSilentWordsWithOpenCycle(LanguageConstants.VOCAB_EXPOSURE_CYCLE_TARGET)
            .filter { w ->
                val normLemma = normalizeVocabLemma(w.lemma)
                (cleanLemmas.isEmpty() || normLemma in cleanLemmas) && normLemma in exposedLemmas
            }
            .take(effMax)

        return if (candidates.size < effMin) emptyList() else candidates
    }

    suspend fun getPendingVocabSyncQueue(): List<VocabSyncQueueEntity> = languageDao.getPendingVocabSyncQueue()

    suspend fun deleteVocabSyncQueueItem(id: Long) = languageDao.deleteVocabSyncQueueItem(id)

    suspend fun markVocabSyncQueueItemFailed(id: Long, lastError: String) =
        languageDao.markVocabSyncQueueItemFailed(id, lastError, System.currentTimeMillis())

    /**
     * Appends remote vocabulary events into `vocab_events` using strictly `UNIQUE(event_uuid)`
     * idempotency (without dropping colliding 24h exposures, so Event-Sourced projection converges
     * identically across PC and Android), never re-enqueues them into `vocab_sync_queue`,
     * and rebuilds `vocab_words` for every affected lemma inside a single transaction.
     */
    suspend fun applyIncomingVocabEvents(
        events: List<VocabEventRecord>,
        defaultDeviceId: String = "",
    ): Int {
        if (events.isEmpty()) return 0
        val fallbackDevice = defaultDeviceId.trim()
        return db.withTransaction {
            val now = System.currentTimeMillis()
            val affectedLemmas = linkedMapOf<String, String>()
            var applied = 0

            for (raw in events) {
                val eventUuid = raw.eventUuid.trim()
                val lemma = normalizeVocabLemma(raw.lemma)
                val eventType = raw.type.trim()
                if (eventUuid.isEmpty() || lemma.isEmpty() || !VocabEventType.isValid(eventType) || raw.timestampMs <= 0L) {
                    continue
                }
                val entityUuid = raw.entityUuid.trim().ifEmpty {
                    affectedLemmas[lemma]?.takeIf { it.isNotEmpty() }
                        ?: languageDao.getVocabWord(lemma)?.entityUuid?.takeIf { it.isNotEmpty() }
                        ?: UUID.randomUUID().toString()
                }
                val deviceId = raw.deviceId.trim().ifEmpty { fallbackDevice }
                val id = languageDao.insertVocabEvent(
                    VocabEventEntity(
                        eventUuid = eventUuid,
                        entityUuid = entityUuid,
                        lemma = lemma,
                        bookFileHash = normalizeFileHash(raw.bookFileHash),
                        bookFileMd5 = normalizeFileHash(raw.bookFileMd5),
                        entryId = raw.entryId.trim(),
                        type = eventType,
                        timestampMs = raw.timestampMs,
                        deviceId = deviceId,
                        createdAt = now,
                    )
                )
                if (id > 0L) {
                    applied++
                    if (!affectedLemmas.containsKey(lemma)) {
                        affectedLemmas[lemma] = entityUuid
                    }
                }
            }

            for ((lemma, fallbackEntity) in affectedLemmas) {
                rebuildVocabWordProjectionTx(
                    normLemma = lemma,
                    displayText = "",
                    fallbackEntityUuid = fallbackEntity,
                    now = now,
                )
            }
            applied
        }
    }

    /**
     * Appends an immutable vocab event with idempotency by `event_uuid` and 24-hour
     * deduplication for `exposure` events by `(book_file_hash, entry_id)`.
     */
    suspend fun recordVocabEvent(
        input: RecordVocabEventInput,
        enqueueSync: Boolean = true,
    ): RecordVocabEventResult {
        val lemma = normalizeVocabLemma(input.lemma)
        require(lemma.isNotEmpty()) { "Vocab lemma cannot be empty" }
        val eventType = input.type.trim()
        require(VocabEventType.isValid(eventType)) { "Invalid vocab event type: $eventType" }

        val now = System.currentTimeMillis()
        val ts = if (input.timestampMs > 0L) input.timestampMs else now
        val eventUuid = input.eventUuid.trim().ifEmpty { UUID.randomUUID().toString() }
        val bookFileHash = normalizeFileHash(input.bookFileHash)
        val bookFileMd5 = normalizeFileHash(input.bookFileMd5)
        val entryId = input.entryId.trim()
        val deviceId = input.deviceId.trim()
        val displayText = input.displayText.trim()

        return db.withTransaction {
            // 1. Idempotency check by UNIQUE(event_uuid).
            val existing = languageDao.getVocabEventByUuid(eventUuid)
            if (existing != null) {
                val word = languageDao.getVocabWord(existing.lemma)
                return@withTransaction RecordVocabEventResult(event = existing, word = word, inserted = false)
            }

            // 2. 24-hour deduplication for exposure events by (book_file_hash, entry_id).
            if (eventType == VocabEventType.EXPOSURE && bookFileHash.isNotEmpty() && entryId.isNotEmpty()) {
                val minTs = ts - LanguageConstants.VOCAB_EXPOSURE_COOLDOWN_MS
                val maxTs = ts + LanguageConstants.VOCAB_EXPOSURE_COOLDOWN_MS
                if (languageDao.hasRecentExposure(bookFileHash, entryId, minTs, maxTs) != null) {
                    val word = languageDao.getVocabWord(lemma)
                    return@withTransaction RecordVocabEventResult(event = null, word = word, inserted = false)
                }
            }

            // 3. Resolve entity_uuid.
            val entityUuid = input.entityUuid.trim().ifEmpty {
                languageDao.getVocabWord(lemma)?.entityUuid?.takeIf { it.isNotEmpty() }
                    ?: UUID.randomUUID().toString()
            }

            // 4. Insert append-only event.
            val toInsert = VocabEventEntity(
                eventUuid = eventUuid,
                entityUuid = entityUuid,
                lemma = lemma,
                bookFileHash = bookFileHash,
                bookFileMd5 = bookFileMd5,
                entryId = entryId,
                type = eventType,
                timestampMs = ts,
                deviceId = deviceId,
                createdAt = now,
            )
            val id = languageDao.insertVocabEvent(toInsert)
            if (id <= 0L) {
                val raceExisting = languageDao.getVocabEventByUuid(eventUuid)
                val word = languageDao.getVocabWord(lemma)
                return@withTransaction RecordVocabEventResult(event = raceExisting, word = word, inserted = false)
            }
            val savedEvent = toInsert.copy(id = id)

            // 5. Optional sync queue enqueue.
            if (enqueueSync) {
                val payloadJson = json.encodeToString(savedEvent.toRecord())
                languageDao.insertVocabSyncQueueItem(
                    VocabSyncQueueEntity(
                        eventUuid = eventUuid,
                        payloadJson = payloadJson,
                        attempts = 0,
                        lastError = "",
                        createdAt = now,
                        updatedAt = now,
                    )
                )
            }

            // 6. Rebuild deterministic projection for this lemma.
            val projectedWord = rebuildVocabWordProjectionTx(
                normLemma = lemma,
                displayText = displayText,
                fallbackEntityUuid = entityUuid,
                now = now,
            )
            RecordVocabEventResult(event = savedEvent, word = projectedWord, inserted = true)
        }
    }

    suspend fun rebuildVocabWordProjection(lemma: String): VocabWordEntity? {
        val norm = normalizeVocabLemma(lemma)
        require(norm.isNotEmpty()) { "Vocab lemma cannot be empty" }
        return db.withTransaction {
            rebuildVocabWordProjectionTx(
                normLemma = norm,
                displayText = "",
                fallbackEntityUuid = "",
                now = System.currentTimeMillis(),
            )
        }
    }

    suspend fun rebuildAllVocabProjections(): Int {
        return db.withTransaction {
            val now = System.currentTimeMillis()
            val lemmas = languageDao.getDistinctVocabLemmas()
            for (lemma in lemmas) {
                rebuildVocabWordProjectionTx(
                    normLemma = lemma,
                    displayText = "",
                    fallbackEntityUuid = "",
                    now = now,
                )
            }
            lemmas.size
        }
    }

    private suspend fun rebuildVocabWordProjectionTx(
        normLemma: String,
        displayText: String,
        fallbackEntityUuid: String,
        now: Long,
    ): VocabWordEntity? {
        val events = languageDao.getVocabEventsForLemma(normLemma)
        if (events.isEmpty()) return null

        val existing = languageDao.getVocabWord(normLemma)
        val fallback = fallbackEntityUuid.ifEmpty { existing?.entityUuid.orEmpty() }
        val projected = projectVocabWord(
            lemma = normLemma,
            fallbackEntityUuid = fallback,
            events = events.map { it.toRecord() },
        )
        val finalEntityUuid = projected.entityUuid.ifEmpty { UUID.randomUUID().toString() }
        val finalDisplay = displayText.trim().ifEmpty { existing?.displayText.orEmpty() }
        val updatedAt = if (projected.updatedAt > 0L) projected.updatedAt else now
        val quietInt = if (projected.quietMode) 1 else 0

        return if (existing != null) {
            val updated = existing.copy(
                entityUuid = finalEntityUuid,
                displayText = finalDisplay,
                status = projected.status,
                quietMode = quietInt,
                exposureCount = projected.exposureCount,
                cycleExposures = projected.cycleExposures,
                streakWithoutHint = projected.streakWithoutHint,
                hintCount = projected.hintCount,
                checkPassCount = projected.checkPassCount,
                checkFailCount = projected.checkFailCount,
                checkSkipCount = projected.checkSkipCount,
                lastSeenAt = projected.lastSeenAt,
                lastEventAt = projected.lastEventAt,
                lastEventUuid = projected.lastEventUuid,
                updatedAt = updatedAt,
            )
            languageDao.updateVocabWord(updated)
            updated
        } else {
            val toInsert = VocabWordEntity(
                entityUuid = finalEntityUuid,
                lemma = projected.lemma,
                displayText = finalDisplay,
                status = projected.status,
                quietMode = quietInt,
                exposureCount = projected.exposureCount,
                cycleExposures = projected.cycleExposures,
                streakWithoutHint = projected.streakWithoutHint,
                hintCount = projected.hintCount,
                checkPassCount = projected.checkPassCount,
                checkFailCount = projected.checkFailCount,
                checkSkipCount = projected.checkSkipCount,
                lastSeenAt = projected.lastSeenAt,
                lastEventAt = projected.lastEventAt,
                lastEventUuid = projected.lastEventUuid,
                updatedAt = updatedAt,
            )
            val id = languageDao.insertVocabWord(toInsert)
            toInsert.copy(id = id)
        }
    }
}
