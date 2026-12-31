package com.myreader.app.data.db

import android.content.Context
import androidx.room.Database
import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.room.migration.Migration
import androidx.sqlite.db.SupportSQLiteDatabase

@Database(
    entities = [
        BookEntity::class,
        ReadingHistoryEntity::class,
        BookmarkEntity::class,
        PresetEntity::class,
        SettingEntity::class,
        SyncQueueEntity::class,
        SyncEventEntity::class,
        RemoteBookEntity::class,
        QuoteEntity::class,
        QuoteTagEntity::class,
        QuoteTagLinkEntity::class,
        QuoteSyncQueueEntity::class,
        BookLayerEntity::class,
        VocabWordEntity::class,
        VocabEventEntity::class,
        VocabSyncQueueEntity::class,
        RemoteStateEntity::class,
        WordLookupCacheEntity::class,
    ],
    version = 5,
    exportSchema = true,
)
abstract class MyReaderDatabase : RoomDatabase() {
    abstract fun bookDao(): BookDao
    abstract fun readingHistoryDao(): ReadingHistoryDao
    abstract fun bookmarkDao(): BookmarkDao
    abstract fun settingsDao(): SettingsDao
    abstract fun syncDao(): SyncDao
    abstract fun quoteDao(): QuoteDao
    abstract fun languageDao(): LanguageDao
    abstract fun remoteStateDao(): RemoteStateDao
    abstract fun wordLookupCacheDao(): WordLookupCacheDao

