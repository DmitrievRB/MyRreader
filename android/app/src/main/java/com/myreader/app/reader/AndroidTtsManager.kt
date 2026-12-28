package com.myreader.app.reader

import android.content.Context
import android.speech.tts.TextToSpeech
import android.speech.tts.Voice
import com.myreader.app.data.model.TtsVoiceInfo
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.util.Locale

data class TtsUiState(
    val isReady: Boolean = false,
    val isAvailable: Boolean = false,
    val voices: List<TtsVoiceInfo> = emptyList(),
    val statusMessage: String = "",
)

/**
 * Pure descriptor for unit-testable filtering of Android TTS voices.
 */
data class RawTtsVoiceDescriptor(
    val name: String,
    val locale: Locale?,
    val isNetworkConnectionRequired: Boolean,
    val features: Set<String> = emptySet(),
    val isDefault: Boolean = false,
)

/**
 * Filters and sorts installed offline English (`en-*`) voices, excluding network-only voices
 * and entries marked with [TextToSpeech.Engine.KEY_FEATURE_NOT_INSTALLED].
 */
fun filterOfflineEnglishVoices(rawVoices: Collection<RawTtsVoiceDescriptor>): List<TtsVoiceInfo> {
    val result = ArrayList<TtsVoiceInfo>()
    val seen = HashSet<String>()
    for (v in rawVoices) {
        val loc = v.locale ?: continue
        if (!loc.language.equals("en", ignoreCase = true)) continue
        if (v.isNetworkConnectionRequired) continue
        if (v.features.contains(TextToSpeech.Engine.KEY_FEATURE_NOT_INSTALLED)) continue
        val cleanName = v.name.trim()
        if (cleanName.isEmpty() || !seen.add(cleanName)) continue
        val localeTag = loc.toLanguageTag().ifBlank { loc.toString() }
        result.add(
            TtsVoiceInfo(
                id = cleanName,
                name = buildFriendlyVoiceLabel(cleanName, loc),
                localeTag = localeTag,
                isOffline = true,
                isDefault = v.isDefault,
            )
        )
    }
    result.sortWith(
        compareByDescending<TtsVoiceInfo> { it.isDefault }
            .thenBy { it.localeTag }
            .thenBy { it.name.lowercase(Locale.ROOT) }
    )
    return result
}

private fun buildFriendlyVoiceLabel(rawName: String, locale: Locale): String {
    val region = locale.country.uppercase(Locale.ROOT)
    val base = if (region.isNotEmpty()) "English ($region)" else "English"
    val shortCode = rawName
        .removePrefix("en-")
        .removePrefix("EN-")
        .take(28)
    return if (shortCode.isNotEmpty()) "$base · $shortCode" else base
}

/**
 * Evaluates TTS availability status for offline English playback.
 */
fun evaluateEnglishTtsAvailability(
    initSucceeded: Boolean,
    languageStatus: Int,
    offlineVoicesCount: Int,
): Pair<Boolean, String> {
    if (!initSucceeded) {
        return false to "Синтезатор речи (TTS) недоступен на устройстве. Проверку можно пройти без аудио."
    }
    if (languageStatus == TextToSpeech.LANG_MISSING_DATA) {
        return false to "Не скачаны офлайн-данные английского языка (en-*) для TTS. Проверьте настройки синтеза речи."
    }
    if (languageStatus == TextToSpeech.LANG_NOT_SUPPORTED) {
        return false to "Английский язык (en-*) не поддерживается текущим TTS-движком."
    }
    if (offlineVoicesCount == 0) {
        return true to "Офлайн-голоса en-* не найдены; используется системный голос по умолчанию."
    }
    return true to ""
}

/**
 * Thread-safe wrapper over [android.speech.tts.TextToSpeech] for offline English playback
 * (ADR-010, TZ v2.0 section 5).
 */
