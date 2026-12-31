package com.myreader.app.reader

import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.data.model.WordLookupException
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.WordLookupType
import com.myreader.app.lookup.WikiLookupClient
import java.io.IOException
import java.util.Locale

enum class WordMeaningStatus {
    LOADING,
    RESULT,
    NOT_FOUND,
    ERROR,
}

data class WordMeaningUiState(
    val requestId: Long,
    val query: String,
    val status: WordMeaningStatus,
    val title: String = "",
    val description: String = "",
    val extract: String = "",
    val isDisambiguation: Boolean = false,
    val fromCache: Boolean = false,
    val url: String = "",
    val copyText: String = "",
    val message: String = "",
)

internal fun buildWordMeaningLoadingState(requestId: Long, query: String): WordMeaningUiState {
    val cleanQuery = query.trim()
    return WordMeaningUiState(
        requestId = requestId,
        query = cleanQuery,
        status = WordMeaningStatus.LOADING,
        title = cleanQuery.ifEmpty { "Значение" },
        message = "Поиск в русской Википедии…",
    )
}

internal fun formatWordMeaningCopyText(result: WordLookupResult): String {
    val title = result.title.ifBlank { result.query }.trim()
    val desc = result.description.trim()
    val extract = result.extract.trim()
    val header = listOf(title, desc).filter { it.isNotEmpty() }.joinToString(" — ")
    return when {
        header.isNotEmpty() && extract.isNotEmpty() -> "$header\n\n$extract"
        header.isNotEmpty() -> header
        else -> extract
    }
}

internal fun buildWordMeaningResultState(
    requestId: Long,
    query: String,
    result: WordLookupResult,
): WordMeaningUiState {
    val cleanQuery = query.trim()
    if (result.type == WordLookupType.NOT_FOUND) {
        val displayQuery = result.query.trim().ifEmpty { cleanQuery }.ifEmpty { "Запрос" }
        val targetUrl = result.url.trim().ifEmpty {
            WikiLookupClient.buildWikipediaSearchUrl(displayQuery)
        }
        return WordMeaningUiState(
            requestId = requestId,
            query = cleanQuery.ifEmpty { displayQuery },
            status = WordMeaningStatus.NOT_FOUND,
            title = displayQuery,
            fromCache = result.fromCache,
            url = targetUrl,
            message = "Не найдено в русской Википедии",
        )
    }

    val title = result.title.trim().ifEmpty { cleanQuery }.ifEmpty { "Значение" }
    val description = result.description.trim()
    val extract = result.extract.trim()
    val targetUrl = result.url.trim().ifEmpty {
        WikiLookupClient.buildWikipediaSearchUrl(title)
    }
    val copyText = formatWordMeaningCopyText(
        result.copy(
            title = title,
            description = description,
            extract = extract,
        ),
    )

    return WordMeaningUiState(
        requestId = requestId,
        query = cleanQuery.ifEmpty { title },
        status = WordMeaningStatus.RESULT,
        title = title,
        description = description,
        extract = extract,
        isDisambiguation = result.type == WordLookupType.DISAMBIGUATION,
        fromCache = result.fromCache,
        url = targetUrl,
        copyText = copyText,
    )
}

internal fun formatWordMeaningErrorMessage(error: Throwable?, isOnline: Boolean = true): String {
    if (!isOnline) {
        return "Нет подключения к интернету. Карточка работает в офлайн-режиме только для слов из кэша."
    }
    val msg = error?.message?.trim().orEmpty()
    val lower = msg.lowercase(Locale.ROOT)
    val looksLikeNetworkFailure = error is WordLookupException.NetworkFailure ||
        error is IOException ||
        msg.isEmpty() ||
        lower.contains("timeout") ||
        lower.contains("timed out") ||
        lower.contains("deadline") ||
        lower.contains("dial") ||
        lower.contains("no such host") ||
        lower.contains("unable to resolve host") ||
        lower.contains("failed to connect") ||
        lower.contains("network") ||
        lower.contains("connection") ||
        lower.contains("eof") ||
        lower.contains("http 5") ||
        lower.contains("http 429")
    return if (looksLikeNetworkFailure) {
        "Не удалось связаться с русской Википедией. Проверьте подключение к интернету и попробуйте снова."
    } else {
        msg
    }
}

