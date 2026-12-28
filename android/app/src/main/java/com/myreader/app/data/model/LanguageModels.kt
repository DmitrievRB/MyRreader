package com.myreader.app.data.model

import com.myreader.app.data.db.VocabEventEntity
import com.myreader.app.data.db.VocabWordEntity
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import java.util.Locale

object BookLayerStatus {
    const val QUEUED = "queued"
    const val GENERATING = "generating"
    const val READY = "ready"
    const val ERROR = "error"

    fun isValid(value: String): Boolean =
        value == QUEUED || value == GENERATING || value == READY || value == ERROR
}

object VocabStatus {
    const val UNTESTED = "untested"
    const val HINT_USED = "hint_used"
    const val SILENT = "silent"

    fun isValid(value: String): Boolean =
        value == UNTESTED || value == HINT_USED || value == SILENT
}

object VocabEventType {
    const val EXPOSURE = "exposure"
    const val HINT_USED = "hint_used"
    const val CHECK_PASS = "check_pass"
    const val CHECK_FAIL = "check_fail"
    const val CHECK_SKIP = "check_skip"

    fun isValid(value: String): Boolean =
        value == EXPOSURE || value == HINT_USED || value == CHECK_PASS || value == CHECK_FAIL || value == CHECK_SKIP
}

object LangEntryKind {
    const val WORD = "word"
    const val CHUNK = "chunk"
}

object LangDensityPreset {
    const val LIGHT = "light"
    const val BASE = "base"
    const val DENSE = "dense"
}

object LangProfile {
    const val HEARING = "hearing"
    const val DEAF = "deaf"
}

object LanguageConstants {
    const val VOCAB_EXPOSURE_CYCLE_TARGET = 8
    const val VOCAB_QUIET_MODE_THRESHOLD = 4
    const val VOCAB_EXPOSURE_COOLDOWN_MS = 24L * 60L * 60L * 1000L // 86_400_000 ms
    const val BOOK_LAYER_SCHEMA_VERSION = 1
    const val VOCAB_PACKET_SCHEMA_VERSION = 1
    const val LANGUAGE_MVP_MAX_STAGE = 2
    const val DEFAULT_CHECK_WINDOW_CHAPTERS = 2
    const val WORD_CHECK_MIN_ITEMS = 3
    const val WORD_CHECK_MAX_ITEMS = 5
}

@Serializable
data class LanguageSettings(
    val enabled: Boolean = true,
    val densityPreset: String = LangDensityPreset.BASE,
    val profile: String = LangProfile.HEARING,
    val checkWindowChapters: Int = LanguageConstants.DEFAULT_CHECK_WINDOW_CHAPTERS,
    val ttsVoiceUri: String = "",
) {
    fun normalized(): LanguageSettings {
        val normDensity = when (densityPreset.trim().lowercase(Locale.ROOT)) {
            LangDensityPreset.LIGHT -> LangDensityPreset.LIGHT
            LangDensityPreset.DENSE -> LangDensityPreset.DENSE
            else -> LangDensityPreset.BASE
        }
        val normProfile = when (profile.trim().lowercase(Locale.ROOT)) {
            LangProfile.DEAF -> LangProfile.DEAF
            else -> LangProfile.HEARING
        }
        val normWindow = when {
            checkWindowChapters < 1 -> LanguageConstants.DEFAULT_CHECK_WINDOW_CHAPTERS
            checkWindowChapters > 3 -> 3
            else -> checkWindowChapters
        }
        return copy(
            densityPreset = normDensity,
            profile = normProfile,
            checkWindowChapters = normWindow,
            ttsVoiceUri = ttsVoiceUri.trim(),
        )
    }
}

@Serializable
data class LayerGloss(
    val ru: String = "",
    val hint: String = "",
    val ipa: String = "",
)

@Serializable
data class LayerCheckPrompt(
    val sentence: String = "",
    val distractors: List<String> = emptyList(),
)

@Serializable
data class LayerEntry(
    val entryId: String = "",
    val stage: Int = 1,
    val kind: String = LangEntryKind.WORD,
    val priority: Int = 0,
    val audioRef: String? = null,
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val lengthCp: Int = 0,
    val sourceText: String = "",
    val targetText: String = "",
    val lemma: String = "",
    val textAnchor: TextQuoteSelector = TextQuoteSelector(),
    val gloss: LayerGloss = LayerGloss(),
    val checkPrompt: LayerCheckPrompt = LayerCheckPrompt(),
)

@Serializable
data class LayerFile(
    val schemaVersion: Int = LanguageConstants.BOOK_LAYER_SCHEMA_VERSION,
    val layerId: String = "",
    val book: LayerBookMetadata = LayerBookMetadata(),
    val generator: LayerGeneratorMetadata = LayerGeneratorMetadata(),
    val entries: List<LayerEntry> = emptyList(),
)

