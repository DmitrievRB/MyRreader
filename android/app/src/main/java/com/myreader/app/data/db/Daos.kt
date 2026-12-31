package com.myreader.app.data.db

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Update
import kotlinx.coroutines.flow.Flow

@Dao
interface BookDao {
    @Query("SELECT * FROM books ORDER BY last_opened_at DESC, added_at DESC, id DESC")
    fun observeAll(): Flow<List<BookEntity>>

    @Query("SELECT * FROM books ORDER BY last_opened_at DESC, added_at DESC, id DESC")
    suspend fun getAll(): List<BookEntity>

    @Query("SELECT COUNT(*) FROM books")
    fun observeCount(): Flow<Int>

    @Query("SELECT * FROM books WHERE id = :id LIMIT 1")
    suspend fun getById(id: Long): BookEntity?

    @Query("SELECT * FROM books WHERE LOWER(file_hash) = LOWER(:hash) AND file_hash != '' LIMIT 1")
    suspend fun findByFileHash(hash: String): BookEntity?

    @Query("SELECT * FROM books WHERE LOWER(file_md5) = LOWER(:md5) AND file_md5 != '' LIMIT 1")
    suspend fun findByFileMd5(md5: String): BookEntity?

    @Query("SELECT * FROM books WHERE drive_file_id = :driveFileId AND drive_file_id != '' LIMIT 1")
    suspend fun findByDriveFileId(driveFileId: String): BookEntity?

    @Query("SELECT * FROM books WHERE LOWER(filename) = LOWER(:filename) LIMIT 1")
    suspend fun findByFilename(filename: String): BookEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insert(book: BookEntity): Long

    @Update
    suspend fun update(book: BookEntity)

    @Query("UPDATE books SET cover_path = :coverPath WHERE id = :bookId")
    suspend fun updateCoverPath(bookId: Long, coverPath: String)

    @Query("UPDATE books SET drive_file_id = :driveFileId WHERE id = :bookId")
    suspend fun updateDriveFileId(bookId: Long, driveFileId: String)

    @Query("UPDATE books SET po_file_id = :poFileId, po_split_idx = :poSplitIdx WHERE id = :bookId")
    suspend fun updatePoMeta(bookId: Long, poFileId: String, poSplitIdx: Int)

    @Query("UPDATE books SET po_file_id = '', po_split_idx = 0, sync_timestamp_ms = 0 WHERE id = :bookId")
    suspend fun clearSyncPoState(bookId: Long)

    @Query(
        """
        UPDATE books
        SET tags_ru_json = :tagsRuJson,
            description_ru = CASE WHEN :descriptionRu != '' THEN :descriptionRu ELSE description_ru END
        WHERE id = :bookId
        """
    )
    suspend fun updateCatalogMetadata(bookId: Long, tagsRuJson: String, descriptionRu: String)

    @Query(
        """
        UPDATE books
        SET chapter_idx = :chapterIdx,
            char_offset = :charOffset,
            text_anchor_json = :textAnchorJson,
            progress_percent = :progressPercent,
            sync_timestamp_ms = :syncTimestampMs,
            last_opened_at = :lastOpenedAt
        WHERE id = :bookId
        """
    )
    suspend fun updateProgress(
        bookId: Long,
        chapterIdx: Int,
        charOffset: Int,
        textAnchorJson: String,
        progressPercent: Double,
        syncTimestampMs: Long,
        lastOpenedAt: Long,
    )

    @Query(
        """
        UPDATE books
        SET chapter_idx = :chapterIdx,
            char_offset = :charOffset,
            text_anchor_json = :textAnchorJson,
            progress_percent = :progressPercent,
            sync_timestamp_ms = :syncTimestampMs,
            po_file_id = CASE WHEN :poFileId != '' THEN :poFileId ELSE po_file_id END,
            po_split_idx = :poSplitIdx,
            last_opened_at = :lastOpenedAt
        WHERE id = :bookId
        """
    )
    suspend fun applySyncedProgress(
        bookId: Long,
        chapterIdx: Int,
        charOffset: Int,
        textAnchorJson: String,
        progressPercent: Double,
        syncTimestampMs: Long,
        poFileId: String,
        poSplitIdx: Int,
        lastOpenedAt: Long,
    )

    @Query("DELETE FROM books WHERE id = :id")
    suspend fun deleteById(id: Long)
}

@Dao
interface ReadingHistoryDao {
    @Query("SELECT * FROM reading_history WHERE book_id = :bookId ORDER BY recorded_at DESC, id DESC")
    suspend fun getForBook(bookId: Long): List<ReadingHistoryEntity>

