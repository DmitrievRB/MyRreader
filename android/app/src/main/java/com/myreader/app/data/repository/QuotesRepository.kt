package com.myreader.app.data.repository

import androidx.room.withTransaction
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.BookmarkEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.db.QuoteEntity
import com.myreader.app.data.db.QuoteSyncQueueEntity
import com.myreader.app.data.db.QuoteTagEntity
import com.myreader.app.data.db.QuoteTagLinkEntity
import com.myreader.app.data.db.SettingEntity
import com.myreader.app.data.model.CreateQuoteRequest
import com.myreader.app.data.model.CreateTagAnchorRequest
import com.myreader.app.data.model.QuoteKind
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteStatus
import com.myreader.app.data.model.QuoteSyncBody
import com.myreader.app.data.model.QuoteSyncPacket
import com.myreader.app.data.model.QuoteSyncStatus
import com.myreader.app.data.model.QuoteWithTags
import com.myreader.app.data.model.TagSyncBody
import com.myreader.app.data.model.UpdateQuoteRequest
import com.myreader.app.data.model.cleanTagDisplay
import com.myreader.app.data.model.normalizeTagName
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.json.JSONArray
import org.json.JSONObject
import java.text.Normalizer
import java.util.UUID

class QuotesRepository(
    private val db: MyReaderDatabase,
    private val json: Json = LibraryRepository.defaultJson,
) {
    private val quoteDao = db.quoteDao()
    private val bookDao = db.bookDao()
    private val bookmarkDao = db.bookmarkDao()
    private val settingsDao = db.settingsDao()

    fun observeQuotesForBook(bookId: Long): Flow<List<QuoteWithTags>> =
        quoteDao.observeQuotesForBook(bookId).map { list ->
            list.map { q -> QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id)) }
        }

    fun observeQuotesForBook(bookId: Long, fileMd5: String): Flow<List<QuoteWithTags>> {
        val cleanMd5 = fileMd5.trim()
        val src = if (cleanMd5.isNotEmpty()) {
            quoteDao.observeQuotesForBookOrMd5(bookId, cleanMd5)
        } else {
            quoteDao.observeQuotesForBook(bookId)
        }
        return src.map { list ->
            list.map { q -> QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id)) }
        }
    }

    suspend fun getQuotesForBook(bookId: Long): List<QuoteWithTags> =
        quoteDao.getQuotesForBook(bookId).map { q ->
            QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id))
        }

    suspend fun getAllActiveQuotes(): List<QuoteWithTags> =
        quoteDao.getAllActiveQuotes().map { q ->
            QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id))
        }

    suspend fun getTotalQuotesCount(): Int = quoteDao.getTotalQuotesCount()

    fun observeAllActiveQuotes(): Flow<List<QuoteWithTags>> =
        quoteDao.observeAllActiveQuotes().map { list ->
            list.map { q -> QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id)) }
        }

    suspend fun getQuoteById(id: Long): QuoteWithTags? {
        val q = quoteDao.getQuoteById(id) ?: return null
        return QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id))
    }

    suspend fun getQuoteByUuid(uuid: String): QuoteWithTags? {
        val q = quoteDao.getQuoteByUuid(uuid) ?: return null
        return QuoteWithTags(quote = q, tags = quoteDao.getTagsForQuote(q.id))
    }

    suspend fun getAllActiveTags(): List<QuoteTagEntity> = quoteDao.getAllActiveTags()

    fun observeAllActiveTags(): Flow<List<QuoteTagEntity>> = quoteDao.observeAllActiveTags()

    fun observeTagQuoteCounts(): Flow<Map<Long, Int>> =
        quoteDao.observeTagQuoteCounts().map { rows ->
            rows.associate { it.tagId to it.quoteCount }
        }

    suspend fun getPendingSyncQueue(): List<QuoteSyncQueueEntity> = quoteDao.getPendingQueue()

    suspend fun deleteSyncQueueItem(id: Long) = quoteDao.deleteQueueItem(id)

    suspend fun upsertTag(rawName: String): QuoteTagEntity {
        val display = cleanTagDisplay(rawName)
        val norm = normalizeTagName(display)
        require(norm.isNotEmpty()) { "Tag name cannot be empty" }
        return db.withTransaction {
            upsertTagTx(
                display = display,
                norm = norm,
                isAnchor = false,
                anchorBookId = null,
                anchorBookMd5 = "",
                anchorChapterIdx = 0,
                anchorCharOffset = 0,
                anchorTextAnchorJson = "",
                anchorExcerpt = "",
                providedUuid = "",
            )
        }
    }

    suspend fun createTagAnchor(request: CreateTagAnchorRequest): QuoteTagEntity {
        val display = cleanTagDisplay(request.name)
        val norm = normalizeTagName(display)
        require(norm.isNotEmpty()) { "Tag name cannot be empty" }

        return db.withTransaction {
            val tag = upsertTagTx(
                display = display,
                norm = norm,
                isAnchor = true,
                anchorBookId = request.anchorBookId?.takeIf { it > 0L },
                anchorBookMd5 = request.anchorBookMd5.trim(),
                anchorChapterIdx = request.anchorChapterIdx,
                anchorCharOffset = request.anchorCharOffset,
                anchorTextAnchorJson = request.anchorTextAnchorJson,
                anchorExcerpt = request.anchorExcerpt.trim(),
                providedUuid = request.uuid.trim(),
            )
            enqueueSyncTx(
                entityType = "tag",
                entityUuid = tag.uuid,
                action = "upsert",
                payloadJson = JSONObject().apply {
                    put("uuid", tag.uuid)
                    put("name", tag.name)
                    put("normalizedName", tag.normalizedName)
                    put("isAnchor", true)
                    put("updatedAt", tag.updatedAt)
                }.toString(),
            )
            tag
        }
    }

    suspend fun createQuote(request: CreateQuoteRequest): QuoteWithTags {
        val kind = request.kind.trim().ifEmpty { QuoteKind.QUOTE }
        require(QuoteKind.isValid(kind)) { "Invalid quote kind: $kind" }

        val text = request.text.trim()
        require(text.isNotEmpty()) { "Quote text cannot be empty" }

        val role = request.role.trim()
        if (kind == QuoteKind.QUOTE) {
            require(QuoteRole.isValid(role)) { "Invalid quote role: $role" }
        } else if (role.isNotEmpty()) {
            require(QuoteRole.isValid(role)) { "Invalid quote role: $role" }
        }

        val status = request.status.trim().ifEmpty { QuoteStatus.INBOX }
        require(QuoteStatus.isValid(status)) { "Invalid quote status: $status" }

        val cleanTags = sanitizeTags(request.tags)
        if (kind == QuoteKind.QUOTE) {
            require(cleanTags.isNotEmpty()) { "Quote requires at least one tag" }
        }

        val uuid = request.uuid.trim().ifEmpty { UUID.randomUUID().toString() }
        val now = System.currentTimeMillis()

        return db.withTransaction {
            val entity = QuoteEntity(
                uuid = uuid,
                bookId = request.bookId?.takeIf { it > 0L },
                bookFileMd5 = request.bookFileMd5.trim(),
                bookFilename = request.bookFilename.trim(),
                bookTitle = request.bookTitle.trim(),
                bookAuthor = request.bookAuthor.trim(),
                kind = kind,
                role = role,
                text = text,
                contextBefore = request.contextBefore.trim(),
                contextAfter = request.contextAfter.trim(),
                comment = request.comment.trim(),
                chapterIdx = request.chapterIdx,
                charOffset = request.charOffset,
                textAnchorJson = request.textAnchorJson,
                progressPercent = request.progressPercent,
                status = status,
                syncStatus = QuoteSyncStatus.PENDING,
                deviceId = request.deviceId.trim(),
                createdAt = now,
                updatedAt = now,
                deletedAt = 0L,
            )
            val quoteId = quoteDao.insertQuote(entity)
            val savedEntity = entity.copy(id = quoteId)

            val savedTags = cleanTags.map { display ->
                val norm = normalizeTagName(display)
                val tag = upsertTagTx(
                    display = display,
                    norm = norm,
                    isAnchor = false,
                    anchorBookId = null,
                    anchorBookMd5 = "",
                    anchorChapterIdx = 0,
                    anchorCharOffset = 0,
                    anchorTextAnchorJson = "",
                    anchorExcerpt = "",
                    providedUuid = "",
                )
                quoteDao.insertTagLink(
                    QuoteTagLinkEntity(
                        quoteId = quoteId,
                        tagId = tag.id,
                        createdAt = now,
                    )
                )
                tag
            }

            enqueueSyncTx(
                entityType = "quote",
                entityUuid = uuid,
                action = "upsert",
                payloadJson = JSONObject().apply {
                    put("uuid", uuid)
                    put("kind", kind)
                    put("role", role)
                    put("text", text)
                    put("status", status)
                    put("tags", JSONArray(cleanTags))
                    put("updatedAt", now)
                }.toString(),
            )

            QuoteWithTags(quote = savedEntity, tags = savedTags)
        }
    }

    suspend fun updateQuote(request: UpdateQuoteRequest): QuoteWithTags {
        val existing = quoteDao.getQuoteById(request.id)
            ?: throw NoSuchElementException("Quote not found: ${request.id}")

        val role = request.role.trim().ifEmpty { existing.role }
        if (existing.kind == QuoteKind.QUOTE) {
            require(QuoteRole.isValid(role)) { "Invalid quote role: $role" }
        } else if (role.isNotEmpty()) {
            require(QuoteRole.isValid(role)) { "Invalid quote role: $role" }
        }

        val status = request.status.trim().ifEmpty { existing.status }
        require(QuoteStatus.isValid(status)) { "Invalid quote status: $status" }

        val cleanTags = sanitizeTags(request.tags)
        if (existing.kind == QuoteKind.QUOTE) {
            require(cleanTags.isNotEmpty()) { "Quote requires at least one tag" }
        }

        val now = System.currentTimeMillis()
        return db.withTransaction {
            val updated = existing.copy(
                role = role,
                comment = request.comment.trim(),
                status = status,
                syncStatus = QuoteSyncStatus.PENDING,
                updatedAt = now,
            )
            quoteDao.updateQuote(updated)
            quoteDao.deleteLinksForQuote(existing.id)

            val savedTags = cleanTags.map { display ->
                val norm = normalizeTagName(display)
                val tag = upsertTagTx(
                    display = display,
                    norm = norm,
                    isAnchor = false,
                    anchorBookId = null,
                    anchorBookMd5 = "",
                    anchorChapterIdx = 0,
                    anchorCharOffset = 0,
                    anchorTextAnchorJson = "",
                    anchorExcerpt = "",
                    providedUuid = "",
                )
                quoteDao.insertTagLink(
                    QuoteTagLinkEntity(
                        quoteId = existing.id,
                        tagId = tag.id,
                        createdAt = now,
                    )
                )
                tag
            }

            enqueueSyncTx(
                entityType = "quote",
                entityUuid = existing.uuid,
                action = "upsert",
                payloadJson = JSONObject().apply {
                    put("uuid", existing.uuid)
                    put("role", role)
                    put("comment", updated.comment)
                    put("status", status)
                    put("tags", JSONArray(cleanTags))
                    put("updatedAt", now)
                }.toString(),
            )

            QuoteWithTags(quote = updated, tags = savedTags)
        }
    }

    suspend fun deleteQuote(id: Long) {
        val now = System.currentTimeMillis()
        db.withTransaction {
            val existing = quoteDao.getQuoteById(id) ?: return@withTransaction
            quoteDao.softDeleteQuote(id, now)
            enqueueSyncTx(
                entityType = "quote",
                entityUuid = existing.uuid,
                action = "delete",
                payloadJson = JSONObject().apply {
                    put("uuid", existing.uuid)
                    put("deletedAt", now)
                }.toString(),
            )
        }
    }

    suspend fun deleteTag(id: Long) {
        val now = System.currentTimeMillis()
        db.withTransaction {
            val existing = quoteDao.getTagById(id) ?: return@withTransaction
            quoteDao.softDeleteTag(id, now)
            enqueueSyncTx(
                entityType = "tag",
                entityUuid = existing.uuid,
                action = "delete",
                payloadJson = JSONObject().apply {
                    put("uuid", existing.uuid)
                    put("deletedAt", now)
                }.toString(),
            )
        }
    }

    private suspend fun upsertTagTx(
        display: String,
        norm: String,
        isAnchor: Boolean,
        anchorBookId: Long?,
        anchorBookMd5: String,
        anchorChapterIdx: Int,
        anchorCharOffset: Int,
        anchorTextAnchorJson: String,
        anchorExcerpt: String,
        providedUuid: String,
    ): QuoteTagEntity {
        val now = System.currentTimeMillis()
        val existing = quoteDao.findTagByNormalizedName(norm)
        if (existing != null) {
            val mergedAnchor = existing.isAnchor == 1 || isAnchor
            val updated = existing.copy(
                name = display,
                isAnchor = if (mergedAnchor) 1 else 0,
                anchorBookId = if (isAnchor && anchorBookId != null) anchorBookId else existing.anchorBookId,
                anchorBookMd5 = if (isAnchor && anchorBookMd5.isNotEmpty()) anchorBookMd5 else existing.anchorBookMd5,
                anchorChapterIdx = if (isAnchor) anchorChapterIdx else existing.anchorChapterIdx,
                anchorCharOffset = if (isAnchor) anchorCharOffset else existing.anchorCharOffset,
                anchorTextAnchorJson = if (isAnchor && anchorTextAnchorJson.isNotEmpty()) {
                    anchorTextAnchorJson
                } else {
                    existing.anchorTextAnchorJson
                },
                anchorExcerpt = if (isAnchor && anchorExcerpt.isNotEmpty()) anchorExcerpt else existing.anchorExcerpt,
                syncStatus = QuoteSyncStatus.PENDING,
                updatedAt = now,
                deletedAt = 0L,
            )
            quoteDao.updateTag(updated)
            return updated
        }

        val uuid = providedUuid.ifEmpty { UUID.randomUUID().toString() }
        val created = QuoteTagEntity(
            uuid = uuid,
            name = display,
            normalizedName = norm,
            isAnchor = if (isAnchor) 1 else 0,
            anchorBookId = anchorBookId,
            anchorBookMd5 = anchorBookMd5,
            anchorChapterIdx = anchorChapterIdx,
            anchorCharOffset = anchorCharOffset,
            anchorTextAnchorJson = anchorTextAnchorJson,
            anchorExcerpt = anchorExcerpt,
            syncStatus = QuoteSyncStatus.PENDING,
            createdAt = now,
            updatedAt = now,
            deletedAt = 0L,
        )
        val id = quoteDao.insertTag(created)
        return created.copy(id = id)
    }

    private suspend fun enqueueSyncTx(
        entityType: String,
        entityUuid: String,
        action: String,
        payloadJson: String,
    ) {
        val now = System.currentTimeMillis()
        val existing = quoteDao.findQueueItem(entityType, entityUuid)
        if (existing != null) {
            quoteDao.upsertQueueItem(
                existing.copy(
                    action = action,
                    payloadJson = payloadJson,
                    updatedAt = now,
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
                    createdAt = now,
                    updatedAt = now,
                )
            )
        }
    }

    private fun sanitizeTags(rawTags: List<String>): List<String> {
        val seen = HashSet<String>(rawTags.size)
        val out = ArrayList<String>(rawTags.size)
        for (raw in rawTags) {
            val display = cleanTagDisplay(raw)
            val norm = normalizeTagName(display)
            if (norm.isEmpty() || !seen.add(norm)) continue
            out.add(display)
        }
        return out
    }

    suspend fun relinkOrphanQuotesAndAnchors(): Int {
        return db.withTransaction {
            var linked = 0
            for (q in quoteDao.getOrphanQuotes()) {
                val book = findLocalBookTx(q.bookFileMd5, q.bookFilename) ?: continue
                if (q.kind == QuoteKind.BOOKMARK && q.deletedAt == 0L) {
                    upsertBookmarkTx(
                        syncId = q.uuid,
                        bookId = book.id,
                        chapterIdx = q.chapterIdx,
                        charOffset = q.charOffset,
                        textAnchorJson = q.textAnchorJson,
                        excerpt = q.text,
                        note = q.comment,
                        progressPercent = q.progressPercent,
                        createdAt = q.createdAt,
                        updatedAt = q.updatedAt,
                    )
                    quoteDao.deleteQuoteHard(q.id)
                    linked++
                } else {
                    quoteDao.linkQuoteToBookWithMeta(
                        quoteId = q.id,
                        bookId = book.id,
                        bookFileMd5 = book.fileMd5,
                        bookFilename = book.filename,
                        bookTitle = book.title,
                        bookAuthor = book.author,
                    )
                    linked++
                }
            }
            for (t in quoteDao.getOrphanAnchorTags()) {
                val book = findLocalBookTx(t.anchorBookMd5, "") ?: continue
                quoteDao.linkTagToBook(t.id, book.id)
                linked++
            }
            linked
        }
    }

    /**
     * Ensures every existing local bookmark is queued once per transport ID so switching
     * transports does not leave bookmarks stranded on a previous backend.
     */
    suspend fun ensureBookmarksSeededForTransport(transportId: String): Int {
        val tid = transportId.trim()
        if (tid.isEmpty()) return 0
        val key = "bookmarks_seeded_v1_$tid"
        if (settingsDao.getValue(key) == "1") return 0
        val queued = enqueueAllBookmarksForSync()
        settingsDao.putSetting(SettingEntity(key = key, value = "1"))
        return queued
    }

    suspend fun enqueueAllBookmarksForSync(): Int = db.withTransaction {
        val now = System.currentTimeMillis()
        var count = 0
        for (bm in bookmarkDao.getAll()) {
            val uid = bm.syncId.trim().ifEmpty { UUID.randomUUID().toString() }
            val upd = when {
                bm.updatedAt > 0L -> bm.updatedAt
                bm.createdAt > 0L -> bm.createdAt
                else -> now
            }
            if (bm.syncId.isBlank() || bm.updatedAt <= 0L) {
                bookmarkDao.update(bm.copy(syncId = uid, updatedAt = upd))
            }
            enqueueSyncTx(
                entityType = "quote",
                entityUuid = uid,
                action = "upsert",
                payloadJson = JSONObject().apply {
                    put("uuid", uid)
                    put("kind", QuoteKind.BOOKMARK)
                    put("bookId", bm.bookId)
                    put("updatedAt", upd)
                }.toString(),
            )
            count++
        }
        count
    }

    suspend fun enqueueAllQuotesAndBookmarksForSync(): Int {
        var total = enqueueAllBookmarksForSync()
        db.withTransaction {
            for (tag in quoteDao.getAllActiveTags()) {
                if (tag.uuid.isBlank()) continue
                enqueueSyncTx(
                    entityType = "tag",
                    entityUuid = tag.uuid,
                    action = "upsert",
                    payloadJson = JSONObject().apply {
                        put("uuid", tag.uuid)
                        put("name", tag.name)
                        put("normalizedName", tag.normalizedName)
                        put("isAnchor", tag.isAnchor == 1)
                        put("updatedAt", tag.updatedAt)
                    }.toString(),
                )
                total++
            }
            for (q in quoteDao.getAllActiveQuotes()) {
                if (q.uuid.isBlank()) continue
                enqueueSyncTx(
                    entityType = "quote",
                    entityUuid = q.uuid,
                    action = "upsert",
                    payloadJson = JSONObject().apply {
                        put("uuid", q.uuid)
                        put("kind", q.kind)
                        put("role", q.role)
                        put("text", q.text)
                        put("status", q.status)
                        put("updatedAt", q.updatedAt)
                    }.toString(),
                )
                total++
            }
        }
        return total
    }

    suspend fun buildPacketForQueueItem(item: QuoteSyncQueueEntity, deviceId: String): QuoteSyncPacket? {
        return when (item.entityType) {
            "quote" -> {
                val q = quoteDao.getQuoteByUuid(item.entityUuid)
                if (q != null) {
                    if (q.deletedAt > 0L || (item.action == "delete" && q.updatedAt <= item.updatedAt)) {
                        val delAt = if (q.deletedAt > 0L) q.deletedAt else maxOf(q.updatedAt, item.updatedAt)
                        val updAt = maxOf(q.updatedAt, delAt)
                        return QuoteSyncPacket(
                            schemaVersion = 1,
                            entityType = "quote",
                            entityUuid = q.uuid,
                            action = "delete",
                            deviceId = deviceId,
                            timestampMs = delAt,
                            quote = QuoteSyncBody(
                                kind = q.kind,
                                updatedAt = updAt,
                                deletedAt = delAt,
                            ),
                        )
                    }
                    val tags = quoteDao.getTagsForQuote(q.id)
                        .filter { it.deletedAt == 0L && it.name.isNotBlank() }
                        .map { it.name }
                    var bookMd5 = q.bookFileMd5
                    var bookFilename = q.bookFilename
                    var bookTitle = q.bookTitle
                    var bookAuthor = q.bookAuthor
                    if (q.bookId != null && (bookMd5.isBlank() || bookFilename.isBlank())) {
                        bookDao.getById(q.bookId)?.let { b ->
                            if (bookMd5.isBlank()) bookMd5 = b.fileMd5
                            if (bookFilename.isBlank()) bookFilename = b.filename
                            if (bookTitle.isBlank()) bookTitle = b.title
                            if (bookAuthor.isBlank()) bookAuthor = b.author
                        }
                    }
                    return QuoteSyncPacket(
                        schemaVersion = 1,
                        entityType = "quote",
                        entityUuid = q.uuid,
                        action = "upsert",
                        deviceId = deviceId,
                        timestampMs = q.updatedAt,
                        quote = QuoteSyncBody(
                            bookFileMd5 = bookMd5,
                            bookFilename = bookFilename,
                            bookTitle = bookTitle,
                            bookAuthor = bookAuthor,
                            kind = q.kind,
                            role = q.role,
                            text = q.text,
                            contextBefore = q.contextBefore,
                            contextAfter = q.contextAfter,
                            comment = q.comment,
                            chapterIdx = q.chapterIdx,
                            charOffset = q.charOffset,
                            textAnchorJson = q.textAnchorJson,
                            progressPercent = q.progressPercent,
                            status = q.status,
                            tags = tags,
                            createdAt = q.createdAt,
                            updatedAt = q.updatedAt,
                            deletedAt = 0L,
                        ),
                    )
                }

                val bm = bookmarkDao.findBySyncId(item.entityUuid)
                if (bm != null) {
                    val b = bookDao.getById(bm.bookId)
                    val upd = if (bm.updatedAt > 0L) bm.updatedAt else bm.createdAt
                    val excerpt = bm.excerpt.trim().ifEmpty { "Закладка" }
                    return QuoteSyncPacket(
                        schemaVersion = 1,
                        entityType = "quote",
                        entityUuid = bm.syncId,
                        action = "upsert",
                        deviceId = deviceId,
                        timestampMs = upd,
                        quote = QuoteSyncBody(
                            bookFileMd5 = b?.fileMd5.orEmpty(),
                            bookFilename = b?.filename.orEmpty(),
                            bookTitle = b?.title.orEmpty(),
                            bookAuthor = b?.author.orEmpty(),
                            kind = QuoteKind.BOOKMARK,
                            text = excerpt,
                            comment = bm.note,
                            chapterIdx = bm.chapterIdx,
                            charOffset = bm.charOffset,
                            textAnchorJson = bm.textAnchorJson,
                            progressPercent = bm.progressPercent,
                            status = QuoteStatus.INBOX,
                            tags = emptyList(),
                            createdAt = bm.createdAt,
                            updatedAt = upd,
                            deletedAt = 0L,
                        ),
                    )
                }

                val delAt = extractTsFromPayload(item.payloadJson, "deletedAt", item.updatedAt)
                val updAt = extractTsFromPayload(item.payloadJson, "updatedAt", delAt)
                val kind = extractStrFromPayload(item.payloadJson, "kind")
                QuoteSyncPacket(
                    schemaVersion = 1,
                    entityType = "quote",
                    entityUuid = item.entityUuid,
                    action = "delete",
                    deviceId = deviceId,
                    timestampMs = delAt,
                    quote = QuoteSyncBody(
                        kind = kind,
                        updatedAt = updAt,
                        deletedAt = delAt,
                    ),
                )
            }
            "tag" -> {
                val tag = quoteDao.getTagByUuid(item.entityUuid)
                if (tag != null) {
                    if (tag.deletedAt > 0L || (item.action == "delete" && tag.updatedAt <= item.updatedAt)) {
                        val delAt = if (tag.deletedAt > 0L) tag.deletedAt else maxOf(tag.updatedAt, item.updatedAt)
                        val updAt = maxOf(tag.updatedAt, delAt)
                        return QuoteSyncPacket(
                            schemaVersion = 1,
                            entityType = "tag",
                            entityUuid = tag.uuid,
                            action = "delete",
                            deviceId = deviceId,
                            timestampMs = delAt,
                            tag = TagSyncBody(
                                name = tag.name,
                                normalizedName = tag.normalizedName,
                                updatedAt = updAt,
                                deletedAt = delAt,
                            ),
                        )
                    }
                    var bookMd5 = tag.anchorBookMd5
                    if (bookMd5.isBlank() && tag.anchorBookId != null) {
                        bookMd5 = bookDao.getById(tag.anchorBookId)?.fileMd5.orEmpty()
                    }
                    return QuoteSyncPacket(
                        schemaVersion = 1,
                        entityType = "tag",
                        entityUuid = tag.uuid,
                        action = "upsert",
                        deviceId = deviceId,
                        timestampMs = tag.updatedAt,
                        tag = TagSyncBody(
                            name = tag.name,
                            normalizedName = tag.normalizedName,
                            isAnchor = tag.isAnchor == 1,
                            anchorBookMd5 = bookMd5,
                            anchorChapterIdx = tag.anchorChapterIdx,
                            anchorCharOffset = tag.anchorCharOffset,
                            anchorTextAnchorJson = tag.anchorTextAnchorJson,
                            anchorExcerpt = tag.anchorExcerpt,
                            createdAt = tag.createdAt,
                            updatedAt = tag.updatedAt,
                            deletedAt = 0L,
                        ),
                    )
                }
                val delAt = extractTsFromPayload(item.payloadJson, "deletedAt", item.updatedAt)
                val updAt = extractTsFromPayload(item.payloadJson, "updatedAt", delAt)
                QuoteSyncPacket(
                    schemaVersion = 1,
                    entityType = "tag",
                    entityUuid = item.entityUuid,
                    action = "delete",
                    deviceId = deviceId,
                    timestampMs = delAt,
                    tag = TagSyncBody(
                        updatedAt = updAt,
                        deletedAt = delAt,
                    ),
                )
            }
            else -> null
        }
    }

    suspend fun markQueueItemProcessed(item: QuoteSyncQueueEntity, syncedAtMs: Long, isDelete: Boolean) {
        db.withTransaction {
            quoteDao.deleteQueueItemIfNotUpdated(item.id, maxOf(syncedAtMs, item.updatedAt))
            if (!isDelete) {
                when (item.entityType) {
                    "quote" -> quoteDao.updateQuoteSyncStatusIfNotNewer(item.entityUuid, QuoteSyncStatus.SYNCED, syncedAtMs)
                    "tag" -> quoteDao.updateTagSyncStatusIfNotNewer(item.entityUuid, QuoteSyncStatus.SYNCED, syncedAtMs)
                }
            }
        }
    }

    suspend fun markQueueItemFailed(id: Long, lastError: String) {
        quoteDao.markQueueFailure(id, lastError.trim())
    }

    suspend fun applyIncomingQuoteSyncPacket(packet: QuoteSyncPacket): Boolean {
        val uuid = packet.entityUuid.trim()
        val type = packet.entityType.trim()
        val action = packet.action.trim()
        require(uuid.isNotEmpty() && (action == "upsert" || action == "delete")) {
            "Invalid sync packet header"
        }
        return when (type) {
            "quote" -> applyIncomingQuotePacket(packet.copy(entityUuid = uuid, entityType = type, action = action))
            "tag" -> applyIncomingTagPacket(packet.copy(entityUuid = uuid, entityType = type, action = action))
            else -> error("Unknown sync packet entityType: $type")
        }
    }

    private suspend fun applyIncomingQuotePacket(packet: QuoteSyncPacket): Boolean {
        return db.withTransaction {
            val body = packet.quote
            val bodyUpd = body?.updatedAt ?: 0L
            val bodyDel = body?.deletedAt ?: 0L
            val bodyKind = body?.kind?.trim().orEmpty()
            val effTs = maxOf(packet.timestampMs, bodyUpd, bodyDel).let {
                if (it > 0L) it else System.currentTimeMillis()
            }
            val isDelete = packet.action == "delete" || bodyDel > 0L

            val existingBm = bookmarkDao.findBySyncId(packet.entityUuid)
            val existingQ = quoteDao.getQuoteByUuid(packet.entityUuid)
            val isBookmark = bodyKind == QuoteKind.BOOKMARK ||
                (isDelete && (existingBm != null || existingQ?.kind == QuoteKind.BOOKMARK))

            if (isBookmark) {
                val localEffTs = maxOf(
                    existingBm?.updatedAt ?: 0L,
                    existingQ?.updatedAt ?: 0L,
                    existingQ?.deletedAt ?: 0L,
                )
                if (existingBm != null || existingQ != null) {
                    if (effTs < localEffTs) return@withTransaction false
                    if (effTs == localEffTs && (!isDelete || (existingBm == null && (existingQ?.deletedAt ?: 0L) > 0L))) {
                        return@withTransaction false
                    }
                }

                if (isDelete) {
                    bookmarkDao.deleteBySyncId(packet.entityUuid)
                    recordBookmarkTombstoneTx(packet.entityUuid, effTs)
                    if (existingQ != null) {
                        quoteDao.updateQuote(
                            existingQ.copy(
                                kind = QuoteKind.BOOKMARK,
                                deletedAt = effTs,
                                updatedAt = effTs,
                                syncStatus = QuoteSyncStatus.DELETED,
                            )
                        )
                    } else {
                        quoteDao.insertQuote(
                            QuoteEntity(
                                uuid = packet.entityUuid,
                                kind = QuoteKind.BOOKMARK,
                                role = "",
                                text = "",
                                status = QuoteStatus.INBOX,
                                syncStatus = QuoteSyncStatus.DELETED,
                                deviceId = packet.deviceId.trim(),
                                createdAt = effTs,
                                updatedAt = effTs,
                                deletedAt = effTs,
                            )
                        )
                    }
                    quoteDao.deleteQueueByEntityIfNotNewer("quote", packet.entityUuid, effTs)
                    return@withTransaction true
                }

                requireNotNull(body) { "Upsert bookmark packet missing quote body" }
                val createdAt = if (body.createdAt > 0L) body.createdAt else effTs
                val excerpt = body.text.trim().ifEmpty { "Закладка" }
                val note = body.comment.trim()
                val book = findLocalBookTx(body.bookFileMd5, body.bookFilename)

                if (book != null) {
                    if (existingQ != null) {
                        quoteDao.deleteQuoteHard(existingQ.id)
                    }
                    upsertBookmarkTx(
                        syncId = packet.entityUuid,
                        bookId = book.id,
                        chapterIdx = body.chapterIdx,
                        charOffset = body.charOffset,
                        textAnchorJson = body.textAnchorJson,
                        excerpt = excerpt,
                        note = note,
                        progressPercent = body.progressPercent,
                        createdAt = createdAt,
                        updatedAt = effTs,
                    )
                } else {
                    upsertOrphanQuoteRowTx(
                        packet = packet,
                        existing = existingQ,
                        effTs = effTs,
                        createdAt = createdAt,
                        kind = QuoteKind.BOOKMARK,
                        role = "",
                        text = excerpt,
                        status = QuoteStatus.INBOX,
                    )
                }
                quoteDao.deleteQueueByEntityIfNotNewer("quote", packet.entityUuid, effTs)
                return@withTransaction true
            }

            if (existingQ != null) {
                val localEffTs = maxOf(existingQ.updatedAt, existingQ.deletedAt)
                if (effTs < localEffTs) return@withTransaction false
                if (effTs == localEffTs && (!isDelete || existingQ.deletedAt > 0L)) {
                    return@withTransaction false
                }
            }

            if (isDelete) {
                if (existingQ != null) {
                    quoteDao.updateQuote(
                        existingQ.copy(
                            deletedAt = effTs,
                            updatedAt = effTs,
                            syncStatus = QuoteSyncStatus.DELETED,
                        )
                    )
                } else {
                    quoteDao.insertQuote(
                        QuoteEntity(
                            uuid = packet.entityUuid,
                            kind = QuoteKind.QUOTE,
                            role = "",
                            text = "",
                            status = QuoteStatus.INBOX,
                            syncStatus = QuoteSyncStatus.DELETED,
                            deviceId = packet.deviceId.trim(),
                            createdAt = effTs,
                            updatedAt = effTs,
                            deletedAt = effTs,
                        )
                    )
                }
                quoteDao.deleteQueueByEntityIfNotNewer("quote", packet.entityUuid, effTs)
                return@withTransaction true
            }

            requireNotNull(body) { "Upsert quote packet missing quote body" }
            val kind = bodyKind.ifEmpty { QuoteKind.QUOTE }
            require(QuoteKind.isValid(kind)) { "Invalid quote kind: $kind" }
            val text = body.text.trim()
            require(text.isNotEmpty()) { "Quote text cannot be empty" }
            var role = body.role.trim()
            if (kind == QuoteKind.QUOTE) {
                if (role.isEmpty()) role = QuoteRole.YELLOW
                require(QuoteRole.isValid(role)) { "Invalid quote role: $role" }
            } else if (role.isNotEmpty()) {
                require(QuoteRole.isValid(role)) { "Invalid quote role: $role" }
            }
            val status = body.status.trim().let {
                if (QuoteStatus.isValid(it)) it else QuoteStatus.INBOX
            }
            val cleanTags = sanitizeTags(body.tags)
            if (kind == QuoteKind.QUOTE) {
                require(cleanTags.isNotEmpty()) { "Quote requires at least one tag" }
            }

            val createdAt = if (body.createdAt > 0L) body.createdAt else effTs
            val persistedQuoteId = upsertOrphanQuoteRowTx(
                packet = packet,
                existing = existingQ,
                effTs = effTs,
                createdAt = createdAt,
                kind = kind,
                role = role,
                text = text,
                status = status,
            )

            quoteDao.deleteLinksForQuote(persistedQuoteId)
            for (display in cleanTags) {
                val tagId = ensureSyncedTagByNameTx(display, effTs)
                quoteDao.insertTagLink(
                    QuoteTagLinkEntity(
                        quoteId = persistedQuoteId,
                        tagId = tagId,
                        createdAt = createdAt,
                    )
                )
            }
            quoteDao.deleteQueueByEntityIfNotNewer("quote", packet.entityUuid, effTs)
            true
        }
    }

    private suspend fun applyIncomingTagPacket(packet: QuoteSyncPacket): Boolean {
        return db.withTransaction {
            val body = packet.tag
            val bodyUpd = body?.updatedAt ?: 0L
            val bodyDel = body?.deletedAt ?: 0L
            val effTs = maxOf(packet.timestampMs, bodyUpd, bodyDel).let {
                if (it > 0L) it else System.currentTimeMillis()
            }
            val isDelete = packet.action == "delete" || bodyDel > 0L

            val rawName = body?.name?.trim()?.ifEmpty { body.normalizedName.trim() }.orEmpty()
            var display = cleanTagDisplay(rawName)
            var norm = normalizeTagName(display)
            if (norm.isEmpty() && body != null) {
                norm = normalizeTagName(body.normalizedName)
                if (display.isEmpty()) display = norm
            }

            val existing = quoteDao.getTagByUuid(packet.entityUuid)
                ?: norm.takeIf { it.isNotEmpty() }?.let { quoteDao.findTagByNormalizedName(it) }

            if (existing != null) {
                val localEffTs = maxOf(existing.updatedAt, existing.deletedAt)
                if (effTs < localEffTs) return@withTransaction false
                if (effTs == localEffTs && (!isDelete || existing.deletedAt > 0L)) {
                    return@withTransaction false
                }
            }

            if (isDelete) {
                if (existing != null) {
                    quoteDao.updateTag(
                        existing.copy(
                            deletedAt = effTs,
                            updatedAt = effTs,
                            syncStatus = QuoteSyncStatus.DELETED,
                        )
                    )
                    quoteDao.deleteQueueByEntityIfNotNewer("tag", packet.entityUuid, effTs)
                    if (existing.uuid != packet.entityUuid) {
                        quoteDao.deleteQueueByEntityIfNotNewer("tag", existing.uuid, effTs)
                    }
                } else if (norm.isNotEmpty()) {
                    quoteDao.insertTag(
                        QuoteTagEntity(
                            uuid = packet.entityUuid,
                            name = display,
                            normalizedName = norm,
                            isAnchor = 0,
                            syncStatus = QuoteSyncStatus.DELETED,
                            createdAt = effTs,
                            updatedAt = effTs,
                            deletedAt = effTs,
                        )
                    )
                }
                return@withTransaction true
            }

            require(body != null && norm.isNotEmpty()) { "Tag name cannot be empty" }
            val anchorBook = findLocalBookTx(body.anchorBookMd5, "")
            val createdAt = if (body.createdAt > 0L) body.createdAt else effTs

            if (existing != null) {
                val targetUuid = if (existing.syncStatus != QuoteSyncStatus.PENDING) packet.entityUuid else existing.uuid
                quoteDao.updateTag(
                    existing.copy(
                        uuid = targetUuid,
                        name = display,
                        normalizedName = norm,
                        isAnchor = if (body.isAnchor) 1 else 0,
                        anchorBookId = anchorBook?.id,
                        anchorBookMd5 = body.anchorBookMd5.trim(),
                        anchorChapterIdx = body.anchorChapterIdx,
                        anchorCharOffset = body.anchorCharOffset,
                        anchorTextAnchorJson = body.anchorTextAnchorJson,
                        anchorExcerpt = body.anchorExcerpt.trim(),
                        syncStatus = QuoteSyncStatus.SYNCED,
                        updatedAt = effTs,
                        deletedAt = 0L,
                    )
                )
                quoteDao.deleteQueueByEntityIfNotNewer("tag", packet.entityUuid, effTs)
                if (existing.uuid != packet.entityUuid) {
                    quoteDao.deleteQueueByEntityIfNotNewer("tag", existing.uuid, effTs)
                }
            } else {
                quoteDao.insertTag(
                    QuoteTagEntity(
                        uuid = packet.entityUuid,
                        name = display,
                        normalizedName = norm,
                        isAnchor = if (body.isAnchor) 1 else 0,
                        anchorBookId = anchorBook?.id,
                        anchorBookMd5 = body.anchorBookMd5.trim(),
                        anchorChapterIdx = body.anchorChapterIdx,
                        anchorCharOffset = body.anchorCharOffset,
                        anchorTextAnchorJson = body.anchorTextAnchorJson,
                        anchorExcerpt = body.anchorExcerpt.trim(),
                        syncStatus = QuoteSyncStatus.SYNCED,
                        createdAt = createdAt,
                        updatedAt = effTs,
                        deletedAt = 0L,
                    )
                )
            }
            true
        }
    }

    private suspend fun upsertOrphanQuoteRowTx(
        packet: QuoteSyncPacket,
        existing: QuoteEntity?,
        effTs: Long,
        createdAt: Long,
        kind: String,
        role: String,
        text: String,
        status: String,
    ): Long {
        val body = packet.quote!!
        val book = findLocalBookTx(body.bookFileMd5, body.bookFilename)
        val bMd5 = body.bookFileMd5.trim().ifEmpty { book?.fileMd5.orEmpty() }
        val bFilename = body.bookFilename.trim().ifEmpty { book?.filename.orEmpty() }
        val bTitle = body.bookTitle.trim().ifEmpty { book?.title.orEmpty() }
        val bAuthor = body.bookAuthor.trim().ifEmpty { book?.author.orEmpty() }

        return if (existing != null) {
            quoteDao.updateQuote(
                existing.copy(
                    bookId = book?.id,
                    bookFileMd5 = bMd5,
                    bookFilename = bFilename,
                    bookTitle = bTitle,
                    bookAuthor = bAuthor,
                    kind = kind,
                    role = role,
                    text = text,
                    contextBefore = body.contextBefore.trim(),
                    contextAfter = body.contextAfter.trim(),
                    comment = body.comment.trim(),
                    chapterIdx = body.chapterIdx,
                    charOffset = body.charOffset,
                    textAnchorJson = body.textAnchorJson,
                    progressPercent = body.progressPercent,
                    status = status,
                    syncStatus = QuoteSyncStatus.SYNCED,
                    deviceId = packet.deviceId.trim(),
                    updatedAt = effTs,
                    deletedAt = 0L,
                )
            )
            existing.id
        } else {
            quoteDao.insertQuote(
                QuoteEntity(
                    uuid = packet.entityUuid,
                    bookId = book?.id,
                    bookFileMd5 = bMd5,
                    bookFilename = bFilename,
                    bookTitle = bTitle,
                    bookAuthor = bAuthor,
                    kind = kind,
                    role = role,
                    text = text,
                    contextBefore = body.contextBefore.trim(),
                    contextAfter = body.contextAfter.trim(),
                    comment = body.comment.trim(),
                    chapterIdx = body.chapterIdx,
                    charOffset = body.charOffset,
                    textAnchorJson = body.textAnchorJson,
                    progressPercent = body.progressPercent,
                    status = status,
                    syncStatus = QuoteSyncStatus.SYNCED,
                    deviceId = packet.deviceId.trim(),
                    createdAt = createdAt,
                    updatedAt = effTs,
                    deletedAt = 0L,
                )
            )
        }
    }

    private suspend fun upsertBookmarkTx(
        syncId: String,
        bookId: Long,
        chapterIdx: Int,
        charOffset: Int,
        textAnchorJson: String,
        excerpt: String,
        note: String,
        progressPercent: Double,
        createdAt: Long,
        updatedAt: Long,
    ) {
        val existing = bookmarkDao.findBySyncId(syncId)
        if (existing != null) {
            bookmarkDao.update(
                existing.copy(
                    bookId = bookId,
                    chapterIdx = chapterIdx,
                    charOffset = charOffset,
                    textAnchorJson = textAnchorJson,
                    excerpt = excerpt,
                    note = note,
                    progressPercent = progressPercent,
                    updatedAt = updatedAt,
                )
            )
        } else {
            bookmarkDao.insert(
                BookmarkEntity(
                    syncId = syncId,
                    bookId = bookId,
                    chapterIdx = chapterIdx,
                    charOffset = charOffset,
                    textAnchorJson = textAnchorJson,
                    excerpt = excerpt,
                    note = note,
                    progressPercent = progressPercent,
                    createdAt = createdAt,
                    updatedAt = updatedAt,
                )
            )
        }
    }

    private suspend fun recordBookmarkTombstoneTx(syncId: String, deletedAtMs: Long) {
        val raw = settingsDao.getValue(LibraryRepository.KEY_BOOKMARK_TOMBSTONES)
        val current = if (raw != null) {
            runCatching { json.decodeFromString<Map<String, Long>>(raw) }.getOrElse { emptyMap() }.toMutableMap()
        } else {
            mutableMapOf()
        }
        val prev = current[syncId] ?: 0L
        if (deletedAtMs >= prev) {
            current[syncId] = deletedAtMs
            val trimmed = if (current.size > 500) {
                current.entries.sortedByDescending { it.value }.take(500).associate { it.key to it.value }
            } else {
                current
            }
            settingsDao.putSetting(
                SettingEntity(
                    key = LibraryRepository.KEY_BOOKMARK_TOMBSTONES,
                    value = json.encodeToString(trimmed),
                )
            )
        }
    }

    private suspend fun ensureSyncedTagByNameTx(display: String, effTs: Long): Long {
        val norm = normalizeTagName(display)
        require(norm.isNotEmpty()) { "Tag name cannot be empty" }
        val existing = quoteDao.findTagByNormalizedName(norm)
        if (existing != null) {
            if (existing.deletedAt > 0L && existing.deletedAt < effTs) {
                quoteDao.updateTag(
                    existing.copy(
                        name = display,
                        deletedAt = 0L,
                        updatedAt = effTs,
                    )
                )
            }
            return existing.id
        }
        return quoteDao.insertTag(
            QuoteTagEntity(
                uuid = UUID.randomUUID().toString(),
                name = display,
                normalizedName = norm,
                isAnchor = 0,
                syncStatus = QuoteSyncStatus.SYNCED,
                createdAt = effTs,
                updatedAt = effTs,
                deletedAt = 0L,
            )
        )
    }

    private suspend fun findLocalBookTx(bookMd5: String, bookFilename: String): BookEntity? {
        val md5 = bookMd5.trim()
        if (md5.isNotEmpty()) {
            bookDao.findByFileMd5(md5)?.let { return it }
        }
        val fn = bookFilename.trim()
        if (fn.isNotEmpty()) {
            bookDao.findByFilename(fn)?.let { return it }
            val normFn = Normalizer.normalize(fn, Normalizer.Form.NFC)
            bookDao.getAll().firstOrNull { b ->
                Normalizer.normalize(b.filename.trim(), Normalizer.Form.NFC)
                    .equals(normFn, ignoreCase = true)
            }?.let { return it }
        }
        return null
    }

    private fun extractTsFromPayload(rawJson: String, key: String, fallback: Long): Long {
        if (rawJson.isBlank()) return fallback
        return runCatching {
            val obj = JSONObject(rawJson)
            val v = obj.optLong(key, 0L)
            if (v > 0L) v else fallback
        }.getOrElse { fallback }
    }

    private fun extractStrFromPayload(rawJson: String, key: String): String {
        if (rawJson.isBlank()) return ""
        return runCatching {
            JSONObject(rawJson).optString(key, "").trim()
        }.getOrElse { "" }
    }
}
