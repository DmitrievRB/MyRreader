package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.myreader.app.data.model.LangProfile
import com.myreader.app.data.model.VocabEventType
import com.myreader.app.data.model.WordCheckBatch
import com.myreader.app.data.model.WordCheckItem

private data class WordCheckOutcomeRecord(
    val eventType: String,
    val selectedOption: String = "",
)

@Composable
fun WordCheckDialog(
    batch: WordCheckBatch,
    profile: String,
    bookBackgroundColor: String,
    bookTextColor: String,
    bookBackgroundImage: String = "",
    ttsAvailable: Boolean,
    ttsStatusMessage: String,
    onSpeak: (text: String, rate: Float) -> Unit,
    onRecordOutcome: (item: WordCheckItem, eventType: String) -> Unit,
    onSkipRemaining: (remaining: List<WordCheckItem>) -> Unit,
    onClose: () -> Unit,
) {
    var currentIndex by remember(batch) { mutableIntStateOf(0) }
    var outcomes by remember(batch) { mutableStateOf<Map<Int, WordCheckOutcomeRecord>>(emptyMap()) }
    var hintVisible by remember(batch, currentIndex) { mutableStateOf(false) }

    val isDeaf = profile == LangProfile.DEAF
    val theme = remember(bookBackgroundColor, bookTextColor, bookBackgroundImage) {
        resolveReaderModalColors(bookBackgroundColor, bookTextColor, bookBackgroundImage)
    }
    val cardBg = theme.bg
    val cardInk = theme.ink

    fun skipRemainingAndExit() {
        val remaining = batch.items.mapIndexedNotNull { idx, item ->
            if (outcomes.containsKey(idx)) null else item
        }
        onSkipRemaining(remaining)
    }

    Dialog(
        onDismissRequest = {
            if (currentIndex >= batch.items.size) onClose() else skipRemainingAndExit()
        },
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 24.dp),
            shape = RoundedCornerShape(16.dp),
            color = cardBg,
            contentColor = cardInk,
            border = BorderStroke(1.5.dp, SheetGold),
            shadowElevation = 10.dp,
        ) {
            if (currentIndex >= batch.items.size) {
                val total = batch.items.size
                val passed = outcomes.values.count { it.eventType == VocabEventType.CHECK_PASS }
                val failed = outcomes.values.count { it.eventType == VocabEventType.CHECK_FAIL }
                val skipped = total - passed - failed

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    Text(
                        text = "Проверка окна чтения завершена",
                        color = cardInk.copy(alpha = 0.7f),
                        fontSize = 12.sp,
                    )
                    Text(
                        text = "Итоги по $total словам",
                        color = cardInk,
                        fontSize = 20.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Serif,
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        WordCheckStatTile("Подтверждено", passed, theme.passAccent, theme.ink, Modifier.weight(1f))
                        WordCheckStatTile("В повтор", failed, theme.failAccent, theme.ink, Modifier.weight(1f))
                        WordCheckStatTile("Пропущено", skipped, theme.mutedInk, theme.ink, Modifier.weight(1f))
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.End,
                    ) {
                        Button(
                            onClick = onClose,
                            colors = ButtonDefaults.buttonColors(containerColor = theme.primaryBtnBg, contentColor = theme.primaryBtnFg),
                        ) {
                            Text("Продолжить чтение")
                        }
                    }
                }
            } else {
                val item = batch.items[currentIndex]
                val answered = outcomes[currentIndex]
                val isLast = currentIndex == batch.items.lastIndex
                val targetText = item.targetText.ifBlank { item.displayText }.ifBlank { item.lemma }
                val ruWord = item.ru.ifBlank { item.sourceText }.ifBlank { targetText }
                val options = if (item.wordOptions.size >= 2) {
                    item.wordOptions
                } else {
                    (listOf(targetText) + item.distractors).filter { it.isNotBlank() }
                }
                val correctAnswer = item.correctWord.ifBlank { targetText }
                val promptSentence = if (isDeaf) item.maskedSentence.ifBlank { "..." } else ""
                val questionLabel = if (isDeaf) {
                    "Выберите слово, подходящее по смыслу вместо многоточия (...)"
                } else {
                    "Выберите английский перевод слова"
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = if (isDeaf) {
                                    "Контекстная проверка без аудио · ${currentIndex + 1} из ${batch.items.size}"
                                } else {
                                    "Проверка слов (TTS) · ${currentIndex + 1} из ${batch.items.size}"
                                },
                                color = cardInk.copy(alpha = 0.7f),
                                fontSize = 11.sp,
                            )
                            Text(
                                text = "Короткая сверка (необязательно)",
                                color = cardInk,
                                fontSize = 18.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Serif,
                            )
                        }
                        TextButton(onClick = { skipRemainingAndExit() }) {
                            Text("✕", color = cardInk, fontSize = 16.sp)
                        }
                    }

                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        batch.items.indices.forEach { idx ->
                            val r = outcomes[idx]
                            val dotColor = when {
                                idx == currentIndex -> SheetGold
                                r?.eventType == VocabEventType.CHECK_PASS -> theme.passAccent
                                r?.eventType == VocabEventType.CHECK_FAIL -> theme.failAccent
                                r?.eventType == VocabEventType.CHECK_SKIP -> theme.mutedInk.copy(alpha = 0.65f)
                                else -> cardInk.copy(alpha = 0.2f)
                            }
                            Box(
                                modifier = Modifier
                                    .size(if (idx == currentIndex) 10.dp else 8.dp)
                                    .clip(CircleShape)
                                    .background(dotColor),
                            )
                        }
                    }

                    if (!isDeaf) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = ruWord,
                                color = cardInk,
                                fontSize = 26.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Serif,
                                modifier = Modifier.weight(1f),
                            )
                            OutlinedButton(
                                onClick = { onSpeak(targetText, 1.0f) },
                                enabled = ttsAvailable,
                                border = BorderStroke(1.dp, SheetGold),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                            ) {
                                Text("🔊 Слово", color = if (ttsAvailable) cardInk else cardInk.copy(alpha = 0.45f), fontSize = 12.sp)
                            }
                        }

                        if (!ttsAvailable && ttsStatusMessage.isNotBlank()) {
                            Text(
                                text = ttsStatusMessage,
                                color = theme.failAccent,
                                fontSize = 11.sp,
                            )
                        }
                    }

                    Text(
                        text = questionLabel,
                        color = cardInk.copy(alpha = 0.78f),
                        fontSize = 13.sp,
                    )

                    if (isDeaf && promptSentence.isNotBlank()) {
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(10.dp),
                            color = cardInk.copy(alpha = 0.05f),
                            border = BorderStroke(1.5.dp, SheetGold.copy(alpha = 0.55f)),
                        ) {
                            val annotated = remember(promptSentence, cardInk) {
                                buildAnnotatedString {
                                    val normalized = promptSentence.replace("...", " … ")
                                    val parts = normalized.split("…")
                                    parts.forEachIndexed { idx, part ->
                                        append(part)
                                        if (idx < parts.lastIndex) {
                                            withStyle(
                                                SpanStyle(
                                                    color = SheetGold,
                                                    fontWeight = FontWeight.Bold,
                                                    textDecoration = TextDecoration.Underline,
                                                )
                                            ) {
                                                append(" ... ")
                                            }
                                        }
                                    }
                                }
                            }
                            Text(
                                text = annotated,
                                color = cardInk,
                                fontSize = 18.sp,
                                fontFamily = FontFamily.Serif,
                                lineHeight = 26.sp,
                                modifier = Modifier.padding(14.dp),
                            )
                        }
                    }

                    val clueText = if (isDeaf) {
                        item.ru.ifBlank { item.hint }
                    } else {
                        item.hint
                    }
                    if (clueText.isNotBlank() && answered == null) {
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            TextButton(
                                onClick = { hintVisible = !hintVisible },
                                contentPadding = PaddingValues(0.dp),
                            ) {
                                Text(
                                    text = if (hintVisible) "Скрыть подсказку" else "Показать подсказку смысла",
                                    color = theme.hintAccent,
                                    fontSize = 12.sp,
                                )
                            }
                            if (hintVisible) {
                                Text(text = clueText, color = cardInk.copy(alpha = 0.78f), fontSize = 13.sp)
                            }
                        }
                    }

                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        options.forEach { opt ->
                            val isSelected = answered?.selectedOption == opt
                            val isRight = opt.trim().equals(correctAnswer.trim(), ignoreCase = true)
                            val borderColor = when {
                                answered == null -> SheetGold.copy(alpha = 0.55f)
                                isRight -> theme.passAccent
                                isSelected && answered.eventType == VocabEventType.CHECK_FAIL -> theme.failAccent
                                else -> cardInk.copy(alpha = 0.18f)
                            }
                            val bgTint = when {
                                answered == null -> if (theme.isDark) cardInk.copy(alpha = 0.05f) else Color.Transparent
                                isRight -> theme.passAccent.copy(alpha = if (theme.isDark) 0.22f else 0.16f)
                                isSelected && answered.eventType == VocabEventType.CHECK_FAIL -> theme.failAccent.copy(alpha = if (theme.isDark) 0.22f else 0.14f)
                                else -> Color.Transparent
                            }
                            Surface(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable(enabled = answered == null) {
                                        val ok = opt.trim().equals(correctAnswer.trim(), ignoreCase = true)
                                        val evType = if (ok) VocabEventType.CHECK_PASS else VocabEventType.CHECK_FAIL
                                        outcomes = outcomes + (currentIndex to WordCheckOutcomeRecord(evType, opt))
                                        onRecordOutcome(item, evType)
                                    },
                                shape = RoundedCornerShape(10.dp),
                                color = bgTint,
                                border = BorderStroke(if (answered != null && (isRight || isSelected)) 1.5.dp else 1.dp, borderColor),
                            ) {
                                Text(
                                    text = opt,
                                    color = cardInk,
                                    fontSize = 15.sp,
                                    fontWeight = if (answered != null && isRight) FontWeight.SemiBold else FontWeight.Normal,
                                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                                )
                            }
                        }
                    }

                    if (answered != null) {
                        val feedbackBg = when (answered.eventType) {
                            VocabEventType.CHECK_PASS -> theme.passAccent.copy(alpha = if (theme.isDark) 0.20f else 0.14f)
                            VocabEventType.CHECK_FAIL -> theme.failAccent.copy(alpha = if (theme.isDark) 0.20f else 0.14f)
                            else -> cardInk.copy(alpha = 0.08f)
                        }
                        val feedbackText = when (answered.eventType) {
                            VocabEventType.CHECK_PASS -> "Верно! Слово переведено в тихий режим (пониженный приоритет показов)."
                            VocabEventType.CHECK_FAIL -> "Почти! Правильный вариант: «$correctAnswer». Слово вернётся в активные вкрапления."
                            else -> "Слово пропущено без изменения состояния."
                        }
                        Surface(
                            shape = RoundedCornerShape(8.dp),
                            color = feedbackBg,
                        ) {
                            Text(
                                text = feedbackText,
                                color = cardInk,
                                fontSize = 13.sp,
                                modifier = Modifier.padding(12.dp),
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TextButton(onClick = { skipRemainingAndExit() }) {
                            Text("Позже", color = cardInk.copy(alpha = 0.72f), fontSize = 13.sp)
                        }
                        if (answered == null) {
                            OutlinedButton(
                                onClick = {
                                    outcomes = outcomes + (currentIndex to WordCheckOutcomeRecord(VocabEventType.CHECK_SKIP))
                                    onRecordOutcome(item, VocabEventType.CHECK_SKIP)
                                    currentIndex++
                                },
                                border = BorderStroke(1.dp, SheetGold),
                            ) {
                                Text("Пропустить слово", color = cardInk, fontSize = 13.sp)
                            }
                        } else {
                            Button(
                                onClick = { currentIndex++ },
                                colors = ButtonDefaults.buttonColors(containerColor = theme.primaryBtnBg, contentColor = theme.primaryBtnFg),
                            ) {
                                Text(if (isLast) "Показать итог" else "Далее →")
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun WordCheckStatTile(
    label: String,
    value: Int,
    accent: Color,
    labelColor: Color,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(10.dp),
        color = accent.copy(alpha = 0.12f),
        border = BorderStroke(1.dp, accent.copy(alpha = 0.35f)),
    ) {
        Column(
            modifier = Modifier.padding(vertical = 10.dp, horizontal = 6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(text = value.toString(), color = accent, fontSize = 20.sp, fontWeight = FontWeight.Bold)
            Text(text = label, color = labelColor, fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}
