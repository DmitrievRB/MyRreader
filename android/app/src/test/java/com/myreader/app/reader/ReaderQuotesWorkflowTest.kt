package com.myreader.app.reader

import android.app.Application
import android.content.Context
import android.os.Looper
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteStatus
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.library.BookImporter
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import org.json.JSONObject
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
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.io.File

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class ReaderQuotesWorkflowTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var libraryRepo: LibraryRepository
    private lateinit var quotesRepo: QuotesRepository
    private lateinit var storage: AppStorage
    private lateinit var sessionManager: BookSessionManager
    private lateinit var importer: BookImporter
    private val json = Json { ignoreUnknownKeys = true }

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        libraryRepo = LibraryRepository(db)
        quotesRepo = QuotesRepository(db)
        storage = AppStorage(
            rootDir = File(tempFolder.root, "files"),
            cacheRootDir = File(tempFolder.root, "cache"),
        ).apply { ensureDirectories() }
        sessionManager = BookSessionManager(storage)
        importer = BookImporter(storage, libraryRepo)
    }

    @After
    fun tearDown() {
        db.close()
    }

    private fun resolveFixtureDir(): File {
        val candidates = listOf(
            File("testdata/quotes_fixture"),
            File("../testdata/quotes_fixture"),
            File("../../testdata/quotes_fixture"),
        )
        return candidates.firstOrNull { it.exists() && it.isDirectory }
            ?: error("Could not locate testdata/quotes_fixture from ${File(".").absolutePath}")
    }

    private suspend fun awaitCondition(timeoutMs: Long = 3000L, predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            shadowOf(Looper.getMainLooper()).idle()
            if (predicate()) return
            delay(20)
        }
        shadowOf(Looper.getMainLooper()).idle()
    }

    @Test
    fun `selection bridge, quote capture, tag anchor, annotations payload and jumps work on sample_quotes_book`() = runBlocking {
        val fixtureDir = resolveFixtureDir()
        val fb2File = File(fixtureDir, "sample_quotes_book.fb2")
        val seedObj = JSONObject(File(fixtureDir, "quotes_seed.json").readText())
        assertTrue(fb2File.exists())

        val bookId = importer.importDownloadedBook(fb2File, "sample_quotes_book.fb2")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        try {
            val controller = ReaderController(
                repository = libraryRepo,
                sessionManager = sessionManager,
                scope = scope,
                quotesRepository = quotesRepo,
            )
            val bridge = ReaderJsBridge(controller)

            controller.openBook(bookId)
            awaitCondition { !controller.uiState.value.isLoading && controller.uiState.value.parsedBook != null }

            val parsed = controller.uiState.value.parsedBook!!
            assertEquals(4, parsed.chapters.size)
            assertEquals("Записки о доверии, стойкости и путях", parsed.title)

            bridge.onReady()
            assertNotNull(controller.uiState.value.pendingRenderRequest)
            controller.markRenderDispatched(controller.uiState.value.pendingRenderRequest!!.requestId)

            // 1. Simulate JS touch selection from Chapter 1
            val selJson = """
                {
                  "chapterIdx": 0,
                  "startChar": 47,
                  "endChar": 131,
                  "text": "Настоящее уважение рождается не из громких титулов и не из страха перед должностью.",
                  "textAnchorJson": "{\"prefix\":\"\",\"anchor\":\"Настоящее уважение рождается\",\"suffix\":\" не из громких\"}",
                  "contextBefore": "",
                  "contextAfter": "Оно вырастает там, где слово человека совпадает с его поступками день за днём.",
                  "progressPercent": 4.2,
                  "topRatio": 0.25,
                  "bottomRatio": 0.34
                }
            """.trimIndent()
            bridge.onSelectionChanged(selJson)
            assertNotNull(controller.uiState.value.activeSelection)
            assertEquals(0.25f, controller.uiState.value.activeSelection!!.topRatio, 0.01f)

            // 2. Open quote capture mode and submit quote with tags
            controller.openCaptureMode(CaptureMode.QUOTE, QuoteRole.GREEN)
            assertEquals(CaptureMode.QUOTE, controller.uiState.value.captureSheetState?.mode)

            controller.submitNewQuote(
                role = QuoteRole.GREEN,
                tags = listOf("#Уважение", "Авторитет"),
                comment = "Голосовая заметка о природе уважения",
            )
            awaitCondition { controller.uiState.value.quotes.isNotEmpty() }

            assertEquals(1, controller.uiState.value.quotes.size)
            val savedQuote = controller.uiState.value.quotes.first()
            assertEquals(QuoteRole.GREEN, savedQuote.quote.role)
            assertEquals(2, savedQuote.tags.size)
            assertNull(controller.uiState.value.activeSelection)
            assertNull(controller.uiState.value.captureSheetState)
            assertEquals(47 to 131, controller.uiState.value.pendingFlashRange)

            // Annotations JSON updated for Canvas rendering
            val annPayload = json.decodeFromString<JsBookAnnotationsPayload>(
                controller.uiState.value.pendingAnnotationsJson!!
            )
            assertEquals(1, annPayload.quotes.size)
            assertEquals(QuoteRole.GREEN, annPayload.quotes.first().role)

            // 3. Create tag-anchor in Chapter 4 (#агорафобия)
            val anchorSelJson = """
                {
                  "chapterIdx": 3,
                  "startChar": 190,
                  "endChar": 200,
                  "text": "агорафобия",
                  "textAnchorJson": "{\"prefix\":\"описывали как \",\"anchor\":\"агорафобия\",\"suffix\":\", связывая его\"}",
                  "contextBefore": "В редких случаях человек остро ощущает тревогу.",
                  "contextAfter": "",
                  "progressPercent": 88.0,
                  "topRatio": 0.65,
                  "bottomRatio": 0.70
                }
            """.trimIndent()
            bridge.onSelectionChanged(anchorSelJson)
            controller.submitNewTagAnchor(name = " #Агорафобия ", excerpt = "агорафобия")
            awaitCondition { controller.getBookTagAnchors().isNotEmpty() }

            val anchors = controller.getBookTagAnchors()
            assertEquals(1, anchors.size)
            val anchorTag = anchors.first()
            assertEquals("агорафобия", anchorTag.normalizedName)
            assertEquals(3, anchorTag.anchorChapterIdx)

            // 4. Tap annotation opens INSPECT sheet
            bridge.onAnnotationClick(
                """{"kind":"quote","id":${savedQuote.quote.id},"chapterIdx":0,"startChar":47,"endChar":131}"""
            )
            assertEquals(CaptureMode.INSPECT, controller.uiState.value.captureSheetState?.mode)
            assertEquals(savedQuote.quote.id, controller.uiState.value.captureSheetState?.inspectedQuote?.quote?.id)

            // 5. Update quote role & comment
            controller.updateExistingQuote(
                quoteId = savedQuote.quote.id,
                role = QuoteRole.RED,
                tags = listOf("Уважение"),
                comment = "Уточнено",
                status = QuoteStatus.PROCESSED,
            )
            awaitCondition { controller.uiState.value.quotes.firstOrNull()?.quote?.role == QuoteRole.RED }
            assertEquals(QuoteRole.RED, controller.uiState.value.quotes.first().quote.role)

            // 6. Jump to quote in same chapter uses pendingJumpTargetJson
            controller.jumpToQuote(controller.uiState.value.quotes.first())
            val jumpTarget = json.decodeFromString<JsFlashTarget>(
                controller.uiState.value.pendingJumpTargetJson!!
            )
            assertEquals(0, jumpTarget.chapterIdx)
            assertEquals(47, jumpTarget.charOffset)

            // 7. Jump to tag anchor in Chapter 4 switches chapter and sets flashTarget in restoreJson
            controller.jumpToTagAnchor(anchorTag)
            assertEquals(3, controller.uiState.value.currentChapterIdx)
            val req = controller.uiState.value.pendingRenderRequest!!
            val restore = json.decodeFromString<JsRestorePayload>(req.restoreJson)
            assertEquals(3, restore.chapterIdx)
            assertEquals("агорафобия", restore.flashTarget?.anchorExcerpt)

            // 8. Delete quote clears list
            val seedCount = seedObj.getJSONArray("quotes").length()
            assertTrue(seedCount >= 20)
            controller.deleteExistingQuote(savedQuote.quote.id)
            awaitCondition { controller.uiState.value.quotes.isEmpty() }
            assertTrue(controller.uiState.value.quotes.isEmpty())
        } finally {
            scope.cancel()
            shadowOf(Looper.getMainLooper()).idle()
        }
    }
}
