package com.myreader.app.sync

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun SyncWizardStep3Probe(
    wizard: SyncWizardUiState,
    onBack: () -> Unit,
    onRunProbe: () -> Unit,
    onSyncMetadataChange: (Boolean) -> Unit,
    onSyncBookFilesChange: (Boolean) -> Unit,
    onWifiOnlyChange: (Boolean) -> Unit,
    onDone: () -> Unit,
) {
    TextButton(
        onClick = onBack,
        contentPadding = PaddingValues(horizontal = 4.dp, vertical = 0.dp),
    ) {
        Text("← Назад", color = Color(0xFF7A5A2B), fontSize = 13.sp)
    }

    val probe = wizard.probeOutcome
    val freeLabel = if (probe?.ok == true && probe.quotaKnown && probe.freeBytes >= 0L) {
        SyncWizardState.formatFreeSpace(probe.freeBytes)
    } else ""

    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, if (probe?.ok == true) OkGreen.copy(alpha = 0.45f) else SheetGold.copy(alpha = 0.45f)),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    modifier = Modifier.weight(1f),
                ) {
                    if (wizard.probeBusy) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = SheetGold)
                    } else {
                        Box(
                            modifier = Modifier
                                .size(10.dp)
                                .clip(CircleShape)
                                .background(if (probe?.ok == true) OkGreen else WarnAmber),
                        )
                    }
                    Text(
                        text = when {
                            wizard.probeBusy -> "Проверяем хранилище…"
                            probe?.ok == true && freeLabel.isNotBlank() -> "Подключено • Свободно $freeLabel"
                            probe?.ok == true -> "Подключено"
                            else -> "Проверка не завершена"
                        },
                        color = if (probe?.ok == true) OkGreen else SheetInk,
                        fontWeight = FontWeight.SemiBold,
                        fontSize = 14.sp,
                    )
                }
                OutlinedButton(
                    enabled = !wizard.probeBusy,
                    onClick = onRunProbe,
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Text("Повторить", fontSize = 12.sp, color = Color(0xFF7A5A2B))
                }
            }

            val stepLabels = mapOf(
                "ping" to "Связь с хранилищем",
                "ensure_dir" to "Подготовка папок библиотеки",
                "put" to "Пробная запись файла",
                "open" to "Пробное чтение файла",
                "move" to "Перемещение в архив",
                "delete" to "Очистка пробного файла",
            )
            probe?.steps?.forEach { step ->
                Text(
                    text = "${if (step.ok) "✓" else "✕"} ${stepLabels[step.name] ?: step.name}",
                    fontSize = 12.5.sp,
                    color = if (step.ok) OkGreen else ErrRed,
                )
            }
        }
    }

    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text("Что синхронизировать", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            PrefSwitchRow("Синхронизировать прогресс, цитаты и словарь", wizard.syncMetadata, onSyncMetadataChange)
            PrefSwitchRow("Синхронизировать файлы книг", wizard.syncBookFiles, onSyncBookFilesChange)
            PrefSwitchRow("Загружать книги только по Wi-Fi", wizard.wifiOnlyForBooks, onWifiOnlyChange)
            Button(
                enabled = !wizard.probeBusy,
                onClick = onDone,
                modifier = Modifier.fillMaxWidth(),
                colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
            ) {
                Text("Готово", fontWeight = FontWeight.SemiBold)
            }
        }
    }
}
