package com.myreader.app.data.db

import androidx.room.ColumnInfo
import androidx.room.Entity
import androidx.room.ForeignKey
import androidx.room.Index
import androidx.room.PrimaryKey

@Entity(
    tableName = "books",
    indices = [
        Index(value = ["filename"]),
        Index(value = ["drive_file_id"]),
        Index(value = ["file_hash"]),
        Index(value = ["file_md5"]),
        Index(value = ["last_opened_at"]),
    ],
)
data class BookEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    val title: String,
    val author: String = "",
    val series: String = "",
    @ColumnInfo(name = "series_index") val seriesIndex: Int = 0,
    val format: String,
    @ColumnInfo(name = "file_path") val filePath: String,
    @ColumnInfo(name = "file_hash") val fileHash: String = "",
    @ColumnInfo(name = "file_md5") val fileMd5: String = "",
    @ColumnInfo(name = "cover_path") val coverPath: String = "",
    @ColumnInfo(name = "drive_file_id") val driveFileId: String = "", // deprecated: migrated to remote_state (ADR-011)
    @ColumnInfo(name = "po_file_id") val poFileId: String = "", // deprecated: migrated to remote_state (ADR-011)
    @ColumnInfo(name = "po_split_idx") val poSplitIdx: Int = 0,
    val filename: String,
    @ColumnInfo(name = "sync_timestamp_ms") val syncTimestampMs: Long = 0L,
    @ColumnInfo(name = "chapter_idx") val chapterIdx: Int = 0,
    @ColumnInfo(name = "char_offset") val charOffset: Int = 0,
    @ColumnInfo(name = "text_anchor_json") val textAnchorJson: String = "",
    @ColumnInfo(name = "progress_percent") val progressPercent: Double = 0.0,
    @ColumnInfo(name = "added_at") val addedAt: Long,
    @ColumnInfo(name = "last_opened_at") val lastOpenedAt: Long = 0L,
    @ColumnInfo(name = "description_ru") val descriptionRu: String = "",
    @ColumnInfo(name = "tags_ru_json") val tagsRuJson: String = "[]",
)

@Entity(
    tableName = "reading_history",
    foreignKeys = [
        ForeignKey(
            entity = BookEntity::class,
            parentColumns = ["id"],
            childColumns = ["book_id"],
            onDelete = ForeignKey.CASCADE,
        ),
    ],
    indices = [
        Index(value = ["book_id", "recorded_at", "id"]),
    ],
)
data class ReadingHistoryEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "book_id") val bookId: Long,
    @ColumnInfo(name = "chapter_idx") val chapterIdx: Int = 0,
    @ColumnInfo(name = "char_offset") val charOffset: Int = 0,
    @ColumnInfo(name = "text_anchor_json") val textAnchorJson: String = "",
    @ColumnInfo(name = "progress_percent") val progressPercent: Double = 0.0,
    val source: String = "local",
    @ColumnInfo(name = "recorded_at") val recordedAt: Long,
)

@Entity(
    tableName = "bookmarks",
    foreignKeys = [
        ForeignKey(
            entity = BookEntity::class,
            parentColumns = ["id"],
            childColumns = ["book_id"],
            onDelete = ForeignKey.CASCADE,
        ),
    ],
    indices = [
        Index(value = ["book_id", "created_at", "id"]),
        Index(value = ["sync_id"], unique = true),
    ],
)
data class BookmarkEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "sync_id") val syncId: String,
    @ColumnInfo(name = "book_id") val bookId: Long,
    @ColumnInfo(name = "chapter_idx") val chapterIdx: Int = 0,
    @ColumnInfo(name = "char_offset") val charOffset: Int = 0,
    @ColumnInfo(name = "text_anchor_json") val textAnchorJson: String = "",
    val excerpt: String = "",
    val note: String = "",
    @ColumnInfo(name = "progress_percent") val progressPercent: Double = 0.0,
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "presets",
    indices = [Index(value = ["slot"], unique = true)],
)
data class PresetEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    val slot: Int,
    val name: String,
    @ColumnInfo(name = "settings_json") val settingsJson: String,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(tableName = "settings")
data class SettingEntity(
    @PrimaryKey val key: String,
    val value: String,
)