internal fun buildWordMeaningErrorState(
    requestId: Long,
    query: String,
    error: Throwable?,
    isOnline: Boolean = true,
): WordMeaningUiState {
    val cleanQuery = query.trim()
    return WordMeaningUiState(
        requestId = requestId,
        query = cleanQuery,
        status = WordMeaningStatus.ERROR,
        title = cleanQuery.ifEmpty { "Значение" },
        url = WikiLookupClient.buildWikipediaSearchUrl(cleanQuery),
        message = formatWordMeaningErrorMessage(error, isOnline),
    )
}

internal fun isSafeWikipediaHttpUrl(rawUrl: String): Boolean {
    val trimmed = rawUrl.trim()
    if (!trimmed.startsWith("https://", ignoreCase = true)) return false
    val uri = runCatching { Uri.parse(trimmed) }.getOrNull() ?: return false
    return uri.scheme.equals("https", ignoreCase = true) && !uri.host.isNullOrBlank()
}

internal fun isNetworkAvailable(context: Context): Boolean {
    val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
        ?: return true
    val network = cm.activeNetwork ?: return false
    val caps = cm.getNetworkCapabilities(network) ?: return false
    return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
}

internal fun openExternalWikipediaUrl(
    context: Context,
    rawUrl: String,
    onFailureNotice: (String) -> Unit,
) {
    if (!isSafeWikipediaHttpUrl(rawUrl)) {
        onFailureNotice("Некорректная ссылка на Википедию")
        return
    }
    val intent = Intent(Intent.ACTION_VIEW, Uri.parse(rawUrl.trim())).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    runCatching {
        context.startActivity(intent)
    }.onFailure {
        onFailureNotice("Не найден браузер для открытия ссылки")
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun WordMeaningBottomSheet(
    state: WordMeaningUiState,
    bookBackgroundColor: String = "#FBF8F1",
    bookTextColor: String = "#24211E",
    bookBackgroundImage: String = "",
    onCopyText: (String) -> Unit,
    onOpenUrl: (String) -> Unit,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val theme = remember(bookBackgroundColor, bookTextColor, bookBackgroundImage) {
        resolveReaderModalColors(bookBackgroundColor, bookTextColor, bookBackgroundImage)
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = theme.bg,
        contentColor = theme.ink,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .padding(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.Top,
            ) {
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = "📖 ru.wikipedia.org",
                        color = theme.hintAccent,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                    )
                    Text(
                        text = state.title.ifBlank { state.query.ifBlank { "Значение" } },
                        color = theme.ink,
                        fontSize = 21.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Serif,
                        maxLines = 3,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(36.dp),
                ) {
                    Text(
                        text = "✕",
                        color = theme.mutedInk,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Bold,
                    )
                }
            }

            if (state.isDisambiguation || state.fromCache) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    if (state.isDisambiguation) {
                        WordMeaningBadge(
                            text = "Многозначный термин",
                            containerColor = theme.hintAccent.copy(alpha = if (theme.isDark) 0.22f else 0.14f),
                            borderColor = theme.hintAccent.copy(alpha = 0.55f),
                            textColor = theme.hintAccent,
                        )
                    }
                    if (state.fromCache) {
                        WordMeaningBadge(
                            text = "из кэша",
                            containerColor = theme.ink.copy(alpha = if (theme.isDark) 0.12f else 0.07f),
                            borderColor = theme.ink.copy(alpha = 0.22f),
                            textColor = theme.mutedInk,
                        )
                    }
                }
            }

            HorizontalDivider(color = theme.hintAccent.copy(alpha = 0.35f))

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 360.dp)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                when (state.status) {
                    WordMeaningStatus.LOADING -> {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(20.dp),
                                strokeWidth = 2.2.dp,
                                color = theme.hintAccent,
                            )
                            Spacer(modifier = Modifier.width(12.dp))
                            Text(
                                text = state.message.ifBlank { "Поиск в русской Википедии…" },
                                color = theme.mutedInk,
                                fontSize = 14.sp,
                            )
                        }
                    }

                    WordMeaningStatus.RESULT -> {
                        if (state.description.isNotBlank()) {
                            Text(
                                text = state.description,
                                color = theme.mutedInk,
                                fontSize = 13.sp,
                                fontStyle = FontStyle.Italic,
                                lineHeight = 18.sp,
                            )
                        }
                        if (state.extract.isNotBlank()) {
                            Text(
                                text = state.extract,
                                color = theme.ink,
                                fontSize = 15.sp,
                                lineHeight = 22.sp,
                            )
                        }
                    }

                    WordMeaningStatus.NOT_FOUND -> {
                        Surface(
                            shape = RoundedCornerShape(10.dp),
                            color = theme.ink.copy(alpha = if (theme.isDark) 0.08f else 0.05f),
                            border = BorderStroke(0.5.dp, theme.ink.copy(alpha = 0.16f)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(
                                text = state.message.ifBlank { "Не найдено в русской Википедии" },
                                color = theme.mutedInk,
                                fontSize = 14.sp,
                                lineHeight = 20.sp,
                                modifier = Modifier.padding(12.dp),
                            )
                        }
                    }

                    WordMeaningStatus.ERROR -> {
                        Surface(
                            shape = RoundedCornerShape(10.dp),
                            color = theme.failAccent.copy(alpha = if (theme.isDark) 0.18f else 0.10f),
                            border = BorderStroke(0.8.dp, theme.failAccent.copy(alpha = 0.45f)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(
                                text = state.message,
                                color = theme.failAccent,
                                fontSize = 14.sp,
                                lineHeight = 20.sp,
                                modifier = Modifier.padding(12.dp),
                            )
                        }
                    }
                }
            }

            val canCopy = state.copyText.isNotBlank()
            val canRetry = state.status == WordMeaningStatus.ERROR && state.query.isNotBlank()
            val canOpenUrl = isSafeWikipediaHttpUrl(state.url)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (canCopy) {
                    OutlinedButton(
                        onClick = { onCopyText(state.copyText) },
                        border = BorderStroke(1.dp, theme.hintAccent.copy(alpha = 0.65f)),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = "📋 Копировать",
                            color = theme.ink,
                            fontSize = 13.sp,
                            maxLines = 1,
                        )
                    }
                }
                if (canRetry) {
                    OutlinedButton(
                        onClick = onRetry,
                        border = BorderStroke(1.dp, theme.hintAccent.copy(alpha = 0.65f)),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = "↻ Повторить",
                            color = theme.ink,
                            fontSize = 13.sp,
                            maxLines = 1,
                        )
                    }
                }
                Spacer(modifier = Modifier.weight(1f))
                if (canOpenUrl) {
                    Button(
                        onClick = { onOpenUrl(state.url) },
                        colors = ButtonDefaults.buttonColors(
                            containerColor = theme.primaryBtnBg,
                            contentColor = theme.primaryBtnFg,
                        ),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = "Открыть в Википедии",
                            fontSize = 13.sp,
                            maxLines = 1,
                        )
                    }
                } else {
                    OutlinedButton(
                        onClick = onDismiss,
                        border = BorderStroke(1.dp, theme.hintAccent.copy(alpha = 0.5f)),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = "Закрыть",
                            color = theme.ink,
                            fontSize = 13.sp,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun WordMeaningBadge(
    text: String,
    containerColor: androidx.compose.ui.graphics.Color,
    borderColor: androidx.compose.ui.graphics.Color,
    textColor: androidx.compose.ui.graphics.Color,
) {
    Surface(
        shape = RoundedCornerShape(999.dp),
        color = containerColor,
        border = BorderStroke(0.8.dp, borderColor),
    ) {
        Text(
            text = text,
            color = textColor,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
        )
    }
}
