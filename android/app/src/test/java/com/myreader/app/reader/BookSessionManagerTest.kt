package com.myreader.app.reader

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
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
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class BookSessionManagerTest {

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

    private fun writeSampleFb2(): File {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
              <description>
                <title-info>
                  <author><first-name>Иван</first-name><last-name>Архивариус</last-name></author>
                  <book-title>Секретер и Перо</book-title>
                </title-info>
              </description>
              <body>
                <section>
                  <title><p>Глава 1</p></title>
                  <p>Старый архивариус открыл заветную шкатулку и достал золотое перо.</p>
                </section>
                <section>
                  <title><p>Глава 2</p></title>
                  <p>На столе лежала карта библиотеки с пометками<a l:href="#n1" type="note">[1]</a> на полях.</p>
                </section>
              </body>
              <body name="notes">
                <section id="n1">
                  <title><p>1</p></title>
                  <p>Карта составлена в 1894 году.</p>
                </section>
              </body>
            </FictionBook>
        """.trimIndent()
        return storage.bookFile("sample.fb2").apply {
            writeText(xml, StandardCharsets.UTF_8)
        }
    }

    @Test
    fun sessionManagerCachesBookExtractsChaptersFootnotesSearchAndFonts() {
        val file = writeSampleFb2()
        val parsed = sessionManager.openBook(1L, file)
        assertEquals("Секретер и Перо", parsed.title)
        assertNotNull(sessionManager.getCachedBook(1L))
        assertNotNull(sessionManager.getChapter(1L, 0))

        val note = sessionManager.getFootnote(1L, "n1")
        assertNotNull(note)
        assertTrue(note!!.text.contains("1894"))

        val hits = sessionManager.searchInBook(1L, "золотое перо")
        assertEquals(1, hits.size)
        assertEquals(0, hits.first().chapterIdx)
        assertTrue(hits.first().selector.anchor.contains("золотое перо"))

        File(storage.fontsDir, "Piazzolla.ttf").writeBytes(byteArrayOf(0, 1, 0, 0))
        File(storage.fontsDir, "Cormorant.otf").writeBytes(byteArrayOf(0, 1, 0, 0))
        File(storage.fontsDir, "readme.txt").writeText("ignore")
        val fonts = sessionManager.listCustomFonts()
        assertEquals(2, fonts.size)
        assertEquals("https://appassets.androidplatform.net/fonts/Cormorant.otf", fonts[0].url)
        assertEquals("opentype", fonts[0].format)
        assertEquals("truetype", fonts[1].format)
    }

    @Test
    fun readerControllerRestoresSavedTextQuoteSelectorAcrossReopen() = runBlocking {
        val file = writeSampleFb2()
        val bookId = repo.upsertBook(
            BookEntity(
                title = "Секретер и Перо",
                author = "Иван Архивариус",
                format = "fb2",
                filePath = file.absolutePath,
                filename = file.name,
                addedAt = 1000L,
            )
        )

        val scope1 = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val controller1 = ReaderController(repo, sessionManager, scope1)
        controller1.openBook(bookId)

        // Wait briefly for IO coroutine
        repeat(20) {
            if (!controller1.uiState.value.isLoading) return@repeat
            delay(25L)
        }

        val selector = TextQuoteSelector(
            prefix = "лежала ",
            anchor = "карта библиотеки",
            suffix = " с пометками",
        )
        controller1.onBridgeReady()
        controller1.onPositionChanged(
            PositionPayload(
                chapterIdx = 1,
                charOffset = 18,
                textAnchor = selector,
                progressPercent = 62.5,
                pageIndex = 0,
                totalPages = 1,
                statusLabel = "Стр. 1 / 1",
            )
        )
        controller1.flushProgress(recordHistory = true)
        delay(80L)
        scope1.cancel()

        // Reopen with a new controller and verify restoreJson carries the exact anchor
        val scope2 = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val controller2 = ReaderController(repo, sessionManager, scope2)
        controller2.openBook(bookId)
        repeat(20) {
            if (!controller2.uiState.value.isLoading) return@repeat
            delay(25L)
        }
        controller2.onBridgeReady()
        val req = controller2.uiState.value.pendingRenderRequest
        assertNotNull(req)
        assertEquals(1, controller2.uiState.value.currentChapterIdx)
        assertTrue(req!!.restoreJson.contains("карта библиотеки"))
        assertTrue(req.restoreJson.contains("\"charOffset\":18"))
        scope2.cancel()
    }

    @Test
    fun importerAndSessionManagerOpenSearchAndCacheEpubBooks() = runBlocking {
        val epubFile = storage.bookFile("archivist_test.epub")
        val pngBytes = byteArrayOf(
            0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
            0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
            0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x03,
            0x08, 0x06, 0x00, 0x00, 0x00, 0x72, 0xB6.toByte(), 0x0D, 0x24,
            0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44,
            0xAE.toByte(), 0x42, 0x60, 0x82.toByte(),
        )
        ZipOutputStream(epubFile.outputStream()).use { zos ->
            fun put(name: String, text: String) {
                zos.putNextEntry(ZipEntry(name))
                zos.write(text.toByteArray(StandardCharsets.UTF_8))
                zos.closeEntry()
            }
            put(
                "META-INF/container.xml",
                """<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"""
            )
            put(
                "OEBPS/content.opf",
                """<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>EPUB Хроника</dc:title><dc:creator>Иван Архивариус</dc:creator><meta name="cover" content="cov"/></metadata><manifest><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="cov" href="img/cover.png" media-type="image/png"/><item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/></manifest><spine toc="ncx"><itemref idref="c1"/></spine></package>"""
            )
            put(
                "OEBPS/toc.ncx",
                """<?xml version="1.0" encoding="utf-8"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><navMap><navPoint id="n1" playOrder="1"><navLabel><text>Глава первая</text></navLabel><content src="ch1.xhtml"/></navPoint></navMap></ncx>"""
            )
            zos.putNextEntry(ZipEntry("OEBPS/img/cover.png"))
            zos.write(pngBytes)
            zos.closeEntry()
            put(
                "OEBPS/ch1.xhtml",
                """<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Глава первая</h1><p>В шкатулке лежало серебряное перо и старинная карта.</p><img src="img/cover.png"/></body></html>"""
            )
        }

        val importer = BookImporter(storage, repo)
        val scanned = importer.scanBooksDirectory()
        assertEquals(1, scanned)

        val books = repo.getAllBooks()
        assertEquals(1, books.size)
        val book = books.first()
        assertEquals("epub", book.format)
        assertEquals("EPUB Хроника", book.title)
        assertTrue(book.coverPath.isNotBlank() && File(book.coverPath).exists())

        val parsed = sessionManager.openBook(book.id, File(book.filePath))
        assertEquals("epub", parsed.format)
        assertEquals(1, parsed.chapters.size)
        assertTrue(File(storage.bookMediaDir(book.id), "asset_0001.png").exists())

        val hits = sessionManager.searchInBook(book.id, "серебряное перо")
        assertEquals(1, hits.size)
        assertEquals(0, hits.first().chapterIdx)
    }
}
