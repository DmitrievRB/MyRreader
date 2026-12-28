package com.myreader.app.library

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.reader.BookSessionManager
import com.myreader.app.reader.PositionPayload
import com.myreader.app.reader.ReaderController
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.cancel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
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
import java.io.File
import java.nio.charset.StandardCharsets

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class LibraryAndReaderUxTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LibraryRepository
    private lateinit var storage: AppStorage
    private lateinit var sessionManager: BookSessionManager

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = LibraryRepository(db)
        storage = AppStorage(
            rootDir = File(tempFolder.root, "files"),
            cacheRootDir = File(tempFolder.root, "cache"),
        ).apply { ensureDirectories() }
        sessionManager = BookSessionManager(storage)
    }

    @After
    fun tearDown() {
        db.close()
    }

    @Test
    fun filterGroupAndHexColorHelpersWork() {
        val books = listOf(
            BookEntity(id = 1, title = "Том 2", author = "Иванов", series = "Хроники", seriesIndex = 2, format = "fb2", filePath = "", filename = "2.fb2", addedAt = 1L),
            BookEntity(id = 2, title = "Том 1", author = "Иванов", series = "Хроники", seriesIndex = 1, format = "fb2", filePath = "", filename = "1.fb2", addedAt = 2L),
            BookEntity(id = 3, title = "Одиночная", author = "Петров", series = "", seriesIndex = 0, format = "fb2", filePath = "", filename = "3.fb2", addedAt = 3L),
        )

        assertEquals(2, LibraryCatalogHelper.filterBooks(books, "Хроники").size)
        assertEquals(1, LibraryCatalogHelper.filterBooks(books, "Петров").size)

        val byAuthor = LibraryCatalogHelper.groupBooks(books, LibraryGroupMode.BY_AUTHOR)
        assertEquals(listOf("Иванов", "Петров"), byAuthor.map { it.title })
        assertEquals(listOf("Хроники"), byAuthor[0].subGroups.map { it.title })
        assertEquals(listOf(2L, 1L), byAuthor[0].subGroups[0].books.map { it.id })

        val taggedBooks = listOf(
            BookEntity(id = 10, title = "А", author = "Авт", tagsRuJson = """["Фантастика","ЛитРПГ"]""", format = "fb2", filePath = "", filename = "10.fb2", addedAt = 1L),
            BookEntity(id = 11, title = "Б", author = "Авт", tagsRuJson = """["Фантастика","Попаданцы"]""", format = "fb2", filePath = "", filename = "11.fb2", addedAt = 2L),
        )
        val incOnly = LibraryCatalogHelper.applyFilters(
            taggedBooks,
            LibraryFilterState(includedTags = setOf("Фантастика"), excludedTags = setOf("Попаданцы")),
        )
        assertEquals(listOf(10L), incOnly.map { it.id })

        val continueCandidates = listOf(
            BookEntity(id = 20, title = "Строитель 1", format = "fb2", filePath = "", filename = "s1.fb2", addedAt = 1L, progressPercent = 80.0, lastOpenedAt = 5_000L, syncTimestampMs = 0L),
            BookEntity(id = 21, title = "Строитель 2", format = "fb2", filePath = "", filename = "s2.fb2", addedAt = 2L, progressPercent = 15.0, lastOpenedAt = 2_000L, syncTimestampMs = 3_000L),
        )
        assertEquals(21L, LibraryCatalogHelper.pickContinueBook(continueCandidates)?.id)

        val bySeries = LibraryCatalogHelper.groupBooks(books, LibraryGroupMode.BY_SERIES)
        assertEquals(listOf("Хроники", "Вне серий"), bySeries.map { it.title })
        assertEquals(listOf(2L, 1L), bySeries[0].books.map { it.id })

        assertTrue(LibraryCatalogHelper.isValidHexColor("#fbf8f1"))
        assertEquals("#FBF8F1", LibraryCatalogHelper.normalizeHexColor("fbf8f1"))
        assertTrue(LibraryCatalogHelper.isValidHexColor("#80fbf8f1"))
        assertEquals("#80FBF8F1", LibraryCatalogHelper.normalizeHexColor("80fbf8f1"))
        assertEquals("#FFFFEFB9", LibraryCatalogHelper.normalizeHexColor("#ffffefb9"))
        assertFalse(LibraryCatalogHelper.isValidHexColor("#12345"))
        assertNull(LibraryCatalogHelper.normalizeHexColor("zzzzzz"))

        val appearance = com.myreader.app.data.model.AppearanceSettings(
            backgroundColor = "#00DCD7D1",
            textColor = "#FFFFEFB9",
            backgroundImage = "builtin:slate",
        )
        val encoded = LibraryRepository.defaultJson.encodeToString(
            com.myreader.app.data.model.AppearanceSettings.serializer(),
            appearance,
        )
        val decoded = LibraryRepository.defaultJson.decodeFromString(
            com.myreader.app.data.model.AppearanceSettings.serializer(),
            encoded,
        )
        assertEquals("builtin:slate", decoded.backgroundImage)
        assertEquals("#00DCD7D1", decoded.backgroundColor)
        assertEquals("#FFFFEFB9", decoded.textColor)
    }

    @Test
    fun readerControllerHandlesBookmarksHistorySearchAndPresets() = runBlocking {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook>
              <description><title-info><book-title>UX Тест</book-title></title-info></description>
              <body>
                <section><title><p>Глава 1</p></title><p>Первый абзац с ключевым словом библиотека.</p></section>
                <section><title><p>Глава 2</p></title><p>Второй абзац про архивариуса и переплёт.</p></section>
              </body>
            </FictionBook>
        """.trimIndent()
        val file = storage.bookFile("ux_test.fb2").apply { writeText(xml, StandardCharsets.UTF_8) }
        val bookId = repo.upsertBook(
            BookEntity(
                title = "UX Тест",
                author = "Автор",
                format = "fb2",
                filePath = file.absolutePath,
                filename = file.name,
                addedAt = 100L,
            )
        )

        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val controller = ReaderController(repo, sessionManager, scope)
        controller.openBook(bookId)
        repeat(20) {
            if (!controller.uiState.value.isLoading) return@repeat
            delay(25L)
        }

        assertTrue(controller.uiState.value.presets.isEmpty())
        assertEquals(2, controller.uiState.value.toc.size)

        controller.searchInBook("архивариуса")
        delay(50L)
        assertEquals(1, controller.uiState.value.searchResults.size)

        controller.onPositionChanged(PositionPayload(chapterIdx = 1, charOffset = 5, progressPercent = 55.0))
        controller.flushProgress(recordHistory = true)
        delay(50L)
        controller.loadReadingHistory()
        delay(50L)
        assertTrue(controller.uiState.value.readingHistory.isNotEmpty())

        controller.addCurrentBookmark("Заметка 1")
        delay(50L)
        assertEquals(1, controller.uiState.value.bookmarks.size)
        val bmId = controller.uiState.value.bookmarks.first().id
        controller.deleteBookmark(bmId)
        delay(50L)
        assertTrue(controller.uiState.value.bookmarks.isEmpty())

        controller.updateAppearance { it.copy(backgroundColor = "#112233", fontSize = 24, volumeKeysPaging = false) }
        controller.saveCurrentToPreset(slot = 2, name = "Ночной тест")
        delay(50L)
        val savedPreset = repo.getPresets().first { it.slot == 2 }
        assertEquals("Ночной тест", savedPreset.name)
        assertNotNull(savedPreset)

        controller.applyPreset(savedPreset)
        assertEquals("#112233", controller.uiState.value.settings.backgroundColor)
        assertEquals(24, controller.uiState.value.settings.fontSize)
        assertFalse(controller.uiState.value.settings.volumeKeysPaging)
        delay(100L)
        scope.cancel()
    }

    @Test
    fun scanBooksDirectoryImportsExistingFilesWithoutDuplicates() = runBlocking {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook>
              <description><title-info><book-title>Найденная книга</book-title></title-info></description>
              <body><section><title><p>Глава 1</p></title><p>Текст книги из общей папки.</p></section></body>
            </FictionBook>
        """.trimIndent()
        storage.bookFile("found_in_books.fb2").writeText(xml, StandardCharsets.UTF_8)

        val importer = BookImporter(storage, repo)
        val addedFirst = importer.scanBooksDirectory()
        val addedSecond = importer.scanBooksDirectory()

        assertEquals(1, addedFirst)
        assertEquals(0, addedSecond)
        assertEquals(1, repo.getAllBooks().size)
        assertEquals("Найденная книга", repo.getAllBooks().first().title)
    }

    @Test
    fun extractTagFacetsNarrowsMutuallyExclusiveTagsInAndMode() {
        val books = listOf(
            BookEntity(id = 1, title = "Книга 1", author = "А", tagsRuJson = """["Фантастика","Космос"]""", format = "fb2", filePath = "", filename = "1.fb2", addedAt = 1L),
            BookEntity(id = 2, title = "Книга 2", author = "А", tagsRuJson = """["Фантастика","Магия"]""", format = "fb2", filePath = "", filename = "2.fb2", addedAt = 2L),
            BookEntity(id = 3, title = "Книга 3", author = "Б", tagsRuJson = """["Детектив","Нуар"]""", format = "fb2", filePath = "", filename = "3.fb2", addedAt = 3L),
        )
        val included = setOf("Космос")
        val filtered = LibraryCatalogHelper.applyFilters(
            books,
            LibraryFilterState(includedTags = included, tagMatchAll = true),
        )
        val facetsAnd = LibraryCatalogHelper.extractTagFacets(
            allBooks = books,
            filteredBooks = filtered,
            includedTags = included,
            excludedTags = emptySet(),
            tagMatchAll = true,
        )
        val byTag = facetsAnd.associateBy { it.tag }
        assertTrue(byTag["Космос"]!!.isAvailable)
        assertTrue(byTag["Фантастика"]!!.isAvailable)
        assertEquals(1, byTag["Фантастика"]!!.matchedCount)
        assertFalse(byTag["Магия"]!!.isAvailable)
        assertFalse(byTag["Детектив"]!!.isAvailable)
        assertFalse(byTag["Нуар"]!!.isAvailable)

        val facetsOr = LibraryCatalogHelper.extractTagFacets(
            allBooks = books,
            filteredBooks = filtered,
            includedTags = included,
            excludedTags = emptySet(),
            tagMatchAll = false,
        )
        assertTrue(facetsOr.all { it.isAvailable })
    }

    @Test
    fun extractAuthorsAndSeriesSortAlphabeticallyWithFallbacksLast() {
        val books = listOf(
            BookEntity(id = 1, title = "B1", author = "Яковлев", series = "Янтарь", format = "fb2", filePath = "", filename = "1.fb2", addedAt = 1L),
            BookEntity(id = 2, title = "B2", author = "Яковлев", series = "Янтарь", format = "fb2", filePath = "", filename = "2.fb2", addedAt = 2L),
            BookEntity(id = 3, title = "B3", author = "Антонов", series = "Альфа", format = "fb2", filePath = "", filename = "3.fb2", addedAt = 3L),
            BookEntity(id = 4, title = "B4", author = "", series = "", format = "fb2", filePath = "", filename = "4.fb2", addedAt = 4L),
            BookEntity(id = 5, title = "B5", author = "Борисов", series = "Бета", format = "fb2", filePath = "", filename = "5.fb2", addedAt = 5L),
        )
        assertEquals(
            listOf("Антонов" to 1, "Борисов" to 1, "Яковлев" to 2, LibraryCatalogHelper.UNKNOWN_AUTHOR_LABEL to 1),
            LibraryCatalogHelper.extractAuthors(books),
        )
        assertEquals(
            listOf("Альфа" to 1, "Бета" to 1, "Янтарь" to 2, LibraryCatalogHelper.NO_SERIES_LABEL to 1),
            LibraryCatalogHelper.extractSeries(books),
        )
    }

    @Test
    fun deduplicateBooksMergesByHashAndPathReassignsLinksAndDeletesOrphanCovers() = runBlocking {
        val quotesRepo = QuotesRepositoryHelper(db)
        val cover1 = storage.coverFile(1L).apply { writeBytes(byteArrayOf(1, 2)) }
        val cover2 = storage.coverFile(2L).apply { writeBytes(byteArrayOf(3, 4)) }
        val cover3 = storage.coverFile(3L).apply { writeBytes(byteArrayOf(5, 6)) }
        val orphanCover = storage.coverFile(999L).apply { writeBytes(byteArrayOf(9, 9)) }

        val id1 = repo.upsertBook(
            BookEntity(
                title = "Книга",
                format = "fb2",
                filePath = "/books/a.fb2",
                fileHash = "HASH_DUP",
                fileMd5 = "md5_dup",
                coverPath = cover1.absolutePath,
                filename = "a.fb2",
                addedAt = 100L,
                lastOpenedAt = 1000L,
                progressPercent = 10.0,
            )
        )
        val id2 = repo.upsertBook(
            BookEntity(
                title = "Книга (свежая)",
                format = "fb2",
                filePath = "/books/a_copy.fb2",
                fileHash = "hash_dup",
                fileMd5 = "md5_dup",
                coverPath = cover2.absolutePath,
                filename = "a_copy.fb2",
                addedAt = 200L,
                lastOpenedAt = 5000L,
                progressPercent = 50.0,
            )
        )
        val id3 = repo.upsertBook(
            BookEntity(
                title = "Книга (по пути)",
                format = "fb2",
                filePath = "/books/a.fb2",
                fileHash = "",
                coverPath = cover3.absolutePath,
                filename = "a.fb2",
                addedAt = 300L,
                lastOpenedAt = 2000L,
                progressPercent = 20.0,
            )
        )

        // Attach dependent records to duplicate IDs (id1 and id3). Canonical must be id2 (highest lastOpenedAt).
        repo.addBookmark(
            bookId = id1,
            chapterIdx = 1,
            charOffset = 10,
            selector = com.myreader.app.data.model.TextQuoteSelector(anchor = "bm1"),
            excerpt = "закладка 1",
            progressPercent = 10.0,
        )
        val quoteId = quotesRepo.insertQuote(id3, "q-dup-1", "Цитата со старого дубля")
        val tagId = quotesRepo.insertAnchorTag(id1, "t-dup-1", "якорь")
        db.languageDao().insertBookLayer(
            com.myreader.app.data.db.BookLayerEntity(
                bookId = id1,
                layerId = "layer-1",
                createdAt = 100L,
                updatedAt = 100L,
            )
        )
        repo.enqueueSync("upload_po", id1)
        repo.enqueueSync("upload_po", id2)
        repo.enqueueSync("upload_book", id3)

        val removed = repo.deduplicateBooks(storage)
        assertEquals(2, removed)
        val remaining = repo.getAllBooks()
        assertEquals(listOf(id2), remaining.map { it.id })

        // All links reassigned to canonical id2
        assertEquals(1, repo.getBookmarks(id2).size)
        assertEquals(id2, db.quoteDao().getQuoteById(quoteId)?.bookId)
        assertEquals(id2, db.quoteDao().getTagById(tagId)?.anchorBookId)
        assertEquals(id2, db.languageDao().getBookLayerByBookId(id2)?.bookId)
        val queueActions = repo.getPendingSyncQueue().map { it.action to it.bookId }.toSet()
        assertEquals(setOf("upload_po" to id2, "upload_book" to id2), queueActions)

        // Canonical cover survives; duplicate and orphan covers removed
        assertFalse(cover1.exists())
        assertTrue(cover2.exists())
        assertFalse(cover3.exists())
        assertFalse(orphanCover.exists())
    }

    @Test
    fun scanBooksDirectoryConcurrentCallsDoNotCreateDuplicates() = runBlocking {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook>
              <description><title-info><book-title>Параллельная книга</book-title></title-info></description>
              <body><section><title><p>Глава 1</p></title><p>Проверка гонки сканирования.</p></section></body>
            </FictionBook>
        """.trimIndent()
        storage.bookFile("race_book.fb2").writeText(xml, StandardCharsets.UTF_8)

        val importer = BookImporter(storage, repo)
        val results = coroutineScope {
            (1..6).map {
                async(Dispatchers.IO) { importer.scanBooksDirectory() }
            }.awaitAll()
        }

        assertEquals(1, results.sum())
        assertEquals(1, repo.getAllBooks().size)
        assertEquals("Параллельная книга", repo.getAllBooks().first().title)
    }

    @Test
    fun scanBooksDirectoryMigratesCoversToPrivateStorageAndDeletesLegacyDir() = runBlocking {
        val sharedRoot = File(tempFolder.root, "shared_lib")
        val privateFiles = File(tempFolder.root, "private_lib")
        val legacyCovers = File(sharedRoot, "covers").apply { mkdirs() }
        val legacyBookCover = File(legacyCovers, "book_1.jpg").apply { writeBytes(byteArrayOf(11, 22, 33)) }
        File(legacyCovers, "book_99.jpg").apply { writeBytes(byteArrayOf(44, 55)) }

        val splitStorage = AppStorage(
            rootDir = sharedRoot,
            cacheRootDir = File(tempFolder.root, "split_cache"),
            usingSharedBooks = true,
            privateFilesDir = privateFiles,
        ).apply { ensureDirectories(migrateLegacyCovers = false) }

        val id = repo.upsertBook(
            BookEntity(
                title = "С обложкой",
                format = "fb2",
                filePath = splitStorage.bookFile("missing.fb2").absolutePath,
                coverPath = legacyBookCover.absolutePath,
                filename = "missing.fb2",
                addedAt = 100L,
            )
        )

        val importer = BookImporter(splitStorage, repo)
        importer.scanBooksDirectory()

        val updated = repo.getBookById(id)!!
        val expectedPrivate = splitStorage.coverFile(id)
        assertEquals(expectedPrivate.absolutePath, updated.coverPath)
        assertTrue(expectedPrivate.isFile)
        assertEquals(3, expectedPrivate.readBytes().size)
        assertFalse(File(splitStorage.coversDir, "book_99.jpg").exists())
        assertFalse(legacyCovers.exists())
        assertTrue(File(splitStorage.backgroundsDir, ".nomedia").isFile)
    }

    private class QuotesRepositoryHelper(private val db: MyReaderDatabase) {
        suspend fun insertQuote(bookId: Long, uuid: String, text: String): Long =
            db.quoteDao().insertQuote(
                com.myreader.app.data.db.QuoteEntity(
                    uuid = uuid,
                    bookId = bookId,
                    text = text,
                    createdAt = 100L,
                    updatedAt = 100L,
                )
            )

        suspend fun insertAnchorTag(bookId: Long, uuid: String, name: String): Long =
            db.quoteDao().insertTag(
                com.myreader.app.data.db.QuoteTagEntity(
                    uuid = uuid,
                    name = name,
                    normalizedName = name.lowercase(),
                    isAnchor = 1,
                    anchorBookId = bookId,
                    anchorBookMd5 = "md5_dup",
                    createdAt = 100L,
                    updatedAt = 100L,
                )
            )
    }
}
