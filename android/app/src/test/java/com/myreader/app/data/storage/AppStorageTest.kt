package com.myreader.app.data.storage

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class AppStorageTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private fun createStorage(): AppStorage {
        return AppStorage(
            rootDir = File(tempFolder.root, "files"),
            cacheRootDir = File(tempFolder.root, "cache"),
        )
    }

    @Test
    fun ensureDirectoriesCreatesAllRequiredSubfolders() {
        val storage = createStorage()
        assertTrue(storage.ensureDirectories())
        assertTrue(storage.booksDir.isDirectory)
        assertTrue(storage.coversDir.isDirectory)
        assertTrue(storage.fontsDir.isDirectory)
        assertTrue(storage.poBackupsDir.isDirectory)
        assertTrue(storage.layersDir.isDirectory)
        assertTrue(storage.mediaCacheDir.isDirectory)
    }

    @Test
    fun layerFileNormalizesHashAndUsesCanonicalSuffix() {
        val storage = createStorage()
        storage.ensureDirectories()
        val hash = "AB".repeat(32)
        val file = storage.layerFile(hash)
        assertEquals(storage.layersDir, file.parentFile)
        assertEquals("${hash.lowercase()}.layer.json", file.name)
    }

    @Test
    fun writeAtomicallyCreatesAndReplacesFileWithoutLeavingTmp() {
        val storage = createStorage()
        storage.ensureDirectories()
        val target = storage.bookFile("sample.fb2.zip")

        storage.writeAtomically(target) { out ->
            out.write("first-version".toByteArray())
        }
        assertEquals("first-version", target.readText())
        assertFalse(File(target.parentFile, "${target.name}.tmp").exists())

        storage.writeAtomically(target) { out ->
            out.write("second-version".toByteArray())
        }
        assertArrayEquals("second-version".toByteArray(), target.readBytes())
        assertFalse(File(target.parentFile, "${target.name}.tmp").exists())
    }

    @Test
    fun clearMediaCacheRemovesOnlyRequestedBookOrAll() {
        val storage = createStorage()
        storage.ensureDirectories()

        val dir1 = storage.bookMediaDir(1L)
        val dir2 = storage.bookMediaDir(2L)
        val img1 = File(dir1, "img1.jpg").apply { writeText("1") }
        val img2 = File(dir2, "img2.jpg").apply { writeText("2") }

        assertTrue(storage.clearMediaCache(1L))
        assertFalse(img1.exists())
        assertTrue(img2.exists())

        assertTrue(storage.clearMediaCache())
        assertFalse(img2.exists())
        assertTrue(storage.mediaCacheDir.isDirectory)
    }

    @Test
    fun privateCoversDirStaysSeparateMigratesLegacyCoversAndCreatesNoMedia() {
        val sharedRoot = File(tempFolder.root, "shared_books")
        val privateFiles = File(tempFolder.root, "app_private_files")
        val legacyCovers = File(sharedRoot, "covers").apply { mkdirs() }
        val legacyCover1 = File(legacyCovers, "book_1.jpg").apply { writeBytes(byteArrayOf(1, 2, 3, 4)) }
        val legacyCover2 = File(legacyCovers, "book_2.jpg").apply { writeBytes(byteArrayOf(5, 6, 7, 8)) }

        val storage = AppStorage(
            rootDir = sharedRoot,
            cacheRootDir = File(tempFolder.root, "cache"),
            usingSharedBooks = true,
            privateFilesDir = privateFiles,
        )

        assertEquals(File(privateFiles, "covers"), storage.coversDir)
        assertTrue(storage.hasSeparateLegacyCoversDir())
        assertTrue(legacyCover1.exists() && legacyCover2.exists())

        assertTrue(storage.ensureDirectories())

        // .nomedia must exist inside shared backgrounds/
        assertTrue(File(storage.backgroundsDir, ".nomedia").isFile)
        // Covers must be copied to private filesDir/covers
        assertArrayEquals(byteArrayOf(1, 2, 3, 4), File(storage.coversDir, "book_1.jpg").readBytes())
        assertArrayEquals(byteArrayOf(5, 6, 7, 8), File(storage.coversDir, "book_2.jpg").readBytes())
        // Legacy public covers directory must be removed
        assertFalse(legacyCovers.exists())
    }
}
