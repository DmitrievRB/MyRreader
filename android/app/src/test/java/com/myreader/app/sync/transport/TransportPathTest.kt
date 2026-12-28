package com.myreader.app.sync.transport

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.text.Normalizer

class TransportPathTest {

    @Test
    fun `cleanRelPath normalizes NFD cyrillic and spaces to NFC`() {
        val nfd = Normalizer.normalize("Книги/Йогурт и ёжик/Война и мир.fb2.zip", Normalizer.Form.NFD)
        val nfc = Normalizer.normalize(nfd, Normalizer.Form.NFC)
        val cleaned = TransportPath.cleanRelPath(nfd)
        assertEquals(nfc, cleaned)
        assertEquals(cleaned.lowercase(), TransportPath.pathKey(nfd))
    }

    @Test
    fun `cleanRelDir accepts empty string as root`() {
        assertEquals("", TransportPath.cleanRelDir(""))
        assertEquals(".myreader_quotes/processed", TransportPath.cleanRelDir(".myreader_quotes/processed"))
    }

    @Test
    fun `splitDirBase and joinPath handle root and nested paths`() {
        assertEquals("" to "book.fb2.zip", TransportPath.splitDirBase("book.fb2.zip"))
        assertEquals("Books/.myreader_quotes" to "q.json", TransportPath.splitDirBase("Books/.myreader_quotes/q.json"))
        assertEquals("a/b", TransportPath.joinPath("a", "b"))
        assertEquals("b", TransportPath.joinPath("", "b"))
        assertEquals("a", TransportPath.joinPath("a", ""))
    }

    @Test
    fun `cleanRelPath rejects traversal, separators, colons, empty and control chars`() {
        val badPaths = listOf(
            "",
            "/",
            "/leading.fb2",
            "trailing/",
            "a//b.fb2",
            ".",
            "..",
            "../secret.db",
            "a/../b.fb2",
            "a/./b.fb2",
            "a\\b.fb2",
            "C:/Windows/win.ini",
            "\\\\server\\share\\book.fb2",
            "foo\u0000bar.fb2",
            "foo\nbar.fb2",
            "foo\tbar.fb2",
        )
        for (raw in badPaths) {
            val failed = runCatching { TransportPath.cleanRelPath(raw) }.exceptionOrNull()
            assertTrue("Expected InvalidPath for '$raw', got $failed", failed is TransportException.InvalidPath)
        }
    }
}