data class WordCheckItem(
    val entryId: String,
    val lemma: String,
    val entityUuid: String,
    val displayText: String,
    val targetText: String,
    val sourceText: String,
    val bookFileHash: String,
    val bookFileMd5: String,
    val ru: String,
    val hint: String,
    val ipa: String,
    val sentence: String,
    val filledSentence: String,
    val maskedSentence: String,
    val distractors: List<String>,
    val wordOptions: List<String>,
    val meaningOptions: List<String>,
    val correctWord: String,
    val correctMeaning: String,
)

data class WordCheckBatch(
    val bookId: Long,
    val bookFileHash: String,
    val bookFileMd5: String,
    val chapters: List<Int>,
    val items: List<WordCheckItem>,
)

data class TtsVoiceInfo(
    val id: String,
    val name: String,
    val localeTag: String,
    val isOffline: Boolean,
    val isDefault: Boolean = false,
)

fun normalizeVocabLemma(raw: String): String = raw.trim().lowercase(Locale.ROOT)

fun normalizeFileHash(raw: String): String = raw.trim().lowercase(Locale.ROOT)

@Serializable
data class VocabEventRecord(
    val eventUuid: String,
    val entityUuid: String = "",
    val lemma: String,
    val bookFileHash: String = "",
    val bookFileMd5: String = "",
    val entryId: String = "",
    val type: String,
    val timestampMs: Long,
    val deviceId: String = "",
)

/**
 * Matches TZ v2.0 section 6.2: `Books/.myreader_vocab/vocab_<UUID>.json`.
 */
@Serializable
data class VocabSyncPacket(
    val schemaVersion: Int = LanguageConstants.VOCAB_PACKET_SCHEMA_VERSION,
    val packetUuid: String = "",
    val deviceId: String = "",
    val createdAtMs: Long = 0L,
    val events: List<VocabEventRecord> = emptyList(),
)

/**
 * Read-only metadata envelope parsed from `Books/.myreader_layers/<file_hash>.layer.json`
 * (TZ v2.0 section 6.1). Raw JSON bytes are written verbatim to `AppStorage.layersDir`.
 */
@Serializable
data class LayerFileMetadata(
    val schemaVersion: Int = 0,
    val layerId: String = "",
    val book: LayerBookMetadata = LayerBookMetadata(),
    val generator: LayerGeneratorMetadata = LayerGeneratorMetadata(),
    val entries: JsonArray = JsonArray(emptyList()),
)

@Serializable
data class LayerBookMetadata(
    val fileHash: String = "",
    val fileMd5: String = "",
    val filename: String = "",
    val format: String = "",
    val chapterCount: Int = 0,
)

@Serializable
data class LayerGeneratorMetadata(
    val engine: String = "",
    val model: String = "",
    val generatedAtMs: Long = 0L,
)

data class VocabWordProjection(
    val entityUuid: String,
    val lemma: String,
    val status: String,
    val quietMode: Boolean,
    val exposureCount: Int,
    val cycleExposures: Int,
    val streakWithoutHint: Int,
    val hintCount: Int,
    val checkPassCount: Int,
    val checkFailCount: Int,
    val checkSkipCount: Int,
    val lastSeenAt: Long,
    val lastEventAt: Long,
    val lastEventUuid: String,
    val updatedAt: Long,
) {
    val isCycleComplete: Boolean
        get() = cycleExposures >= LanguageConstants.VOCAB_EXPOSURE_CYCLE_TARGET
}

data class RecordVocabEventInput(
    val eventUuid: String = "",
    val entityUuid: String = "",
    val lemma: String,
    val displayText: String = "",
    val bookFileHash: String = "",
    val bookFileMd5: String = "",
    val entryId: String = "",
    val type: String,
    val timestampMs: Long = 0L,
    val deviceId: String = "",
)

data class RecordVocabEventResult(
    val event: VocabEventEntity?,
    val word: VocabWordEntity?,
    val inserted: Boolean,
)

fun VocabEventEntity.toRecord(): VocabEventRecord = VocabEventRecord(
    eventUuid = eventUuid,
    entityUuid = entityUuid,
    lemma = lemma,
    bookFileHash = bookFileHash,
    bookFileMd5 = bookFileMd5,
    entryId = entryId,
    type = type,
    timestampMs = timestampMs,
    deviceId = deviceId,
)

/**
 * Pure deterministic Event-Sourced projection of a vocabulary word.
 * Strictly mirrors Go `models.ProjectVocabWord`:
 * - Deduplicates identical non-empty eventUuid and skips invalid event types.
 * - Sorts deterministically by (timestampMs ASC, eventUuid ASC).
 * - Deduplicates exposure events sharing non-empty (bookFileHash, entryId) within < 24h cooldown.
 * - exposure: increments exposureCount, cycleExposures, streakWithoutHint;
 *   untested -> silent; at streakWithoutHint >= 4 sets quietMode = true and status = silent.
 * - hint_used / check_fail: local rollback — status = hint_used, quietMode = false,
 *   streakWithoutHint = 0, cycleExposures = 0.
 * - check_pass: increments checkPassCount, quietMode = true, untested/hint_used -> silent.
 * - check_skip: increments checkSkipCount without altering status, quietMode, or cycle counters.
 */