@Entity(
    tableName = "sync_queue",
    foreignKeys = [
        ForeignKey(
            entity = BookEntity::class,
            parentColumns = ["id"],
            childColumns = ["book_id"],
            onDelete = ForeignKey.CASCADE,
        ),
    ],
    indices = [
        Index(value = ["action", "book_id"], unique = true),
        Index(value = ["book_id"]),
    ],
)
data class SyncQueueEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    val action: String,
    @ColumnInfo(name = "book_id") val bookId: Long,
    @ColumnInfo(name = "payload_json") val payloadJson: String = "",
    val attempts: Int = 0,
    @ColumnInfo(name = "last_error") val lastError: String = "",
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "sync_events",
    indices = [Index(value = ["created_at", "id"])],
)
data class SyncEventEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    val level: String = "info",
    val kind: String = "sync",
    @ColumnInfo(name = "book_title") val bookTitle: String = "",
    val message: String,
    @ColumnInfo(name = "created_at") val createdAt: Long,
)

@Entity(tableName = "remote_books")
data class RemoteBookEntity(
    @PrimaryKey @ColumnInfo(name = "drive_file_id") val driveFileId: String, // deprecated: migrated to remote_state (ADR-011)
    val name: String,
    val size: Long = 0L,
    @ColumnInfo(name = "md5_checksum") val md5Checksum: String = "",
    @ColumnInfo(name = "modified_ms") val modifiedMs: Long = 0L,
    @ColumnInfo(name = "po_file_id") val poFileId: String = "", // deprecated: migrated to remote_state (ADR-011)
    @ColumnInfo(name = "po_timestamp_ms") val poTimestampMs: Long = 0L,
    @ColumnInfo(name = "po_percent") val poPercent: Double = 0.0,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "quotes",
    foreignKeys = [
        ForeignKey(
            entity = BookEntity::class,
            parentColumns = ["id"],
            childColumns = ["book_id"],
            onDelete = ForeignKey.SET_NULL,
        ),
    ],
    indices = [
        Index(name = "idx_quotes_uuid", value = ["uuid"], unique = true),
        Index(name = "idx_quotes_book_id", value = ["book_id"]),
        Index(name = "idx_quotes_status_updated", value = ["status", "updated_at", "id"]),
        Index(name = "idx_quotes_sync_status", value = ["sync_status"]),
        Index(name = "idx_quotes_book_md5", value = ["book_file_md5"]),
    ],
)
data class QuoteEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    val uuid: String,
    @ColumnInfo(name = "book_id") val bookId: Long? = null,
    @ColumnInfo(name = "book_file_md5") val bookFileMd5: String = "",
    @ColumnInfo(name = "book_filename") val bookFilename: String = "",
    @ColumnInfo(name = "book_title") val bookTitle: String = "",
    @ColumnInfo(name = "book_author") val bookAuthor: String = "",
    val kind: String = "quote",
    val role: String = "",
    val text: String,
    @ColumnInfo(name = "context_before") val contextBefore: String = "",
    @ColumnInfo(name = "context_after") val contextAfter: String = "",
    val comment: String = "",
    @ColumnInfo(name = "chapter_idx") val chapterIdx: Int = 0,
    @ColumnInfo(name = "char_offset") val charOffset: Int = 0,
    @ColumnInfo(name = "text_anchor_json") val textAnchorJson: String = "",
    @ColumnInfo(name = "progress_percent") val progressPercent: Double = 0.0,
    val status: String = "inbox",
    @ColumnInfo(name = "sync_status") val syncStatus: String = "pending",
    @ColumnInfo(name = "device_id") val deviceId: String = "",
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
    @ColumnInfo(name = "deleted_at") val deletedAt: Long = 0L,
)

@Entity(
    tableName = "quote_tags",
    foreignKeys = [
        ForeignKey(
            entity = BookEntity::class,
            parentColumns = ["id"],
            childColumns = ["anchor_book_id"],
            onDelete = ForeignKey.SET_NULL,
        ),
    ],
    indices = [
        Index(name = "idx_quote_tags_uuid", value = ["uuid"], unique = true),
        Index(name = "idx_quote_tags_normalized", value = ["normalized_name"], unique = true),
        Index(name = "idx_quote_tags_anchor_book", value = ["anchor_book_id"]),
        Index(name = "idx_quote_tags_sync_status", value = ["sync_status"]),
    ],
)
data class QuoteTagEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    val uuid: String,
    val name: String,
    @ColumnInfo(name = "normalized_name") val normalizedName: String,
    @ColumnInfo(name = "is_anchor") val isAnchor: Int = 0,
    @ColumnInfo(name = "anchor_book_id") val anchorBookId: Long? = null,
    @ColumnInfo(name = "anchor_book_md5") val anchorBookMd5: String = "",
    @ColumnInfo(name = "anchor_chapter_idx") val anchorChapterIdx: Int = 0,
    @ColumnInfo(name = "anchor_char_offset") val anchorCharOffset: Int = 0,
    @ColumnInfo(name = "anchor_text_anchor_json") val anchorTextAnchorJson: String = "",
    @ColumnInfo(name = "anchor_excerpt") val anchorExcerpt: String = "",
    @ColumnInfo(name = "sync_status") val syncStatus: String = "pending",
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
    @ColumnInfo(name = "deleted_at") val deletedAt: Long = 0L,
)

