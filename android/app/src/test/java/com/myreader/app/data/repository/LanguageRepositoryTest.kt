package com.myreader.app.data.repository

import android.app.Application
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.BookLayerEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.BookLayerStatus
import com.myreader.app.data.model.LanguageConstants
import com.myreader.app.data.model.RecordVocabEventInput
import com.myreader.app.data.model.VocabEventRecord
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.VocabStatus
import com.myreader.app.data.model.projectVocabWord
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class LanguageRepositoryTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var context: Context
    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LanguageRepository
    private lateinit var libraryRepo: LibraryRepository

    @Before
    fun setUp() {
        context = ApplicationProvider.getApplicationContext()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = LanguageRepository(db)
        libraryRepo = LibraryRepository(db)
    }

    @After
    fun tearDown() {
        db.close()
    }

    @Test
    fun projectVocabWordParityVectorsMatchGo() {
        val baseTs = 1_766_000_000_000L
        val dayMs = LanguageConstants.VOCAB_EXPOSURE_COOLDOWN_MS

        fun exp(uuid: String, entry: String, book: String, ts: Long) = VocabEventRecord(
            eventUuid = uuid,
            entityUuid = "word-window",
            lemma = "Window",
            bookFileHash = book,
            entryId = entry,
            type = VocabEventType.EXPOSURE,
            timestampMs = ts,
        )

        data class Case(
            val name: String,
            val events: List<VocabEventRecord>,
            val wantStatus: String,
            val wantQuiet: Boolean = false,
            val wantExposure: Int = 0,
            val wantCycle: Int = 0,
            val wantStreak: Int = 0,
            val wantHint: Int = 0,
            val wantPass: Int = 0,
            val wantFail: Int = 0,
            val wantSkip: Int = 0,
            val wantCycleComplete: Boolean = false,
            val wantEntityUuid: String = "word-window",
        )

        val cases = listOf(
            Case("empty", emptyList(), VocabStatus.UNTESTED, wantEntityUuid = "fallback-uuid"),
            Case(
                "silent_1_to_3",
                listOf(exp("e1", "c0_1", "b1", baseTs + 1), exp("e2", "c0_2", "b1", baseTs + 2), exp("e3", "c0_3", "b1", baseTs + 3)),
                VocabStatus.SILENT, wantExposure = 3, wantCycle = 3, wantStreak = 3,
            ),
            Case(
                "quiet_at_4",
                (1..4).map { exp("e$it", "c0_$it", "b1", baseTs + it) },
                VocabStatus.SILENT, wantQuiet = true, wantExposure = 4, wantCycle = 4, wantStreak = 4,
            ),
            Case(
                "cycle_complete_at_8",
                (1..8).map { exp("e$it", "c$it", "b1", baseTs + it) },
                VocabStatus.SILENT, wantQuiet = true, wantExposure = 8, wantCycle = 8, wantStreak = 8, wantCycleComplete = true,
            ),
            Case(
                "hint_rollback_and_recover",
                (1..5).map { exp("e$it", "c$it", "b1", baseTs + it) } +
                    listOf(VocabEventRecord("h1", "word-window", "window", type = VocabEventType.HINT_USED, timestampMs = baseTs + 6)) +
                    (6..9).map { exp("e$it", "c$it", "b1", baseTs + it + 1) },
                VocabStatus.SILENT, wantQuiet = true, wantExposure = 9, wantCycle = 4, wantStreak = 4, wantHint = 1,
            ),
            Case(
                "hint_rollback_not_yet_recovered",
                (1..4).map { exp("e$it", "c$it", "b1", baseTs + it) } +
                    listOf(VocabEventRecord("h1", "word-window", "window", type = VocabEventType.HINT_USED, timestampMs = baseTs + 5)) +
                    (5..7).map { exp("e$it", "c$it", "b1", baseTs + it + 1) },
                VocabStatus.HINT_USED, wantQuiet = false, wantExposure = 7, wantCycle = 3, wantStreak = 3, wantHint = 1,
            ),
            Case(
                "check_skip_fail_pass",
                (1..4).map { exp("e$it", "c$it", "b1", baseTs + it) } + listOf(
                    VocabEventRecord("s1", "word-window", "window", type = VocabEventType.CHECK_SKIP, timestampMs = baseTs + 5),
                    VocabEventRecord("f1", "word-window", "window", type = VocabEventType.CHECK_FAIL, timestampMs = baseTs + 6),
                    VocabEventRecord("p1", "word-window", "window", type = VocabEventType.CHECK_PASS, timestampMs = baseTs + 7),
                ),
                VocabStatus.SILENT, wantQuiet = true, wantExposure = 4, wantCycle = 0, wantStreak = 0, wantPass = 1, wantFail = 1, wantSkip = 1,
            ),
            Case(
                "out_of_order_tiebreak_duplicate_uuid",
                listOf(
                    VocabEventRecord("b-hint", "word-window", "window", type = VocabEventType.HINT_USED, timestampMs = baseTs + 100),
                    exp("a-exp", "c1", "b1", baseTs + 100),
                    exp("a-exp", "c1", "b1", baseTs + 100),
                ),
                VocabStatus.HINT_USED, wantQuiet = false, wantExposure = 1, wantCycle = 0, wantStreak = 0, wantHint = 1,
            ),
            Case(
                "exposure_24h_dedup_in_projection",
                listOf(
                    exp("d1", "ch0_10", "BOOK1", baseTs),
                    exp("d2", "ch0_10", "book1", baseTs + dayMs - 1),
                    exp("d3", "ch0_10", "book1", baseTs + dayMs),
                    exp("d4", "ch0_11", "book1", baseTs + 1000),
                    exp("d5", "ch0_10", "book2", baseTs + 1000),
                ),
                VocabStatus.SILENT, wantQuiet = true, wantExposure = 4, wantCycle = 4, wantStreak = 4,
            ),
        )

        for (tc in cases) {
            val got = projectVocabWord("  Window ", "fallback-uuid", tc.events)
            assertEquals("${tc.name}: lemma", "window", got.lemma)
            assertEquals("${tc.name}: entityUuid", tc.wantEntityUuid, got.entityUuid)
            assertEquals("${tc.name}: status", tc.wantStatus, got.status)
            assertEquals("${tc.name}: quietMode", tc.wantQuiet, got.quietMode)
            assertEquals("${tc.name}: exposureCount", tc.wantExposure, got.exposureCount)
            assertEquals("${tc.name}: cycleExposures", tc.wantCycle, got.cycleExposures)
            assertEquals("${tc.name}: streakWithoutHint", tc.wantStreak, got.streakWithoutHint)
            assertEquals("${tc.name}: hintCount", tc.wantHint, got.hintCount)
            assertEquals("${tc.name}: checkPassCount", tc.wantPass, got.checkPassCount)
            assertEquals("${tc.name}: checkFailCount", tc.wantFail, got.checkFailCount)
            assertEquals("${tc.name}: checkSkipCount", tc.wantSkip, got.checkSkipCount)
            assertEquals("${tc.name}: isCycleComplete", tc.wantCycleComplete, got.isCycleComplete)
        }
    }

    @Test
    fun recordVocabEventEnforces24hDedupAndSyncQueue() = runTest {
        val t0 = 1_766_100_000_000L
        val dayMs = LanguageConstants.VOCAB_EXPOSURE_COOLDOWN_MS

        val r1 = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-1", lemma = " Window ", displayText = "window",
                bookFileHash = "HASH_A", entryId = "ch0_10_window", type = VocabEventType.EXPOSURE,
                timestampMs = t0, deviceId = "android-1",
            ),
            enqueueSync = true,
        )
        assertTrue(r1.inserted)
        assertEquals(1, r1.word?.exposureCount)
        assertEquals(VocabStatus.SILENT, r1.word?.status)

        val dupUuid = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-1", lemma = "window", bookFileHash = "hash_a",
                entryId = "ch0_10_window", type = VocabEventType.EXPOSURE, timestampMs = t0 + dayMs * 2,
            ),
            enqueueSync = true,
        )
        assertFalse(dupUuid.inserted)
        assertEquals(1, dupUuid.word?.exposureCount)

        val tooSoonPlus = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-2", lemma = "window", bookFileHash = "hash_a",
                entryId = "ch0_10_window", type = VocabEventType.EXPOSURE, timestampMs = t0 + dayMs - 1,
            ),
            enqueueSync = true,
        )
        assertFalse(tooSoonPlus.inserted)

        val tooSoonMinus = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-2b", lemma = "window", bookFileHash = "hash_a",
                entryId = "ch0_10_window", type = VocabEventType.EXPOSURE, timestampMs = t0 - 1000,
            ),
            enqueueSync = true,
        )
        assertFalse(tooSoonMinus.inserted)

        val after24h = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-3", lemma = "window", bookFileHash = "hash_a",
                entryId = "ch0_10_window", type = VocabEventType.EXPOSURE, timestampMs = t0 + dayMs,
            ),
            enqueueSync = true,
        )
        assertTrue(after24h.inserted)
        assertEquals(2, after24h.word?.exposureCount)

        val otherEntry = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-4", lemma = "window", bookFileHash = "hash_a",
                entryId = "ch0_99_window", type = VocabEventType.EXPOSURE, timestampMs = t0 + 1000,
            ),
            enqueueSync = true,
        )
        assertTrue(otherEntry.inserted)
        assertEquals(3, otherEntry.word?.exposureCount)

        val otherBook = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-5", lemma = "window", bookFileHash = "hash_b",
                entryId = "ch0_10_window", type = VocabEventType.EXPOSURE, timestampMs = t0 + 1000,
            ),
            enqueueSync = true,
        )
        assertTrue(otherBook.inserted)
        assertEquals(4, otherBook.word?.exposureCount)
        assertEquals(1, otherBook.word?.quietMode)

        assertEquals(4, repo.getPendingVocabSyncQueue().size)

        val hintRemote = repo.recordVocabEvent(
            RecordVocabEventInput(
                eventUuid = "ev-6", lemma = "window", type = VocabEventType.HINT_USED,
                timestampMs = t0 + dayMs + 5000,
            ),
            enqueueSync = false,
        )
        assertTrue(hintRemote.inserted)
        assertEquals(VocabStatus.HINT_USED, hintRemote.word?.status)
        assertEquals(0, hintRemote.word?.quietMode)
        assertEquals(0, hintRemote.word?.cycleExposures)
        assertEquals(4, repo.getPendingVocabSyncQueue().size)

        assertEquals(1, repo.rebuildAllVocabProjections())
        val rebuilt = repo.getVocabWord("window")
        assertNotNull(rebuilt)
        assertEquals(VocabStatus.HINT_USED, rebuilt?.status)
        assertEquals(4, rebuilt?.exposureCount)
        assertEquals(1, rebuilt?.hintCount)
    }

    @Test
    fun relinkOrphanBookLayersFollowsHashMd5FilenamePrecedence() = runTest {
        val b1Id = libraryRepo.upsertBook(
            BookEntity(title = "B1", format = "fb2", filePath = "b1.fb2", fileHash = "sha-1", fileMd5 = "md5-1", filename = "same.fb2", addedAt = 1L)
        )
        val b2Id = libraryRepo.upsertBook(
            BookEntity(title = "B2", format = "fb2", filePath = "b2.fb2", fileHash = "sha-2", fileMd5 = "md5-2", filename = "same.fb2", addedAt = 2L)
        )
        val b3Id = libraryRepo.upsertBook(
            BookEntity(title = "B3", format = "fb2", filePath = "b3.fb2", fileHash = "sha-3", fileMd5 = "md5-3", filename = "only-name.fb2", addedAt = 3L)
        )

        val now = 1_766_100_000_000L
        val l1 = repo.upsertBookLayer(
            BookLayerEntity(layerId = "l-1", status = BookLayerStatus.READY, fileHash = "SHA-1", fileMd5 = "md5-2", filename = "only-name.fb2", format = "fb2", createdAt = now, updatedAt = now)
        )
        val l2 = repo.upsertBookLayer(
            BookLayerEntity(layerId = "l-2", status = BookLayerStatus.READY, fileHash = "missing-sha", fileMd5 = "MD5-2", filename = "only-name.fb2", format = "fb2", createdAt = now, updatedAt = now)
        )
        val l3 = repo.upsertBookLayer(
            BookLayerEntity(layerId = "l-3", status = BookLayerStatus.READY, fileHash = "missing-sha-2", fileMd5 = "missing-md5", filename = "ONLY-NAME.FB2", format = "fb2", createdAt = now, updatedAt = now)
        )
        val l4 = repo.upsertBookLayer(
            BookLayerEntity(layerId = "l-4", status = BookLayerStatus.QUEUED, fileHash = "ghost-sha", fileMd5 = "ghost-md5", filename = "ghost.fb2", format = "fb2", createdAt = now, updatedAt = now)
        )

        assertEquals(3, repo.relinkOrphanBookLayers())
        assertEquals(b1Id, repo.getBookLayerById(l1.id)?.bookId)
        assertEquals(b2Id, repo.getBookLayerById(l2.id)?.bookId)
        assertEquals(b3Id, repo.getBookLayerById(l3.id)?.bookId)
        assertNull(repo.getBookLayerById(l4.id)?.bookId)
    }

    @Test
    fun migration2To3PreservesExistingDataAndCreatesLanguageTables() = runTest {
        val dbFile = tempFolder.newFile("migrate_v2_v3.db")
        val raw = SQLiteDatabase.openOrCreateDatabase(dbFile, null)
        // Build exact Room v2 schema tables.
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `books` (
                `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                `title` TEXT NOT NULL,
                `author` TEXT NOT NULL,
                `series` TEXT NOT NULL,
                `series_index` INTEGER NOT NULL,
                `format` TEXT NOT NULL,
                `file_path` TEXT NOT NULL,
                `file_hash` TEXT NOT NULL,
                `file_md5` TEXT NOT NULL,
                `cover_path` TEXT NOT NULL,
                `drive_file_id` TEXT NOT NULL,
                `po_file_id` TEXT NOT NULL,
                `po_split_idx` INTEGER NOT NULL,
                `filename` TEXT NOT NULL,
                `sync_timestamp_ms` INTEGER NOT NULL,
                `chapter_idx` INTEGER NOT NULL,
                `char_offset` INTEGER NOT NULL,
                `text_anchor_json` TEXT NOT NULL,
                `progress_percent` REAL NOT NULL,
                `added_at` INTEGER NOT NULL,
                `last_opened_at` INTEGER NOT NULL,
                `description_ru` TEXT NOT NULL,
                `tags_ru_json` TEXT NOT NULL
            )
            """.trimIndent()
        )
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_books_filename` ON `books` (`filename`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_books_drive_file_id` ON `books` (`drive_file_id`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_books_file_hash` ON `books` (`file_hash`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_books_file_md5` ON `books` (`file_md5`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_books_last_opened_at` ON `books` (`last_opened_at`)")
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `reading_history` (
                `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                `book_id` INTEGER NOT NULL,
                `chapter_idx` INTEGER NOT NULL,
                `char_offset` INTEGER NOT NULL,
                `text_anchor_json` TEXT NOT NULL,
                `progress_percent` REAL NOT NULL,
                `source` TEXT NOT NULL,
                `recorded_at` INTEGER NOT NULL,
                FOREIGN KEY(`book_id`) REFERENCES `books`(`id`) ON UPDATE NO ACTION ON DELETE CASCADE
            )
            """.trimIndent()
        )
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_reading_history_book_id_recorded_at_id` ON `reading_history` (`book_id`, `recorded_at`, `id`)")
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `bookmarks` (
                `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                `sync_id` TEXT NOT NULL,
                `book_id` INTEGER NOT NULL,
                `chapter_idx` INTEGER NOT NULL,
                `char_offset` INTEGER NOT NULL,
                `text_anchor_json` TEXT NOT NULL,
                `excerpt` TEXT NOT NULL,
                `note` TEXT NOT NULL,
                `progress_percent` REAL NOT NULL,
                `created_at` INTEGER NOT NULL,
                `updated_at` INTEGER NOT NULL,
                FOREIGN KEY(`book_id`) REFERENCES `books`(`id`) ON UPDATE NO ACTION ON DELETE CASCADE
            )
            """.trimIndent()
        )
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_bookmarks_book_id_created_at_id` ON `bookmarks` (`book_id`, `created_at`, `id`)")
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `index_bookmarks_sync_id` ON `bookmarks` (`sync_id`)")
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `presets` (
                `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                `slot` INTEGER NOT NULL,
                `name` TEXT NOT NULL,
                `settings_json` TEXT NOT NULL,
                `updated_at` INTEGER NOT NULL
            )
            """.trimIndent()
        )
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `index_presets_slot` ON `presets` (`slot`)")
        raw.execSQL("CREATE TABLE IF NOT EXISTS `settings` (`key` TEXT NOT NULL, `value` TEXT NOT NULL, PRIMARY KEY(`key`))")
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `sync_queue` (
                `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                `action` TEXT NOT NULL,
                `book_id` INTEGER NOT NULL,
                `payload_json` TEXT NOT NULL,
                `attempts` INTEGER NOT NULL,
                `last_error` TEXT NOT NULL,
                `created_at` INTEGER NOT NULL,
                `updated_at` INTEGER NOT NULL,
                FOREIGN KEY(`book_id`) REFERENCES `books`(`id`) ON UPDATE NO ACTION ON DELETE CASCADE
            )
            """.trimIndent()
        )
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `index_sync_queue_action_book_id` ON `sync_queue` (`action`, `book_id`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_sync_queue_book_id` ON `sync_queue` (`book_id`)")
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `sync_events` (
                `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
                `level` TEXT NOT NULL,
                `kind` TEXT NOT NULL,
                `book_title` TEXT NOT NULL,
                `message` TEXT NOT NULL,
                `created_at` INTEGER NOT NULL
            )
            """.trimIndent()
        )
        raw.execSQL("CREATE INDEX IF NOT EXISTS `index_sync_events_created_at_id` ON `sync_events` (`created_at`, `id`)")
        raw.execSQL(
            """
            CREATE TABLE IF NOT EXISTS `remote_books` (
                `drive_file_id` TEXT NOT NULL,
                `name` TEXT NOT NULL,
                `size` INTEGER NOT NULL,
                `md5_checksum` TEXT NOT NULL,
                `modified_ms` INTEGER NOT NULL,
                `po_file_id` TEXT NOT NULL,
                `po_timestamp_ms` INTEGER NOT NULL,
                `po_percent` REAL NOT NULL,
                `updated_at` INTEGER NOT NULL,
                PRIMARY KEY(`drive_file_id`)
            )
            """.trimIndent()
        )
        raw.execSQL(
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
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quotes_uuid` ON `quotes` (`uuid`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_book_id` ON `quotes` (`book_id`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_status_updated` ON `quotes` (`status`, `updated_at`, `id`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_sync_status` ON `quotes` (`sync_status`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quotes_book_md5` ON `quotes` (`book_file_md5`)")
        raw.execSQL(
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
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quote_tags_uuid` ON `quote_tags` (`uuid`)")
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quote_tags_normalized` ON `quote_tags` (`normalized_name`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quote_tags_anchor_book` ON `quote_tags` (`anchor_book_id`)")
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quote_tags_sync_status` ON `quote_tags` (`sync_status`)")
        raw.execSQL(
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
        raw.execSQL("CREATE INDEX IF NOT EXISTS `idx_quote_tag_links_tag` ON `quote_tag_links` (`tag_id`, `quote_id`)")
        raw.execSQL(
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
        raw.execSQL("CREATE UNIQUE INDEX IF NOT EXISTS `idx_quote_sync_queue_entity` ON `quote_sync_queue` (`entity_type`, `entity_uuid`)")
        raw.execSQL(
            """
            INSERT INTO books (title, author, series, series_index, format, file_path, file_hash, file_md5, cover_path, drive_file_id, po_file_id, po_split_idx, filename, sync_timestamp_ms, chapter_idx, char_offset, text_anchor_json, progress_percent, added_at, last_opened_at, description_ru, tags_ru_json)
            VALUES ('Книга v2', 'Автор', '', 0, 'fb2', '/tmp/v2.fb2', 'h2', 'm2', '', '', '', 0, 'v2.fb2', 0, 0, 0, '', 0.0, 1700000000000, 0, '', '[]')
            """.trimIndent()
        )
        raw.execSQL(
            """
            INSERT INTO quotes (uuid, book_id, book_file_md5, book_filename, book_title, book_author, kind, role, text, context_before, context_after, comment, chapter_idx, char_offset, text_anchor_json, progress_percent, status, sync_status, device_id, created_at, updated_at, deleted_at)
            VALUES ('q-v2-1', 1, 'm2', 'v2.fb2', 'Книга v2', 'Автор', 'quote', 'yellow', 'Цитата v2', '', '', '', 0, 0, '', 0.0, 'inbox', 'pending', 'dev', 1700000001000, 1700000001000, 0)
            """.trimIndent()
        )
        raw.version = 2
        raw.close()

        val migrated = Room.databaseBuilder(context, MyReaderDatabase::class.java, dbFile.absolutePath)
            .addMigrations(MyReaderDatabase.MIGRATION_1_2, MyReaderDatabase.MIGRATION_2_3, MyReaderDatabase.MIGRATION_3_4)
            .allowMainThreadQueries()
            .build()
        try {
            val books = migrated.bookDao().getAll()
            assertEquals(1, books.size)
            assertEquals("Книга v2", books.first().title)

            val quotes = migrated.quoteDao().getAllActiveQuotes()
            assertEquals(1, quotes.size)
            assertEquals("q-v2-1", quotes.first().uuid)

            val migratedLangRepo = LanguageRepository(migrated)
            val savedLayer = migratedLangRepo.upsertBookLayer(
                BookLayerEntity(
                    bookId = books.first().id,
                    layerId = "layer-v3",
                    status = BookLayerStatus.READY,
                    fileHash = "h2",
                    fileMd5 = "m2",
                    filename = "v2.fb2",
                    format = "fb2",
                    entriesCount = 12,
                    createdAt = 1700000002000L,
                    updatedAt = 1700000002000L,
                )
            )
            assertEquals(books.first().id, migratedLangRepo.getBookLayerById(savedLayer.id)?.bookId)

            val evRes = migratedLangRepo.recordVocabEvent(
                RecordVocabEventInput(
                    eventUuid = "ev-v3-1",
                    lemma = "window",
                    bookFileHash = "h2",
                    entryId = "ch0_1",
                    type = VocabEventType.EXPOSURE,
                    timestampMs = 1700000003000L,
                ),
                enqueueSync = true,
            )
            assertTrue(evRes.inserted)
            assertEquals(VocabStatus.SILENT, migratedLangRepo.getVocabWord("window")?.status)
            assertEquals(1, migratedLangRepo.getPendingVocabSyncQueue().size)
        } finally {
            migrated.close()
        }
    }
}