    companion object {
        const val DB_NAME = "library.db"

        val MIGRATION_1_2 = object : Migration(1, 2) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `quotes` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `uuid` TEXT NOT NULL,
                        `book_id` INTEGER,
                        `book_file_md5` TEXT NOT NULL,
                        `book_filename` TEXT NOT NULL,
                        `book_title` TEXT NOT NULL,
                        `book_author` TEXT NOT NULL,
                        `kind` TEXT NOT NULL,
                        `role` TEXT NOT NULL,
                        `text` TEXT NOT NULL,
                        `context_before` TEXT NOT NULL,
                        `context_after` TEXT NOT NULL,
                        `comment` TEXT NOT NULL,
                        `chapter_idx` INTEGER NOT NULL,
                        `char_offset` INTEGER NOT NULL,
                        `text_anchor_json` TEXT NOT NULL,
                        `progress_percent` REAL NOT NULL,
                        `status` TEXT NOT NULL,
                        `sync_status` TEXT NOT NULL,
                        `device_id` TEXT NOT NULL,
                        `created_at` INTEGER NOT NULL,
                        `updated_at` INTEGER NOT NULL,
                        `deleted_at` INTEGER NOT NULL,
                        FOREIGN KEY(`book_id`) REFERENCES `books`(`id`) ON UPDATE NO ACTION ON DELETE SET NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quotes_uuid` ON `quotes` (`uuid`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_book_id` ON `quotes` (`book_id`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_status_updated` ON `quotes` (`status`, `updated_at`, `id`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_sync_status` ON `quotes` (`sync_status`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_book_md5` ON `quotes` (`book_file_md5`)")

                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `quote_tags` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `uuid` TEXT NOT NULL,
                        `name` TEXT NOT NULL,
                        `normalized_name` TEXT NOT NULL,
                        `is_anchor` INTEGER NOT NULL,
                        `anchor_book_id` INTEGER,
                        `anchor_book_md5` TEXT NOT NULL,
                        `anchor_chapter_idx` INTEGER NOT NULL,
                        `anchor_char_offset` INTEGER NOT NULL,
                        `anchor_text_anchor_json` TEXT NOT NULL,
                        `anchor_excerpt` TEXT NOT NULL,
                        `sync_status` TEXT NOT NULL,
                        `created_at` INTEGER NOT NULL,
                        `updated_at` INTEGER NOT NULL,
                        `deleted_at` INTEGER NOT NULL,
                        FOREIGN KEY(`anchor_book_id`) REFERENCES `books`(`id`) ON UPDATE NO ACTION ON DELETE SET NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quote_tags_uuid` ON `quote_tags` (`uuid`)")
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quote_tags_normalized` ON `quote_tags` (`normalized_name`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quote_tags_anchor_book` ON `quote_tags` (`anchor_book_id`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quote_tags_sync_status` ON `quote_tags` (`sync_status`)")

                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `quote_tag_links` (
                        `quote_id` INTEGER NOT NULL,
                        `tag_id` INTEGER NOT NULL,
                        `created_at` INTEGER NOT NULL,
                        PRIMARY KEY(`quote_id`, `tag_id`),
                        FOREIGN KEY(`quote_id`) REFERENCES `quotes`(`id`) ON UPDATE NO ACTION ON DELETE CASCADE,
                        FOREIGN KEY(`tag_id`) REFERENCES `quote_tags`(`id`) ON UPDATE NO ACTION ON DELETE CASCADE
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_quote_tag_links_tag` ON `quote_tag_links` (`tag_id`, `quote_id`)")

                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `quote_sync_queue` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `entity_type` TEXT NOT NULL,
                        `entity_uuid` TEXT NOT NULL,
                        `action` TEXT NOT NULL,
                        `payload_json` TEXT NOT NULL,
                        `attempts` INTEGER NOT NULL,
                        `last_error` TEXT NOT NULL,
                        `created_at` INTEGER NOT NULL,
                        `updated_at` INTEGER NOT NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quote_sync_queue_entity` ON `quote_sync_queue` (`entity_type`, `entity_uuid`)")
            }
        }

        val MIGRATION_2_3 = object : Migration(2, 3) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `book_layers` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `book_id` INTEGER,
                        `layer_id` TEXT NOT NULL,
                        `schema_version` INTEGER NOT NULL,
                        `status` TEXT NOT NULL,
                        `file_hash` TEXT NOT NULL,
                        `file_md5` TEXT NOT NULL,
                        `filename` TEXT NOT NULL,
                        `format` TEXT NOT NULL,
                        `local_path` TEXT NOT NULL,
                        `drive_file_id` TEXT NOT NULL,
                        `generator_engine` TEXT NOT NULL,
                        `generator_model` TEXT NOT NULL,
                        `entries_count` INTEGER NOT NULL,
                        `error_message` TEXT NOT NULL,
                        `created_at` INTEGER NOT NULL,
                        `updated_at` INTEGER NOT NULL,
                        FOREIGN KEY(`book_id`) REFERENCES `books`(`id`) ON UPDATE NO ACTION ON DELETE SET NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_book_layers_book_id` ON `book_layers` (`book_id`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_book_layers_file_hash` ON `book_layers` (`file_hash`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_book_layers_file_md5` ON `book_layers` (`file_md5`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_book_layers_filename` ON `book_layers` (`filename`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_book_layers_status` ON `book_layers` (`status`)")

                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `vocab_words` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `entity_uuid` TEXT NOT NULL,
                        `lemma` TEXT NOT NULL,
                        `display_text` TEXT NOT NULL,
                        `status` TEXT NOT NULL,
                        `quiet_mode` INTEGER NOT NULL,
                        `exposure_count` INTEGER NOT NULL,
                        `cycle_exposures` INTEGER NOT NULL,
                        `streak_without_hint` INTEGER NOT NULL,
                        `hint_count` INTEGER NOT NULL,
                        `check_pass_count` INTEGER NOT NULL,
                        `check_fail_count` INTEGER NOT NULL,
                        `check_skip_count` INTEGER NOT NULL,
                        `last_seen_at` INTEGER NOT NULL,
                        `last_event_at` INTEGER NOT NULL,
                        `last_event_uuid` TEXT NOT NULL,
                        `updated_at` INTEGER NOT NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_vocab_words_entity_uuid` ON `vocab_words` (`entity_uuid`)")
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_vocab_words_lemma` ON `vocab_words` (`lemma`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_vocab_words_status_quiet` ON `vocab_words` (`status`, `quiet_mode`)")

                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `vocab_events` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `event_uuid` TEXT NOT NULL,
                        `entity_uuid` TEXT NOT NULL,
                        `lemma` TEXT NOT NULL,
                        `book_file_hash` TEXT NOT NULL,
                        `book_file_md5` TEXT NOT NULL,
                        `entry_id` TEXT NOT NULL,
                        `type` TEXT NOT NULL,
                        `timestamp_ms` INTEGER NOT NULL,
                        `device_id` TEXT NOT NULL,
                        `created_at` INTEGER NOT NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_vocab_events_uuid` ON `vocab_events` (`event_uuid`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_vocab_events_book_entry_ts` ON `vocab_events` (`book_file_hash`, `entry_id`, `timestamp_ms`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_vocab_events_lemma_ts` ON `vocab_events` (`lemma`, `timestamp_ms`, `event_uuid`)")
                db.execSQL("CREATE INDEX IF NOT EXISTS `idx_vocab_events_entity_uuid` ON `vocab_events` (`entity_uuid`)")

                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `vocab_sync_queue` (
                        `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                        `event_uuid` TEXT NOT NULL,
                        `payload_json` TEXT NOT NULL,
                        `attempts` INTEGER NOT NULL,
                        `last_error` TEXT NOT NULL,
                        `created_at` INTEGER NOT NULL,
                        `updated_at` INTEGER NOT NULL
                    )
                    """.trimIndent()
                )
                db.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_vocab_sync_queue_event_uuid` ON `vocab_sync_queue` (`event_uuid`)")
            }
        }

        val MIGRATION_3_4 = object : Migration(3, 4) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `remote_state` (
                        `transport_id` TEXT NOT NULL,
                        `path` TEXT NOT NULL,
                        `etag` TEXT NOT NULL DEFAULT '',
                        `md5` TEXT NOT NULL DEFAULT '',
                        `sha256` TEXT NOT NULL DEFAULT '',
                        `size` INTEGER NOT NULL DEFAULT 0,
                        `mod_time` INTEGER NOT NULL DEFAULT 0,
                        `provider_id` TEXT NOT NULL DEFAULT '',
                        `synced_at` INTEGER NOT NULL DEFAULT 0,
                        PRIMARY KEY(`transport_id`, `path`)
                    )
                    """.trimIndent()
                )
                db.execSQL(
                    "CREATE INDEX IF NOT EXISTS `idx_remote_state_transport_provider` ON `remote_state` (`transport_id`, `provider_id`)"
                )

                val nowSec = System.currentTimeMillis() / 1000L

                fun insertState(path: String, md5: String, size: Long, modSec: Long, providerId: String) {
                    val cleanPath = path.trim().trimStart('/')
                    val cleanPid = providerId.trim()
                    if (cleanPath.isEmpty() || cleanPid.isEmpty()) return
                    db.execSQL(
                        """
                        INSERT OR IGNORE INTO `remote_state`
                            (`transport_id`, `path`, `etag`, `md5`, `sha256`, `size`, `mod_time`, `provider_id`, `synced_at`)
                        VALUES ('gdrive_legacy', ?, '', ?, '', ?, ?, ?, ?)
                        """.trimIndent(),
                        arrayOf(cleanPath, md5.trim().lowercase(), size, modSec, cleanPid, nowSec),
                    )
                }

                db.query(
                    "SELECT `filename`, `file_path`, `file_md5`, `drive_file_id`, `po_file_id`, `sync_timestamp_ms` FROM `books` WHERE `drive_file_id` != '' OR `po_file_id` != ''"
                ).use { c ->
                    while (c.moveToNext()) {
                        val filename = c.getString(0)?.trim().orEmpty()
                        val filePath = c.getString(1)?.trim().orEmpty()
                        val fileMd5 = c.getString(2).orEmpty()
                        val driveId = c.getString(3).orEmpty()
                        val poId = c.getString(4).orEmpty()
                        val syncTsMs = c.getLong(5)
                        val name = filename.ifEmpty { java.io.File(filePath).name }
                        if (name.isEmpty()) continue
                        if (driveId.isNotBlank()) {
                            insertState(name, fileMd5, 0L, 0L, driveId)
                        }
                        if (poId.isNotBlank()) {
                            insertState(".myreader_positions/$name.po", "", 0L, syncTsMs / 1000L, poId)
                        }
                    }
                }

                db.query(
                    "SELECT `name`, `size`, `md5_checksum`, `modified_ms`, `drive_file_id`, `po_file_id`, `po_timestamp_ms` FROM `remote_books` WHERE `drive_file_id` != '' OR `po_file_id` != ''"
                ).use { c ->
                    while (c.moveToNext()) {
                        val name = c.getString(0)?.trim().orEmpty()
                        val size = c.getLong(1)
                        val md5 = c.getString(2).orEmpty()
                        val modMs = c.getLong(3)
                        val driveId = c.getString(4).orEmpty()
                        val poId = c.getString(5).orEmpty()
                        val poTsMs = c.getLong(6)
                        if (name.isEmpty()) continue
                        if (driveId.isNotBlank()) {
                            insertState(name, md5, size, modMs / 1000L, driveId)
                        }
                        if (poId.isNotBlank()) {
                            insertState(".myreader_positions/$name.po", "", 0L, poTsMs / 1000L, poId)
                        }
                    }
                }

                db.query(
                    "SELECT `file_hash`, `file_md5`, `drive_file_id`, `updated_at` FROM `book_layers` WHERE `drive_file_id` != '' AND `file_hash` != ''"
                ).use { c ->
                    while (c.moveToNext()) {
                        val fileHash = c.getString(0)?.trim()?.lowercase().orEmpty()
                        val fileMd5 = c.getString(1).orEmpty()
                        val driveId = c.getString(2).orEmpty()
                        val updatedAt = c.getLong(3)
                        if (fileHash.isNotEmpty() && driveId.isNotBlank()) {
                            insertState(
                                ".myreader_layers/$fileHash.layer.json",
                                fileMd5,
                                0L,
                                updatedAt / 1000L,
                                driveId,
                            )
                        }
                    }
                }
            }
        }

        val MIGRATION_4_5 = object : Migration(4, 5) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL(
                    """
                    CREATE TABLE IF NOT EXISTS `word_lookup_cache` (
                        `query_norm` TEXT NOT NULL,
                        `title` TEXT NOT NULL DEFAULT '',
                        `description` TEXT NOT NULL DEFAULT '',
                        `extract` TEXT NOT NULL DEFAULT '',
                        `page_type` TEXT NOT NULL DEFAULT 'standard',
                        `url` TEXT NOT NULL DEFAULT '',
                        `source` TEXT NOT NULL DEFAULT 'ru.wikipedia.org',
                        `cached_at` TEXT NOT NULL DEFAULT '',
                        PRIMARY KEY(`query_norm`)
                    )
                    """.trimIndent()
                )
            }
        }

        val ALL_MIGRATIONS = arrayOf(
            MIGRATION_1_2,
            MIGRATION_2_3,
            MIGRATION_3_4,
            MIGRATION_4_5,
        )

        fun build(context: Context): MyReaderDatabase {
            return Room.databaseBuilder(
                context.applicationContext,
                MyReaderDatabase::class.java,
                DB_NAME,
            )
                .addMigrations(*ALL_MIGRATIONS)
                .setJournalMode(JournalMode.WRITE_AHEAD_LOGGING)
                .build()
        }
    }
}
