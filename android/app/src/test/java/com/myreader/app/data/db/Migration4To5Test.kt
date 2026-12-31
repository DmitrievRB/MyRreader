package com.myreader.app.data.db

import android.app.Application
import androidx.room.Room
import androidx.room.testing.MigrationTestHelper
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
import androidx.test.core.app.ApplicationProvider
import androidx.test.platform.app.InstrumentationRegistry
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.WordLookupType
import com.myreader.app.lookup.RoomWordLookupCacheStore
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class Migration4To5Test {

    @get:Rule
    val helper = MigrationTestHelper(
        InstrumentationRegistry.getInstrumentation(),
        MyReaderDatabase::class.java,
        emptyList(),
        FrameworkSQLiteOpenHelperFactory(),
    )

    @Test
    fun `migration 4 to 5 creates word_lookup_cache and preserves books`() = runTest {
        val dbName = "migration_4_5_test.db"

        helper.createDatabase(dbName, 4).apply {
            execSQL(
                """
                INSERT INTO books (
                    title, author, series, series_index, format, file_path, file_hash, file_md5,
                    cover_path, drive_file_id, po_file_id, po_split_idx, filename,
                    sync_timestamp_ms, chapter_idx, char_offset, text_anchor_json, progress_percent,
                    added_at, last_opened_at, description_ru, tags_ru_json
                ) VALUES (
                    'Мастер и Маргарита', 'Булгаков', '', 0, 'fb2.zip', '/books/master.fb2.zip', 'hash-m', '112233',
                    '', '', '', 0, 'master.fb2.zip',
                    1700000000000, 1, 50, '', 5.0,
                    1699999000000, 1700000000000, '', '[]'
                )
                """.trimIndent()
            )
            close()
        }

        val migrated = helper.runMigrationsAndValidate(dbName, 5, true, MyReaderDatabase.MIGRATION_4_5)
        migrated.close()

        val roomDb = Room.databaseBuilder(
            ApplicationProvider.getApplicationContext(),
            MyReaderDatabase::class.java,
            dbName,
        )
            .addMigrations(MyReaderDatabase.MIGRATION_4_5)
            .allowMainThreadQueries()
            .build()

        try {
            val books = roomDb.bookDao().getAll()
            assertEquals(1, books.size)
            assertEquals("Мастер и Маргарита", books[0].title)

            val dao = roomDb.wordLookupCacheDao()
            val store = RoomWordLookupCacheStore(dao)

            assertNull(store.get("детерминизм"))

            store.save(
                "детерминизм",
                WordLookupResult(
                    query = "Детерминизм",
                    title = "Детерминизм",
                    description = "доктрина о всеобщей причинности",
                    extract = "Детерминизм — философская концепция.",
                    type = WordLookupType.STANDARD,
                    url = "https://ru.wikipedia.org/wiki/Детерминизм",
                    source = "ru.wikipedia.org",
                    cachedAt = "2026-12-31T10:00:00Z",
                    fromCache = false,
                ),
            )

            val loaded = store.get("детерминизм")
            assertNotNull(loaded)
            assertEquals("Детерминизм", loaded?.title)
            assertEquals("доктрина о всеобщей причинности", loaded?.description)
            assertEquals("Детерминизм — философская концепция.", loaded?.extract)
            assertEquals(WordLookupType.STANDARD, loaded?.type)
            assertEquals("2026-12-31T10:00:00Z", loaded?.cachedAt)
            assertTrue(loaded?.fromCache == true)

            dao.deleteByQueryNorm("детерминизм")
            assertNull(store.get("детерминизм"))
        } finally {
            roomDb.close()
        }
    }
}
