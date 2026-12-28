package com.myreader.app.opds

import android.app.Application
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.nio.charset.StandardCharsets
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class OpdsClientTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    @Test
    fun parseAtomFeedExtractsNavigationBooksAndSearch() {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <feed xmlns="http://www.w3.org/2005/Atom">
              <title>Флибуста: Новинки</title>
              <link rel="search" type="application/atom+xml" href="/opds/search?searchTerm={searchTerms}" />
              <link rel="next" href="/opds/new/1" />
              <entry>
                <id>tag:nav:1</id>
                <title>По авторам</title>
                <content>Алфавитный указатель</content>
                <link rel="subsection" type="application/atom+xml;profile=opds-catalog" href="/opds/authors" />
              </entry>
              <entry>
                <id>tag:book:42</id>
                <title>Записки архивариуса</title>
                <author><name>Иван Петров</name></author>
                <summary>&lt;p&gt;Исторический роман&lt;/p&gt;</summary>
                <link rel="http://opds-spec.org/acquisition" type="application/fb2+zip" href="/b/42/fb2" />
              </entry>
            </feed>
        """.trimIndent()

        val feed = OpdsClient.parseAtomFeed(
            bytes = xml.toByteArray(StandardCharsets.UTF_8),
            baseUrl = "https://flibusta.is/opds",
        )

        assertEquals("Флибуста: Новинки", feed.title)
        assertEquals("https://flibusta.is/opds/search?searchTerm={searchTerms}", feed.searchHref)
        assertEquals("https://flibusta.is/opds/new/1", feed.nextHref)
        assertEquals(2, feed.entries.size)

        val nav = feed.entries[0]
        assertEquals("https://flibusta.is/opds/authors", nav.navigationHref)
        assertNull(nav.acquisitionHref)

        val book = feed.entries[1]
        assertEquals("Записки архивариуса", book.title)
        assertEquals("Иван Петров", book.author)
        assertEquals("Исторический роман", book.summary)
        assertEquals("https://flibusta.is/b/42/fb2", book.acquisitionHref)
        assertNotNull(book.acquisitionMime)
    }

    @Test
    fun parseAtomFeedAcceptsLibrusecSearchTemplateWithOsdxMime() {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <feed xmlns="http://www.w3.org/2005/Atom">
              <title>Либрусек</title>
              <link href="http://lib.rus.ec/searchopds?ask={searchTerms}" rel="search" type="application/opensearchdescription+xml;profile=opds-catalog;kind=navigation" />
            </feed>
        """.trimIndent()

        val feed = OpdsClient.parseAtomFeed(
            bytes = xml.toByteArray(StandardCharsets.UTF_8),
            baseUrl = "http://lib.rus.ec/opds",
        )
        assertEquals("http://lib.rus.ec/searchopds?ask={searchTerms}", feed.searchHref)
        assertEquals(
            "http://lib.rus.ec/searchopds?ask=%D0%9F%D0%B0%D0%BD%D0%BE%D0%B2",
            OpdsClient.buildSearchUrl(feed.searchHref!!, "Панов"),
        )
        assertEquals(
            "https://flibusta.is/opds/search?searchTerm=%D0%9F%D0%B0%D0%BD%D0%BE%D0%B2",
            OpdsClient.buildSearchUrl("https://flibusta.is/opds/search?searchTerm={searchTerms?}&page={startPage?}", "Панов"),
        )
    }

    @Test
    fun defaultLibrusecUsesHttpAndMigratesSavedHttpsUrl() = runTest {
        val librusecDefault = DefaultOpdsCatalogs.presets.first { it.id == "librusec" }
        assertEquals("http://lib.rus.ec/opds", librusecDefault.url)

        val ctx = ApplicationProvider.getApplicationContext<android.content.Context>()
        val db = Room.inMemoryDatabaseBuilder(ctx, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        try {
            val storage = AppStorage(tempFolder.newFolder("root"), tempFolder.newFolder("cache")).apply {
                ensureDirectories()
            }
            val repo = LibraryRepository(db, storage = storage)
            val client = OpdsClient(repo, storage, BookImporter(storage, repo))
            client.saveCatalogs(
                listOf(
                    OpdsCatalogConfig(id = "flibusta", name = "Флибуста", url = "https://flibusta.is/opds"),
                    OpdsCatalogConfig(id = "librusec", name = "Либрусек", url = "https://lib.rus.ec/opds"),
                )
            )
            val loaded = client.getCatalogs()
            assertEquals("http://lib.rus.ec/opds", loaded.first { it.id == "librusec" }.url)
        } finally {
            db.close()
        }
    }

    @Test
    fun parseAtomFeedAndDetectExtensionSupportEpubDownloads() {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <feed xmlns="http://www.w3.org/2005/Atom">
              <title>EPUB Каталог</title>
              <entry>
                <id>tag:book:99</id>
                <title>Книга в EPUB</title>
                <author><name>Анна Тест</name></author>
                <link rel="http://opds-spec.org/acquisition" type="application/epub+zip" href="/b/99/epub" />
              </entry>
            </feed>
        """.trimIndent()

        val feed = OpdsClient.parseAtomFeed(
            bytes = xml.toByteArray(StandardCharsets.UTF_8),
            baseUrl = "https://catalog.example/opds",
        )
        assertEquals(1, feed.entries.size)
        val entry = feed.entries.first()
        assertEquals("https://catalog.example/b/99/epub", entry.acquisitionHref)
        assertEquals("application/epub+zip", entry.acquisitionMime)

        val epubBytes = ByteArrayOutputStream().apply {
            ZipOutputStream(this).use { zos ->
                zos.putNextEntry(ZipEntry("META-INF/container.xml"))
                zos.write("<container/>".toByteArray(StandardCharsets.UTF_8))
                zos.closeEntry()
            }
        }.toByteArray()

        val fb2ZipBytes = ByteArrayOutputStream().apply {
            ZipOutputStream(this).use { zos ->
                zos.putNextEntry(ZipEntry("book.fb2"))
                zos.write("<FictionBook/>".toByteArray(StandardCharsets.UTF_8))
                zos.closeEntry()
            }
        }.toByteArray()

        val client = createClientForUnitHelper()
        try {
            assertEquals(
                ".epub",
                client.first.detectExtension("Книга", "https://catalog.example/b/99/download", "application/zip", "", epubBytes),
            )
            assertEquals(
                ".fb2.zip",
                client.first.detectExtension("Книга", "https://catalog.example/b/99/download", "application/zip", "", fb2ZipBytes),
            )
        } finally {
            client.second.close()
        }
    }

    @Test
    fun qa6_parseAtomFeedHandlesBomNestedXhtmlAndSkipsBuyLinks() {
        val bom = byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte())
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <feed xmlns="http://www.w3.org/2005/Atom">
              <title>Тестовая лента</title>
              <link rel="search" href="/search/{searchTerms}" />
              <entry>
                <id>tag:book:buy-and-free</id>
                <title>Книга с XHTML</title>
                <summary type="xhtml"><div xmlns="http://www.w3.org/1999/xhtml"><p>Первый абзац.</p><p>Второй абзац.</p></div></summary>
                <link rel="http://opds-spec.org/acquisition/buy" type="text/html" href="/buy/1" />
                <link rel="http://opds-spec.org/acquisition/open-access" type="application/fb2+zip" href="/dl/1" />
              </entry>
              <entry>
                <id>tag:book:buy-only</id>
                <title>Только покупка</title>
                <link rel="http://opds-spec.org/acquisition/buy" type="application/epub+zip" href="/buy/2" />
              </entry>
            </feed>
        """.trimIndent().toByteArray(StandardCharsets.UTF_8)

        val feed = OpdsClient.parseAtomFeed(bom + xml, "https://catalog.example/opds")
        assertEquals("Тестовая лента", feed.title)
        assertEquals(2, feed.entries.size)
        assertEquals("Первый абзац. Второй абзац.", feed.entries[0].summary)
        assertEquals("https://catalog.example/dl/1", feed.entries[0].acquisitionHref)
        assertNull(feed.entries[1].acquisitionHref)

        // Path placeholder uses %20 instead of +
        assertEquals(
            "https://catalog.example/search/%D0%A1%D0%B5%D1%80%D0%B8%D1%8F%201",
            OpdsClient.buildSearchUrl(feed.searchHref!!, "Серия 1"),
        )
    }

    @Test
    fun qa6_validationHtmlDetectionAndLimits() {
        assertEquals("https://example.org/opds", OpdsClient.validateHttpUrl("https://example.org/opds"))
        val badScheme = runCatching { OpdsClient.validateHttpUrl("file:///etc/passwd") }
        assertEquals(true, badScheme.isFailure)
        val badJs = runCatching { OpdsClient.validateHttpUrl("javascript:alert(1)") }
        assertEquals(true, badJs.isFailure)

        assertEquals(true, OpdsClient.looksLikeHtml("<!DOCTYPE html><html><body>Login</body></html>".toByteArray(), "text/html"))
        assertEquals(true, OpdsClient.looksLikeHtml("  <html><body>Blocked</body></html>".toByteArray(), "application/octet-stream"))
        assertEquals(false, OpdsClient.looksLikeHtml("<?xml version=\"1.0\"?><FictionBook/>".toByteArray(), "application/fb2"))

        val overLimit = runCatching {
            OpdsClient.readBytesLimited(ByteArrayInputStream(ByteArray(32)), 16L)
        }
        assertEquals(true, overLimit.isFailure)

        val randomZip = ByteArrayOutputStream().apply {
            ZipOutputStream(this).use { zos ->
                zos.putNextEntry(ZipEntry("readme.txt"))
                zos.write("not a book".toByteArray(StandardCharsets.UTF_8))
                zos.closeEntry()
            }
        }.toByteArray()
        val (client, db) = createClientForUnitHelper()
        try {
            val badZip = runCatching {
                client.detectExtension("archive", "https://catalog.example/file.zip", "application/zip", "application/zip", randomZip)
            }
            assertEquals(true, badZip.isFailure)
        } finally {
            db.close()
        }
    }

    private fun createClientForUnitHelper(): Pair<OpdsClient, MyReaderDatabase> {
        val ctx = ApplicationProvider.getApplicationContext<android.content.Context>()
        val db = Room.inMemoryDatabaseBuilder(ctx, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        val storage = AppStorage(tempFolder.newFolder("opds_root"), tempFolder.newFolder("opds_cache")).apply {
            ensureDirectories()
        }
        val repo = LibraryRepository(db, storage = storage)
        return OpdsClient(repo, storage, BookImporter(storage, repo)) to db
    }
}
