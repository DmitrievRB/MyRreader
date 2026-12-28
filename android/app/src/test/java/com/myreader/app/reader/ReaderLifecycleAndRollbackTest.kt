package com.myreader.app.reader

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.db.ReadingHistoryEntity
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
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
class ReaderLifecycleAndRollbackTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LibraryRepository
    private lateinit var storage: AppStorage
    private lateinit var sessionManager: BookSessionManager
    private lateinit var importer: BookImporter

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
        importer = BookImporter(storage, repo)
    }

    @After
    fun tearDown() {
        db.close()
    }

    private fun writeTwoChapterFb2(name: String): File {
        val file = File(tempFolder.root, name)
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
              <description><title-info>
                <author><first-name>Лев</first-name><last-name>Толстой</last-name></author>
                <book-title>Рассказы</book-title>
              </title-info></description>
              <body>
                <section>
                  <title><p>Глава 1</p></title>
                  <p>Первая глава для проверки отката позиции и кэша сессий.</p>
                </section>
                <section>
                  <title><p>Глава 2</p></title>
                  <p>Вторая глава содержит дальнейший текст книги.</p>
                </section>
              </body>
            </FictionBook>
        """.trimIndent()
        file.writeText(xml, StandardCharsets.UTF_8)
        return file
    }

    @Test
    fun `rollbackToHistory switches chapter and persists rolled back progress`() = runBlocking {
        val bookId = importer.importDownloadedBook(writeTwoChapterFb2("stories.fb2"), "stories.fb2")
        repo.updateReadingProgress(
            bookId = bookId,
            chapterIdx = 1,
            charOffset = 10,
            selector = TextQuoteSelector(anchor = "Вторая глава"),
            progressPercent = 75.0,
            recordHistory = true,
        )

        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        try {
            val controller = ReaderController(repo, sessionManager, scope)
            controller.openBook(bookId)
            for (i in 0..30) {
                if (!controller.uiState.value.isLoading && controller.uiState.value.parsedBook != null) break
                delay(25)
            }
            controller.onBridgeReady()
            assertEquals(1, controller.uiState.value.currentChapterIdx)

            val historyEntry = ReadingHistoryEntity(
                id = 1L,
                bookId = bookId,
                chapterIdx = 0,
                charOffset = 42,
                textAnchorJson = """{"prefix":"","anchor":"отката позиции","suffix":""}""",
                progressPercent = 12.5,
                source = "local",
                recordedAt = System.currentTimeMillis() - 10_000L,
            )

            controller.rollbackToHistory(historyEntry)
            delay(100)

            assertEquals(0, controller.uiState.value.currentChapterIdx)
            assertNotNull(controller.uiState.value.pendingRenderRequest)

            val updatedBook = repo.getBookById(bookId)!!
            assertEquals(0, updatedBook.chapterIdx)
            assertEquals(42, updatedBook.charOffset)
            assertEquals(12.5, updatedBook.progressPercent, 0.01)
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun `sessionManager trimMemory keeps only active book and clearCache evicts all`() {
        val f1 = writeTwoChapterFb2("book1.fb2")
        val f2 = writeTwoChapterFb2("book2.fb2")

        sessionManager.openBook(101L, f1)
        sessionManager.openBook(102L, f2)
        assertNotNull(sessionManager.getCachedBook(101L))
        assertNotNull(sessionManager.getCachedBook(102L))

        sessionManager.trimMemory(keepBookId = 102L)
        assertNull(sessionManager.getCachedBook(101L))
        assertNotNull(sessionManager.getCachedBook(102L))

        sessionManager.clearCache()
        assertNull(sessionManager.getCachedBook(102L))
    }

    @Test
    fun `getFootnote strips leading hash and listCustomFonts percent-encodes url`() {
        val file = File(tempFolder.root, "notes.fb2")
        file.writeText(
            """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
              <description><title-info><book-title>Сноски</book-title></title-info></description>
              <body>
                <section><p>Текст<a l:href="#n1" type="note">[1]</a></p></section>
              </body>
              <body name="notes">
                <section id="n1"><title><p>1</p></title><p>Пояснение.</p></section>
              </body>
            </FictionBook>
            """.trimIndent(),
            StandardCharsets.UTF_8,
        )
        sessionManager.openBook(201L, file)
        assertNotNull(sessionManager.getFootnote(201L, "n1"))
        assertNotNull(sessionManager.getFootnote(201L, "#n1"))

        val specialFont = File(storage.fontsDir, "Мой шрифт #1.ttf")
        specialFont.writeBytes(byteArrayOf(0, 1, 2))
        val info = sessionManager.listCustomFonts().first { it.fileName == specialFont.name }
        assertEquals(
            "https://appassets.androidplatform.net/fonts/%D0%9C%D0%BE%D0%B9%20%D1%88%D1%80%D0%B8%D1%84%D1%82%20%231.ttf",
            info.url,
        )
    }

    @Test
    fun `jumpToChapter clears activeFootnote`() = runBlocking {
        val file = File(tempFolder.root, "notes_jump.fb2")
        file.writeText(
            """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
              <description><title-info><book-title>Сноски</book-title></title-info></description>
              <body>
                <section><title><p>Гл 1</p></title><p>Текст<a l:href="#n1" type="note">[1]</a></p></section>
                <section><title><p>Гл 2</p></title><p>Другой текст.</p></section>
              </body>
              <body name="notes">
                <section id="n1"><title><p>1</p></title><p>Пояснение.</p></section>
              </body>
            </FictionBook>
            """.trimIndent(),
            StandardCharsets.UTF_8,
        )
        val bookId = importer.importDownloadedBook(file, "notes_jump.fb2")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        try {
            val controller = ReaderController(repo, sessionManager, scope)
            controller.openBook(bookId)
            for (i in 0..30) {
                if (!controller.uiState.value.isLoading && controller.uiState.value.parsedBook != null) break
                delay(25)
            }
            controller.onBridgeReady()
            controller.onFootnoteClick("#n1")
            assertNotNull(controller.uiState.value.activeFootnote)

            controller.jumpToChapter(1)
            assertNull(controller.uiState.value.activeFootnote)
        } finally {
            scope.cancel()
        }
    }
}
