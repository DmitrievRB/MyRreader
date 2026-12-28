package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.data.model.LangProfile
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

internal data class ReaderModalColors(
    val bg: Color,
    val ink: Color,
    val mutedInk: Color,
    val isDark: Boolean,
    val hintAccent: Color,
    val passAccent: Color,
    val failAccent: Color,
    val primaryBtnBg: Color,
    val primaryBtnFg: Color,
)

private fun srgbChannelToLinear(c: Float): Double {
    val v = c.toDouble().coerceIn(0.0, 1.0)
    return if (v <= 0.04045) v / 12.92 else ((v + 0.055) / 1.055).pow(2.4)
}

internal fun relativeLuminance(color: Color): Double {
    val r = srgbChannelToLinear(color.red)
    val g = srgbChannelToLinear(color.green)
    val b = srgbChannelToLinear(color.blue)
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

internal fun contrastRatio(a: Color, b: Color): Double {
    val l1 = relativeLuminance(a)
    val l2 = relativeLuminance(b)
    val bright = max(l1, l2)
    val dark = min(l1, l2)
    return (bright + 0.05) / (dark + 0.05)
}

internal fun resolveReaderModalColors(
    backgroundColor: String,
    textColor: String,
    backgroundImage: String = "",
): ReaderModalColors {
    val rawInk = parseHexToArgb(textColor, android.graphics.Color.parseColor("#24211E"))
    val ink = Color(
        android.graphics.Color.rgb(
            android.graphics.Color.red(rawInk),
            android.graphics.Color.green(rawInk),
            android.graphics.Color.blue(rawInk),
        ),
    )
    val inkLum = relativeLuminance(ink)
    val rawBg = parseHexToArgb(backgroundColor, android.graphics.Color.parseColor("#FBF8F1"))
    val bgAlpha = android.graphics.Color.alpha(rawBg)
    val opaqueBg = Color(
        android.graphics.Color.rgb(
            android.graphics.Color.red(rawBg),
            android.graphics.Color.green(rawBg),
            android.graphics.Color.blue(rawBg),
        ),
    )
    val bgKey = backgroundImage.trim()
    var bg = when {
        bgKey == "builtin:leather" -> Color(0xFF2B1E17)
        bgKey == "builtin:slate" -> Color(0xFF2B343C)
        bgKey == "builtin:night_stone" -> Color(0xFF1A1C20)
        bgKey == "builtin:parchment" -> Color(0xFFEBE0C9)
        bgKey == "builtin:warm_paper" -> Color(0xFFF3EBDA)
        bgKey.startsWith("custom:") -> {
            if (bgAlpha >= 180) opaqueBg
            else if (inkLum > 0.45) Color(0xFF1E1D1B) else Color(0xFFFBF8F1)
        }
        else -> opaqueBg
    }

    if (contrastRatio(bg, ink) < 4.5) {
        bg = if (inkLum > 0.45) {
            if (bgKey == "builtin:leather") Color(0xFF241B15) else Color(0xFF1E1D1B)
        } else {
            Color(0xFFFBF8F1)
        }
    }

    val isDark = relativeLuminance(bg) < 0.25
    val mutedInk = ink.copy(alpha = if (isDark) 0.72f else 0.68f)
    val hintAccent = if (isDark) SheetGold else Color(0xFF7A5A2B)
    val passAccent = if (isDark) Color(0xFF52B788) else Color(0xFF2D6A4F)
    val failAccent = if (isDark) Color(0xFFE07A7A) else Color(0xFF9B2C2C)
    val primaryBtnBg = if (isDark) SheetGold else SheetDark
    val primaryBtnFg = if (isDark) Color(0xFF1E1712) else SheetGold

    return ReaderModalColors(
        bg = bg,
        ink = ink,
        mutedInk = mutedInk,
        isDark = isDark,
        hintAccent = hintAccent,
        passAccent = passAccent,
        failAccent = failAccent,
        primaryBtnBg = primaryBtnBg,
        primaryBtnFg = primaryBtnFg,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VocabSpotBottomSheet(
    spot: VocabSpotClickPayload,
    profile: String,
    bookBackgroundColor: String = "#FBF8F1",
    bookTextColor: String = "#24211E",
    bookBackgroundImage: String = "",
    ttsAvailable: Boolean,
    ttsStatusMessage: String,
    onSpeak: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val word = spot.displayText.ifBlank { spot.targetText }.ifBlank { spot.lemma }
    val showTts = profile != LangProfile.DEAF
    val theme = remember(bookBackgroundColor, bookTextColor, bookBackgroundImage) {
        resolveReaderModalColors(bookBackgroundColor, bookTextColor, bookBackgroundImage)
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = theme.bg,
        contentColor = theme.ink,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .padding(bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = word,
                        color = theme.ink,
                        fontSize = 22.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Serif,
                    )
                    if (spot.ipa.isNotBlank()) {
                        Text(
                            text = spot.ipa,
                            color = theme.mutedInk,
                            fontSize = 13.sp,
                            fontStyle = FontStyle.Italic,
                        )
                    }
                }
                if (showTts) {
                    OutlinedButton(
                        onClick = { onSpeak(word) },
                        enabled = ttsAvailable,
                        border = BorderStroke(1.dp, SheetGold),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                    ) {
                        Text(
                            text = "🔊 Озвучить",
                            color = if (ttsAvailable) theme.ink else theme.mutedInk.copy(alpha = 0.55f),
                            fontSize = 13.sp,
                        )
                    }
                }
            }

            HorizontalDivider(color = SheetGold.copy(alpha = 0.45f))

            Text(
                text = spot.ru.ifBlank { spot.sourceText }.ifBlank { "—" },
                color = theme.ink,
                fontSize = 18.sp,
                fontWeight = FontWeight.Medium,
            )

            if (spot.hint.isNotBlank()) {
                Text(
                    text = spot.hint,
                    color = theme.mutedInk,
                    fontSize = 14.sp,
                    lineHeight = 20.sp,
                )
            }

            if (spot.sourceText.isNotBlank()) {
                Surface(
                    shape = RoundedCornerShape(8.dp),
                    color = SheetGold.copy(alpha = if (theme.isDark) 0.16f else 0.14f),
                    border = BorderStroke(0.5.dp, SheetGold.copy(alpha = 0.45f)),
                ) {
                    Text(
                        text = "В тексте: «${spot.sourceText}»",
                        color = theme.ink,
                        fontSize = 13.sp,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                    )
                }
            }

            if (showTts && !ttsAvailable && ttsStatusMessage.isNotBlank()) {
                Text(
                    text = ttsStatusMessage,
                    color = theme.failAccent,
                    fontSize = 11.sp,
                )
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                horizontalArrangement = Arrangement.End,
            ) {
                Button(
                    onClick = onDismiss,
                    colors = ButtonDefaults.buttonColors(containerColor = theme.primaryBtnBg, contentColor = theme.primaryBtnFg),
                ) {
                    Text("Закрыть")
                }
            }
        }
    }
}