@Entity(
    tableName = "quote_tag_links",
    primaryKeys = ["quote_id", "tag_id"],
    foreignKeys = [
        ForeignKey(
            entity = QuoteEntity::class,
            parentColumns = ["id"],
            childColumns = ["quote_id"],
            onDelete = ForeignKey.CASCADE,
        ),
        ForeignKey(
            entity = QuoteTagEntity::class,
            parentColumns = ["id"],
            childColumns = ["tag_id"],
            onDelete = ForeignKey.CASCADE,
        ),
    ],
    indices = [
        Index(name = "idx_quote_tag_links_tag", value = ["tag_id", "quote_id"]),
    ],
)
data class QuoteTagLinkEntity(
    @ColumnInfo(name = "quote_id") val quoteId: Long,
    @ColumnInfo(name = "tag_id") val tagId: Long,
    @ColumnInfo(name = "created_at") val createdAt: Long,
)

@Entity(
    tableName = "quote_sync_queue",
    indices = [
        Index(name = "idx_quote_sync_queue_entity", value = ["entity_type", "entity_uuid"], unique = true),
    ],
)
data class QuoteSyncQueueEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "entity_type") val entityType: String,
    @ColumnInfo(name = "entity_uuid") val entityUuid: String,
    val action: String,
    @ColumnInfo(name = "payload_json") val payloadJson: String = "",
    val attempts: Int = 0,
    @ColumnInfo(name = "last_error") val lastError: String = "",
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "book_layers",
    foreignKeys = [
        ForeignKey(
            entity = BookEntity::class,
            parentColumns = ["id"],
            childColumns = ["book_id"],
            onDelete = ForeignKey.SET_NULL,
        ),
    ],
    indices = [
        Index(name = "idx_book_layers_book_id", value = ["book_id"]),
        Index(name = "idx_book_layers_file_hash", value = ["file_hash"]),
        Index(name = "idx_book_layers_file_md5", value = ["file_md5"]),
        Index(name = "idx_book_layers_filename", value = ["filename"]),
        Index(name = "idx_book_layers_status", value = ["status"]),
    ],
)
data class BookLayerEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "book_id") val bookId: Long? = null,
    @ColumnInfo(name = "layer_id") val layerId: String = "",
    @ColumnInfo(name = "schema_version") val schemaVersion: Int = 1,
    val status: String = "queued",
    @ColumnInfo(name = "file_hash") val fileHash: String = "",
    @ColumnInfo(name = "file_md5") val fileMd5: String = "",
    val filename: String = "",
    val format: String = "",
    @ColumnInfo(name = "local_path") val localPath: String = "",
    @ColumnInfo(name = "drive_file_id") val driveFileId: String = "", // deprecated: migrated to remote_state (ADR-011)
    @ColumnInfo(name = "generator_engine") val generatorEngine: String = "",
    @ColumnInfo(name = "generator_model") val generatorModel: String = "",
    @ColumnInfo(name = "entries_count") val entriesCount: Int = 0,
    @ColumnInfo(name = "error_message") val errorMessage: String = "",
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "vocab_words",
    indices = [
        Index(name = "idx_vocab_words_entity_uuid", value = ["entity_uuid"], unique = true),
        Index(name = "idx_vocab_words_lemma", value = ["lemma"], unique = true),
        Index(name = "idx_vocab_words_status_quiet", value = ["status", "quiet_mode"]),
    ],
)
data class VocabWordEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "entity_uuid") val entityUuid: String,
    val lemma: String,
    @ColumnInfo(name = "display_text") val displayText: String = "",
    val status: String = "untested",
    @ColumnInfo(name = "quiet_mode") val quietMode: Int = 0,
    @ColumnInfo(name = "exposure_count") val exposureCount: Int = 0,
    @ColumnInfo(name = "cycle_exposures") val cycleExposures: Int = 0,
    @ColumnInfo(name = "streak_without_hint") val streakWithoutHint: Int = 0,
    @ColumnInfo(name = "hint_count") val hintCount: Int = 0,
    @ColumnInfo(name = "check_pass_count") val checkPassCount: Int = 0,
    @ColumnInfo(name = "check_fail_count") val checkFailCount: Int = 0,
    @ColumnInfo(name = "check_skip_count") val checkSkipCount: Int = 0,
    @ColumnInfo(name = "last_seen_at") val lastSeenAt: Long = 0L,
    @ColumnInfo(name = "last_event_at") val lastEventAt: Long = 0L,
    @ColumnInfo(name = "last_event_uuid") val lastEventUuid: String = "",
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "vocab_events",
    indices = [
        Index(name = "idx_vocab_events_uuid", value = ["event_uuid"], unique = true),
        Index(name = "idx_vocab_events_book_entry_ts", value = ["book_file_hash", "entry_id", "timestamp_ms"]),
        Index(name = "idx_vocab_events_lemma_ts", value = ["lemma", "timestamp_ms", "event_uuid"]),
        Index(name = "idx_vocab_events_entity_uuid", value = ["entity_uuid"]),
    ],
)
data class VocabEventEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "event_uuid") val eventUuid: String,
    @ColumnInfo(name = "entity_uuid") val entityUuid: String,
    val lemma: String,
    @ColumnInfo(name = "book_file_hash") val bookFileHash: String = "",
    @ColumnInfo(name = "book_file_md5") val bookFileMd5: String = "",
    @ColumnInfo(name = "entry_id") val entryId: String = "",
    val type: String,
    @ColumnInfo(name = "timestamp_ms") val timestampMs: Long,
    @ColumnInfo(name = "device_id") val deviceId: String = "",
    @ColumnInfo(name = "created_at") val createdAt: Long,
)

