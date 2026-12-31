package com.myreader.app.reader

import android.app.Application
import android.content.Context
import android.os.Looper
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.WordLookupException
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.WordLookupType
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.lookup.WikiLookupClient
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
import java.io.IOException

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class WordMeaningControllerTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    private lateinit var db: MyReaderDatabase
    private lateinit var libraryRepo: LibraryRepository
    private lateinit var storage: AppStorage
    private lateinit var sessionManager: BookSessionManager

    @Before
    fun setUp() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        libraryRepo = LibraryRepository(db)
        storage = AppStorage(
            rootDir = File(tempFolder.root, "files"),
            cacheRootDir = File(tempFolder.root, "cache"),
        ).apply { ensureDirectories() }
        sessionManager = BookSessionManager(storage)
    }

    @After
    fun tearDown() {
        db.close()
    }

    private suspend fun awaitCondition(timeoutMs: Long = 3000L, predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            shadowOf(Looper.getMainLooper()).idle()
            if (predicate()) return
            delay(15)
        }
        shadowOf(Looper.getMainLooper()).idle()
    }

    @Test
    fun `isEligible and normalizeQueryOrNull enforce punctuation trimming and 120 codepoint limit`() {
        assertFalse(WikiLookupClient.isEligible(""))
        assertFalse(WikiLookupClient.isEligible("   «...» — ! "))
        assertNull(WikiLookupClient.normalizeQueryOrNull("   "))

        assertEquals("Котёнок", WikiLookupClient.normalizeQueryOrNull("  «Котёнок»! "))
        assertTrue(WikiLookupClient.isEligible("  «Котёнок»! "))

        val exactly120 = "а".repeat(120)
        assertTrue(WikiLookupClient.isEligible("«$exactly120»"))
        assertEquals(exactly120, WikiLookupClient.normalizeQueryOrNull("«$exactly120»"))

        val over120 = "а".repeat(121)
        assertFalse(WikiLookupClient.isEligible(over120))
        assertNull(WikiLookupClient.normalizeQueryOrNull(over120))

        // Emoji counts as 1 Unicode code point despite 2 UTF-16 chars
        val emoji120 = "📖".repeat(120)
        assertTrue(WikiLookupClient.isEligible(emoji120))
        assertFalse(WikiLookupClient.isEligible("📖".repeat(121)))
    }

    @Test
    fun `state builders map standard, disambiguation, cache, not_found and error states`() {
        val loading = buildWordMeaningLoadingState(requestId = 1L, query = "Агорафобия")
        assertEquals(WordMeaningStatus.LOADING, loading.status)
        assertEquals("Агорафобия", loading.title)

        val std = buildWordMeaningResultState(
            requestId = 2L,
            query = "агорафобия",
            result = WordLookupResult(
                query = "агорафобия",
                title = "Агорафобия",
                description = "боязнь открытого пространства",
                extract = "Тревожное расстройство...",
                type = WordLookupType.STANDARD,
                url = "https://ru.wikipedia.org/wiki/Агорафобия",
                fromCache = true,
            ),
        )
        assertEquals(WordMeaningStatus.RESULT, std.status)
        assertFalse(std.isDisambiguation)
        assertTrue(std.fromCache)
        assertEquals("Агорафобия — боязнь открытого пространства\n\nТревожное расстройство...", std.copyText)

        val disambig = buildWordMeaningResultState(
            requestId = 3L,
            query = "Замок",
            result = WordLookupResult(
                query = "Замок",
                title = "Замок",
                extract = "Замок — многозначный термин.",
                type = WordLookupType.DISAMBIGUATION,
            ),
        )
        assertEquals(WordMeaningStatus.RESULT, disambig.status)
        assertTrue(disambig.isDisambiguation)
        assertTrue(disambig.url.startsWith("https://ru.wikipedia.org/w/index.php?search="))

        val notFound = buildWordMeaningResultState(
            requestId = 4L,
            query = "несуществующеездесьслово",
            result = WordLookupResult(
                query = "несуществующеездесьслово",
                type = WordLookupType.NOT_FOUND,
            ),
        )
        assertEquals(WordMeaningStatus.NOT_FOUND, notFound.status)
        assertEquals("", notFound.copyText)
        assertTrue(notFound.message.contains("Не найдено"))

        val offlineErr = buildWordMeaningErrorState(
            requestId = 5L,
            query = "море",
            error = IOException("timeout"),
            isOnline = false,
        )
        assertEquals(WordMeaningStatus.ERROR, offlineErr.status)
        assertTrue(offlineErr.message.contains("офлайн-режиме"))

        val networkErr = buildWordMeaningErrorState(
            requestId = 6L,
            query = "море",
            error = WordLookupException.NetworkFailure("HTTP 503"),
            isOnline = true,
        )
        assertEquals(WordMeaningStatus.ERROR, networkErr.status)
        assertTrue(networkErr.message.contains("Не удалось связаться"))

        assertTrue(isSafeWikipediaHttpUrl("https://ru.wikipedia.org/wiki/Море"))
        assertFalse(isSafeWikipediaHttpUrl("http://ru.wikipedia.org/wiki/Море"))
        assertFalse(isSafeWikipediaHttpUrl("javascript:alert(1)"))
    }

    @Test
    fun `controller handles lookup lifecycle, stale response guard, dismiss and retry`() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        try {
            val firstDeferred = CompletableDeferred<WordLookupResult>()
            val secondDeferred = CompletableDeferred<WordLookupResult>()
            var failThird = true

            val controller = ReaderController(
                repository = libraryRepo,
                sessionManager = sessionManager,
                scope = scope,
                wordLookupRunner = { query ->
                    when (query) {
                        "первое" -> firstDeferred.await()
                        "второе" -> secondDeferred.await()
                        "повтор" -> {
                            if (failThird) {
                                failThird = false
                                throw WordLookupException.NetworkFailure("connect timed out")
                            }
                            WordLookupResult(
                                query = "повтор",
                                title = "Повтор",
                                extract = "Определение после повтора.",
                                type = WordLookupType.STANDARD,
                                url = "https://ru.wikipedia.org/wiki/Повтор",
                            )
                        }
                        else -> WordLookupResult(query = query, type = WordLookupType.NOT_FOUND)
                    }
                },
            )

            // Over-limit query must be ignored
            controller.lookupSelectionMeaning("x".repeat(121))
            assertNull(controller.uiState.value.wordMeaningState)

            // Start first lookup -> stays in LOADING
            controller.lookupSelectionMeaning("«первое»")
            val loading1 = controller.uiState.value.wordMeaningState
            assertNotNull(loading1)
            assertEquals(WordMeaningStatus.LOADING, loading1!!.status)
            assertEquals("первое", loading1.query)

            // Start second lookup before first finishes
            controller.lookupSelectionMeaning("второе")
            val loading2 = controller.uiState.value.wordMeaningState!!
            assertEquals("второе", loading2.query)
            assertTrue(loading2.requestId > loading1.requestId)

            // Late completion of first must NOT overwrite second
            firstDeferred.complete(
                WordLookupResult(
                    query = "первое",
                    title = "Первое (устаревшее)",
                    extract = "Не должно появиться",
                ),
            )
            awaitCondition { false } // pump main looper briefly
            assertEquals("второе", controller.uiState.value.wordMeaningState?.query)
            assertEquals(WordMeaningStatus.LOADING, controller.uiState.value.wordMeaningState?.status)

            // Complete second -> RESULT shown
            secondDeferred.complete(
                WordLookupResult(
                    query = "второе",
                    title = "Второе",
                    description = "числительное",
                    extract = "Актуальный результат",
                    type = WordLookupType.DISAMBIGUATION,
                    url = "https://ru.wikipedia.org/wiki/Второе",
                    fromCache = true,
                ),
            )
            awaitCondition { controller.uiState.value.wordMeaningState?.status == WordMeaningStatus.RESULT }
            val resultState = controller.uiState.value.wordMeaningState!!
            assertEquals("Второе", resultState.title)
            assertTrue(resultState.isDisambiguation)
            assertTrue(resultState.fromCache)

            // Dismiss clears card and bumps pendingClearSelectionVersion
            val prevClearVer = controller.uiState.value.pendingClearSelectionVersion
            controller.dismissWordMeaning()
            assertNull(controller.uiState.value.wordMeaningState)
            assertEquals(prevClearVer + 1L, controller.uiState.value.pendingClearSelectionVersion)

            // Error followed by retry
            controller.lookupSelectionMeaning("повтор")
            awaitCondition { controller.uiState.value.wordMeaningState?.status == WordMeaningStatus.ERROR }
            assertEquals(WordMeaningStatus.ERROR, controller.uiState.value.wordMeaningState?.status)

            controller.retryWordMeaning()
            awaitCondition { controller.uiState.value.wordMeaningState?.status == WordMeaningStatus.RESULT }
            assertEquals("Определение после повтора.", controller.uiState.value.wordMeaningState?.extract)
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun `dismissing during in-flight lookup ignores late completion`() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        try {
            val deferred = CompletableDeferred<WordLookupResult>()
            val controller = ReaderController(
                repository = libraryRepo,
                sessionManager = sessionManager,
                scope = scope,
                wordLookupRunner = { deferred.await() },
            )

            controller.lookupSelectionMeaning("слово")
            assertEquals(WordMeaningStatus.LOADING, controller.uiState.value.wordMeaningState?.status)

            controller.dismissWordMeaning()
            assertNull(controller.uiState.value.wordMeaningState)

            deferred.complete(
                WordLookupResult(
                    query = "слово",
                    title = "Слово",
                    extract = "Не должно открываться после закрытия",
                ),
            )
            awaitCondition { false }
            assertNull(controller.uiState.value.wordMeaningState)
        } finally {
            scope.cancel()
        }
    }
}