fun projectVocabWord(
    lemma: String,
    fallbackEntityUuid: String,
    events: List<VocabEventRecord>,
): VocabWordProjection {
    var normLemma = normalizeVocabLemma(lemma)
    val seenUuids = HashSet<String>(events.size)
    val unique = ArrayList<VocabEventRecord>(events.size)

    for (raw in events) {
        if (!VocabEventType.isValid(raw.type)) continue
        val evUuid = raw.eventUuid.trim()
        if (evUuid.isNotEmpty() && !seenUuids.add(evUuid)) continue
        unique.add(
            raw.copy(
                eventUuid = evUuid,
                entityUuid = raw.entityUuid.trim(),
                lemma = normalizeVocabLemma(raw.lemma),
                bookFileHash = normalizeFileHash(raw.bookFileHash),
                entryId = raw.entryId.trim(),
            )
        )
    }

    unique.sortWith(compareBy<VocabEventRecord> { it.timestampMs }.thenBy { it.eventUuid })

    var status = VocabStatus.UNTESTED
    var quietMode = false
    var exposureCount = 0
    var cycleExposures = 0
    var streakWithoutHint = 0
    var hintCount = 0
    var checkPassCount = 0
    var checkFailCount = 0
    var checkSkipCount = 0
    var lastSeenAt = 0L
    var lastEventAt = 0L
    var lastEventUuid = ""
    var updatedAt = 0L
    var resolvedEntityUuid = ""

    val lastExposureByBookEntry = HashMap<String, Long>()

    for (ev in unique) {
        if (normLemma.isEmpty() && ev.lemma.isNotEmpty()) {
            normLemma = ev.lemma
        }
        if (resolvedEntityUuid.isEmpty() && ev.entityUuid.isNotEmpty()) {
            resolvedEntityUuid = ev.entityUuid
        }

        when (ev.type) {
            VocabEventType.EXPOSURE -> {
                if (ev.bookFileHash.isNotEmpty() && ev.entryId.isNotEmpty()) {
                    val key = "${ev.bookFileHash}\u0000${ev.entryId}"
                    val prevTs = lastExposureByBookEntry[key]
                    if (prevTs != null && (ev.timestampMs - prevTs) < LanguageConstants.VOCAB_EXPOSURE_COOLDOWN_MS) {
                        continue
                    }
                    lastExposureByBookEntry[key] = ev.timestampMs
                }
                exposureCount++
                cycleExposures++
                streakWithoutHint++
                if (status == VocabStatus.UNTESTED) {
                    status = VocabStatus.SILENT
                }
                if (streakWithoutHint >= LanguageConstants.VOCAB_QUIET_MODE_THRESHOLD) {
                    quietMode = true
                    status = VocabStatus.SILENT
                }
                if (ev.timestampMs > lastSeenAt) {
                    lastSeenAt = ev.timestampMs
                }
            }

            VocabEventType.HINT_USED -> {
                hintCount++
                status = VocabStatus.HINT_USED
                quietMode = false
                streakWithoutHint = 0
                cycleExposures = 0
                if (ev.timestampMs > lastSeenAt) {
                    lastSeenAt = ev.timestampMs
                }
            }

            VocabEventType.CHECK_PASS -> {
                checkPassCount++
                quietMode = true
                if (status == VocabStatus.UNTESTED || status == VocabStatus.HINT_USED) {
                    status = VocabStatus.SILENT
                }
                if (ev.timestampMs > lastSeenAt) {
                    lastSeenAt = ev.timestampMs
                }
            }

            VocabEventType.CHECK_FAIL -> {
                checkFailCount++
                status = VocabStatus.HINT_USED
                quietMode = false
                streakWithoutHint = 0
                cycleExposures = 0
                if (ev.timestampMs > lastSeenAt) {
                    lastSeenAt = ev.timestampMs
                }
            }

            VocabEventType.CHECK_SKIP -> {
                checkSkipCount++
            }
        }

        lastEventAt = ev.timestampMs
        lastEventUuid = ev.eventUuid
        updatedAt = ev.timestampMs
    }

    val finalEntityUuid = if (resolvedEntityUuid.isNotEmpty()) {
        resolvedEntityUuid
    } else {
        fallbackEntityUuid.trim()
    }

    return VocabWordProjection(
        entityUuid = finalEntityUuid,
        lemma = normLemma,
        status = status,
        quietMode = quietMode,
        exposureCount = exposureCount,
        cycleExposures = cycleExposures,
        streakWithoutHint = streakWithoutHint,
        hintCount = hintCount,
        checkPassCount = checkPassCount,
        checkFailCount = checkFailCount,
        checkSkipCount = checkSkipCount,
        lastSeenAt = lastSeenAt,
        lastEventAt = lastEventAt,
        lastEventUuid = lastEventUuid,
        updatedAt = updatedAt,
    )
}
