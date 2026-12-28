package com.myreader.app.reader

import android.webkit.JavascriptInterface
import com.myreader.app.data.model.TextQuoteSelector
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.descriptors.buildClassSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.decodeFromJsonElement

object FlexibleTextQuoteSelectorSerializer : KSerializer<TextQuoteSelector> {
    override val descriptor: SerialDescriptor = buildClassSerialDescriptor("TextQuoteSelector")

    override fun serialize(encoder: Encoder, value: TextQuoteSelector) {
        encoder.encodeSerializableValue(TextQuoteSelector.serializer(), value)
    }

    override fun deserialize(decoder: Decoder): TextQuoteSelector {
        val jsonDecoder = decoder as? JsonDecoder
            ?: return TextQuoteSelector.serializer().deserialize(decoder)
        val element = jsonDecoder.decodeJsonElement()
        return when (element) {
            is JsonNull -> TextQuoteSelector()
            is JsonObject -> runCatching {
                jsonDecoder.json.decodeFromJsonElement(TextQuoteSelector.serializer(), element)
            }.getOrElse { TextQuoteSelector() }
            is JsonPrimitive -> {
                val raw = element.content.trim()
                if (raw.isEmpty()) {
                    TextQuoteSelector()
                } else {
                    runCatching {
                        jsonDecoder.json.decodeFromString(TextQuoteSelector.serializer(), raw)
                    }.getOrElse { TextQuoteSelector() }
                }
            }
            else -> TextQuoteSelector()
        }
    }
}

@Serializable
data class PositionPayload(
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    @Serializable(with = FlexibleTextQuoteSelectorSerializer::class)
    val textAnchor: TextQuoteSelector = TextQuoteSelector(),
    val progressPercent: Double = 0.0,
    val pageIndex: Int = 0,
    val totalPages: Int = 1,
    val statusLabel: String = "",
)

@Serializable
data class SelectionPayload(
    val chapterIdx: Int = 0,
    val startChar: Int = 0,
    val endChar: Int = 0,
    val text: String = "",
    val textAnchorJson: String = "",
    val contextBefore: String = "",
    val contextAfter: String = "",
    val progressPercent: Double = 0.0,
    val topRatio: Float = 0.4f,
    val bottomRatio: Float = 0.5f,
)

@Serializable
data class AnnotationClickPayload(
    val kind: String = "quote",
    val id: Long = 0L,
    val chapterIdx: Int = 0,
    val startChar: Int = 0,
    val endChar: Int = 0,
)

@Serializable
data class VocabSpotClickPayload(
    val entryId: String = "",
    val lemma: String = "",
    val displayText: String = "",
    val targetText: String = "",
    val sourceText: String = "",
    val ru: String = "",
    val hint: String = "",
    val ipa: String = "",
    val bookFileHash: String = "",
    val bookFileMd5: String = "",
    val chapterIdx: Int = 0,
)

@Serializable
data class VocabExposurePayload(
    val eventUuid: String = "",
    val lemma: String = "",
    val displayText: String = "",
    val bookFileHash: String = "",
    val bookFileMd5: String = "",
    val entryId: String = "",
    val type: String = "exposure",
    val timestampMs: Long = 0L,
)

interface ReaderBridgeListener {
    fun onBridgeReady()
    fun onPositionChanged(payload: PositionPayload)
    fun onChapterEdge(direction: Int)
    fun onFootnoteClick(noteId: String)
    fun onToggleChrome()
    fun onSelectionChanged(payload: SelectionPayload?) {}
    fun onAnnotationClick(payload: AnnotationClickPayload) {}
    fun onSelectionHaptic() {}
    fun onVocabSpotClick(payload: VocabSpotClickPayload) {}
    fun onVocabExposures(events: List<VocabExposurePayload>) {}
    fun onTtsSpeak(text: String, voiceId: String, rate: Float) {}
    fun onTtsStop() {}
    fun onGetTtsVoicesJson(): String = "[]"
}

class ReaderJsBridge(
    private val listener: ReaderBridgeListener,
    private val json: Json = Json { ignoreUnknownKeys = true },
) {
    @JavascriptInterface
    fun onReady() {
        listener.onBridgeReady()
    }

    @JavascriptInterface
    fun onPositionChanged(payloadJson: String) {
        val parsed = runCatching {
            json.decodeFromString<PositionPayload>(payloadJson)
        }.getOrNull() ?: return
        listener.onPositionChanged(parsed)
    }

    @JavascriptInterface
    fun onChapterEdge(direction: Int) {
        listener.onChapterEdge(direction)
    }

    @JavascriptInterface
    fun onFootnoteClick(noteId: String) {
        listener.onFootnoteClick(noteId)
    }

    @JavascriptInterface
    fun onToggleChrome() {
        listener.onToggleChrome()
    }

    @JavascriptInterface
    fun onSelectionChanged(payloadJson: String?) {
        val raw = payloadJson?.trim().orEmpty()
        if (raw.isEmpty()) {
            listener.onSelectionChanged(null)
            return
        }
        val parsed = runCatching {
            json.decodeFromString<SelectionPayload>(raw)
        }.getOrNull()
        listener.onSelectionChanged(parsed)
    }

    @JavascriptInterface
    fun onAnnotationClick(payloadJson: String) {
        val parsed = runCatching {
            json.decodeFromString<AnnotationClickPayload>(payloadJson)
        }.getOrNull() ?: return
        listener.onAnnotationClick(parsed)
    }

    @JavascriptInterface
    fun onSelectionHaptic() {
        listener.onSelectionHaptic()
    }

    @JavascriptInterface
    fun onVocabSpotClick(payloadJson: String) {
        val parsed = runCatching {
            json.decodeFromString<VocabSpotClickPayload>(payloadJson)
        }.getOrNull() ?: return
        listener.onVocabSpotClick(parsed)
    }

    @JavascriptInterface
    fun onVocabExposures(payloadJson: String) {
        val parsed = runCatching {
            json.decodeFromString<List<VocabExposurePayload>>(payloadJson)
        }.getOrNull() ?: return
        if (parsed.isNotEmpty()) {
            listener.onVocabExposures(parsed)
        }
    }

    @JavascriptInterface
    fun speakTts(text: String, voiceId: String, rate: Double) {
        val safeRate = if (rate.isFinite() && rate > 0.0) rate.toFloat() else 1.0f
        listener.onTtsSpeak(text, voiceId, safeRate)
    }

    @JavascriptInterface
    fun stopTts() {
        listener.onTtsStop()
    }

    @JavascriptInterface
    fun getOfflineEnglishVoicesJson(): String = listener.onGetTtsVoicesJson()
}