    @Insert
    suspend fun insert(entry: ReadingHistoryEntity): Long

    @Query(
        """
        DELETE FROM reading_history
        WHERE book_id = :bookId
          AND id NOT IN (
            SELECT id FROM reading_history
            WHERE book_id = :bookId
            ORDER BY recorded_at DESC, id DESC
            LIMIT :keepLimit
          )
        """
    )
    suspend fun trimToLimit(bookId: Long, keepLimit: Int = 10)

    @Query("UPDATE reading_history SET book_id = :toBookId WHERE book_id = :fromBookId")
    suspend fun reassignBook(fromBookId: Long, toBookId: Long)
}

@Dao
interface BookmarkDao {
    @Query("SELECT * FROM bookmarks WHERE book_id = :bookId ORDER BY created_at DESC, id DESC")
    fun observeForBook(bookId: Long): Flow<List<BookmarkEntity>>

    @Query("SELECT * FROM bookmarks WHERE book_id = :bookId ORDER BY created_at DESC, id DESC")
    suspend fun getForBook(bookId: Long): List<BookmarkEntity>

    @Query("SELECT * FROM bookmarks ORDER BY updated_at DESC, id DESC")
    fun observeAll(): Flow<List<BookmarkEntity>>

    @Query("SELECT * FROM bookmarks ORDER BY updated_at DESC, id DESC")
    suspend fun getAll(): List<BookmarkEntity>

    @Query("SELECT * FROM bookmarks WHERE id = :bookmarkId LIMIT 1")
    suspend fun getById(bookmarkId: Long): BookmarkEntity?

    @Query("SELECT * FROM bookmarks WHERE sync_id = :syncId LIMIT 1")
    suspend fun findBySyncId(syncId: String): BookmarkEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insert(bookmark: BookmarkEntity): Long

    @Update
    suspend fun update(bookmark: BookmarkEntity)

    @Query("DELETE FROM bookmarks WHERE id = :bookmarkId")
    suspend fun deleteById(bookmarkId: Long)

    @Query("DELETE FROM bookmarks WHERE sync_id = :syncId")
    suspend fun deleteBySyncId(syncId: String)

    @Query("UPDATE bookmarks SET book_id = :toBookId WHERE book_id = :fromBookId")
    suspend fun reassignBook(fromBookId: Long, toBookId: Long)
}

@Dao
interface SettingsDao {
    @Query("SELECT value FROM settings WHERE key = :key LIMIT 1")
    suspend fun getValue(key: String): String?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun putSetting(setting: SettingEntity)

    @Query("SELECT * FROM presets ORDER BY slot ASC")
    fun observePresets(): Flow<List<PresetEntity>>

    @Query("SELECT * FROM presets ORDER BY slot ASC")
    suspend fun getPresets(): List<PresetEntity>

    @Query("SELECT COUNT(*) FROM presets")
    suspend fun getPresetCount(): Int

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertPreset(preset: PresetEntity): Long

    @Query("DELETE FROM presets WHERE slot = :slot")
    suspend fun deletePresetBySlot(slot: Int)
}

@Dao
interface SyncDao {
    @Query("SELECT * FROM sync_queue WHERE action = :action AND book_id = :bookId LIMIT 1")
    suspend fun findQueueItem(action: String, bookId: Long): SyncQueueEntity?

    @Update
    suspend fun updateQueueItem(item: SyncQueueEntity)

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertQueueItem(item: SyncQueueEntity): Long

    @Query("SELECT * FROM sync_queue ORDER BY created_at ASC, id ASC")
    suspend fun getPendingQueue(): List<SyncQueueEntity>

    @Query("SELECT * FROM sync_queue ORDER BY created_at ASC, id ASC")
    fun observePendingQueue(): Flow<List<SyncQueueEntity>>

    @Query("UPDATE sync_queue SET attempts = attempts + 1, last_error = :lastError, updated_at = :updatedAt WHERE id = :id")
    suspend fun markQueueFailure(id: Long, lastError: String, updatedAt: Long)

    @Query("DELETE FROM sync_queue WHERE id = :id")
    suspend fun deleteQueueItem(id: Long)

    @Query("SELECT * FROM sync_queue WHERE book_id = :bookId")
    suspend fun getQueueForBook(bookId: Long): List<SyncQueueEntity>

    @Query("UPDATE sync_queue SET book_id = :toBookId WHERE id = :id")
    suspend fun reassignQueueItemBook(id: Long, toBookId: Long)

