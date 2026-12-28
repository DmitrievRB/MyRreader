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
import java.io.ByteArrayOutputStream
import java.io.File
import java.nio.charset.Charset
import java.nio.charset.StandardCharsets
import java.util.Base64
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class Fb2ParserTest {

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

    private fun buildRichFb2Xml(encodingDecl: String = "utf-8"): String {
        val b64Png = Base64.getEncoder().encodeToString(samplePngBytes)
        return """
            <?xml version="1.0" encoding="$encodingDecl"?>
            <FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
              <description>
                <title-info>
                  <genre>sf_history</genre>
                  <genre>prose_classic</genre>
                  <author>
                    <first-name>Иван</first-name>
                    <middle-name>Петрович</middle-name>
                    <last-name>Архивариус</last-name>
                  </author>
                  <author>
                    <nickname>Летописец</nickname>
                  </author>
                  <book-title>Хроники Кабинета</book-title>
                  <annotation><p>История &laquo;старинной&raquo; библиотеки &mdash; тест&nbsp;сносок.</p></annotation>
                  <lang>ru</lang>
                  <sequence name="Архивы" number="3"/>
                  <coverpage><image l:href="#cover.png"/></coverpage>
                </title-info>
              </description>
              <body>
                <section>
                  <title><p>Часть первая</p></title>
                  <section>
                    <title><p>Глава 1</p></title>
                    <p>Старый архивариус сидел в кресле у окна, и пыль танцевала вокруг его седых волос, как миллионы маленьких звезд.</p>
                    <p>Он бережно открыл страницы<a l:href="#n1" type="note">[1]</a> и увидел иллюстрацию.</p>
                    <image l:href="#pic1.png"/>
                  </section>
                </section>
              </body>
              <body name="notes">
                <section id="n1">
                  <title><p>1</p></title>
                  <p>Пергамент XVI века из собрания фонда.</p>
                </section>
              </body>
              <binary id="cover.png" content-type="image/png">$b64Png</binary>
              <binary id="pic1.png" content-type="image/png">$b64Png</binary>
            </FictionBook>
        """.trimIndent()
    }

    @Test
    fun parsesUtf8Fb2AndZipWithMetadataFootnotesMediaAndHyphens() {
        val xml = buildRichFb2Xml("utf-8")
        val mediaDir = File(tempFolder.root, "media_out")
        val fb2File = File(tempFolder.root, "book.fb2").apply {
            writeText(xml, StandardCharsets.UTF_8)
        }

        val parsed = Fb2Parser.parseFile(fb2File, bookId = 42L, mediaOutputDir = mediaDir)
        assertEquals("fb2", parsed.format)
        assertEquals("Хроники Кабинета", parsed.title)
        assertEquals("Иван Петрович Архивариус, Летописец", parsed.author)
        assertEquals("Архивы", parsed.series)
        assertEquals(3, parsed.seriesIndex)
        assertEquals("ru", parsed.lang)
        assertEquals(listOf("sf_history", "prose_classic"), parsed.genres)
        assertTrue(parsed.annotation.contains("История"))

        assertNotNull(parsed.coverAsset)
        assertEquals(2, parsed.coverAsset!!.width)
        assertEquals(3, parsed.coverAsset!!.height)
        assertNull("Streaming to disk must not retain binary bytes in RAM", parsed.coverAsset!!.bytes)
        assertTrue(parsed.coverAsset!!.file!!.exists())

        // Title-only "Часть первая" should merge into "Глава 1" chapter and preserve both TOC entries (+ notes TOC)
        assertEquals(listOf("Часть первая", "Глава 1", "1"), parsed.toc.map { it.title })

        val ch0 = parsed.chapters.first()
        assertTrue(ch0.html.contains(RussianHyphenator.SOFT_HYPHEN_ENTITY))
        assertFalse(ch0.plainText.contains(RussianHyphenator.SOFT_HYPHEN))
        assertTrue(ch0.html.contains("""data-note-id="n1""""))
        assertTrue(ch0.html.contains("""https://appassets.androidplatform.net/book-media/42/asset-0001.png"""))
        assertTrue(ch0.html.contains("""width="2" height="3""""))

        val note = parsed.notes["n1"]
        assertNotNull(note)
        assertTrue(note!!.text.contains("Пергамент XVI века"))

        // Also verify .fb2.zip
        val zipFile = File(tempFolder.root, "book.fb2.zip")
        ZipOutputStream(zipFile.outputStream()).use { zos ->
            zos.putNextEntry(ZipEntry("nested/book.fb2"))
            zos.write(xml.toByteArray(StandardCharsets.UTF_8))
            zos.closeEntry()
        }
        val parsedZip = Fb2Parser.parseFile(zipFile, bookId = 42L, mediaOutputDir = mediaDir)
        assertEquals("fb2.zip", parsedZip.format)
        assertEquals("Хроники Кабинета", parsedZip.title)
    }

    @Test
    fun parsesWindows1251Koi8rUtf16AndBrokenHeadersWithControlChars() {
        val cp1251 = Charset.forName("windows-1251")
        val koi8r = Charset.forName("KOI8-R")

        // 1. Valid Windows-1251 with illegal control char 0x0B
        val xml1251 = buildRichFb2Xml("windows-1251").replace("Хроники", "Хро\u000Bники")
        val parsed1251 = Fb2Parser.parseStream(
            input = xml1251.toByteArray(cp1251).inputStream(),
            fallbackTitle = "fallback",
        )
        assertEquals("Хроники Кабинета", parsed1251.title)

        // 2. Valid KOI8-R
        val xmlKoi8 = buildRichFb2Xml("koi8-r")
        val parsedKoi8 = Fb2Parser.parseStream(
            input = xmlKoi8.toByteArray(koi8r).inputStream(),
            fallbackTitle = "fallback",
        )
        assertEquals("Хроники Кабинета", parsedKoi8.title)

        // 3. UTF-16 LE with BOM
        val bom = byteArrayOf(0xFF.toByte(), 0xFE.toByte())
        val utf16Bytes = bom + buildRichFb2Xml("utf-16").toByteArray(StandardCharsets.UTF_16LE)
        val parsedUtf16 = Fb2Parser.parseStream(
            input = utf16Bytes.inputStream(),
            fallbackTitle = "fallback",
        )
        assertEquals("Хроники Кабинета", parsedUtf16.title)

        // 4. Broken header: UTF-8 bytes claiming windows-1251
        val brokenUtf8 = buildRichFb2Xml("windows-1251").toByteArray(StandardCharsets.UTF_8)
        val parsedBroken1 = Fb2Parser.parseStream(brokenUtf8.inputStream(), "fallback")
        assertEquals("Хроники Кабинета", parsedBroken1.title)

        // 5. Broken header: CP1251 bytes claiming utf-8
        val brokenCp1251 = buildRichFb2Xml("utf-8").toByteArray(cp1251)
        val parsedBroken2 = Fb2Parser.parseStream(brokenCp1251.inputStream(), "fallback")
        assertEquals("Хроники Кабинета", parsedBroken2.title)
    }

    @Test
    fun splitsOversizedSectionsIntoSequentialChapters() {
        val longParagraph = "<p>" + "Архивариус открыл старинную книгу и прочитал длинную главу о библиотеке. ".repeat(120) + "</p>\n"
        val bodyParagraphs = longParagraph.repeat(18) // > 150 KB HTML
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook>
              <description><title-info><book-title>Большой Том</book-title></title-info></description>
              <body>
                <section>
                  <title><p>Длинная глава</p></title>
                  __BODY__
                </section>
              </body>
            </FictionBook>
        """.trimIndent().replace("__BODY__", bodyParagraphs)

        val parsed = Fb2Parser.parseStream(xml.byteInputStream(StandardCharsets.UTF_8), "fallback")
        assertTrue("Expected oversized section to split into multiple chapters", parsed.chapters.size >= 2)
        assertEquals("Длинная глава", parsed.chapters[0].title)
        assertEquals("Длинная глава (ч. 2)", parsed.chapters[1].title)
        assertEquals(0, parsed.chapters[0].startChar)
        assertEquals(parsed.chapters[0].charLength, parsed.chapters[1].startChar)
        assertEquals(100.0, parsed.chapters.last().endPct, 0.001)
    }

    @Test
    fun parsesDecimalSequenceNumber() {
        val xml = """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook>
              <description><title-info>
                <author><first-name>Иван</first-name><last-name>Петров</last-name></author>
                <book-title>Серийная книга</book-title>
                <sequence name="Хроники" number="3.0"/>
              </title-info></description>
              <body><section><title><p>Глава 1</p></title><p>Текст.</p></section></body>
            </FictionBook>
        """.trimIndent()
        val parsed = Fb2Parser.parseStream(xml.byteInputStream(StandardCharsets.UTF_8), "fallback")
        assertEquals("Хроники", parsed.series)
        assertEquals(3, parsed.seriesIndex)
    }
}
