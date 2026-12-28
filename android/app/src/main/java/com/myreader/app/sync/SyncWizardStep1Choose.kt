package com.myreader.app.sync

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun SyncWizardStep1Choose(
    onSelectTransport: (String) -> Unit,
) {
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.45f)),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Выберите, где хранить библиотеку и заметки",
                fontWeight = FontWeight.SemiBold,
                fontSize = 15.sp,
                color = SheetInk,
            )
            SyncWizardState.step1Options().forEach { opt ->
                TransportOptionCard(
                    option = opt,
                    onClick = { onSelectTransport(opt.id) },
                )
            }
            Text(
                text = SyncWizardState.STORAGE_PRIVACY_NOTE,
                color = SheetMuted,
                fontSize = 11.5.sp,
            )
        }
    }
}

@Composable
internal fun WizardStepperRow(currentStep: WizardStep) {
    val items = listOf(
        WizardStep.CHOOSE_TRANSPORT to "1. Выбор",
        WizardStep.CONNECT to "2. Вход",
        WizardStep.PROBE_AND_OPTIONS to "3. Проверка",
        WizardStep.MANAGE to "4. Готово",
    )
    Row(
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        items.forEach { (step, label) ->
            val active = step == currentStep
            val done = step.number < currentStep.number
            Text(
                text = label,
                fontSize = 11.5.sp,
                fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                color = when {
                    active -> SheetInk
                    done -> OkGreen
                    else -> SheetMuted
                },
            )
        }
    }
}

@Composable
internal fun TransportOptionCard(
    option: TransportOptionUi,
    onClick: () -> Unit,
) {
    val bg = if (option.enabled) Color(0xFFFBF8F1) else Color(0xFFF4F1EA)
    val borderColor = if (option.enabled) SheetGold.copy(alpha = 0.65f) else SheetMuted.copy(alpha = 0.25f)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(bg)
            .border(1.dp, borderColor, RoundedCornerShape(10.dp))
            .let { mod -> if (option.enabled) mod.clickable(onClick = onClick) else mod }
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = option.title,
                fontWeight = FontWeight.SemiBold,
                fontSize = 14.5.sp,
                color = if (option.enabled) SheetInk else SheetMuted,
            )
            if (option.badge.isNotBlank()) {
                Text(
                    text = option.badge,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = if (option.enabled) OkGreen else SheetMuted,
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (option.enabled) Color(0xFFEAF6EF) else Color(0xFFE8E2D6))
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                )
            }
        }
        Text(
            text = option.subtitle,
            fontSize = 12.sp,
            color = SheetMuted,
        )
    }
}

@Composable
internal fun PrefSwitchRow(
    label: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, fontSize = 13.sp, color = SheetInk, modifier = Modifier.weight(1f))
        Switch(checked = checked, onCheckedChange = onCheckedChange)
    }
}