    @Insert
    suspend fun insertEvent(event: SyncEventEntity): Long

    @Query(
        """
        DELETE FROM sync_events
        WHERE id NOT IN (
            SELECT id FROM sync_events
            ORDER BY created_at DESC, id DESC
            LIMIT :keepLimit
        )
        """
    )
    suspend fun trimEvents(keepLimit: Int = 50)

    @Query("SELECT * FROM sync_events ORDER BY created_at DESC, id DESC LIMIT :limit")
    fun observeRecentEvents(limit: Int = 20): Flow<List<SyncEventEntity>>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertRemoteBooks(items: List<RemoteBookEntity>)

    @Query("DELETE FROM remote_books")
    suspend fun clearRemoteBooks()

    @Query("DELETE FROM remote_books WHERE drive_file_id = :driveFileId")
    suspend fun deleteRemoteBook(driveFileId: String)

    @Query(
        """
        SELECT * FROM remote_books
        ORDER BY CASE WHEN po_timestamp_ms > 0 THEN 0 ELSE 1 END, po_timestamp_ms DESC, LOWER(name) ASC
        """
    )
    fun observeRemoteBooks(): Flow<List<RemoteBookEntity>>

    @Query(
        """
        SELECT * FROM remote_books
        ORDER BY CASE WHEN po_timestamp_ms > 0 THEN 0 ELSE 1 END, po_timestamp_ms DESC, LOWER(name) ASC
        """
    )
    suspend fun getRemoteBooks(): List<RemoteBookEntity>
}

@Dao
interface QuoteDao {
    @Query("SELECT * FROM quotes WHERE deleted_at = 0 AND book_id = :bookId ORDER BY updated_at DESC, id DESC")
    fun observeQuotesForBook(bookId: Long): Flow<List<QuoteEntity>>

    @Query(
        """
        SELECT * FROM quotes
        WHERE deleted_at = 0
          AND (book_id = :bookId OR (:fileMd5 != '' AND LOWER(book_file_md5) = LOWER(:fileMd5)))
        ORDER BY updated_at DESC, id DESC
        """
    )
    fun observeQuotesForBookOrMd5(bookId: Long, fileMd5: String): Flow<List<QuoteEntity>>

    @Query("SELECT * FROM quotes WHERE deleted_at = 0 AND book_id = :bookId ORDER BY updated_at DESC, id DESC")
    suspend fun getQuotesForBook(bookId: Long): List<QuoteEntity>

    @Query("SELECT * FROM quotes WHERE deleted_at = 0 ORDER BY updated_at DESC, id DESC")
    suspend fun getAllActiveQuotes(): List<QuoteEntity>

    @Query("SELECT * FROM quotes WHERE deleted_at = 0 ORDER BY updated_at DESC, id DESC")
    fun observeAllActiveQuotes(): Flow<List<QuoteEntity>>

    @Query("SELECT COUNT(*) FROM quotes")
    suspend fun getTotalQuotesCount(): Int

    @Query("SELECT * FROM quotes WHERE id = :id LIMIT 1")
    suspend fun getQuoteById(id: Long): QuoteEntity?

    @Query("SELECT * FROM quotes WHERE uuid = :uuid LIMIT 1")
    suspend fun getQuoteByUuid(uuid: String): QuoteEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insertQuote(quote: QuoteEntity): Long

    @Update
    suspend fun updateQuote(quote: QuoteEntity)

    @Query("UPDATE quotes SET deleted_at = :deletedAt, updated_at = :deletedAt, sync_status = 'deleted' WHERE id = :id")
    suspend fun softDeleteQuote(id: Long, deletedAt: Long)

    @Query("SELECT * FROM quote_tags WHERE deleted_at = 0 ORDER BY normalized_name ASC")
    fun observeAllActiveTags(): Flow<List<QuoteTagEntity>>

    @Query("SELECT * FROM quote_tags WHERE deleted_at = 0 ORDER BY normalized_name ASC")
    suspend fun getAllActiveTags(): List<QuoteTagEntity>

    @Query(
        """
        SELECT l.tag_id AS tagId, COUNT(*) AS quoteCount
        FROM quote_tag_links l
        INNER JOIN quotes q ON q.id = l.quote_id
        WHERE q.deleted_at = 0
        GROUP BY l.tag_id
        """
    )
    fun observeTagQuoteCounts(): Flow<List<TagQuoteCountRow>>

