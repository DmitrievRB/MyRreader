package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.data.model.BookLayerStatus
import com.myreader.app.data.model.LangDensityPreset
import com.myreader.app.data.model.LangProfile
import com.myreader.app.data.model.LanguageSettings
import com.myreader.app.data.model.TtsVoiceInfo

private fun describeBookLayerStatus(status: String, entriesCount: Int): String = when (status) {
    BookLayerStatus.READY -> "Слой готов ($entriesCount точек)"
    BookLayerStatus.QUEUED -> "Слой в очереди генерации на ПК"
    BookLayerStatus.GENERATING -> "Слой генерируется на ПК"
    BookLayerStatus.ERROR -> "Ошибка чтения файла слоя"
    "epub_deferred" -> "Формат EPUB: подключение слоя отложено"
    "missing" -> "Слой ещё не создан (генерация на ПК)"
    else -> "Слой не подключён"
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun LanguageSettingsSection(
    languageSettings: LanguageSettings,
    bookLayerStatus: String,
    bookLayerEntriesCount: Int,
    ttsVoices: List<TtsVoiceInfo>,
    ttsAvailable: Boolean,
    ttsStatusMessage: String,
    onUpdateLanguageSettings: ((LanguageSettings) -> LanguageSettings) -> Unit,
    onSpeakSample: (String) -> Unit,
    onRefreshTtsVoices: () -> Unit,
) {
    var voiceMenuOpen by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "Английский в контексте",
                    color = SheetInk,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    fontFamily = FontFamily.Serif,
                )
                Text(
                    text = describeBookLayerStatus(bookLayerStatus, bookLayerEntriesCount),
                    color = SheetMuted,
                    fontSize = 11.sp,
                )
            }
            Switch(
                checked = languageSettings.enabled,
                onCheckedChange = { checked ->
                    onUpdateLanguageSettings { it.copy(enabled = checked) }
                },
            )
        }

        if (languageSettings.enabled) {
            Text("Плотность вкраплений", fontSize = 13.sp, color = SheetMuted)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                listOf(
                    LangDensityPreset.LIGHT to "~1%",
                    LangDensityPreset.BASE to "~2%",
                    LangDensityPreset.DENSE to "~3.5%",
                ).forEach { (preset, label) ->
                    FilterChip(
                        selected = languageSettings.densityPreset == preset,
                        onClick = { onUpdateLanguageSettings { it.copy(densityPreset = preset) } },
                        label = { Text(label, fontSize = 12.sp) },
                        colors = FilterChipDefaults.filterChipColors(
                            selectedContainerColor = SheetGold.copy(alpha = 0.25f),
                            selectedLabelColor = SheetInk,
                        ),
                    )
                }
            }

            Text("Профиль проверки", fontSize = 13.sp, color = SheetMuted)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                FilterChip(
                    selected = languageSettings.profile == LangProfile.HEARING,
                    onClick = { onUpdateLanguageSettings { it.copy(profile = LangProfile.HEARING) } },
                    label = { Text("Для слышащих (TTS)", fontSize = 12.sp) },
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = SheetGold.copy(alpha = 0.25f),
                        selectedLabelColor = SheetInk,
                    ),
                )
                FilterChip(
                    selected = languageSettings.profile == LangProfile.DEAF,
                    onClick = { onUpdateLanguageSettings { it.copy(profile = LangProfile.DEAF) } },
                    label = { Text("Без аудио (пропуски ...)", fontSize = 12.sp) },
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = SheetGold.copy(alpha = 0.25f),
                        selectedLabelColor = SheetInk,
                    ),
                )
            }

            Text("Окно проверки", fontSize = 13.sp, color = SheetMuted)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                listOf(1 to "1 глава", 2 to "2 главы", 3 to "3 главы").forEach { (count, label) ->
                    FilterChip(
                        selected = languageSettings.checkWindowChapters == count,
                        onClick = { onUpdateLanguageSettings { it.copy(checkWindowChapters = count) } },
                        label = { Text(label, fontSize = 12.sp) },
                        colors = FilterChipDefaults.filterChipColors(
                            selectedContainerColor = SheetGold.copy(alpha = 0.25f),
                            selectedLabelColor = SheetInk,
                        ),
                    )
                }
            }

            if (languageSettings.profile == LangProfile.HEARING) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("Офлайн-голос TTS (en-*)", fontSize = 13.sp, color = SheetMuted)
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        TextButton(
                            onClick = onRefreshTtsVoices,
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
                        ) {
                            Text("Обновить", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                        }
                        TextButton(
                            onClick = { onSpeakSample("Reading in context helps remember new words.") },
                            enabled = ttsAvailable,
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
                        ) {
                            Text("🔊 Проба", color = if (ttsAvailable) Color(0xFF7A5A2B) else SheetMuted, fontSize = 12.sp)
                        }
                    }
                }

                val selectedVoice = ttsVoices.firstOrNull { it.id == languageSettings.ttsVoiceUri }
                val voiceLabel = when {
                    selectedVoice != null -> selectedVoice.name
                    ttsVoices.isNotEmpty() -> "Авто (${ttsVoices.first().name})"
                    else -> "Системный голос по умолчанию"
                }

                Box(modifier = Modifier.fillMaxWidth()) {
                    OutlinedButton(
                        onClick = { voiceMenuOpen = true },
                        modifier = Modifier.fillMaxWidth(),
                        border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.7f)),
                    ) {
                        Text(
                            text = voiceLabel,
                            color = SheetInk,
                            fontSize = 13.sp,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        Text(text = "▾", color = SheetMuted, fontSize = 12.sp)
                    }
                    DropdownMenu(
                        expanded = voiceMenuOpen,
                        onDismissRequest = { voiceMenuOpen = false },
                    ) {
                        DropdownMenuItem(
                            text = { Text("Авто (лучший офлайн en-*)", fontSize = 13.sp) },
                            onClick = {
                                onUpdateLanguageSettings { it.copy(ttsVoiceUri = "") }
                                voiceMenuOpen = false
                            },
                        )
                        ttsVoices.forEach { voice ->
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = "${voice.name} (${voice.localeTag})",
                                        fontSize = 13.sp,
                                    )
                                },
                                onClick = {
                                    onUpdateLanguageSettings { it.copy(ttsVoiceUri = voice.id) }
                                    voiceMenuOpen = false
                                },
                            )
                        }
                    }
                }

                if (ttsStatusMessage.isNotBlank()) {
                    Text(
                        text = ttsStatusMessage,
                        color = if (ttsAvailable) SheetMuted else Color(0xFF8C3B2B),
                        fontSize = 11.sp,
                        lineHeight = 15.sp,
                    )
                }
            }
        }
    }
}
