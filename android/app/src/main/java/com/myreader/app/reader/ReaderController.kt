package com.myreader.app.reader

import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.BookmarkEntity
import com.myreader.app.data.db.PresetEntity
import com.myreader.app.data.db.QuoteTagEntity
import com.myreader.app.data.db.ReadingHistoryEntity
import com.myreader.app.data.model.AppearanceSettings
import com.myreader.app.data.model.BookLayerStatus
import com.myreader.app.data.model.CreateQuoteRequest
import com.myreader.app.data.model.CreateTagAnchorRequest
import com.myreader.app.data.model.LanguageConstants
import com.myreader.app.data.model.LanguageSettings
import com.myreader.app.data.model.LayerEntry
import com.myreader.app.data.model.LayerFile
import com.myreader.app.data.model.QuoteKind
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteStatus
import com.myreader.app.data.model.QuoteWithTags
import com.myreader.app.data.model.RecordVocabEventInput
import com.myreader.app.data.model.TextQuoteSelector
import com.myreader.app.data.model.TtsVoiceInfo
import com.myreader.app.data.model.UpdateQuoteRequest
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.WordCheckBatch
import com.myreader.app.data.model.WordCheckItem
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.normalizeFileHash
import com.myreader.app.data.model.normalizeVocabLemma
import com.myreader.app.data.repository.LanguageRepository
import com.myreader.app.data.repository.LibraryRepository
import com.myreader.app.data.repository.QuotesRepository
import com.myreader.app.data.storage.AppStorage
import com.myreader.app.lookup.WikiLookupClient
import com.myreader.app.parser.FootnoteContent
import com.myreader.app.parser.ParsedBook
import com.myreader.app.parser.ParsedChapter
import com.myreader.app.parser.TocItem
import com.myreader.app.sync.SyncCoordinator
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File

@Serializable
data class JsChapterPayload(
    val bookId: Long,
    val bookTitle: String,
    val index: Int,
    val id: String,
    val title: String,
    val html: String,
    val charLength: Int,
    val startChar: Int,
    val totalChars: Int,
)

@Serializable
data class JsFlashTarget(
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val textAnchorJson: String = "",
    val text: String = "",
    val anchorExcerpt: String = "",
)

@Serializable
data class JsAnnotationQuoteDto(
    val id: Long,
    val kind: String,
    val role: String,
    val text: String,
    val chapterIdx: Int,
    val charOffset: Int,
    val textAnchorJson: String,
)

@Serializable
data class JsAnnotationTagAnchorDto(
    val id: Long,
    val name: String,
    val anchorChapterIdx: Int,
    val anchorCharOffset: Int,
    val anchorTextAnchorJson: String,
    val anchorExcerpt: String,
)

@Serializable
data class JsBookAnnotationsPayload(
    val quotes: List<JsAnnotationQuoteDto> = emptyList(),
    val tagAnchors: List<JsAnnotationTagAnchorDto> = emptyList(),
)

@Serializable
data class JsRestorePayload(
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val textAnchor: TextQuoteSelector? = null,
    val progressPercent: Double = 0.0,
    val goToEnd: Boolean = false,
    val flashTarget: JsFlashTarget? = null,
)

@Serializable
data class JsChapterLanguagePayload(
    val chapterIdx: Int = 0,
    val enabled: Boolean = true,
    val densityPreset: String = "base",
    val bookFileHash: String = "",
    val bookFileMd5: String = "",
    val entries: List<LayerEntry> = emptyList(),
)

@Serializable
data class JsLanguageConfigPayload(
    val enabled: Boolean = true,
    val densityPreset: String = "base",
    val bookFileHash: String = "",
    val bookFileMd5: String = "",
)

data class ChapterRenderRequest(
    val requestId: Long,
    val chapterJson: String,
    val settingsJson: String,
    val restoreJson: String,
    val customFontsJson: String,
    val annotationsJson: String = "",
    val languageJson: String = "",
)

enum class CaptureMode {
    REASON,
    QUOTE,
    TAG_ANCHOR,
    INSPECT,
    EDIT,
}

data class QuoteCaptureUiState(
    val mode: CaptureMode,
    val selection: SelectionPayload? = null,
    val inspectedQuote: QuoteWithTags? = null,
    val inspectedTagAnchor: QuoteTagEntity? = null,
    val initialRole: String = QuoteRole.YELLOW,
)

data class ReaderJumpTarget(
    val chapterIdx: Int,
    val charOffset: Int = 0,
    val textAnchorJson: String = "",
    val text: String = "",
    val progressPercent: Double = 0.0,
    val anchorExcerpt: String = "",
)

data class ReaderUiState(
    val isLoading: Boolean = true,
    val errorMessage: String? = null,
    val book: BookEntity? = null,
    val parsedBook: ParsedBook? = null,
    val currentChapterIdx: Int = 0,
    val chapterTitle: String = "",
    val statusLabel: String = "",
    val progressPercent: Double = 0.0,
    val chromeVisible: Boolean = false,
    val activeFootnote: FootnoteContent? = null,
    val settings: AppearanceSettings = AppearanceSettings(),
    val toc: List<TocItem> = emptyList(),
    val bookmarks: List<BookmarkEntity> = emptyList(),
    val quotes: List<QuoteWithTags> = emptyList(),
    val allTags: List<QuoteTagEntity> = emptyList(),
    val tagQuoteCounts: Map<Long, Int> = emptyMap(),
    val readingHistory: List<ReadingHistoryEntity> = emptyList(),
    val presets: List<PresetEntity> = emptyList(),
    val customFonts: List<CustomFontInfo> = emptyList(),
    val searchQuery: String = "",
    val searchResults: List<SearchMatch> = emptyList(),
    val activeSelection: SelectionPayload? = null,
    val captureSheetState: QuoteCaptureUiState? = null,
    val wordMeaningState: WordMeaningUiState? = null,
    val languageSettings: LanguageSettings = LanguageSettings(),
    val bookLayerStatus: String = "",
    val bookLayerEntriesCount: Int = 0,
    val activeVocabSpot: VocabSpotClickPayload? = null,
    val activeWordCheckBatch: WordCheckBatch? = null,
    val ttsVoices: List<TtsVoiceInfo> = emptyList(),
    val ttsAvailable: Boolean = false,
    val ttsStatusMessage: String = "",
    val pendingRenderRequest: ChapterRenderRequest? = null,
    val pendingSettingsJson: String? = null,
    val pendingSettingsVersion: Long = 0L,
    val pendingFontsJson: String? = null,
    val pendingAnnotationsJson: String? = null,
    val pendingAnnotationsVersion: Long = 0L,
    val pendingLanguageConfigJson: String? = null,
    val pendingLanguageConfigVersion: Long = 0L,
    val pendingFlushVocabVersion: Long = 0L,
    val pendingJumpTargetJson: String? = null,
    val pendingJumpTargetVersion: Long = 0L,
    val pendingFlashRange: Pair<Int, Int>? = null,
    val pendingFlashVersion: Long = 0L,
    val pendingClearSelectionVersion: Long = 0L,
    val statusNotice: String? = null,
)

