package com.myreader.app.reader

import android.speech.tts.TextToSpeech
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Locale

class AndroidTtsManagerTest {

    @Test
    fun filterOfflineEnglishVoices_keepsOnlyInstalledOfflineEnglishAndSortsDefaultFirst() {
        val raw = listOf(
            RawTtsVoiceDescriptor(
                name = "ru-ru-x-dfc-local",
                locale = Locale("ru", "RU"),
                isNetworkConnectionRequired = false,
            ),
            RawTtsVoiceDescriptor(
                name = "en-us-x-sfg-network",
                locale = Locale.US,
                isNetworkConnectionRequired = true,
            ),
            RawTtsVoiceDescriptor(
                name = "en-gb-x-gba-missing",
                locale = Locale.UK,
                isNetworkConnectionRequired = false,
                features = setOf(TextToSpeech.Engine.KEY_FEATURE_NOT_INSTALLED),
            ),
            RawTtsVoiceDescriptor(
                name = "en-us-x-sfg-local",
                locale = Locale.US,
                isNetworkConnectionRequired = false,
                isDefault = false,
            ),
            RawTtsVoiceDescriptor(
                name = "en-gb-x-gbb-local",
                locale = Locale.UK,
                isNetworkConnectionRequired = false,
                isDefault = true,
            ),
            RawTtsVoiceDescriptor(
                name = "en-gb-x-gbb-local", // duplicate name
                locale = Locale.UK,
                isNetworkConnectionRequired = false,
            ),
            RawTtsVoiceDescriptor(
                name = "null-locale",
                locale = null,
                isNetworkConnectionRequired = false,
            ),
        )

        val filtered = filterOfflineEnglishVoices(raw)
        assertEquals(2, filtered.size)
        assertEquals("en-gb-x-gbb-local", filtered[0].id)
        assertTrue(filtered[0].isDefault)
        assertTrue(filtered[0].isOffline)
        assertEquals("en-us-x-sfg-local", filtered[1].id)
        assertFalse(filtered[1].isDefault)
    }

    @Test
    fun evaluateEnglishTtsAvailability_handlesInitFailureAndMissingLanguageData() {
        val (initOk, initMsg) = evaluateEnglishTtsAvailability(
            initSucceeded = false,
            languageStatus = TextToSpeech.LANG_AVAILABLE,
            offlineVoicesCount = 0,
        )
        assertFalse(initOk)
        assertTrue(initMsg.isNotBlank())

        val (missingOk, missingMsg) = evaluateEnglishTtsAvailability(
            initSucceeded = true,
            languageStatus = TextToSpeech.LANG_MISSING_DATA,
            offlineVoicesCount = 0,
        )
        assertFalse(missingOk)
        assertTrue(missingMsg.contains("en-*"))

        val (unsupportedOk, _) = evaluateEnglishTtsAvailability(
            initSucceeded = true,
            languageStatus = TextToSpeech.LANG_NOT_SUPPORTED,
            offlineVoicesCount = 0,
        )
        assertFalse(unsupportedOk)

        val (fallbackOk, fallbackMsg) = evaluateEnglishTtsAvailability(
            initSucceeded = true,
            languageStatus = TextToSpeech.LANG_AVAILABLE,
            offlineVoicesCount = 0,
        )
        assertTrue(fallbackOk)
        assertTrue(fallbackMsg.isNotBlank())

        val (readyOk, readyMsg) = evaluateEnglishTtsAvailability(
            initSucceeded = true,
            languageStatus = TextToSpeech.LANG_COUNTRY_AVAILABLE,
            offlineVoicesCount = 2,
        )
        assertTrue(readyOk)
        assertEquals("", readyMsg)
    }
}
