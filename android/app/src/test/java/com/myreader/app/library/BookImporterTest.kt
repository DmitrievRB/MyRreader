package com.myreader.app.library

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.File

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class BookImporterTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LibraryRepository
    private lateinit var storage: AppStorage

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = LibraryRepository(db, storage = null)
        storage = AppStorage(
            rootDir = File(tempFolder.root, "shared"),
            cacheRootDir = File(tempFolder.root, "cache"),
            usingSharedBooks = true,
            privateFilesDir = File(tempFolder.root, "private"),
        )
        storage.ensureDirectories(migrateLegacyCovers = false)
    }

    @After
    fun tearDown() {
        db.close()
    }

    @Test
    fun scanBooksDirectoryRunsMaintenanceOnceAndSkipsOnNextScan() = runBlocking {
        val legacyCover = File(storage.legacyCoversDir, "book_1.jpg")
        legacyCover.parentFile?.mkdirs()
        legacyCover.writeBytes(byteArrayOf(1, 2, 3, 4))

        val id1 = repo.upsertBook(
            BookEntity(
                title = "Дубликат",
                author = "Автор",
                format = "fb2",
                filePath = storage.bookFile("dup.fb2").absolutePath,
                fileHash = "same-hash",
                fileMd5 = "same-md5",
                filename = "dup.fb2",
                coverPath = legacyCover.absolutePath,
                addedAt = 100L,
                lastOpenedAt = 200L,
            )
        )
        repo.upsertBook(
            BookEntity(
                title = "Дубликат старый",
                author = "Автор",
                format = "fb2",
                filePath = storage.bookFile("dup_old.fb2").absolutePath,
                fileHash = "same-hash",
                fileMd5 = "same-md5",
                filename = "dup_old.fb2",
                addedAt = 50L,
                lastOpenedAt = 100L,
            )
        )

        val importer = BookImporter(storage, repo)
        importer.scanBooksDirectory()

        assertEquals(
            BookImporter.LIBRARY_MAINTENANCE_VERSION,
            repo.getSettingValue(LibraryRepository.KEY_LIBRARY_MAINTENANCE_VERSION),
        )
        assertEquals(1, repo.getAllBooks().size)
        assertEquals(id1, repo.getAllBooks().first().id)
        assertTrue(storage.coverFile(id1).isFile)
        assertEquals(storage.coverFile(id1).absolutePath, repo.getBookById(id1)?.coverPath)
        assertFalse(storage.legacyCoversDir.exists())

        // Insert a new duplicate row after maintenance flag is persisted:
        // subsequent scan must skip deduplicateBooks because the flag already matches.
        repo.upsertBook(
            BookEntity(
                title = "Вторая строка",
                author = "Автор",
                format = "fb2",
                filePath = storage.bookFile("dup_after.fb2").absolutePath,
                fileHash = "after-hash",
                fileMd5 = "after-md5",
                filename = "dup_after.fb2",
                addedAt = 300L,
            )
        )
        repo.upsertBook(
            BookEntity(
                title = "Вторая строка копия",
                author = "Автор",
                format = "fb2",
                filePath = storage.bookFile("dup_after_2.fb2").absolutePath,
                fileHash = "after-hash",
                fileMd5 = "after-md5",
                filename = "dup_after_2.fb2",
                addedAt = 301L,
            )
        )

        importer.scanBooksDirectory()
        assertEquals(3, repo.getAllBooks().size)

        // Bumping/clearing the persisted version triggers maintenance again.
        repo.saveSettingValue(LibraryRepository.KEY_LIBRARY_MAINTENANCE_VERSION, "0")
        importer.scanBooksDirectory()
        assertEquals(2, repo.getAllBooks().size)
        assertEquals(
            BookImporter.LIBRARY_MAINTENANCE_VERSION,
            repo.getSettingValue(LibraryRepository.KEY_LIBRARY_MAINTENANCE_VERSION),
        )
    }

    @Test
    fun scanBooksDirectoryMigratesReappearingLegacyCoversEvenAfterFlagSet() = runBlocking {
        val bookId = repo.upsertBook(
            BookEntity(
                title = "Книга",
                author = "Автор",
                format = "fb2",
                filePath = storage.bookFile("book.fb2").absolutePath,
                fileHash = "h1",
                fileMd5 = "m1",
                filename = "book.fb2",
                addedAt = 10L,
            )
        )
        repo.saveSettingValue(
            LibraryRepository.KEY_LIBRARY_MAINTENANCE_VERSION,
            BookImporter.LIBRARY_MAINTENANCE_VERSION,
        )
        val legacyCover = File(storage.legacyCoversDir, "book_$bookId.jpg")
        legacyCover.parentFile?.mkdirs()
        legacyCover.writeBytes(byteArrayOf(9, 8, 7, 6))

        val importer = BookImporter(storage, repo)
        importer.scanBooksDirectory()

        assertTrue(storage.coverFile(bookId).isFile)
        assertEquals(storage.coverFile(bookId).absolutePath, repo.getBookById(bookId)?.coverPath)
        assertFalse(storage.legacyCoversDir.exists())
    }

    @Test
    fun `importDownloadedBook sanitizes traversal segments in preferredName`() = runBlocking {
        val src = File(tempFolder.root, "source.fb2")
        src.writeText(
            """
            <?xml version="1.0" encoding="utf-8"?>
            <FictionBook>
              <description><title-info><book-title>Safe</book-title></title-info></description>
              <body><section><p>Текст.</p></section></body>
            </FictionBook>
            """.trimIndent(),
            Charsets.UTF_8,
        )
        val importer = BookImporter(storage, repo)
        val bookId = importer.importDownloadedBook(src, "../evil/safe.fb2")
        val book = repo.getBookById(bookId)!!
        assertTrue(File(book.filePath).canonicalPath.startsWith(storage.booksDir.canonicalPath + File.separator))
        assertFalse(book.filename.contains(".."))
        assertFalse(book.filename.contains("/"))
        assertFalse(book.filename.contains("\\"))
    }
}