class ReaderController(
    private val repository: LibraryRepository,
    private val sessionManager: BookSessionManager,
    private val scope: CoroutineScope,
    private val syncCoordinator: SyncCoordinator? = null,
    private val json: Json = LibraryRepository.defaultJson,
    private val persistScope: CoroutineScope = scope,
    private val quotesRepository: QuotesRepository? = null,
    private val languageRepository: LanguageRepository? = null,
    private val storage: AppStorage? = null,
    private val ttsManager: AndroidTtsManager? = null,
    private val wikiLookupClient: WikiLookupClient? = null,
    private val wordLookupRunner: (suspend (String) -> WordLookupResult)? = null,
    private val isOnlineProvider: () -> Boolean = { true },
) : ReaderBridgeListener {

    private val _uiState = MutableStateFlow(ReaderUiState())
    val uiState: StateFlow<ReaderUiState> = _uiState.asStateFlow()

    private val _hapticEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 2)
    val hapticEvents: SharedFlow<Unit> = _hapticEvents.asSharedFlow()

    private val wordCheckTracker = WordCheckWindowTracker()
    @Volatile
    private var activeLayerFile: LayerFile? = null
    @Volatile
    private var activeLayerFileHash: String = ""

    private var bridgeReady = false
    private var requestSeq = 0L
    private var lastPosition: PositionPayload? = null
    private var saveJob: Job? = null
    private var openSyncJob: Job? = null
    private var bookmarksJob: Job? = null
    private var presetsJob: Job? = null
    private var quotesJob: Job? = null
    private var tagsJob: Job? = null
    private var tagCountsJob: Job? = null
    private var ttsJob: Job? = null
    private var noticeJob: Job? = null
    private var wordMeaningJob: Job? = null
    private var wordMeaningSeq: Long = 0L
    @Volatile
    private var closeSyncDispatched = false
    private var pendingInitialTarget: ReaderJumpTarget? = null

    fun openBook(bookId: Long, initialTarget: ReaderJumpTarget? = null) {
        closeSyncDispatched = false
        pendingInitialTarget = initialTarget
        openSyncJob?.cancel()
        invalidateWordMeaning()
        sessionManager.activeBookId = bookId
        bookmarksJob?.cancel()
        bookmarksJob = scope.launch {
            repository.observeBookmarks(bookId).collect { list ->
                _uiState.update { it.copy(bookmarks = list) }
            }
        }
        presetsJob?.cancel()
        presetsJob = scope.launch {
            repository.ensureDefaultPresets()
            repository.observePresets().collect { list ->
                _uiState.update { it.copy(presets = list) }
            }
        }
        quotesJob?.cancel()
        tagsJob?.cancel()
        tagCountsJob?.cancel()
        if (quotesRepository != null) {
            quotesJob = scope.launch {
                quotesRepository.observeQuotesForBook(bookId).collect { list ->
                    _uiState.update { state ->
                        val nextState = state.copy(quotes = list)
                        withUpdatedAnnotations(nextState)
                    }
                }
            }
            tagsJob = scope.launch {
                quotesRepository.observeAllActiveTags().collect { list ->
                    _uiState.update { state ->
                        val nextState = state.copy(allTags = list)
                        withUpdatedAnnotations(nextState)
                    }
                }
            }
            tagCountsJob = scope.launch {
                quotesRepository.observeTagQuoteCounts().collect { counts ->
                    _uiState.update { it.copy(tagQuoteCounts = counts) }
                }
            }
        }

        ttsJob?.cancel()
        if (ttsManager != null) {
            ttsManager.initialize()
            ttsJob = scope.launch {
                ttsManager.state.collect { st ->
                    _uiState.update {
                        it.copy(
                            ttsVoices = st.voices,
                            ttsAvailable = st.isAvailable,
                            ttsStatusMessage = st.statusMessage,
                        )
                    }
                }
            }
        }

        scope.launch(Dispatchers.IO) {
            _uiState.update { it.copy(isLoading = true, errorMessage = null) }
            val entity = repository.getBookById(bookId)
            if (entity == null) {
                _uiState.update { it.copy(isLoading = false, errorMessage = "Книга не найдена в базе данных") }
                return@launch
            }
            val file = File(entity.filePath)
            if (!file.exists()) {
                _uiState.update { it.copy(isLoading = false, errorMessage = "Файл книги не найден: ${entity.filename}") }
                return@launch
            }

            val parsed = runCatching { sessionManager.openBook(bookId, file) }.getOrElse { err ->
                _uiState.update { it.copy(isLoading = false, errorMessage = "Ошибка разбора книги: ${err.message}") }
                return@launch
            }

            if (parsed.chapters.isEmpty()) {
                _uiState.update { it.copy(isLoading = false, errorMessage = "Книга не содержит читаемых глав") }
                return@launch
            }

            val settings = repository.getAppearanceSettings()
            val languageSettings = repository.getLanguageSettings()
            wordCheckTracker.reset()
            wordCheckTracker.setWindowChapters(languageSettings.checkWindowChapters)
            val layerLoad = loadBookLayerOnOpen(entity)
            activeLayerFile = layerLoad.layerFile
            activeLayerFileHash = layerLoad.effectiveFileHash

            val history = repository.getReadingHistory(bookId)
            val fonts = sessionManager.listCustomFonts()
            val safeChapterIdx = (initialTarget?.chapterIdx ?: entity.chapterIdx).coerceIn(0, parsed.chapters.lastIndex)
            val targetAnchorJson = initialTarget?.textAnchorJson?.takeIf { it.isNotBlank() } ?: entity.textAnchorJson
            val savedSelector = runCatching {
                if (targetAnchorJson.isNotBlank()) {
                    json.decodeFromString<TextQuoteSelector>(targetAnchorJson)
                } else {
                    null
                }
            }.getOrNull()

            if (quotesRepository != null && entity.fileMd5.isNotBlank()) {
                quotesJob?.cancel()
                quotesJob = scope.launch {
                    quotesRepository.observeQuotesForBook(bookId, entity.fileMd5).collect { list ->
                        _uiState.update { state ->
                            val nextState = state.copy(quotes = list)
                            withUpdatedAnnotations(nextState)
                        }
                    }
                }
            }

            val flash = initialTarget?.let { jt ->
                JsFlashTarget(
                    chapterIdx = safeChapterIdx,
                    charOffset = jt.charOffset,
                    textAnchorJson = jt.textAnchorJson,
                    text = jt.text,
                    anchorExcerpt = jt.anchorExcerpt,
                )
            }
            val restore = JsRestorePayload(
                chapterIdx = safeChapterIdx,
                charOffset = initialTarget?.charOffset ?: entity.charOffset,
                textAnchor = savedSelector,
                progressPercent = initialTarget?.progressPercent ?: entity.progressPercent,
                goToEnd = false,
                flashTarget = flash,
            )

            _uiState.update {
                it.copy(
                    isLoading = false,
                    book = entity,
                    parsedBook = parsed,
                    currentChapterIdx = safeChapterIdx,
                    chapterTitle = parsed.chapters[safeChapterIdx].title,
                    progressPercent = initialTarget?.progressPercent ?: entity.progressPercent,
                    settings = settings,
                    languageSettings = languageSettings,
                    bookLayerStatus = layerLoad.status,
                    bookLayerEntriesCount = layerLoad.entriesCount,
                    toc = parsed.toc,
                    readingHistory = history,
                    customFonts = fonts,
                )
            }

            if (bridgeReady) {
                pendingInitialTarget = null
                dispatchChapter(parsed, entity, safeChapterIdx, settings, restore, fonts)
            }
            if (syncCoordinator != null) {
                openSyncJob = scope.launch(Dispatchers.IO) {
                    val updated = runCatching { syncCoordinator.syncOnBookOpenIfEnabled(bookId) }.getOrDefault(false)
                    if (updated && _uiState.value.book?.id == bookId) {
                        val latest = repository.getBookById(bookId)
                        if (latest != null) {
                            _uiState.update { st ->
                                if (st.book?.id == bookId) st.copy(book = latest) else st
                            }
                            val curPos = lastPosition
                            val differs = curPos == null ||
                                curPos.chapterIdx != latest.chapterIdx ||
                                kotlin.math.abs(curPos.charOffset - latest.charOffset) >= 20 ||
                                kotlin.math.abs(curPos.progressPercent - latest.progressPercent) >= 0.2
                            if (differs && initialTarget == null) {
                                showStatusNotice("Позиция обновлена с другого устройства")
                            }
                        }
                    }
                }
            }
            syncCoordinator?.syncQuotesInBackground()
        }
    }

    override fun onBridgeReady() {
        bridgeReady = true
        val state = _uiState.value
        val parsed = state.parsedBook ?: return
        val entity = state.book ?: return
        val initTarget = pendingInitialTarget
        pendingInitialTarget = null
        val targetAnchorJson = initTarget?.textAnchorJson?.takeIf { it.isNotBlank() } ?: entity.textAnchorJson
        val savedSelector = runCatching {
            if (targetAnchorJson.isNotBlank()) {
                json.decodeFromString<TextQuoteSelector>(targetAnchorJson)
            } else {
                null
            }
        }.getOrNull()
        val safeIdx = (initTarget?.chapterIdx ?: state.currentChapterIdx).coerceIn(0, parsed.chapters.lastIndex)
        val restore = JsRestorePayload(
            chapterIdx = safeIdx,
            charOffset = initTarget?.charOffset ?: entity.charOffset,
            textAnchor = savedSelector,
            progressPercent = initTarget?.progressPercent ?: entity.progressPercent,
            flashTarget = initTarget?.let { jt ->
                JsFlashTarget(
                    chapterIdx = safeIdx,
                    charOffset = jt.charOffset,
                    textAnchorJson = jt.textAnchorJson,
                    text = jt.text,
                    anchorExcerpt = jt.anchorExcerpt,
                )
            },
        )
        dispatchChapter(parsed, entity, safeIdx, state.settings, restore, state.customFonts)
    }

    override fun onPositionChanged(payload: PositionPayload) {
        lastPosition = payload
        _uiState.update {
            it.copy(
                statusLabel = payload.statusLabel,
                progressPercent = payload.progressPercent,
            )
        }
        scheduleSaveProgress(payload)
    }

    override fun onChapterEdge(direction: Int) {
        val state = _uiState.value
        val parsed = state.parsedBook ?: return
        val entity = state.book ?: return
        val prevIdx = state.currentChapterIdx
        val nextIdx = prevIdx + direction
        if (nextIdx !in parsed.chapters.indices) return

        val restore = JsRestorePayload(
            chapterIdx = nextIdx,
            charOffset = 0,
            goToEnd = direction < 0,
        )
        _uiState.update {
            it.copy(
                currentChapterIdx = nextIdx,
                chapterTitle = parsed.chapters[nextIdx].title,
                activeFootnote = null,
            )
        }
        dispatchChapter(parsed, entity, nextIdx, state.settings, restore, state.customFonts)
        if (direction > 0) {
            maybeTriggerWordCheck(prevIdx, nextIdx)
        }
    }

    override fun onFootnoteClick(noteId: String) {
        val bookId = _uiState.value.book?.id ?: return
        if (noteId.isBlank()) return
        val note = sessionManager.getFootnote(bookId, noteId)
        if (note != null) {
            _uiState.update { it.copy(activeFootnote = note) }
        }
    }

    override fun onToggleChrome() {
        _uiState.update { it.copy(chromeVisible = !it.chromeVisible) }
    }

    override fun onSelectionChanged(payload: SelectionPayload?) {
        _uiState.update { state ->
            if (payload == null) {
                if (state.captureSheetState != null && state.captureSheetState.mode != CaptureMode.INSPECT && state.captureSheetState.mode != CaptureMode.EDIT) {
                    state.copy(activeSelection = null)
                } else {
                    state.copy(activeSelection = null)
                }
            } else {
                state.copy(
                    activeSelection = payload,
                    chromeVisible = false,
                    activeFootnote = null,
                )
            }
        }
    }

    override fun onAnnotationClick(payload: AnnotationClickPayload) {
        val state = _uiState.value
        invalidateWordMeaning()
        if (payload.kind == QuoteKind.TAG_ANCHOR) {
            val tag = state.allTags.firstOrNull { it.id == payload.id } ?: return
            _uiState.update {
                it.copy(
                    activeSelection = null,
                    chromeVisible = false,
                    activeFootnote = null,
                    captureSheetState = QuoteCaptureUiState(
                        mode = CaptureMode.INSPECT,
                        inspectedTagAnchor = tag,
                    ),
                )
            }
        } else {
            val quote = state.quotes.firstOrNull { it.quote.id == payload.id } ?: return
            _uiState.update {
                it.copy(
                    activeSelection = null,
                    chromeVisible = false,
                    activeFootnote = null,
                    captureSheetState = QuoteCaptureUiState(
                        mode = CaptureMode.INSPECT,
                        inspectedQuote = quote,
                    ),
                )
            }
        }
    }

    override fun onSelectionHaptic() {
        _hapticEvents.tryEmit(Unit)
    }

    override fun onVocabSpotClick(payload: VocabSpotClickPayload) {
        val normLemma = normalizeVocabLemma(payload.lemma)
        if (normLemma.isEmpty()) return
        val book = _uiState.value.book
        val effectiveHash = normalizeFileHash(payload.bookFileHash)
            .ifEmpty { activeLayerFileHash }
            .ifEmpty { normalizeFileHash(book?.fileHash.orEmpty()) }
        val effectiveMd5 = normalizeFileHash(payload.bookFileMd5)
            .ifEmpty { normalizeFileHash(book?.fileMd5.orEmpty()) }
        val enriched = payload.copy(
            lemma = normLemma,
            bookFileHash = effectiveHash,
            bookFileMd5 = effectiveMd5,
        )
        _uiState.update {
            it.copy(
                activeSelection = null,
                chromeVisible = false,
                activeFootnote = null,
                captureSheetState = null,
                activeVocabSpot = enriched,
            )
        }
        invalidateWordMeaning()
        val langRepo = languageRepository ?: return
        persistScope.launch(Dispatchers.IO) {
            withContext(NonCancellable) {
                val deviceId = runCatching { repository.getOrCreateQuoteDeviceId("android") }.getOrDefault("android")
                val res = runCatching {
                    langRepo.recordVocabEvent(
                        RecordVocabEventInput(
                            lemma = normLemma,
                            displayText = enriched.displayText.ifEmpty { enriched.targetText },
                            bookFileHash = effectiveHash,
                            bookFileMd5 = effectiveMd5,
                            entryId = enriched.entryId,
                            type = VocabEventType.HINT_USED,
                            timestampMs = System.currentTimeMillis(),
                            deviceId = deviceId,
                        ),
                        enqueueSync = true,
                    )
                }.getOrNull()
                if (res?.inserted == true) {
                    syncCoordinator?.onVocabMutation()
                }
            }
        }
    }

    override fun onVocabExposures(events: List<VocabExposurePayload>) {
        val langRepo = languageRepository ?: return
        if (events.isEmpty()) return
        val book = _uiState.value.book
        val fallbackHash = activeLayerFileHash.ifEmpty { normalizeFileHash(book?.fileHash.orEmpty()) }
        val fallbackMd5 = normalizeFileHash(book?.fileMd5.orEmpty())
        persistScope.launch(Dispatchers.IO) {
            withContext(NonCancellable) {
                val deviceId = runCatching { repository.getOrCreateQuoteDeviceId("android") }.getOrDefault("android")
                var anyInserted = false
                for (ev in events) {
                    if (ev.type != VocabEventType.EXPOSURE) continue
                    val normLemma = normalizeVocabLemma(ev.lemma)
                    if (normLemma.isEmpty()) continue
                    val res = runCatching {
                        langRepo.recordVocabEvent(
                            RecordVocabEventInput(
                                eventUuid = ev.eventUuid,
                                lemma = normLemma,
                                displayText = ev.displayText,
                                bookFileHash = normalizeFileHash(ev.bookFileHash).ifEmpty { fallbackHash },
                                bookFileMd5 = normalizeFileHash(ev.bookFileMd5).ifEmpty { fallbackMd5 },
                                entryId = ev.entryId,
                                type = VocabEventType.EXPOSURE,
                                timestampMs = ev.timestampMs,
                                deviceId = deviceId,
                            ),
                            enqueueSync = true,
                        )
                    }.getOrNull()
                    if (res?.inserted == true) {
                        anyInserted = true
                    }
                }
                if (anyInserted) {
                    syncCoordinator?.onVocabMutation()
                }
            }
        }
    }

    override fun onTtsSpeak(text: String, voiceId: String, rate: Float) {
        val chosenVoice = voiceId.trim().ifEmpty { _uiState.value.languageSettings.ttsVoiceUri }
        ttsManager?.speak(text = text, voiceId = chosenVoice, rate = rate)
    }

    override fun onTtsStop() {
        ttsManager?.stop()
    }

    override fun onGetTtsVoicesJson(): String {
        val voices = ttsManager?.listOfflineEnglishVoices().orEmpty()
        return runCatching { json.encodeToString(voices) }.getOrDefault("[]")
    }

    fun dismissVocabSpot() {
        ttsManager?.stop()
        _uiState.update { it.copy(activeVocabSpot = null) }
    }

    fun dismissWordCheck() {
        ttsManager?.stop()
        _uiState.update { it.copy(activeWordCheckBatch = null) }
    }

    fun lookupSelectionMeaning(rawText: String? = _uiState.value.activeSelection?.text) {
        val norm = rawText?.let { WikiLookupClient.normalizeQueryOrNull(it) } ?: return
        wordMeaningJob?.cancel()
        val reqId = ++wordMeaningSeq
        _uiState.update {
            it.copy(
                chromeVisible = false,
                activeFootnote = null,
                wordMeaningState = buildWordMeaningLoadingState(requestId = reqId, query = norm),
            )
        }
        val runner: (suspend (String) -> WordLookupResult)? = when {
            wordLookupRunner != null -> wordLookupRunner
            wikiLookupClient != null -> { query -> wikiLookupClient.lookup(query) }
            else -> null
        }
        if (runner == null) {
            _uiState.update { state ->
                if (wordMeaningSeq != reqId || state.wordMeaningState?.requestId != reqId) {
                    state
                } else {
                    state.copy(
                        wordMeaningState = buildWordMeaningErrorState(
                            requestId = reqId,
                            query = norm,
                            error = IllegalStateException("Сервис поиска недоступен"),
                            isOnline = isOnlineProvider(),
                        ),
                    )
                }
            }
            return
        }
        wordMeaningJob = scope.launch {
            val nextState = try {
                val result = runner(norm)
                buildWordMeaningResultState(requestId = reqId, query = norm, result = result)
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                buildWordMeaningErrorState(
                    requestId = reqId,
                    query = norm,
                    error = err,
                    isOnline = isOnlineProvider(),
                )
            }
            _uiState.update { state ->
                if (wordMeaningSeq != reqId || state.wordMeaningState?.requestId != reqId) {
                    state
                } else {
                    state.copy(wordMeaningState = nextState)
                }
            }
        }
    }

    fun retryWordMeaning() {
        val current = _uiState.value.wordMeaningState ?: return
        if (current.query.isBlank()) return
        lookupSelectionMeaning(current.query)
    }

    fun dismissWordMeaning(clearSelection: Boolean = true) {
        invalidateWordMeaning()
        if (clearSelection) {
            _uiState.update { state ->
                state.copy(
                    activeSelection = null,
                    pendingClearSelectionVersion = state.pendingClearSelectionVersion + 1L,
                )
            }
        }
    }

    private fun invalidateWordMeaning() {
        wordMeaningJob?.cancel()
        wordMeaningJob = null
        wordMeaningSeq += 1L
        _uiState.update { state ->
            if (state.wordMeaningState == null) state else state.copy(wordMeaningState = null)
        }
    }

    fun speakEnglish(text: String, rate: Float = 1.0f) {
        val cfg = _uiState.value.languageSettings
        ttsManager?.speak(text = text, voiceId = cfg.ttsVoiceUri, rate = rate)
    }

    fun refreshTtsVoices() {
        ttsManager?.refreshVoices()
    }

    fun recordWordCheckResult(item: WordCheckItem, eventType: String) {
        val langRepo = languageRepository ?: return
        val allowed = eventType == VocabEventType.CHECK_PASS ||
            eventType == VocabEventType.CHECK_FAIL ||
            eventType == VocabEventType.CHECK_SKIP
        if (!allowed) return
        persistScope.launch(Dispatchers.IO) {
            withContext(NonCancellable) {
                val deviceId = runCatching { repository.getOrCreateQuoteDeviceId("android") }.getOrDefault("android")
                val res = runCatching {
                    langRepo.recordVocabEvent(
                        RecordVocabEventInput(
                            entityUuid = item.entityUuid,
                            lemma = item.lemma,
                            displayText = item.displayText,
                            bookFileHash = item.bookFileHash,
                            bookFileMd5 = item.bookFileMd5,
                            entryId = item.entryId,
                            type = eventType,
                            timestampMs = System.currentTimeMillis(),
                            deviceId = deviceId,
                        ),
                        enqueueSync = true,
                    )
                }.getOrNull()
                if (res?.inserted == true) {
                    syncCoordinator?.onVocabMutation()
                }
            }
        }
    }

    fun skipRemainingWordCheck(items: List<WordCheckItem>) {
        items.forEach { item ->
            recordWordCheckResult(item, VocabEventType.CHECK_SKIP)
        }
        dismissWordCheck()
    }

    fun updateLanguageSettings(transform: (LanguageSettings) -> LanguageSettings) {
        val prev = _uiState.value.languageSettings
        val updated = transform(prev).normalized()
        wordCheckTracker.setWindowChapters(updated.checkWindowChapters)
        val configChanged = updated.enabled != prev.enabled || updated.densityPreset != prev.densityPreset
        val book = _uiState.value.book
        val configJson = if (configChanged) {
            json.encodeToString(
                JsLanguageConfigPayload(
                    enabled = updated.enabled,
                    densityPreset = updated.densityPreset,
                    bookFileHash = activeLayerFileHash.ifEmpty { normalizeFileHash(book?.fileHash.orEmpty()) },
                    bookFileMd5 = normalizeFileHash(book?.fileMd5.orEmpty()),
                )
            )
        } else {
            null
        }
        _uiState.update {
            it.copy(
                languageSettings = updated,
                pendingLanguageConfigJson = configJson ?: it.pendingLanguageConfigJson,
                pendingLanguageConfigVersion = if (configJson != null) {
                    it.pendingLanguageConfigVersion + 1L
                } else {
                    it.pendingLanguageConfigVersion
                },
            )
        }
        scope.launch(Dispatchers.IO) {
            repository.saveLanguageSettings(updated)
        }
    }

    fun markLanguageConfigDispatched() {
        _uiState.update { it.copy(pendingLanguageConfigJson = null) }
    }

    fun requestFlushVocabExposures() {
        _uiState.update { it.copy(pendingFlushVocabVersion = it.pendingFlushVocabVersion + 1L) }
    }

    fun openCaptureMode(mode: CaptureMode, initialRole: String = QuoteRole.YELLOW) {
        val sel = _uiState.value.activeSelection ?: return
        _uiState.update {
            it.copy(
                captureSheetState = QuoteCaptureUiState(
                    mode = mode,
                    selection = sel,
                    initialRole = initialRole,
                ),
            )
        }
    }

    fun openEditQuoteFromPanel(quote: QuoteWithTags) {
        _uiState.update {
            it.copy(
                activeSelection = null,
                captureSheetState = QuoteCaptureUiState(
                    mode = CaptureMode.EDIT,
                    inspectedQuote = quote,
                    initialRole = quote.quote.role.ifBlank { QuoteRole.YELLOW },
                ),
            )
        }
    }

    fun closeCaptureSheet(clearSelection: Boolean = true) {
        _uiState.update { state ->
            if (clearSelection) {
                state.copy(
                    captureSheetState = null,
                    activeSelection = null,
                    pendingClearSelectionVersion = state.pendingClearSelectionVersion + 1L,
                )
            } else {
                state.copy(captureSheetState = null)
            }
        }
    }

    fun clearActiveSelection() {
        _uiState.update { state ->
            state.copy(
                activeSelection = null,
                pendingClearSelectionVersion = state.pendingClearSelectionVersion + 1L,
            )
        }
    }

    fun submitNewQuote(role: String, tags: List<String>, comment: String) {
        val repo = quotesRepository ?: return
        val state = _uiState.value
        val book = state.book ?: return
        val sel = state.captureSheetState?.selection ?: state.activeSelection ?: return

        scope.launch(Dispatchers.IO) {
            val deviceId = runCatching { repository.getOrCreateQuoteDeviceId("android") }.getOrDefault("android")
            runCatching {
                repo.createQuote(
                    CreateQuoteRequest(
                        bookId = book.id,
                        bookFileMd5 = book.fileMd5,
                        bookFilename = book.filename,
                        bookTitle = book.title,
                        bookAuthor = book.author,
                        kind = QuoteKind.QUOTE,
                        role = role,
                        text = sel.text,
                        contextBefore = sel.contextBefore,
                        contextAfter = sel.contextAfter,
                        comment = comment,
                        chapterIdx = sel.chapterIdx,
                        charOffset = sel.startChar,
                        textAnchorJson = sel.textAnchorJson,
                        progressPercent = sel.progressPercent,
                        status = QuoteStatus.INBOX,
                        deviceId = deviceId,
                        tags = tags,
                    )
                )
            }.onSuccess {
                _uiState.update { s ->
                    s.copy(
                        activeSelection = null,
                        captureSheetState = null,
                        pendingClearSelectionVersion = s.pendingClearSelectionVersion + 1L,
                        pendingFlashRange = sel.startChar to sel.endChar,
                        pendingFlashVersion = s.pendingFlashVersion + 1L,
                    )
                }
                showStatusNotice("Цитата сохранена")
                syncCoordinator?.onQuoteMutation()
            }.onFailure { err ->
                showStatusNotice("Ошибка сохранения: ${err.message ?: "проверьте теги"}")
            }
        }
    }

    fun submitNewTagAnchor(name: String, excerpt: String) {
        val repo = quotesRepository ?: return
        val state = _uiState.value
        val book = state.book ?: return
        val sel = state.captureSheetState?.selection ?: state.activeSelection ?: return

        scope.launch(Dispatchers.IO) {
            runCatching {
                repo.createTagAnchor(
                    CreateTagAnchorRequest(
                        name = name,
                        anchorBookId = book.id,
                        anchorBookMd5 = book.fileMd5,
                        anchorChapterIdx = sel.chapterIdx,
                        anchorCharOffset = sel.startChar,
                        anchorTextAnchorJson = sel.textAnchorJson,
                        anchorExcerpt = excerpt.ifBlank { sel.text }.take(120),
                    )
                )
            }.onSuccess { tag ->
                _uiState.update { s ->
                    s.copy(
                        activeSelection = null,
                        captureSheetState = null,
                        pendingClearSelectionVersion = s.pendingClearSelectionVersion + 1L,
                        pendingFlashRange = sel.startChar to sel.endChar,
                        pendingFlashVersion = s.pendingFlashVersion + 1L,
                    )
                }
                showStatusNotice("Тег-якорь #${tag.name} создан")
                syncCoordinator?.onQuoteMutation()
            }.onFailure { err ->
                showStatusNotice("Ошибка создания якоря: ${err.message ?: "неверное имя"}")
            }
        }
    }

    fun updateExistingQuote(
        quoteId: Long,
        role: String,
        tags: List<String>,
        comment: String,
        status: String,
    ) {
        val repo = quotesRepository ?: return
        scope.launch(Dispatchers.IO) {
            runCatching {
                repo.updateQuote(
                    UpdateQuoteRequest(
                        id = quoteId,
                        role = role,
                        comment = comment,
                        status = status,
                        tags = tags,
                    )
                )
            }.onSuccess {
                _uiState.update { it.copy(captureSheetState = null) }
                showStatusNotice("Цитата обновлена")
                syncCoordinator?.onQuoteMutation()
            }.onFailure { err ->
                showStatusNotice("Ошибка обновления: ${err.message ?: "проверьте теги"}")
            }
        }
    }

    fun deleteExistingQuote(quoteId: Long) {
        val repo = quotesRepository ?: return
        scope.launch(Dispatchers.IO) {
            runCatching {
                repo.deleteQuote(quoteId)
            }.onSuccess {
                _uiState.update { it.copy(captureSheetState = null) }
                showStatusNotice("Цитата удалена")
                syncCoordinator?.onQuoteMutation()
            }.onFailure { err ->
                showStatusNotice("Ошибка удаления: ${err.message ?: ""}")
            }
        }
    }

    fun showStatusNotice(message: String) {
        noticeJob?.cancel()
        _uiState.update { it.copy(statusNotice = message) }
        noticeJob = scope.launch {
            delay(2500L)
            _uiState.update { cur ->
                if (cur.statusNotice == message) cur.copy(statusNotice = null) else cur
            }
        }
    }

    fun clearStatusNotice() {
        noticeJob?.cancel()
        _uiState.update { it.copy(statusNotice = null) }
    }

    fun dismissFootnote() {
        _uiState.update { it.copy(activeFootnote = null) }
    }

    fun jumpToChapter(chapterIdx: Int, charOffset: Int = 0, selector: TextQuoteSelector? = null) {
        val state = _uiState.value
        val parsed = state.parsedBook ?: return
        val entity = state.book ?: return
        val prevIdx = state.currentChapterIdx
        val safeIdx = chapterIdx.coerceIn(0, parsed.chapters.lastIndex)
        val restore = JsRestorePayload(
            chapterIdx = safeIdx,
            charOffset = charOffset,
            textAnchor = selector,
        )
        _uiState.update {
            it.copy(
                currentChapterIdx = safeIdx,
                chapterTitle = parsed.chapters[safeIdx].title,
                chromeVisible = false,
                activeSelection = null,
                captureSheetState = null,
                activeFootnote = null,
            )
        }
        invalidateWordMeaning()
        dispatchChapter(parsed, entity, safeIdx, state.settings, restore, state.customFonts)
        if (safeIdx > prevIdx) {
            maybeTriggerWordCheck(prevIdx, safeIdx)
        }
    }

    fun jumpToQuote(quote: QuoteWithTags) {
        val q = quote.quote
        val target = JsFlashTarget(
            chapterIdx = q.chapterIdx,
            charOffset = q.charOffset,
            textAnchorJson = q.textAnchorJson,
            text = q.text,
        )
        jumpToFlashTarget(
            targetChapterIdx = q.chapterIdx,
            charOffset = q.charOffset,
            textAnchorJson = q.textAnchorJson,
            progressPercent = q.progressPercent,
            target = target,
        )
    }

    fun jumpToTagAnchor(tag: QuoteTagEntity) {
        val target = JsFlashTarget(
            chapterIdx = tag.anchorChapterIdx,
            charOffset = tag.anchorCharOffset,
            textAnchorJson = tag.anchorTextAnchorJson,
            text = tag.anchorExcerpt.ifBlank { tag.name },
            anchorExcerpt = tag.anchorExcerpt,
        )
        jumpToFlashTarget(
            targetChapterIdx = tag.anchorChapterIdx,
            charOffset = tag.anchorCharOffset,
            textAnchorJson = tag.anchorTextAnchorJson,
            progressPercent = 0.0,
            target = target,
        )
    }

    private fun jumpToFlashTarget(
        targetChapterIdx: Int,
        charOffset: Int,
        textAnchorJson: String,
        progressPercent: Double,
        target: JsFlashTarget,
    ) {
        val state = _uiState.value
        val parsed = state.parsedBook ?: return
        val entity = state.book ?: return
        val safeIdx = targetChapterIdx.coerceIn(0, parsed.chapters.lastIndex)

        if (safeIdx == state.currentChapterIdx && bridgeReady) {
            val payloadJson = json.encodeToString(target.copy(chapterIdx = safeIdx))
            _uiState.update {
                it.copy(
                    chromeVisible = false,
                    activeSelection = null,
                    captureSheetState = null,
                    activeFootnote = null,
                    pendingClearSelectionVersion = it.pendingClearSelectionVersion + 1L,
                    pendingJumpTargetJson = payloadJson,
                    pendingJumpTargetVersion = it.pendingJumpTargetVersion + 1L,
                )
            }
            return
        }

        val selector = runCatching {
            if (textAnchorJson.isNotBlank()) json.decodeFromString<TextQuoteSelector>(textAnchorJson) else null
        }.getOrNull()
        val restore = JsRestorePayload(
            chapterIdx = safeIdx,
            charOffset = charOffset,
            textAnchor = selector,
            progressPercent = progressPercent,
            flashTarget = target.copy(chapterIdx = safeIdx),
        )
        _uiState.update {
            it.copy(
                currentChapterIdx = safeIdx,
                chapterTitle = parsed.chapters[safeIdx].title,
                chromeVisible = false,
                activeSelection = null,
                captureSheetState = null,
                activeFootnote = null,
                pendingClearSelectionVersion = it.pendingClearSelectionVersion + 1L,
            )
        }
        dispatchChapter(parsed, entity, safeIdx, state.settings, restore, state.customFonts)
    }

    fun addCurrentBookmark(note: String = "") {
        val bookId = _uiState.value.book?.id ?: return
        val pos = lastPosition ?: PositionPayload(
            chapterIdx = _uiState.value.currentChapterIdx,
            charOffset = _uiState.value.book?.charOffset ?: 0,
            progressPercent = _uiState.value.progressPercent,
        )
        val excerpt = buildBookmarkExcerpt(pos)
        scope.launch(Dispatchers.IO) {
            runCatching {
                repository.addBookmark(
                    bookId = bookId,
                    chapterIdx = pos.chapterIdx,
                    charOffset = pos.charOffset,
                    selector = pos.textAnchor,
                    excerpt = excerpt,
                    note = note.trim(),
                    progressPercent = pos.progressPercent,
                )
            }.onSuccess {
                showStatusNotice("Закладка сохранена")
                syncCoordinator?.onQuoteMutation()
            }.onFailure { err ->
                showStatusNotice("Ошибка закладки: ${err.message ?: ""}")
            }
        }
    }

    fun deleteBookmark(bookmarkId: Long) {
        scope.launch(Dispatchers.IO) {
            repository.deleteBookmark(bookmarkId)
            showStatusNotice("Закладка удалена")
            syncCoordinator?.onQuoteMutation()
        }
    }

    fun jumpToBookmark(bookmark: BookmarkEntity) {
        val target = JsFlashTarget(
            chapterIdx = bookmark.chapterIdx,
            charOffset = bookmark.charOffset,
            textAnchorJson = bookmark.textAnchorJson,
            text = bookmark.excerpt,
        )
        jumpToFlashTarget(
            targetChapterIdx = bookmark.chapterIdx,
            charOffset = bookmark.charOffset,
            textAnchorJson = bookmark.textAnchorJson,
            progressPercent = bookmark.progressPercent,
            target = target,
        )
    }

    fun loadReadingHistory() {
        val bookId = _uiState.value.book?.id ?: return
        scope.launch(Dispatchers.IO) {
            val list = repository.getReadingHistory(bookId)
            _uiState.update { it.copy(readingHistory = list) }
        }
    }

    fun resetCloseSyncFlag() {
        closeSyncDispatched = false
    }

    fun rollbackToHistory(entry: ReadingHistoryEntity) {
        val selector = runCatching {
            if (entry.textAnchorJson.isNotBlank()) {
                json.decodeFromString<TextQuoteSelector>(entry.textAnchorJson)
            } else {
                null
            }
        }.getOrNull()
        val bookId = _uiState.value.book?.id
        lastPosition = PositionPayload(
            chapterIdx = entry.chapterIdx,
            charOffset = entry.charOffset,
            textAnchor = selector ?: TextQuoteSelector(),
            progressPercent = entry.progressPercent,
        )
        if (bookId != null) {
            scope.launch(Dispatchers.IO) {
                repository.updateReadingProgress(
                    bookId = bookId,
                    chapterIdx = entry.chapterIdx,
                    charOffset = entry.charOffset,
                    selector = selector ?: TextQuoteSelector(),
                    progressPercent = entry.progressPercent,
                    recordHistory = false,
                )
            }
        }
        jumpToChapter(entry.chapterIdx, entry.charOffset, selector)
    }

    fun searchInBook(query: String) {
        val bookId = _uiState.value.book?.id ?: return
        _uiState.update { it.copy(searchQuery = query) }
        if (query.trim().length < 2) {
            _uiState.update { it.copy(searchResults = emptyList()) }
            return
        }
        scope.launch(Dispatchers.IO) {
            val matches = sessionManager.searchInBook(bookId, query)
            _uiState.update { it.copy(searchResults = matches) }
        }
    }

    fun applyPreset(preset: PresetEntity) {
        val parsed = runCatching {
            json.decodeFromString<AppearanceSettings>(preset.settingsJson)
        }.getOrNull() ?: return
        updateAppearance { parsed }
    }

    fun saveCurrentToPreset(slot: Int, name: String) {
        val current = _uiState.value.settings
        val cleanName = name.trim().ifEmpty { "Моя тема $slot" }
        scope.launch(Dispatchers.IO) {
            repository.savePreset(slot, cleanName, current)
        }
    }

    fun deletePreset(slot: Int) {
        scope.launch(Dispatchers.IO) {
            repository.deletePreset(slot)
        }
    }

    fun refreshCustomFonts() {
        scope.launch(Dispatchers.IO) {
            val fonts = sessionManager.listCustomFonts()
            _uiState.update {
                it.copy(
                    customFonts = fonts,
                    pendingFontsJson = json.encodeToString(fonts),
                )
            }
        }
    }

    fun updateAppearance(transform: (AppearanceSettings) -> AppearanceSettings) {
        val updated = transform(_uiState.value.settings)
        val settingsJson = json.encodeToString(updated)
        _uiState.update {
            it.copy(
                settings = updated,
                pendingSettingsJson = settingsJson,
                pendingSettingsVersion = it.pendingSettingsVersion + 1L,
            )
        }
        scope.launch(Dispatchers.IO) {
            repository.saveAppearanceSettings(updated)
        }
    }

    fun markRenderDispatched(requestId: Long) {
        _uiState.update { state ->
            if (state.pendingRenderRequest?.requestId == requestId) {
                state.copy(pendingRenderRequest = null)
            } else {
                state
            }
        }
    }

    fun markSettingsDispatched() {
        _uiState.update { it.copy(pendingSettingsJson = null) }
    }

    fun markFontsDispatched() {
        _uiState.update { it.copy(pendingFontsJson = null) }
    }

    fun markAnnotationsDispatched() {
        _uiState.update { it.copy(pendingAnnotationsJson = null) }
    }

    fun markJumpTargetDispatched() {
        _uiState.update { it.copy(pendingJumpTargetJson = null) }
    }

    fun markFlashDispatched() {
        _uiState.update { it.copy(pendingFlashRange = null) }
    }

    fun getBookTagAnchors(): List<QuoteTagEntity> =
        filterBookTagAnchors(_uiState.value.book, _uiState.value.allTags)

    private fun filterBookTagAnchors(book: BookEntity?, tags: List<QuoteTagEntity>): List<QuoteTagEntity> {
        if (book == null) return emptyList()
        return tags.filter { t ->
            t.isAnchor == 1 && (
                t.anchorBookId == book.id ||
                    (book.fileMd5.isNotBlank() && t.anchorBookMd5.equals(book.fileMd5, ignoreCase = true))
                )
        }
    }

    private fun buildAnnotationsJson(
        book: BookEntity?,
        quotes: List<QuoteWithTags>,
        tags: List<QuoteTagEntity>,
    ): String {
        val quoteDtos = quotes
            .filter { it.quote.kind == QuoteKind.QUOTE }
            .map { qwt ->
                val q = qwt.quote
                JsAnnotationQuoteDto(
                    id = q.id,
                    kind = q.kind,
                    role = q.role.ifBlank { QuoteRole.YELLOW },
                    text = q.text,
                    chapterIdx = q.chapterIdx,
                    charOffset = q.charOffset,
                    textAnchorJson = q.textAnchorJson,
                )
            }
        val anchorDtos = filterBookTagAnchors(book, tags).map { t ->
            JsAnnotationTagAnchorDto(
                id = t.id,
                name = t.name,
                anchorChapterIdx = t.anchorChapterIdx,
                anchorCharOffset = t.anchorCharOffset,
                anchorTextAnchorJson = t.anchorTextAnchorJson,
                anchorExcerpt = t.anchorExcerpt,
            )
        }
        return json.encodeToString(
            JsBookAnnotationsPayload(
                quotes = quoteDtos,
                tagAnchors = anchorDtos,
            )
        )
    }

    private fun withUpdatedAnnotations(state: ReaderUiState): ReaderUiState {
        if (state.book == null) return state
        val payload = buildAnnotationsJson(state.book, state.quotes, state.allTags)
        return state.copy(
            pendingAnnotationsJson = payload,
            pendingAnnotationsVersion = state.pendingAnnotationsVersion + 1L,
        )
    }

    fun flushProgress(recordHistory: Boolean = true, syncOnClose: Boolean = false) {
        val pos = lastPosition
        val bookId = _uiState.value.book?.id ?: return
        val shouldSyncClose = syncOnClose && !closeSyncDispatched
        if (shouldSyncClose) {
            closeSyncDispatched = true
        }
        saveJob?.cancel()
        persistScope.launch(Dispatchers.IO) {
            withContext(NonCancellable) {
                if (pos != null) {
                    repository.updateReadingProgress(
                        bookId = bookId,
                        chapterIdx = pos.chapterIdx,
                        charOffset = pos.charOffset,
                        selector = pos.textAnchor,
                        progressPercent = pos.progressPercent,
                        recordHistory = recordHistory,
                    )
                }
                if (shouldSyncClose) {
                    syncCoordinator?.onBookClosed(bookId)
                }
            }
        }
    }

    private fun buildBookmarkExcerpt(pos: PositionPayload): String {
        val anchorText = "${pos.textAnchor.prefix}${pos.textAnchor.anchor}${pos.textAnchor.suffix}".trim()
        if (anchorText.isNotEmpty()) return anchorText.take(96)
        val ch = _uiState.value.parsedBook?.chapters?.getOrNull(pos.chapterIdx)
        return ch?.title?.ifEmpty { "Глава ${pos.chapterIdx + 1}" } ?: "Позиция"
    }

    private fun scheduleSaveProgress(payload: PositionPayload) {
        val bookId = _uiState.value.book?.id ?: return
        saveJob?.cancel()
        saveJob = scope.launch(Dispatchers.IO) {
            delay(800L)
            repository.updateReadingProgress(
                bookId = bookId,
                chapterIdx = payload.chapterIdx,
                charOffset = payload.charOffset,
                selector = payload.textAnchor,
                progressPercent = payload.progressPercent,
                recordHistory = false,
            )
        }
    }

    private fun dispatchChapter(
        parsed: ParsedBook,
        entity: BookEntity,
        chapterIdx: Int,
        settings: AppearanceSettings,
        restore: JsRestorePayload,
        fonts: List<CustomFontInfo>,
    ) {
        val chapter: ParsedChapter = parsed.chapters.getOrNull(chapterIdx) ?: return
        val chPayload = JsChapterPayload(
            bookId = entity.id,
            bookTitle = parsed.title,
            index = chapter.index,
            id = chapter.id,
            title = chapter.title,
            html = chapter.html,
            charLength = chapter.charLength,
            startChar = chapter.startChar,
            totalChars = parsed.totalChars,
        )
        val stateSnap = _uiState.value
        val langPayload = buildChapterLanguageJson(
            chapterIdx = chapterIdx,
            entity = entity,
            languageSettings = stateSnap.languageSettings,
        )
        val req = ChapterRenderRequest(
            requestId = ++requestSeq,
            chapterJson = json.encodeToString(chPayload),
            settingsJson = json.encodeToString(settings),
            restoreJson = json.encodeToString(restore),
            customFontsJson = json.encodeToString(fonts),
            annotationsJson = buildAnnotationsJson(entity, stateSnap.quotes, stateSnap.allTags),
            languageJson = langPayload,
        )
        _uiState.update { it.copy(pendingRenderRequest = req) }
    }

    private data class LayerLoadResult(
        val status: String,
        val entriesCount: Int,
        val layerFile: LayerFile?,
        val effectiveFileHash: String,
    )

    private suspend fun loadBookLayerOnOpen(entity: BookEntity): LayerLoadResult {
        val langRepo = languageRepository ?: return LayerLoadResult("", 0, null, normalizeFileHash(entity.fileHash))
        val normHash = normalizeFileHash(entity.fileHash)
        if (entity.format.equals("epub", ignoreCase = true)) {
            return LayerLoadResult("epub_deferred", 0, null, normHash)
        }
        runCatching { langRepo.relinkOrphanBookLayers() }
        val layer = langRepo.getBookLayerByBookId(entity.id)
            ?: (if (normHash.isNotEmpty()) langRepo.getBookLayerByFileHash(normHash) else null)
        if (layer == null) {
            return LayerLoadResult("missing", 0, null, normHash)
        }
        if (layer.status != BookLayerStatus.READY) {
            return LayerLoadResult(layer.status, layer.entriesCount, null, normalizeFileHash(layer.fileHash).ifEmpty { normHash })
        }
        val layerFileObj = layer.localPath.takeIf { it.isNotBlank() }?.let(::File)?.takeIf { it.isFile }
            ?: storage?.layerFile(layer.fileHash)?.takeIf { it.isFile }
        if (layerFileObj == null) {
            return LayerLoadResult("missing", 0, null, normalizeFileHash(layer.fileHash).ifEmpty { normHash })
        }
        val parsed = runCatching {
            json.decodeFromString(LayerFile.serializer(), layerFileObj.readText(Charsets.UTF_8))
        }.getOrNull()
        if (parsed == null) {
            return LayerLoadResult(BookLayerStatus.ERROR, 0, null, normalizeFileHash(layer.fileHash).ifEmpty { normHash })
        }
        val effectiveHash = normHash
            .ifEmpty { normalizeFileHash(layer.fileHash) }
            .ifEmpty { normalizeFileHash(parsed.book.fileHash) }
        return LayerLoadResult(
            status = BookLayerStatus.READY,
            entriesCount = parsed.entries.size,
            layerFile = parsed,
            effectiveFileHash = effectiveHash,
        )
    }

    private fun buildChapterLanguageJson(
        chapterIdx: Int,
        entity: BookEntity,
        languageSettings: LanguageSettings,
    ): String {
        val entries = activeLayerFile?.entries
            ?.filter { it.chapterIdx == chapterIdx && it.stage <= LanguageConstants.LANGUAGE_MVP_MAX_STAGE }
            .orEmpty()
        val payload = JsChapterLanguagePayload(
            chapterIdx = chapterIdx,
            enabled = languageSettings.enabled,
            densityPreset = languageSettings.densityPreset,
            bookFileHash = activeLayerFileHash.ifEmpty { normalizeFileHash(entity.fileHash) },
            bookFileMd5 = normalizeFileHash(entity.fileMd5),
            entries = entries,
        )
        return json.encodeToString(payload)
    }

    private fun maybeTriggerWordCheck(prevChapterIdx: Int, nextChapterIdx: Int) {
        val langRepo = languageRepository ?: return
        val state = _uiState.value
        if (!state.languageSettings.enabled) return
        if (state.activeWordCheckBatch != null) return
        val layer = activeLayerFile ?: return
        val book = state.book ?: return
        val windowChapters = wordCheckTracker.recordChapterTransition(prevChapterIdx, nextChapterIdx) ?: return

        wordCheckTracker.inFlight = true
        val bookHash = activeLayerFileHash
            .ifEmpty { normalizeFileHash(book.fileHash) }
            .ifEmpty { normalizeFileHash(layer.book.fileHash) }
        val bookMd5 = normalizeFileHash(book.fileMd5)
            .ifEmpty { normalizeFileHash(layer.book.fileMd5) }

        scope.launch(Dispatchers.IO) {
            try {
                val candidates = collectWindowLayerCandidates(layer, windowChapters)
                if (candidates.lemmas.isEmpty()) return@launch
                val selected = langRepo.selectSilentWordsForCheck(
                    bookFileHash = bookHash,
                    windowEntryIds = candidates.entryIds,
                    windowLemmas = candidates.lemmas,
                    minCount = LanguageConstants.WORD_CHECK_MIN_ITEMS,
                    maxCount = LanguageConstants.WORD_CHECK_MAX_ITEMS,
                )
                if (selected.isEmpty()) return@launch
                val items = buildWordCheckItems(
                    selected = selected,
                    entryByLemma = candidates.entryByLemma,
                    targetPool = candidates.targetPool,
                    meaningPool = candidates.meaningPool,
                    bookFileHash = bookHash,
                    bookFileMd5 = bookMd5,
                )
                if (items.size < LanguageConstants.WORD_CHECK_MIN_ITEMS) return@launch
                wordCheckTracker.markWindowShown(windowChapters)
                _uiState.update {
                    it.copy(
                        activeWordCheckBatch = WordCheckBatch(
                            bookId = book.id,
                            bookFileHash = bookHash,
                            bookFileMd5 = bookMd5,
                            chapters = windowChapters,
                            items = items,
                        ),
                        chromeVisible = false,
                        activeVocabSpot = null,
                    )
                }
            } finally {
                wordCheckTracker.inFlight = false
            }
        }
    }
}