@Entity(
    tableName = "vocab_sync_queue",
    indices = [
        Index(name = "idx_vocab_sync_queue_event_uuid", value = ["event_uuid"], unique = true),
    ],
)
data class VocabSyncQueueEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0L,
    @ColumnInfo(name = "event_uuid") val eventUuid: String,
    @ColumnInfo(name = "payload_json") val payloadJson: String = "",
    val attempts: Int = 0,
    @ColumnInfo(name = "last_error") val lastError: String = "",
    @ColumnInfo(name = "created_at") val createdAt: Long,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
)

@Entity(
    tableName = "remote_state",
    primaryKeys = ["transport_id", "path"],
    indices = [
        Index(name = "idx_remote_state_transport_provider", value = ["transport_id", "provider_id"]),
    ],
)
data class RemoteStateEntity(
    @ColumnInfo(name = "transport_id") val transportId: String,
    val path: String,
    @ColumnInfo(defaultValue = "''") val etag: String = "",
    @ColumnInfo(defaultValue = "''") val md5: String = "",
    @ColumnInfo(defaultValue = "''") val sha256: String = "",
    @ColumnInfo(defaultValue = "0") val size: Long = 0L,
    @ColumnInfo(name = "mod_time", defaultValue = "0") val modTime: Long = 0L,
    @ColumnInfo(name = "provider_id", defaultValue = "''") val providerId: String = "",
    @ColumnInfo(name = "synced_at", defaultValue = "0") val syncedAt: Long = 0L,
)

@Entity(tableName = "word_lookup_cache")
data class WordLookupCacheEntity(
    @PrimaryKey
    @ColumnInfo(name = "query_norm")
    val queryNorm: String,
    @ColumnInfo(defaultValue = "''")
    val title: String = "",
    @ColumnInfo(defaultValue = "''")
    val description: String = "",
    @ColumnInfo(defaultValue = "''")
    val extract: String = "",
    @ColumnInfo(name = "page_type", defaultValue = "'standard'")
    val pageType: String = "standard",
    @ColumnInfo(defaultValue = "''")
    val url: String = "",
    @ColumnInfo(defaultValue = "'ru.wikipedia.org'")
    val source: String = "ru.wikipedia.org",
    @ColumnInfo(name = "cached_at", defaultValue = "''")
    val cachedAt: String = "",
)
