package com.myreader.app.reader

import android.app.Application
import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.myreader.app.data.db.MyReaderDatabase
import com.myreader.app.data.model.LanguageSettings
import com.myreader.app.data.model.LayerCheckPrompt
import com.myreader.app.data.model.LayerEntry
import com.myreader.app.data.model.LayerFile
import com.myreader.app.data.model.LayerGloss
import com.myreader.app.data.model.RecordVocabEventInput
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.VocabStatus
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class WordCheckAndBridgeTest {

    private lateinit var context: Context
    private lateinit var db: MyReaderDatabase
    private lateinit var languageRepo: LanguageRepository
    private lateinit var libraryRepo: LibraryRepository

    @Before
    fun setUp() {
        context = ApplicationProvider.getApplicationContext()
        db = Room.inMemoryDatabaseBuilder(context, MyReaderDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        languageRepo = LanguageRepository(db)
        libraryRepo = LibraryRepository(db)
    }

    @After
    fun tearDown() {
        db.close()
    }

    @Test
    fun wordCheckWindowTracker_triggersAfterConfiguredWindowAndMarksShown() {
        val tracker = WordCheckWindowTracker(windowChapters = 2)
        assertNull(tracker.recordChapterTransition(0, 1))
        tracker.recordChapterTransition(0, 1) // idempotent for chapter 0
        val ready = tracker.recordChapterTransition(1, 2)
        assertEquals(listOf(0, 1), ready)
        tracker.markWindowShown(ready!!)

        // Going back or repeating already checked chapters never re-triggers
        assertNull(tracker.recordChapterTransition(2, 1))
        assertNull(tracker.recordChapterTransition(0, 1))

        // Next window (chapters 2 and 3)
        tracker.setWindowChapters(1)
        assertEquals(listOf(2), tracker.recordChapterTransition(2, 3))
    }

    @Test
    fun buildWordCheckSentences_andItems_supportHearingAndDeafModes() {
        val entry = LayerEntry(
            entryId = "e1",
            stage = 1,
            chapterIdx = 0,
            sourceText = "фонарь",
            targetText = "lantern",
            lemma = "lantern",
            textAnchor = TextQuoteSelector("Он поднял", "фонарь", "над дверью."),
            gloss = LayerGloss(ru = "фонарь", hint = "переносной источник света", ipa = "/ˈlæn.tən/"),
            checkPrompt = LayerCheckPrompt(
                sentence = "She carried a ___ through the dark alley.",
                distractors = listOf("window", "shadow", "bridge"),
            ),
        )
        val sentences = buildWordCheckSentences(entry)
        assertEquals("She carried a lantern through the dark alley.", sentences.filled)
        assertEquals("Он поднял ... над дверью.", sentences.masked)

        val midWordEntry = entry.copy(
            sourceText = "окно",
            textAnchor = TextQuoteSelector(
                prefix = "Она открыла ",
                anchor = "окно, и прохладный ветер ворвался в тихую ко",
                suffix = "мнату у сада.",
            ),
        )
        assertEquals(
            "Она открыла ..., и прохладный ветер ворвался в тихую комнату у сада.",
            buildWordCheckSentences(midWordEntry).masked,
        )

        val layer = LayerFile(entries = listOf(
            entry,
            LayerEntry(entryId = "e2", stage = 1, chapterIdx = 0, targetText = "harbor", lemma = "harbor", gloss = LayerGloss(ru = "гавань")),
            LayerEntry(entryId = "e3", stage = 1, chapterIdx = 0, targetText = "meadow", lemma = "meadow", gloss = LayerGloss(ru = "луг")),
            LayerEntry(entryId = "e4", stage = 3, chapterIdx = 0, targetText = "skipstage", lemma = "skipstage", gloss = LayerGloss(ru = "пропуск")),
        ))
        val candidates = collectWindowLayerCandidates(layer, listOf(0))
        assertEquals(listOf("e1", "e2", "e3"), candidates.entryIds)
        assertEquals(listOf("lantern", "harbor", "meadow"), candidates.lemmas)

        val items = buildWordCheckItems(
            selected = listOf(com.myreader.app.data.db.VocabWordEntity(lemma = "lantern", entityUuid = "u1", updatedAt = 0L)),
            entryByLemma = candidates.entryByLemma,
            targetPool = candidates.targetPool,
            meaningPool = candidates.meaningPool,
            bookFileHash = "hash",
            bookFileMd5 = "md5",
        )
        assertEquals(1, items.size)
        assertEquals("Он поднял ... над дверью.", items[0].maskedSentence)
        assertEquals("lantern", items[0].correctWord)
        assertTrue(items[0].wordOptions.contains("lantern"))
    }

    @Test
    fun buildWordCheckItems_usesCanonicalLemmaAndFiltersWordFamilyDistractors() {
        val layer = LayerFile(
            entries = listOf(
                LayerEntry(
                    entryId = "e_win",
                    stage = 1,
                    chapterIdx = 0,
                    sourceText = "окна",
                    targetText = "windows",
                    lemma = "window",
                    gloss = LayerGloss(ru = "окно", hint = "сущ.; оконный проём"),
                    checkPrompt = LayerCheckPrompt(
                        distractors = listOf("window", "windows", "jacket", "river"),
                    ),
                ),
                LayerEntry(entryId = "e_pal", stage = 1, chapterIdx = 0, targetText = "Palaces", lemma = "palace", gloss = LayerGloss(ru = "дворец")),
                LayerEntry(entryId = "e_walk", stage = 1, chapterIdx = 0, targetText = "walked", lemma = "walk", gloss = LayerGloss(ru = "идти")),
            )
        )
        val candidates = collectWindowLayerCandidates(layer, listOf(0))
        val items = buildWordCheckItems(
            selected = listOf(com.myreader.app.data.db.VocabWordEntity(lemma = "window", entityUuid = "u-win", updatedAt = 0L)),
            entryByLemma = candidates.entryByLemma,
            targetPool = candidates.targetPool + listOf("windows"),
            meaningPool = candidates.meaningPool,
            bookFileHash = "hash",
            bookFileMd5 = "md5",
        )
        assertEquals(1, items.size)
        val item = items[0]
        assertEquals("window", item.correctWord)
        assertEquals("window", item.targetText)
        assertEquals("window", item.displayText)
        assertTrue(item.wordOptions.none { it.equals("windows", ignoreCase = true) })
        assertEquals(4, item.wordOptions.size)

        val distractors = collectDistractors(
            correct = "walk",
            primary = listOf("walked", "walking", "walks", "river"),
            fallback = listOf("palaces", "Palace", "garden"),
            maxDistractors = 3,
            extraExcluded = listOf("walked"),
        )
        assertEquals(listOf("river", "palaces", "garden"), distractors)
    }

    @Test
    fun selectSilentWordsForCheck_andLanguageSettingsRoundTrip() = runTest {
        libraryRepo.saveLanguageSettings(
            LanguageSettings(
                enabled = true,
                densityPreset = "dense",
                profile = "deaf",
                checkWindowChapters = 3,
                ttsVoiceUri = "en-us-x-sfg-local",
            )
        )
        val loaded = libraryRepo.getLanguageSettings()
        assertEquals("dense", loaded.densityPreset)
        assertEquals("deaf", loaded.profile)
        assertEquals(3, loaded.checkWindowChapters)
        assertEquals("en-us-x-sfg-local", loaded.ttsVoiceUri)

        val hash = "sha256-book"
        val words = listOf(
            "e1" to "lantern",
            "e2" to "harbor",
            "e3" to "meadow",
            "e4" to "anchor",
        )
        for ((entryId, lemma) in words) {
            languageRepo.recordVocabEvent(
                RecordVocabEventInput(
                    lemma = lemma,
                    bookFileHash = hash,
                    entryId = entryId,
                    type = VocabEventType.EXPOSURE,
                    timestampMs = 1_000_000L,
                ),
                enqueueSync = true,
            )
        }
        // Make anchor hint_used so it is excluded from silent candidates
        languageRepo.recordVocabEvent(
            RecordVocabEventInput(
                lemma = "anchor",
                bookFileHash = hash,
                entryId = "e4",
                type = VocabEventType.HINT_USED,
                timestampMs = 1_005_000L,
            ),
            enqueueSync = true,
        )

        val selected = languageRepo.selectSilentWordsForCheck(
            bookFileHash = hash,
            windowEntryIds = words.map { it.first },
            windowLemmas = words.map { it.second },
            minCount = 3,
            maxCount = 5,
        )
        assertEquals(3, selected.size)
        assertTrue(selected.all { it.status == VocabStatus.SILENT })
        assertTrue(selected.none { it.lemma == "anchor" })
    }

    @Test
    fun readerJsBridge_dispatchesVocabSpotExposuresAndTts() {
        var clicked: VocabSpotClickPayload? = null
        var exposures: List<VocabExposurePayload> = emptyList()
        var spoken: Triple<String, String, Float>? = null
        var stopped = false

        val bridge = ReaderJsBridge(object : ReaderBridgeListener {
            override fun onBridgeReady() {}
            override fun onPositionChanged(payload: PositionPayload) {}
            override fun onChapterEdge(direction: Int) {}
            override fun onFootnoteClick(noteId: String) {}
            override fun onToggleChrome() {}
            override fun onVocabSpotClick(payload: VocabSpotClickPayload) {
                clicked = payload
            }
            override fun onVocabExposures(events: List<VocabExposurePayload>) {
                exposures = events
            }
            override fun onTtsSpeak(text: String, voiceId: String, rate: Float) {
                spoken = Triple(text, voiceId, rate)
            }
            override fun onTtsStop() {
                stopped = true
            }
            override fun onGetTtsVoicesJson(): String = """[{"id":"en-us-local","name":"English (US)","localeTag":"en-US","isOffline":true}]"""
        })

        bridge.onVocabSpotClick("""{"entryId":"e1","lemma":"lantern","targetText":"lantern","ru":"фонарь"}""")
        assertNotNull(clicked)
        assertEquals("lantern", clicked?.lemma)

        bridge.onVocabExposures("""[{"eventUuid":"u1","lemma":"lantern","entryId":"e1","bookFileHash":"abc","type":"exposure","timestampMs":5000}]""")
        assertEquals(1, exposures.size)
        assertEquals("u1", exposures[0].eventUuid)

        bridge.speakTts("lantern", "en-us-local", 0.9)
        assertEquals(Triple("lantern", "en-us-local", 0.9f), spoken)

        bridge.stopTts()
        assertTrue(stopped)
        assertTrue(bridge.getOfflineEnglishVoicesJson().contains("en-us-local"))
    }
}