    @Query("SELECT * FROM quote_tags WHERE normalized_name = :normalizedName LIMIT 1")
    suspend fun findTagByNormalizedName(normalizedName: String): QuoteTagEntity?

    @Query("SELECT * FROM quote_tags WHERE uuid = :uuid LIMIT 1")
    suspend fun getTagByUuid(uuid: String): QuoteTagEntity?

    @Query("SELECT * FROM quote_tags WHERE id = :id LIMIT 1")
    suspend fun getTagById(id: Long): QuoteTagEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insertTag(tag: QuoteTagEntity): Long

    @Update
    suspend fun updateTag(tag: QuoteTagEntity)

    @Query("UPDATE quote_tags SET deleted_at = :deletedAt, updated_at = :deletedAt, sync_status = 'deleted' WHERE id = :id")
    suspend fun softDeleteTag(id: Long, deletedAt: Long)

    @Query(
        """
        SELECT t.* FROM quote_tags t
        INNER JOIN quote_tag_links l ON l.tag_id = t.id
        WHERE l.quote_id = :quoteId AND t.deleted_at = 0
        ORDER BY t.normalized_name ASC
        """
    )
    suspend fun getTagsForQuote(quoteId: Long): List<QuoteTagEntity>

    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insertTagLink(link: QuoteTagLinkEntity)

    @Query("DELETE FROM quote_tag_links WHERE quote_id = :quoteId")
    suspend fun deleteLinksForQuote(quoteId: Long)

    @Query("SELECT * FROM quote_sync_queue WHERE entity_type = :entityType AND entity_uuid = :entityUuid LIMIT 1")
    suspend fun findQueueItem(entityType: String, entityUuid: String): QuoteSyncQueueEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertQueueItem(item: QuoteSyncQueueEntity): Long

    @Query("SELECT * FROM quote_sync_queue ORDER BY created_at ASC, id ASC")
    suspend fun getPendingQueue(): List<QuoteSyncQueueEntity>

    @Query("DELETE FROM quote_sync_queue WHERE id = :id")
    suspend fun deleteQueueItem(id: Long)

    @Query("DELETE FROM quote_sync_queue WHERE id = :id AND updated_at <= :maxUpdatedAt")
    suspend fun deleteQueueItemIfNotUpdated(id: Long, maxUpdatedAt: Long)

    @Query("DELETE FROM quote_sync_queue WHERE entity_type = :entityType AND entity_uuid = :entityUuid AND updated_at <= :maxUpdatedAt")
    suspend fun deleteQueueByEntityIfNotNewer(entityType: String, entityUuid: String, maxUpdatedAt: Long)

    @Query("UPDATE quote_sync_queue SET attempts = attempts + 1, last_error = :lastError WHERE id = :id")
    suspend fun markQueueFailure(id: Long, lastError: String)

    @Query("SELECT * FROM quotes WHERE book_id IS NULL OR book_id NOT IN (SELECT id FROM books)")
    suspend fun getOrphanQuotes(): List<QuoteEntity>

    @Query("UPDATE quotes SET book_id = :bookId WHERE id = :quoteId")
    suspend fun linkQuoteToBook(quoteId: Long, bookId: Long)

    @Query(
        """
        UPDATE quotes
        SET book_id = :bookId,
            book_file_md5 = CASE WHEN book_file_md5 = '' THEN :bookFileMd5 ELSE book_file_md5 END,
            book_filename = CASE WHEN book_filename = '' THEN :bookFilename ELSE book_filename END,
            book_title = CASE WHEN book_title = '' THEN :bookTitle ELSE book_title END,
            book_author = CASE WHEN book_author = '' THEN :bookAuthor ELSE book_author END
        WHERE id = :quoteId
        """
    )
    suspend fun linkQuoteToBookWithMeta(
        quoteId: Long,
        bookId: Long,
        bookFileMd5: String,
        bookFilename: String,
        bookTitle: String,
        bookAuthor: String,
    )

    @Query("UPDATE quotes SET book_id = :toBookId WHERE book_id = :fromBookId")
    suspend fun reassignQuotesBook(fromBookId: Long, toBookId: Long)

    @Query("UPDATE quote_tags SET anchor_book_id = :toBookId WHERE anchor_book_id = :fromBookId")
    suspend fun reassignTagAnchorsBook(fromBookId: Long, toBookId: Long)

    @Query("DELETE FROM quotes WHERE id = :id")
    suspend fun deleteQuoteHard(id: Long)

