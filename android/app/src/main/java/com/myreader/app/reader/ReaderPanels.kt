package com.myreader.app.reader

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.library.LibraryCatalogHelper
import java.util.Locale

enum class ReaderPanel(val label: String) {
    TOC("Оглавление"),
    SEARCH("Поиск"),
    QUOTES("Цитаты и теги"),
    APPEARANCE("Вид"),
}

internal val SheetBg = Color(0xFFFBF8F1)
internal val SheetInk = Color(0xFF24211E)
internal val SheetMuted = Color(0xFF6B5D4D)
internal val SheetGold = Color(0xFFC9A25B)
internal val SheetDark = Color(0xFF1E1813)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ReaderPanelSheet(
    panel: ReaderPanel,
    uiState: ReaderUiState,
    controller: ReaderController,
    onPickFontFile: () -> Unit,
    onPickBackgroundImage: () -> Unit,
    onDismiss: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = SheetBg,
        contentColor = SheetInk,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = panel.label,
                color = SheetInk,
                fontSize = 20.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Serif,
            )

            when (panel) {
                ReaderPanel.TOC -> TocPanelContent(
                    toc = uiState.toc,
                    currentChapterIdx = uiState.currentChapterIdx,
                    onSelect = { item ->
                        controller.jumpToChapter(item.chapterIdx)
                        onDismiss()
                    },
                )
                ReaderPanel.SEARCH -> SearchPanelContent(
                    query = uiState.searchQuery,
                    results = uiState.searchResults,
                    onQueryChange = { controller.searchInBook(it) },
                    onSelect = { match ->
                        controller.jumpToChapter(match.chapterIdx, match.charOffset, match.selector)
                        onDismiss()
                    },
                )
                ReaderPanel.QUOTES -> QuotesPanelContent(
                    quotes = uiState.quotes,
                    tagAnchors = controller.getBookTagAnchors(),
                    bookmarks = uiState.bookmarks,
                    onSelectQuote = { q ->
                        controller.jumpToQuote(q)
                        onDismiss()
                    },
                    onEditQuote = { q ->
                        onDismiss()
                        controller.openEditQuoteFromPanel(q)
                    },
                    onDeleteQuote = { quoteId -> controller.deleteExistingQuote(quoteId) },
                    onSelectTagAnchor = { tag ->
                        controller.jumpToTagAnchor(tag)
                        onDismiss()
                    },
                    onSelectBookmark = { bm ->
                        controller.jumpToBookmark(bm)
                        onDismiss()
                    },
                    onDeleteBookmark = { bookmarkId -> controller.deleteBookmark(bookmarkId) },
                )
                ReaderPanel.APPEARANCE -> AppearancePanelContent(
                    settings = uiState.settings,
                    presets = uiState.presets,
                    customFonts = uiState.customFonts,
                    languageSettings = uiState.languageSettings,
                    bookLayerStatus = uiState.bookLayerStatus,
                    bookLayerEntriesCount = uiState.bookLayerEntriesCount,
                    ttsVoices = uiState.ttsVoices,
                    ttsAvailable = uiState.ttsAvailable,
                    ttsStatusMessage = uiState.ttsStatusMessage,
                    onUpdateSettings = { transform -> controller.updateAppearance(transform) },
                    onUpdateLanguageSettings = { transform -> controller.updateLanguageSettings(transform) },
                    onSpeakSample = { text -> controller.speakEnglish(text) },
                    onRefreshTtsVoices = { controller.refreshTtsVoices() },
                    onApplyPreset = { preset -> controller.applyPreset(preset) },
                    onSavePreset = { slot, name -> controller.saveCurrentToPreset(slot, name) },
                    onDeletePreset = { slot -> controller.deletePreset(slot) },
                    onPickFontFile = onPickFontFile,
                    onPickBackgroundImage = onPickBackgroundImage,
                )
            }
        }
    }
}

internal fun parseHexToArgb(hex: String, fallback: Int): Int {
    val norm = LibraryCatalogHelper.normalizeHexColor(hex) ?: return fallback
    return runCatching { android.graphics.Color.parseColor(norm) }.getOrDefault(fallback)
}

internal fun parseHexToColor(hex: String, fallback: Color): Color {
    val norm = LibraryCatalogHelper.normalizeHexColor(hex) ?: return fallback
    return runCatching { Color(android.graphics.Color.parseColor(norm)) }.getOrDefault(fallback)
}

internal fun argbToHex(argb: Int): String {
    val alpha = android.graphics.Color.alpha(argb)
    return if (alpha == 255) {
        String.format(Locale.US, "#%06X", argb and 0xFFFFFF)
    } else {
        String.format(Locale.US, "#%08X", argb)
    }
}
