package com.myreader.app.parser

import android.app.Application
import com.myreader.app.parser.hyphen.RussianHyphenator
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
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
class EpubParserTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    // Minimal valid 2x3 PNG (RGBA)
    private val samplePngBytes: ByteArray = byteArrayOf(
        0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
        0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
        0x00, 0x00, 0x00, 0x02, // width = 2
        0x00, 0x00, 0x00, 0x03, // height = 3
        0x08, 0x06, 0x00, 0x00, 0x00, 0x72, 0xB6.toByte(), 0x0D, 0x24,
        0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44,
        0xAE.toByte(), 0x42, 0x60, 0x82.toByte(),
    )

    private fun buildEpubFile(name: String, entries: Map<String, ByteArray>): File {
        val epubFile = File(tempFolder.root, name)
        ZipOutputStream(epubFile.outputStream()).use { zos ->
            for ((entryName, bytes) in entries) {
                zos.putNextEntry(ZipEntry(entryName))
                zos.write(bytes)
                zos.closeEntry()
            }
        }
        return epubFile
    }

    @Test
    fun parsesEpub2WithNcxCoverAssetsSanitizationAndRussianHyphens() {
        val entries = linkedMapOf<String, ByteArray>(
            "mimetype" to "application/epub+zip".toByteArray(StandardCharsets.US_ASCII),
            "META-INF/container.xml" to """
                <?xml version="1.0" encoding="utf-8"?>
                <container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
                  <rootfiles>
                    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
                  </rootfiles>
                </container>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "OEBPS/content.opf" to """
                <?xml version="1.0" encoding="utf-8"?>
                <package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="BookId">
                  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
                    <dc:title>Хроники Архива</dc:title>
                    <dc:creator>Иван Петров</dc:creator>
                    <dc:creator>Мария Соколова</dc:creator>
                    <dc:subject>sf_history</dc:subject>
                    <dc:subject>Приключения</dc:subject>
                    <dc:language>ru</dc:language>
                    <dc:description>&lt;p&gt;Старинная &amp;laquo;книга&amp;raquo; о библиотеке.&lt;/p&gt;</dc:description>
                    <meta name="cover" content="cover-img"/>
                    <meta name="calibre:series" content="Хроники Кабинета"/>
                    <meta name="calibre:series_index" content="4"/>
                  </metadata>
                  <manifest>
                    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
                    <item id="cover-img" href="Images/cover.png" media-type="image/png"/>
                    <item id="fig-img" href="Images/fig%201.png" media-type="image/png"/>
                    <item id="ch1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
                    <item id="ch2" href="Text/ch2.xhtml" media-type="application/xhtml+xml"/>
                  </manifest>
                  <spine toc="ncx">
                    <itemref idref="ch1"/>
                    <itemref idref="ch2"/>
                  </spine>
                </package>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "OEBPS/toc.ncx" to """
                <?xml version="1.0" encoding="utf-8"?>
                <ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
                  <navMap>
                    <navPoint id="np1" playOrder="1">
                      <navLabel><text>Часть I. Введение</text></navLabel>
                      <content src="Text/ch1.xhtml#top"/>
                      <navPoint id="np2" playOrder="2">
                        <navLabel><text>Глава 2. Библиотека</text></navLabel>
                        <content src="Text/ch2.xhtml"/>
                      </navPoint>
                    </navPoint>
                  </navMap>
                </ncx>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "OEBPS/Images/cover.png" to samplePngBytes,
            "OEBPS/Images/fig 1.png" to samplePngBytes,
            "OEBPS/Text/ch1.xhtml" to """
                <?xml version="1.0" encoding="utf-8"?>
                <html xmlns="http://www.w3.org/1999/xhtml" xmlns:xlink="http://www.w3.org/1999/xlink">
                  <head>
                    <style>body { color: red; }</style>
                    <script>alert(1)</script>
                  </head>
                  <body>
                    <h1>Введение</h1>
                    <p onclick="evil()">Архивариус налил молоко и открыл фолиант.</p>
                    <a href="javascript:alert(2)">Опасная ссылка</a>
                    <img src="../Images/fig%201.png" alt="fig"/>
                  </body>
                </html>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "OEBPS/Text/ch2.xhtml" to """
                <?xml version="1.0" encoding="utf-8"?>
                <html xmlns="http://www.w3.org/1999/xhtml" xmlns:xlink="http://www.w3.org/1999/xlink">
                  <body>
                    <p>Вторая глава с иллюстрацией.</p>
                    <svg viewBox="0 0 2 3"><image xlink:href="../Images/cover.png" width="2" height="3"/></svg>
                  </body>
                </html>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
        )

        val epubFile = buildEpubFile("sample_epub2.epub", entries)
        val mediaDir = File(tempFolder.root, "media_out")
        val parsed = EpubParser.parseFile(epubFile, bookId = 7L, mediaOutputDir = mediaDir)

        assertEquals("epub", parsed.format)
        assertEquals("Хроники Архива", parsed.title)
        assertEquals("Иван Петров, Мария Соколова", parsed.author)
        assertEquals("Хроники Кабинета", parsed.series)
        assertEquals(4, parsed.seriesIndex)
        assertEquals("ru", parsed.lang)
        assertEquals(listOf("sf_history", "Приключения"), parsed.genres)
        assertEquals("Старинная «книга» о библиотеке.", parsed.annotation)

        assertNotNull(parsed.coverAsset)
        assertEquals(2, parsed.coverAsset!!.width)
        assertEquals(3, parsed.coverAsset!!.height)
        assertNull("Streaming to disk must not retain bytes in RAM", parsed.coverAsset!!.bytes)
        assertTrue(parsed.coverAsset!!.file!!.exists())

        assertEquals(2, parsed.toc.size)
        assertEquals("Часть I. Введение", parsed.toc[0].title)
        assertEquals(0, parsed.toc[0].level)
        assertEquals(0, parsed.toc[0].chapterIdx)
        assertEquals("Глава 2. Библиотека", parsed.toc[1].title)
        assertEquals(1, parsed.toc[1].level)
        assertEquals(1, parsed.toc[1].chapterIdx)

        assertEquals(2, parsed.chapters.size)
        val ch0 = parsed.chapters[0]
        assertEquals("Часть I. Введение", ch0.title)
        assertFalse(ch0.html.contains("<script>"))
        assertFalse(ch0.html.contains("<style>"))
        assertFalse(ch0.html.contains("onclick="))
        assertFalse(ch0.html.contains("javascript:"))
        assertTrue(ch0.html.contains("""src="https://appassets.androidplatform.net/book-media/7/asset_0001.png""""))
        assertTrue(ch0.html.contains("""width="2" height="3""""))
        assertTrue(ch0.html.contains("""loading="lazy""""))
        assertTrue(ch0.html.contains("мо&shy;ло&shy;ко"))
        assertFalse(ch0.plainText.contains("&shy;"))
        assertFalse(ch0.plainText.contains(RussianHyphenator.SOFT_HYPHEN))
        assertTrue(File(mediaDir, "asset_0001.png").exists())

        val ch1 = parsed.chapters[1]
        assertEquals("Глава 2. Библиотека", ch1.title)
        assertTrue(ch1.html.contains("""<img src="https://appassets.androidplatform.net/book-media/7/asset_0002.png""""))
        assertTrue(File(mediaDir, "asset_0002.png").exists())
        assertEquals(0, ch0.startChar)
        assertEquals(ch0.charLength, ch1.startChar)
        assertEquals(100.0, ch1.endPct, 0.001)
    }

    @Test
    fun parsesEpub3NavWithCollectionsEntitiesAndCoverProperty() {
        val entries = linkedMapOf<String, ByteArray>(
            "META-INF/container.xml" to """
                <?xml version="1.0"?>
                <container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
                  <rootfiles><rootfile full-path="package.opf" media-type="application/oebps-package+xml"/></rootfiles>
                </container>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "package.opf" to """
                <?xml version="1.0" encoding="utf-8"?>
                <package xmlns="http://www.idpf.org/2007/opf" version="3.0">
                  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
                    <dc:title>EPUB3 Книга</dc:title>
                    <dc:creator>Автор Три</dc:creator>
                    <meta property="belongs-to-collection">Цикл Эпохи</meta>
                    <meta property="group-position">2</meta>
                  </metadata>
                  <manifest>
                    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
                    <item id="cov" href="cover.png" media-type="image/png" properties="cover-image"/>
                    <item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/>
                    <item id="c2" href="c2.xhtml" media-type="application/xhtml+xml"/>
                  </manifest>
                  <spine>
                    <itemref idref="c1"/>
                    <itemref idref="c2"/>
                  </spine>
                </package>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "nav.xhtml" to """
                <?xml version="1.0" encoding="utf-8"?>
                <html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
                  <body>
                    <nav epub:type="toc">
                      <ol>
                        <li>
                          <a href="c1.xhtml">Пролог</a>
                          <ol>
                            <li><a href="c2.xhtml#sec">Основная часть</a></li>
                          </ol>
                        </li>
                      </ol>
                    </nav>
                    <nav epub:type="landmarks">
                      <ol><li><a href="c1.xhtml">Начало чтения</a></li></ol>
                    </nav>
                  </body>
                </html>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "cover.png" to samplePngBytes,
            "c1.xhtml" to """
                <!DOCTYPE html>
                <html><head><title>Prologue</title></head>
                <body><p>&laquo;Привет&raquo;&nbsp;&mdash; тест&#169; программирование.</p></body></html>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "c2.xhtml" to """
                <html><body><h2>Глава</h2><p>Продолжение&hellip;</p></body></html>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
        )

        val epubFile = buildEpubFile("sample_epub3.epub", entries)
        val parsed = EpubParser.parseFile(epubFile)

        assertEquals("EPUB3 Книга", parsed.title)
        assertEquals("Цикл Эпохи", parsed.series)
        assertEquals(2, parsed.seriesIndex)
        assertNotNull(parsed.coverAsset)
        assertNotNull("coverAsset without mediaOutputDir should carry bytes", parsed.coverAsset!!.bytes)

        assertEquals(listOf("Пролог", "Основная часть"), parsed.toc.map { it.title })
        assertEquals(listOf(0, 1), parsed.toc.map { it.level })
        assertEquals(listOf(0, 1), parsed.toc.map { it.chapterIdx })

        assertTrue(parsed.chapters[0].plainText.contains("«Привет»\u00A0— тест© программирование."))
        assertTrue(parsed.chapters[0].html.contains("про&shy;грам&shy;ми&shy;ро&shy;ва&shy;ние"))
        assertTrue(parsed.chapters[1].plainText.contains("Продолжение…"))
    }

    @Test
    fun handlesSelfClosingRawTextTagsFb2SequenceAndSplitsOversizedChapters() {
        val longBody = buildString {
            repeat(1600) {
                append("<p class=\"p1\">Длинный абзац текста на русском языке с переносом слова программирование и молоко для проверки разбивки.</p>")
            }
        }
        val entries = linkedMapOf<String, ByteArray>(
            "META-INF/container.xml" to """
                <?xml version="1.0"?>
                <container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
                  <rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
                </container>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "OPS/content.opf" to """
                <?xml version="1.0" encoding="utf-8"?>
                <package xmlns="http://www.idpf.org/2007/opf" version="2.0">
                  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
                    <dc:title>Книга с self-closing title</dc:title>
                    <dc:creator>Тест Автор</dc:creator>
                    <meta name="FB2.book-info.sequence" content="Мой Цикл; number=7"/>
                  </metadata>
                  <manifest>
                    <item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
                  </manifest>
                  <spine><itemref idref="ch1"/></spine>
                </package>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
            "OPS/ch1.xhtml" to """
                <?xml version="1.0" encoding="UTF-8"?>
                <html xmlns="http://www.w3.org/1999/xhtml">
                <head><title/><link rel="stylesheet" href="style.css" type="text/css"/></head>
                <body><span id="id1"><div class="title1"><p>Глава 14</p></div>$longBody</span></body>
                </html>
            """.trimIndent().toByteArray(StandardCharsets.UTF_8),
        )

        val epubFile = buildEpubFile("fb2epub_split.epub", entries)
        val parsed = EpubParser.parseFile(epubFile)

        assertEquals("Мой Цикл", parsed.series)
        assertEquals(7, parsed.seriesIndex)
        assertTrue("Expected wrapped span chapter to split into >= 2 chapters", parsed.chapters.size >= 2)
        assertTrue(parsed.chapters[0].plainText.contains("Глава 14"))
        assertTrue(parsed.chapters[0].html.contains("&shy;"))
        assertEquals(0, parsed.chapters[0].startChar)
        assertEquals(parsed.chapters[0].charLength, parsed.chapters[1].startChar)
        assertEquals(100.0, parsed.chapters.last().endPct, 0.001)
    }

    @Test
    fun resolvesRelativeZipPathsAndUrlEscapes() {
        assertEquals("OEBPS/Images/pic.png", EpubParser.resolveZipPath("OEBPS/Text", "../Images/pic.png"))
        assertEquals("Images/pic.png", EpubParser.resolveZipPath("", "Images/./pic.png"))
        assertEquals("OEBPS/Images/pic 1+2.png", EpubParser.unescapePath("OEBPS/Images/pic%201+2.png"))
        assertEquals("OEBPS/Глава 1.xhtml", EpubParser.unescapePath("OEBPS/%D0%93%D0%BB%D0%B0%D0%B2%D0%B0%201.xhtml"))
    }
}