    @Query("UPDATE quotes SET sync_status = :syncStatus WHERE uuid = :uuid AND updated_at <= :maxUpdatedAt AND deleted_at = 0")
    suspend fun updateQuoteSyncStatusIfNotNewer(uuid: String, syncStatus: String, maxUpdatedAt: Long)

    @Query("SELECT * FROM quote_tags WHERE is_anchor = 1 AND (anchor_book_id IS NULL OR anchor_book_id NOT IN (SELECT id FROM books)) AND anchor_book_md5 != ''")
    suspend fun getOrphanAnchorTags(): List<QuoteTagEntity>

    @Query("UPDATE quote_tags SET anchor_book_id = :bookId WHERE id = :tagId")
    suspend fun linkTagToBook(tagId: Long, bookId: Long)

    @Query("UPDATE quote_tags SET sync_status = :syncStatus WHERE uuid = :uuid AND updated_at <= :maxUpdatedAt AND deleted_at = 0")
    suspend fun updateTagSyncStatusIfNotNewer(uuid: String, syncStatus: String, maxUpdatedAt: Long)
}

data class TagQuoteCountRow(
    val tagId: Long,
    val quoteCount: Int,
)

data class VocabExposurePairRow(
    val lemma: String,
    val entryId: String,
)

@Dao
interface LanguageDao {
    @Query("SELECT * FROM book_layers WHERE id = :id LIMIT 1")
    suspend fun getBookLayerById(id: Long): BookLayerEntity?

    @Query("SELECT * FROM book_layers WHERE book_id = :bookId ORDER BY updated_at DESC, id DESC LIMIT 1")
    suspend fun getBookLayerByBookId(bookId: Long): BookLayerEntity?

    @Query("SELECT * FROM book_layers WHERE LOWER(file_hash) = LOWER(:fileHash) AND file_hash != '' ORDER BY updated_at DESC, id DESC LIMIT 1")
    suspend fun getBookLayerByFileHash(fileHash: String): BookLayerEntity?

    @Query("SELECT * FROM book_layers WHERE layer_id = :layerId AND layer_id != '' ORDER BY updated_at DESC, id DESC LIMIT 1")
    suspend fun getBookLayerByLayerId(layerId: String): BookLayerEntity?

    @Query("SELECT * FROM book_layers WHERE status = :status ORDER BY updated_at ASC, id ASC")
    suspend fun getBookLayersByStatus(status: String): List<BookLayerEntity>

    @Query("SELECT * FROM book_layers ORDER BY updated_at DESC, id DESC")
    suspend fun getAllBookLayers(): List<BookLayerEntity>

    @Query("SELECT * FROM book_layers ORDER BY updated_at DESC, id DESC")
    fun observeAllBookLayers(): Flow<List<BookLayerEntity>>

    @Query("SELECT * FROM book_layers WHERE book_id IS NULL")
    suspend fun getOrphanBookLayers(): List<BookLayerEntity>

    @Insert
    suspend fun insertBookLayer(layer: BookLayerEntity): Long

    @Update
    suspend fun updateBookLayer(layer: BookLayerEntity)

    @Query("UPDATE book_layers SET status = :status, error_message = :errorMessage, updated_at = :updatedAt WHERE id = :id")
    suspend fun updateBookLayerStatus(id: Long, status: String, errorMessage: String, updatedAt: Long)

    @Query("UPDATE book_layers SET book_id = :bookId, updated_at = :updatedAt WHERE id = :layerRowId")
    suspend fun linkBookLayerToBook(layerRowId: Long, bookId: Long, updatedAt: Long)

    @Query("UPDATE book_layers SET book_id = :toBookId WHERE book_id = :fromBookId")
    suspend fun reassignBookLayersBook(fromBookId: Long, toBookId: Long)

    @Query("SELECT id FROM books WHERE file_hash != '' AND LOWER(file_hash) = LOWER(:fileHash) LIMIT 1")
    suspend fun findBookIdByFileHash(fileHash: String): Long?

    @Query("SELECT id FROM books WHERE file_md5 != '' AND LOWER(file_md5) = LOWER(:fileMd5) LIMIT 1")
    suspend fun findBookIdByFileMd5(fileMd5: String): Long?

    @Query("SELECT id FROM books WHERE filename != '' AND LOWER(filename) = LOWER(:filename) LIMIT 1")
    suspend fun findBookIdByFilename(filename: String): Long?

    @Query("SELECT * FROM vocab_words WHERE lemma = :lemma LIMIT 1")
    suspend fun getVocabWord(lemma: String): VocabWordEntity?

