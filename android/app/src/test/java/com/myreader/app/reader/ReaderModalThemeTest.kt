package com.myreader.app.reader

import android.app.Application
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(application = Application::class)
class ReaderModalThemeTest {

    @Test
    fun leatherWithTransparentDefaultBg_usesDarkBackgroundWithHighContrast() {
        val colors = resolveReaderModalColors(
            backgroundColor = "#00FBF8F1",
            textColor = "#E8DEC8",
            backgroundImage = "builtin:leather",
        )
        assertTrue("Expected dark theme for builtin:leather", colors.isDark)
        val ratio = contrastRatio(colors.bg, colors.ink)
        assertTrue("Expected WCAG contrast >= 4.5, got $ratio", ratio >= 4.5)
    }

    @Test
    fun parchmentWithDarkText_usesLightBackgroundWithHighContrast() {
        val colors = resolveReaderModalColors(
            backgroundColor = "#00FBF8F1",
            textColor = "#24211E",
            backgroundImage = "builtin:parchment",
        )
        assertFalse("Expected light theme for builtin:parchment", colors.isDark)
        val ratio = contrastRatio(colors.bg, colors.ink)
        assertTrue("Expected WCAG contrast >= 4.5, got $ratio", ratio >= 4.5)
    }

    @Test
    fun customBgWithConflictingLightOnLight_enforcesContrastGuard() {
        val colors = resolveReaderModalColors(
            backgroundColor = "#FFFBF8F1",
            textColor = "#F0E9D8",
            backgroundImage = "custom:photo.jpg",
        )
        assertTrue("Expected WCAG guard to switch to dark bg for light text", colors.isDark)
        val ratio = contrastRatio(colors.bg, colors.ink)
        assertTrue("Expected WCAG contrast >= 4.5, got $ratio", ratio >= 4.5)
    }

    @Test
    fun solidColorWithDarkOnDark_enforcesContrastGuard() {
        val colors = resolveReaderModalColors(
            backgroundColor = "#1A1A1A",
            textColor = "#222222",
            backgroundImage = "",
        )
        assertFalse("Expected WCAG guard to switch to light bg for dark text", colors.isDark)
        val ratio = contrastRatio(colors.bg, colors.ink)
        assertTrue("Expected WCAG contrast >= 4.5, got $ratio", ratio >= 4.5)
    }
}
