package com.myreader.app.data.repository

import android.app.Application
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.CreateQuoteRequest
import com.myreader.app.data.model.CreateTagAnchorRequest
import com.myreader.app.data.model.QuoteKind
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteStatus
import com.myreader.app.data.model.UpdateQuoteRequest
import com.myreader.app.data.model.cleanTagDisplay
import com.myreader.app.data.model.normalizeTagName
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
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
class QuotesRepositoryTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var context: Context
    private lateinit var db: MyReaderDatabase
    private lateinit var repo: QuotesRepository
    private lateinit var libraryRepo: LibraryRepository

    @Before
    fun setUp() {
        context = ApplicationProvider.getApplicationContext()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = QuotesRepository(db)
        libraryRepo = LibraryRepository(db)
    }

    @After
    fun tearDown() {
        db.close()
    }

    @Test
    fun normalizeTagRulesMatchDesktop() {
        assertEquals("Уважение", cleanTagDisplay("  ##Уважение  "))
        assertEquals("уважение", normalizeTagName("  ##Уважение  "))
        assertEquals("авторитет власти", normalizeTagName("#Авторитет   власти"))
        assertEquals("", normalizeTagName("###  "))
    }

    @Test
    fun createQuoteRequiresValidRoleAndAtLeastOneTag() = runTest {
        val bookId = libraryRepo.upsertBook(
            BookEntity(
                title = "Книга",
                format = "fb2",
                filePath = "/tmp/book.fb2",
                filename = "book.fb2",
                addedAt = 1_700_000_000_000L,
            )
        )

        var threwTag = false
        try {
            repo.createQuote(
                CreateQuoteRequest(
                    bookId = bookId,
                    kind = QuoteKind.QUOTE,
                    role = QuoteRole.YELLOW,
                    text = "Без тега",
                    tags = listOf("  ", "###"),
                )
            )
        } catch (_: IllegalArgumentException) {
            threwTag = true
        }
        assertTrue("Expected IllegalArgumentException when no tags provided", threwTag)

        var threwRole = false
        try {
            repo.createQuote(
                CreateQuoteRequest(
                    bookId = bookId,
                    kind = QuoteKind.QUOTE,
                    role = "blue",
                    text = "Неверная роль",
                    tags = listOf("уважение"),
                )
            )
        } catch (_: IllegalArgumentException) {
            threwRole = true
        }
        assertTrue("Expected IllegalArgumentException for invalid role", threwRole)
    }

    @Test
    fun crudTagAnchorAndSyncQueue() = runTest {
        val bookId = libraryRepo.upsertBook(
            BookEntity(
                title = "Записки",
                author = "Архивариус",
                format = "fb2",
                filePath = "/tmp/notes.fb2",
                fileMd5 = "md5-1",
                filename = "notes.fb2",
                addedAt = 1_700_000_000_000L,
            )
        )

        val created = repo.createQuote(
            CreateQuoteRequest(
                bookId = bookId,
                bookFileMd5 = "md5-1",
                bookFilename = "notes.fb2",
                bookTitle = "Записки",
                bookAuthor = "Архивариус",
                kind = QuoteKind.QUOTE,
                role = QuoteRole.GREEN,
                text = "Проверка временем",
                comment = "Комментарий",
                chapterIdx = 2,
                charOffset = 15,
                progressPercent = 25.0,
                tags = listOf("#Уважение", "уважение", "Авторитет"),
            )
        )
        assertEquals(2, created.tags.size)
        assertEquals(1, repo.getQuotesForBook(bookId).size)

        val updated = repo.updateQuote(
            UpdateQuoteRequest(
                id = created.quote.id,
                role = QuoteRole.RED,
                comment = "Обновлено",
                status = QuoteStatus.PROCESSED,
                tags = listOf("Уважение"),
            )
        )
        assertEquals(QuoteRole.RED, updated.quote.role)
        assertEquals(QuoteStatus.PROCESSED, updated.quote.status)
        assertEquals(1, updated.tags.size)

        val anchor = repo.createTagAnchor(
            CreateTagAnchorRequest(
                name = "#Агорафобия",
                anchorBookId = bookId,
                anchorBookMd5 = "md5-1",
                anchorChapterIdx = 3,
                anchorCharOffset = 80,
                anchorExcerpt = "агорафобия",
            )
        )
        assertEquals(1, anchor.isAnchor)
        assertEquals("агорафобия", anchor.normalizedName)

        repo.deleteQuote(created.quote.id)
        assertTrue(repo.getQuotesForBook(bookId).isEmpty())

        val queue = repo.getPendingSyncQueue()
        assertEquals(2, queue.size)
        assertEquals("delete", queue.first { it.entityType == "quote" }.action)
    }

    @Test
    fun migration1To2PreservesV1DataAndValidatesRoomSchema() = runTest {
        val dbFile = tempFolder.newFile("v1_library.db")
        val raw = SQLiteDatabase.openOrCreateDatabase(dbFile, null)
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
            INSERT INTO books (title, author, series, series_index, format, file_path, file_hash, file_md5, cover_path, drive_file_id, po_file_id, po_split_idx, filename, sync_timestamp_ms, chapter_idx, char_offset, text_anchor_json, progress_percent, added_at, last_opened_at, description_ru, tags_ru_json)
            VALUES ('Книга v1', 'Автор', '', 0, 'fb2', '/tmp/v1.fb2', 'h1', 'm1', '', '', '', 0, 'v1.fb2', 0, 0, 0, '', 0.0, 1700000000000, 0, '', '[]')
            """.trimIndent()
        )
        raw.execSQL(
            """
            INSERT INTO bookmarks (sync_id, book_id, chapter_idx, char_offset, text_anchor_json, excerpt, note, progress_percent, created_at, updated_at)
            VALUES ('bm-1', 1, 1, 10, '', 'Фрагмент', 'Заметка', 5.0, 1700000001000, 1700000001000)
            """.trimIndent()
        )
        raw.version = 1
        raw.close()

        val migratedDb = Room.databaseBuilder(context, MyReaderDatabase::class.java, dbFile.absolutePath)
            .addMigrations(MyReaderDatabase.MIGRATION_1_2, MyReaderDatabase.MIGRATION_2_3, MyReaderDatabase.MIGRATION_3_4)
            .allowMainThreadQueries()
            .build()
        try {
            val books = migratedDb.bookDao().getAll()
            assertEquals(1, books.size)
            assertEquals("Книга v1", books.first().title)

            val bookmarks = migratedDb.bookmarkDao().getForBook(books.first().id)
            assertEquals(1, bookmarks.size)
            assertEquals("bm-1", bookmarks.first().syncId)

            val migratedQuotesRepo = QuotesRepository(migratedDb)
            val saved = migratedQuotesRepo.createQuote(
                CreateQuoteRequest(
                    bookId = books.first().id,
                    kind = QuoteKind.QUOTE,
                    role = QuoteRole.YELLOW,
                    text = "Цитата после миграции",
                    tags = listOf("уважение"),
                )
            )
            assertNotNull(migratedQuotesRepo.getQuoteById(saved.quote.id))
        } finally {
            migratedDb.close()
        }
    }

    @Test
    fun relinkOrphanQuoteFillsMetadataAndObserveByMd5FindsUnlinkedQuote() = runTest {
        val db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        try {
            val repo = QuotesRepository(db)
            val libRepo = LibraryRepository(db)
            val nfdName = java.text.Normalizer.normalize("Путь в стаю - Кузнецов.fb2.zip", java.text.Normalizer.Form.NFD)
            val nfcName = java.text.Normalizer.normalize("Путь в стаю - Кузнецов.fb2.zip", java.text.Normalizer.Form.NFC)

            val bookId = libRepo.upsertBook(
                BookEntity(
                    title = "Путь в стаю",
                    author = "Павел Кузнецов",
                    format = "fb2.zip",
                    filePath = "/tmp/$nfcName",
                    fileHash = "sha-pack",
                    fileMd5 = "25019eda63ec50438092a72564c635b6",
                    filename = nfcName,
                    addedAt = 1_000L,
                )
            )

            // Orphan quote with NFD filename and missing md5/title/author
            val created = repo.createQuote(
                CreateQuoteRequest(
                    bookId = null,
                    bookFileMd5 = "",
                    bookFilename = nfdName,
                    bookTitle = "",
                    bookAuthor = "",
                    kind = QuoteKind.QUOTE,
                    role = QuoteRole.YELLOW,
                    text = "Вот видишь, всё равно обнимешь!",
                    chapterIdx = 20,
                    charOffset = 70610,
                    progressPercent = 84.12,
                    tags = listOf("фемдом"),
                )
            )

            val linked = repo.relinkOrphanQuotesAndAnchors()
            assertEquals(1, linked)

            val updated = repo.getQuoteById(created.quote.id)
            assertNotNull(updated)
            assertEquals(bookId, updated!!.quote.bookId)
            assertEquals("25019eda63ec50438092a72564c635b6", updated.quote.bookFileMd5)
            assertEquals("Путь в стаю", updated.quote.bookTitle)
            assertEquals("Павел Кузнецов", updated.quote.bookAuthor)

            // Even if bookId is cleared, observeQuotesForBook(bookId, fileMd5) still surfaces the quote (case-insensitive MD5)
            db.quoteDao().updateQuote(updated.quote.copy(bookId = null))
            val byMd5 = repo.observeQuotesForBook(bookId, "25019EDA63EC50438092A72564C635B6").first()
            assertEquals(1, byMd5.size)
            assertEquals(created.quote.uuid, byMd5.first().quote.uuid)

            // observeAllBookmarks emits saved bookmarks
            libRepo.addBookmark(
                bookId = bookId,
                chapterIdx = 1,
                charOffset = 20,
                selector = com.myreader.app.data.model.TextQuoteSelector(anchor = "тест"),
                excerpt = "тест",
                progressPercent = 5.0,
            )
            assertEquals(1, libRepo.observeAllBookmarks().first().size)
        } finally {
            db.close()
        }
    }
}