class AndroidTtsManager(
    context: Context,
) {
    private val appContext = context.applicationContext
    private val lock = Any()

    @Volatile
    private var tts: TextToSpeech? = null

    @Volatile
    private var voiceMap: Map<String, Voice> = emptyMap()

    @Volatile
    private var initialized = false

    @Volatile
    private var initializing = false

    @Volatile
    private var destroyed = false

    @Volatile
    private var pendingUtterance: Triple<String, String, Float>? = null

    private val _state = MutableStateFlow(TtsUiState())
    val state: StateFlow<TtsUiState> = _state.asStateFlow()

    fun initialize() {
        synchronized(lock) {
            if (destroyed || initialized || initializing) return
            initializing = true
            runCatching {
                val created = TextToSpeech(appContext) { status ->
                    handleInit(status)
                }
                tts = created
            }.onFailure {
                initializing = false
                initialized = false
                _state.value = TtsUiState(
                    isReady = true,
                    isAvailable = false,
                    voices = emptyList(),
                    statusMessage = "Не удалось запустить системный TTS. Проверку можно пройти без аудио.",
                )
            }
        }
    }

    private fun handleInit(status: Int) {
        val toSpeakLater: Triple<String, String, Float>?
        synchronized(lock) {
            initializing = false
            val engine = tts
            if (destroyed || engine == null) {
                return
            }
            if (status != TextToSpeech.SUCCESS) {
                initialized = false
                pendingUtterance = null
                _state.value = TtsUiState(
                    isReady = true,
                    isAvailable = false,
                    voices = emptyList(),
                    statusMessage = evaluateEnglishTtsAvailability(false, TextToSpeech.ERROR, 0).second,
                )
                return
            }
            initialized = true
            refreshVoicesLocked(engine)
            toSpeakLater = pendingUtterance
            pendingUtterance = null
        }
        if (toSpeakLater != null) {
            speak(toSpeakLater.first, toSpeakLater.second, toSpeakLater.third)
        }
    }

    fun refreshVoices() {
        synchronized(lock) {
            if (destroyed) return
            val engine = tts
            if (!initialized || engine == null) {
                initialize()
                return
            }
            refreshVoicesLocked(engine)
        }
    }

    private fun refreshVoicesLocked(engine: TextToSpeech) {
        val langStatus = resolveBestEnglishAvailability(engine)
        val rawVoices = runCatching { engine.voices }.getOrNull().orEmpty()
        val defaultVoiceName = runCatching { engine.defaultVoice?.name }.getOrNull().orEmpty()
        val descriptors = rawVoices.map { voice ->
            RawTtsVoiceDescriptor(
                name = voice.name,
                locale = voice.locale,
                isNetworkConnectionRequired = voice.isNetworkConnectionRequired,
                features = voice.features ?: emptySet(),
                isDefault = voice.name == defaultVoiceName,
            )
        }
        val filtered = filterOfflineEnglishVoices(descriptors)
        val allowedNames = filtered.map { it.id }.toSet()
        voiceMap = rawVoices.filter { it.name in allowedNames }.associateBy { it.name }
        val (available, message) = evaluateEnglishTtsAvailability(
            initSucceeded = true,
            languageStatus = langStatus,
            offlineVoicesCount = filtered.size,
        )
        _state.value = TtsUiState(
            isReady = true,
            isAvailable = available,
            voices = filtered,
            statusMessage = message,
        )
    }

    private fun resolveBestEnglishAvailability(engine: TextToSpeech): Int {
        val candidates = listOf(Locale.US, Locale.UK, Locale.ENGLISH)
        var best = TextToSpeech.LANG_NOT_SUPPORTED
        for (locale in candidates) {
            val res = runCatching { engine.isLanguageAvailable(locale) }
                .getOrDefault(TextToSpeech.LANG_NOT_SUPPORTED)
            if (res >= TextToSpeech.LANG_AVAILABLE) {
                return res
            }
            if (res > best) {
                best = res
            }
        }
        return best
    }

    fun listOfflineEnglishVoices(): List<TtsVoiceInfo> = _state.value.voices

    fun speak(text: String, voiceId: String = "", rate: Float = 1.0f): Boolean {
        val cleanText = text.replace("\u00AD", "").trim()
        if (cleanText.isEmpty()) return false
        val safeRate = rate.coerceIn(0.6f, 1.5f)
        synchronized(lock) {
            if (destroyed) return false
            val engine = tts
            if (!initialized || engine == null) {
                pendingUtterance = Triple(cleanText, voiceId.trim(), safeRate)
                initialize()
                return false
            }
            if (!_state.value.isAvailable) {
                refreshVoicesLocked(engine)
                if (!_state.value.isAvailable) return false
            }
            val selectedVoice = voiceId.trim().takeIf { it.isNotEmpty() }?.let { voiceMap[it] }
                ?: voiceMap.values.firstOrNull()
            if (selectedVoice != null) {
                runCatching { engine.voice = selectedVoice }
            } else {
                val langRes = runCatching { engine.setLanguage(Locale.US) }
                    .getOrDefault(TextToSpeech.LANG_NOT_SUPPORTED)
                if (langRes < TextToSpeech.LANG_AVAILABLE) {
                    runCatching { engine.setLanguage(Locale.ENGLISH) }
                }
            }
            runCatching { engine.setSpeechRate(safeRate) }
            val result = runCatching {
                engine.speak(cleanText, TextToSpeech.QUEUE_FLUSH, null, "myreader-vocab-${System.nanoTime()}")
            }.getOrDefault(TextToSpeech.ERROR)
            return result == TextToSpeech.SUCCESS
        }
    }

    fun stop() {
        synchronized(lock) {
            pendingUtterance = null
            if (destroyed) return
            val engine = tts ?: return
            if (initialized) {
                runCatching { engine.stop() }
            }
        }
    }

    fun shutdown() {
        val engineToClose: TextToSpeech?
        synchronized(lock) {
            if (destroyed) return
            destroyed = true
            initialized = false
            initializing = false
            pendingUtterance = null
            engineToClose = tts
            tts = null
            voiceMap = emptyMap()
        }
        if (engineToClose != null) {
            runCatching { engineToClose.stop() }
            runCatching { engineToClose.shutdown() }
        }
    }
}