    @Query("SELECT * FROM vocab_words ORDER BY lemma ASC")
    suspend fun getAllVocabWords(): List<VocabWordEntity>

    @Query("SELECT * FROM vocab_words ORDER BY lemma ASC")
    fun observeAllVocabWords(): Flow<List<VocabWordEntity>>

    @Query(
        """
        SELECT * FROM vocab_words
        WHERE status = 'silent'
          AND cycle_exposures < :maxCycleExposures
        ORDER BY check_pass_count ASC, quiet_mode ASC, cycle_exposures DESC, last_seen_at DESC, lemma ASC
        """
    )
    suspend fun getSilentWordsWithOpenCycle(maxCycleExposures: Int): List<VocabWordEntity>

    @Query(
        """
        SELECT DISTINCT lemma, entry_id AS entryId FROM vocab_events
        WHERE LOWER(book_file_hash) = LOWER(:bookFileHash)
          AND type = 'exposure'
        """
    )
    suspend fun getExposedPairsForBook(bookFileHash: String): List<VocabExposurePairRow>

    @Insert
    suspend fun insertVocabWord(word: VocabWordEntity): Long

    @Update
    suspend fun updateVocabWord(word: VocabWordEntity)

    @Query("SELECT * FROM vocab_events WHERE event_uuid = :eventUuid LIMIT 1")
    suspend fun getVocabEventByUuid(eventUuid: String): VocabEventEntity?

    @Query(
        """
        SELECT 1 FROM vocab_events
        WHERE LOWER(book_file_hash) = LOWER(:bookFileHash)
          AND entry_id = :entryId
          AND type = 'exposure'
          AND timestamp_ms > :minTs
          AND timestamp_ms < :maxTs
        LIMIT 1
        """
    )
    suspend fun hasRecentExposure(bookFileHash: String, entryId: String, minTs: Long, maxTs: Long): Int?

    @Query("SELECT * FROM vocab_events WHERE lemma = :lemma ORDER BY timestamp_ms ASC, event_uuid ASC")
    suspend fun getVocabEventsForLemma(lemma: String): List<VocabEventEntity>

    @Query("SELECT DISTINCT lemma FROM vocab_events ORDER BY lemma ASC")
    suspend fun getDistinctVocabLemmas(): List<String>

    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insertVocabEvent(event: VocabEventEntity): Long

    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insertVocabSyncQueueItem(item: VocabSyncQueueEntity): Long

    @Query("SELECT * FROM vocab_sync_queue ORDER BY created_at ASC, id ASC")
    suspend fun getPendingVocabSyncQueue(): List<VocabSyncQueueEntity>

    @Query("DELETE FROM vocab_sync_queue WHERE id = :id")
    suspend fun deleteVocabSyncQueueItem(id: Long)

    @Query("UPDATE vocab_sync_queue SET attempts = attempts + 1, last_error = :lastError, updated_at = :updatedAt WHERE id = :id")
    suspend fun markVocabSyncQueueItemFailed(id: Long, lastError: String, updatedAt: Long)
}

@Dao
interface RemoteStateDao {
    @Query("SELECT * FROM remote_state WHERE transport_id = :transportId AND path = :path LIMIT 1")
    suspend fun get(transportId: String, path: String): RemoteStateEntity?

    @Query("SELECT * FROM remote_state WHERE transport_id = :transportId AND provider_id = :providerId LIMIT 1")
    suspend fun getByProviderId(transportId: String, providerId: String): RemoteStateEntity?

    @Query("SELECT * FROM remote_state WHERE transport_id = :transportId ORDER BY path ASC")
    suspend fun listByTransport(transportId: String): List<RemoteStateEntity>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsert(entity: RemoteStateEntity)

    @Query("DELETE FROM remote_state WHERE transport_id = :transportId AND path = :path")
    suspend fun delete(transportId: String, path: String)

    @Query("DELETE FROM remote_state WHERE transport_id = :transportId")
    suspend fun deleteByTransport(transportId: String)
}

@Dao
interface WordLookupCacheDao {
    @Query("SELECT * FROM word_lookup_cache WHERE query_norm = :queryNorm LIMIT 1")
    suspend fun getByQueryNorm(queryNorm: String): WordLookupCacheEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsert(entry: WordLookupCacheEntity)

    @Query("DELETE FROM word_lookup_cache WHERE query_norm = :queryNorm")
    suspend fun deleteByQueryNorm(queryNorm: String)

    @Query("DELETE FROM word_lookup_cache")
    suspend fun clearAll()
}
