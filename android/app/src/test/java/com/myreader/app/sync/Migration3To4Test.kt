package com.myreader.app.sync

import android.app.Application
import androidx.room.Room
import androidx.room.testing.MigrationTestHelper
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
import androidx.test.core.app.ApplicationProvider
import androidx.test.platform.app.InstrumentationRegistry
import com.myreader.app.data.db.MyReaderDatabase
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class Migration3To4Test {

    @get:Rule
    val helper = MigrationTestHelper(
        InstrumentationRegistry.getInstrumentation(),
        MyReaderDatabase::class.java,
        emptyList(),
        FrameworkSQLiteOpenHelperFactory(),
    )

    @Test
    fun `migration 3 to 4 creates remote_state and backfills legacy drive ids`() = runTest {
        val dbName = "migration_3_4_test.db"

        helper.createDatabase(dbName, 3).apply {
            execSQL(
                """
                INSERT INTO books (
                    title, author, series, series_index, format, file_path, file_hash, file_md5,
                    cover_path, drive_file_id, po_file_id, po_split_idx, filename,
                    sync_timestamp_ms, chapter_idx, char_offset, text_anchor_json, progress_percent,
                    added_at, last_opened_at, description_ru, tags_ru_json
                ) VALUES (
                    'Война и мир', 'Толстой', '', 0, 'fb2.zip', '/books/war.fb2.zip', 'hash-war', 'AABBCC',
                    '', 'drv-book-war', 'drv-po-war', 1, 'war.fb2.zip',
                    1700000000000, 2, 100, '', 12.5,
                    1699999000000, 1700000000000, '', '[]'
                )
                """.trimIndent()
            )
            execSQL(
                """
                INSERT INTO remote_books (
                    drive_file_id, name, size, md5_checksum, modified_ms, po_file_id, po_timestamp_ms, po_percent, updated_at
                ) VALUES (
                    'drv-remote-1', 'dune.fb2.zip', 50000, 'DDEEFF', 1700001000000, 'drv-remote-po-1', 1700002000000, 33.0, 1700003000000
                )
                """.trimIndent()
            )
            execSQL(
                """
                INSERT INTO book_layers (
                    book_id, layer_id, schema_version, status, file_hash, file_md5, filename, format,
                    local_path, drive_file_id, generator_engine, generator_model, entries_count,
                    error_message, created_at, updated_at
                ) VALUES (
                    NULL, 'lay-1', 1, 'ready', 'ABCDEF01', '112233', 'war.fb2.zip', 'fb2.zip',
                    '/layers/abcdef01.layer.json', 'drv-layer-war', 'lmstudio', 'qwen', 10,
                    '', 1700004000000, 1700005000000
                )
                """.trimIndent()
            )
            close()
        }

        val migrated = helper.runMigrationsAndValidate(dbName, 4, true, MyReaderDatabase.MIGRATION_3_4)
        migrated.close()

        val roomDb = Room.databaseBuilder(
            ApplicationProvider.getApplicationContext(),
            MyReaderDatabase::class.java,
            dbName,
        )
            .addMigrations(*MyReaderDatabase.ALL_MIGRATIONS)
            .allowMainThreadQueries()
            .build()

        try {
            val dao = roomDb.remoteStateDao()
            val bookState = dao.get("gdrive_legacy", "war.fb2.zip")
            assertNotNull(bookState)
            assertEquals("drv-book-war", bookState?.providerId)
            assertEquals("aabbcc", bookState?.md5)

            val poState = dao.get("gdrive_legacy", ".myreader_positions/war.fb2.zip.po")
            assertNotNull(poState)
            assertEquals("drv-po-war", poState?.providerId)
            assertEquals(1700000000L, poState?.modTime)

            val remoteState = dao.get("gdrive_legacy", "dune.fb2.zip")
            assertNotNull(remoteState)
            assertEquals("drv-remote-1", remoteState?.providerId)
            assertEquals(50000L, remoteState?.size)
            assertEquals("ddeeff", remoteState?.md5)

            val byProvider = dao.getByProviderId("gdrive_legacy", "drv-layer-war")
            assertNotNull(byProvider)
            assertEquals(".myreader_layers/abcdef01.layer.json", byProvider?.path)
            assertEquals("112233", byProvider?.md5)
            assertEquals(1700005000L, byProvider?.modTime)
        } finally {
            roomDb.close()
        }
    }
}
