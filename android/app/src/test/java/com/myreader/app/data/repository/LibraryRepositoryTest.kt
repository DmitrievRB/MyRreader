package com.myreader.app.data.repository

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.db.RemoteBookEntity
import com.myreader.app.data.model.AppearanceSettings
import com.myreader.app.data.model.SyncPreferences
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.storage.AppStorage
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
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

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class LibraryRepositoryTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var repo: LibraryRepository

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        repo = LibraryRepository(db)
    }

    @After
    fun tearDown() {
        db.close()
    }

    private fun sampleBook(filename: String = "test_book.fb2.zip"): BookEntity {
        return BookEntity(
            title = "Тестовая книга",
            author = "Автор Тестовый",
            series = "Цикл",
            seriesIndex = 1,
            format = "fb2.zip",
            filePath = "/files/books/$filename",
            fileHash = "sha256-abc",
            fileMd5 = "md5-123",
            filename = filename,
            addedAt = 1_700_000_000_000L,
        )
    }

    @Test
    fun insertAndLookupBookByHashMd5AndFilename() = runTest {
        val bookId = repo.upsertBook(sampleBook())
        assertTrue(bookId > 0)

        assertEquals(bookId, repo.findByFileHash("sha256-abc")?.id)
        assertEquals(bookId, repo.findByFileMd5("md5-123")?.id)
        assertEquals(bookId, repo.findByFilename("test_book.fb2.zip")?.id)
        assertNull(repo.findByFileMd5("missing"))
    }

    @Test
    fun updateProgressRecordsTrimmedHistoryAndUpdatesBook() = runTest {
        val bookId = repo.upsertBook(sampleBook())

        repeat(12) { idx ->
            repo.updateReadingProgress(
                bookId = bookId,
                chapterIdx = idx,
                charOffset = idx * 100,
                selector = TextQuoteSelector(prefix = "pre", anchor = "anc$idx", suffix = "suf"),
                progressPercent = idx * 5.0,
                timestampMs = 1_000L + idx,
            )
        }

        val updated = repo.getBookById(bookId)
        assertNotNull(updated)
        assertEquals(11, updated!!.chapterIdx)
        assertEquals(1100, updated.charOffset)
        assertEquals(55.0, updated.progressPercent, 0.001)
        assertTrue(updated.textAnchorJson.contains("anc11"))

        val history = repo.getReadingHistory(bookId)
        assertEquals(LibraryRepository.MAX_HISTORY_PER_BOOK, history.size)
        assertEquals(11, history.first().chapterIdx)
    }

    @Test
    fun bookmarksAndCascadeDeleteOnBookRemoval() = runTest {
        val bookId = repo.upsertBook(sampleBook())
        repo.updateReadingProgress(
            bookId = bookId,
            chapterIdx = 2,
            charOffset = 42,
            selector = TextQuoteSelector(anchor = "цитата"),
            progressPercent = 12.5,
        )
        val bmId = repo.addBookmark(
            bookId = bookId,
            chapterIdx = 2,
            charOffset = 42,
            selector = TextQuoteSelector(anchor = "цитата"),
            excerpt = "Важная цитата",
            note = "Заметка",
            progressPercent = 12.5,
        )

        assertEquals(1, repo.getBookmarks(bookId).size)
        assertTrue(bmId > 0)

        repo.deleteBook(bookId)

        assertTrue(repo.getBookmarks(bookId).isEmpty())
        assertTrue(repo.getReadingHistory(bookId).isEmpty())
    }

    @Test
    fun defaultPresetsAndAppearanceSettingsPersist() = runTest {
        repo.ensureDefaultPresets()
        repo.ensureDefaultPresets() // idempotent

        val presets = repo.getPresets()
        assertTrue(presets.isEmpty())

        val custom = AppearanceSettings(
            backgroundColor = "#101010",
            textColor = "#EFEFEF",
            fontSize = 22,
            readingMode = "ribbon",
            readingRuler = true,
        )
        repo.saveAppearanceSettings(custom)
        assertEquals(custom, repo.getAppearanceSettings())

        repo.savePreset(slot = 3, name = "Мой стиль", settings = custom)
        assertEquals("Мой стиль", repo.getPresets().first { it.slot == 3 }.name)

        repo.deletePreset(3)
        assertTrue(repo.getPresets().isEmpty())
    }

    @Test
    fun syncQueueDeduplicatesAndEventsAndRemoteBooksWork() = runTest {
        val bookId = repo.upsertBook(sampleBook())
        repo.enqueueSync(action = "push_po", bookId = bookId, payloadJson = "{\"pct\":10}", nowMs = 100L)
        repo.enqueueSync(action = "push_po", bookId = bookId, payloadJson = "{\"pct\":20}", nowMs = 200L)

        val queue = repo.getPendingSyncQueue()
        assertEquals(1, queue.size)
        assertEquals("{\"pct\":20}", queue.first().payloadJson)

        repo.logSyncEvent(message = "Синхронизация завершена", bookTitle = "Тестовая книга", nowMs = 300L)
        val events = repo.observeRecentSyncEvents().first()
        assertEquals(1, events.size)

        repo.upsertRemoteBooks(
            listOf(
                RemoteBookEntity(
                    driveFileId = "drv-1",
                    name = "cloud.fb2.zip",
                    size = 1024L,
                    md5Checksum = "abc",
                    updatedAt = 300L,
                )
            )
        )
        val remote = repo.observeRemoteBooks().first()
        assertEquals(1, remote.size)
        assertEquals("cloud.fb2.zip", remote.first().name)
    }

    @Test
    fun settingsBackupRestoresAppearancePresetsSyncAndOpdsIntoFreshDb() = runTest {
        val sharedRoot = tempFolder.newFolder("shared_books")
        val storage = AppStorage(sharedRoot, tempFolder.newFolder("cache1")).apply { ensureDirectories() }
        val repoWithBackup = LibraryRepository(db, storage = storage)

        val customAppearance = AppearanceSettings(
            backgroundColor = "#1C140E",
            textColor = "#EAD8B8",
            fontSize = 24,
            readingMode = "spread",
        )
        repoWithBackup.saveAppearanceSettings(customAppearance)
        repoWithBackup.savePreset(slot = 2, name = "Ночной пергамент", settings = customAppearance)
        repoWithBackup.saveSyncPreferences(SyncPreferences(autoSyncOnStartup = false, autoDownloadMode = "all"))
        repoWithBackup.saveSettingValue(
            LibraryRepository.KEY_OPDS_CATALOGS,
            """[{"id":"librusec","name":"Либрусек","url":"https://lib.rus.ec/opds"}]""",
        )

        // Fresh Room DB (simulates full app uninstall + reinstall)
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val freshDb = Room.inMemoryDatabaseBuilder(ctx, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        try {
            val freshRepo = LibraryRepository(freshDb, storage = storage)
            val restored = freshRepo.restoreSettingsBackupIfNeeded()
            assertTrue(restored)
            assertEquals(customAppearance, freshRepo.getAppearanceSettings())
            assertEquals("Ночной пергамент", freshRepo.getPresets().first { it.slot == 2 }.name)
            assertEquals("all", freshRepo.getSyncPreferences().autoDownloadMode)
            assertEquals(false, freshRepo.getSyncPreferences().autoSyncOnStartup)
            assertTrue(freshRepo.getSettingValue(LibraryRepository.KEY_OPDS_CATALOGS)?.contains("https://lib.rus.ec/opds") == true)
        } finally {
            freshDb.close()
        }
    }

    @Test
    fun presetsSurviveReinstallEvenIfSyncOrAppearanceSavedBeforeRestore() = runTest {
        val sharedRoot = tempFolder.newFolder("shared_books_presets")
        val storage = AppStorage(sharedRoot, tempFolder.newFolder("cache2")).apply { ensureDirectories() }
        val repoWithBackup = LibraryRepository(db, storage = storage)

        val themeSettings = AppearanceSettings(
            backgroundColor = "#001C140E",
            textColor = "#FFEAD8B8",
            backgroundImage = "builtin:leather",
            fontSize = 21,
        )
        repoWithBackup.savePreset(slot = 1, name = "Кожаная тема", settings = themeSettings)

        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val freshDb = Room.inMemoryDatabaseBuilder(ctx, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        try {
            val freshRepo = LibraryRepository(freshDb, storage = storage)
            // Simulate sync/appearance write happening before backup restore
            freshRepo.saveSyncPreferences(SyncPreferences(autoSyncOnStartup = true, autoDownloadMode = "po_only"))
            freshRepo.saveAppearanceSettings(AppearanceSettings())

            val restored = freshRepo.restoreSettingsBackupIfNeeded()
            assertTrue(restored)
            val restoredPresets = freshRepo.getPresets()
            assertEquals(1, restoredPresets.size)
            assertEquals("Кожаная тема", restoredPresets.first().name)
        } finally {
            freshDb.close()
        }
    }
}
