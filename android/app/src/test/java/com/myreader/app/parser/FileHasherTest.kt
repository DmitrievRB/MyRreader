package com.myreader.app.parser

import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class FileHasherTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    @Test
    fun computesExactSha256AndMd5() {
        val f = File(tempFolder.root, "sample.fb2")
        f.writeText("abc", Charsets.UTF_8)

        val hashes = FileHasher.compute(f)
        assertEquals("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", hashes.sha256)
        assertEquals("900150983cd24fb0d6963f7d28e17f72", hashes.md5)
    }

    @Test
    fun detectsSupportedFormats() {
        assertEquals("fb2.zip", FileHasher.detectFormat("book.FB2.ZIP"))
        assertEquals("fb2", FileHasher.detectFormat("book.fb2"))
        assertEquals("epub", FileHasher.detectFormat("book.epub"))
        assertEquals("epub", FileHasher.detectFormat("BOOK.EPUB"))
    }

    @Test(expected = IllegalArgumentException::class)
    fun rejectsUnsupportedFormat() {
        FileHasher.detectFormat("book.txt")
    }
}
