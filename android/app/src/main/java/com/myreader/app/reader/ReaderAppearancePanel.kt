package com.myreader.app.reader

import android.graphics.BitmapFactory
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.R
import com.myreader.app.data.db.PresetEntity
import com.myreader.app.data.model.AppearanceSettings
import com.myreader.app.data.model.LanguageSettings
import com.myreader.app.data.model.TtsVoiceInfo
import java.util.Locale
import kotlin.math.roundToInt

@Composable
internal fun AppearancePanelContent(
    settings: AppearanceSettings,
    presets: List<PresetEntity>,
    customFonts: List<CustomFontInfo>,
    languageSettings: LanguageSettings,
    bookLayerStatus: String,
    bookLayerEntriesCount: Int,
    ttsVoices: List<TtsVoiceInfo>,
    ttsAvailable: Boolean,
    ttsStatusMessage: String,
    onUpdateSettings: ((AppearanceSettings) -> AppearanceSettings) -> Unit,
    onUpdateLanguageSettings: ((LanguageSettings) -> LanguageSettings) -> Unit,
    onSpeakSample: (String) -> Unit,
    onRefreshTtsVoices: () -> Unit,
    onApplyPreset: (PresetEntity) -> Unit,
    onSavePreset: (Int, String) -> Unit,
    onDeletePreset: (Int) -> Unit,
    onPickFontFile: () -> Unit,
    onPickBackgroundImage: () -> Unit,
) {
    var selectedSlot by remember(presets) {
        mutableStateOf(presets.firstOrNull()?.slot)
    }
    val selectedPreset = presets.firstOrNull { it.slot == selectedSlot }

    var themesDropdownOpen by remember { mutableStateOf(false) }
    var saveDialogOpen by remember { mutableStateOf(false) }
    var saveDialogName by remember { mutableStateOf("") }
    var saveAsNew by remember { mutableStateOf(true) }
    var deleteConfirmPreset by remember { mutableStateOf<PresetEntity?>(null) }
    var colorPickerTarget by remember { mutableStateOf<Int?>(null) } // 0 = Фон, 1 = Шрифт

    val bgArgb = remember(settings.backgroundColor) { parseHexToArgb(settings.backgroundColor, android.graphics.Color.parseColor("#FBF8F1")) }
    val fgArgb = remember(settings.textColor) { parseHexToArgb(settings.textColor, android.graphics.Color.parseColor("#24211E")) }
    val parsedBg = remember(bgArgb) { Color(bgArgb) }
    val parsedText = remember(fgArgb) { Color(fgArgb) }
    val bgAlphaByte = android.graphics.Color.alpha(bgArgb)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(max = 540.dp)
            .verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // Live book preview (texture + RGBA background overlay + RGBA text)
        LiveReaderPreviewCard(
            settings = settings,
            bgColor = parsedBg,
            textColor = parsedText,
        )

        // User Themes dropdown + Load / Save / Delete
        Text("Мои темы", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
        Box(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(8.dp))
                    .background(Color.White)
                    .border(1.dp, Color(0xFFB59B72), RoundedCornerShape(8.dp))
                    .clickable(enabled = presets.isNotEmpty()) { themesDropdownOpen = true }
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    modifier = Modifier.weight(1f),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (selectedPreset != null) {
                        PresetColorMiniSwatch(selectedPreset.settingsJson)
                    }
                    Text(
                        text = selectedPreset?.name ?: if (presets.isEmpty()) "Сохранённых тем пока нет" else "Выберите тему",
                        color = if (selectedPreset != null) SheetInk else SheetMuted,
                        fontSize = 13.sp,
                        fontWeight = if (selectedPreset != null) FontWeight.Medium else FontWeight.Normal,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = if (themesDropdownOpen) "▲" else "▼",
                    color = SheetMuted,
                    fontSize = 12.sp,
                )
            }
            DropdownMenu(
                expanded = themesDropdownOpen,
                onDismissRequest = { themesDropdownOpen = false },
            ) {
                presets.forEach { preset ->
                    DropdownMenuItem(
                        text = {
                            Row(
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                PresetColorMiniSwatch(preset.settingsJson)
                                Text(
                                    text = preset.name,
                                    fontWeight = if (preset.slot == selectedSlot) FontWeight.Bold else FontWeight.Normal,
                                )
                            }
                        },
                        onClick = {
                            selectedSlot = preset.slot
                            themesDropdownOpen = false
                        },
                    )
                }
            }
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedButton(
                enabled = selectedPreset != null,
                onClick = { selectedPreset?.let(onApplyPreset) },
                modifier = Modifier.weight(1f),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
            ) {
                Text("Загрузить", fontSize = 12.sp, maxLines = 1)
            }
            Button(
                onClick = {
                    val nextNum = (presets.maxOfOrNull { it.slot } ?: 0) + 1
                    saveAsNew = true
                    saveDialogName = "Моя тема $nextNum"
                    saveDialogOpen = true
                },
                modifier = Modifier.weight(1f),
                colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
            ) {
                Text("Сохранить", fontSize = 12.sp, fontWeight = FontWeight.Bold, maxLines = 1)
            }
            OutlinedButton(
                enabled = selectedPreset != null,
                onClick = { selectedPreset?.let { deleteConfirmPreset = it } },
                modifier = Modifier.weight(1f),
                border = BorderStroke(
                    1.dp,
                    if (selectedPreset != null) Color(0xFFB3261E) else Color(0xFFD6C7AE),
                ),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 6.dp),
            ) {
                Text(
                    text = "Удалить",
                    fontSize = 12.sp,
                    color = if (selectedPreset != null) Color(0xFFB3261E) else SheetMuted,
                    maxLines = 1,
                )
            }
        }

        // Reading Mode
        Text("Режим чтения", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf("spread" to "Листание", "desk" to "Слайд", "ribbon" to "Лента").forEach { (key, label) ->
                FilterChip(
                    selected = settings.readingMode == key,
                    onClick = { onUpdateSettings { it.copy(readingMode = key) } },
                    label = { Text(label, fontSize = 12.sp) },
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = SheetGold,
                        selectedLabelColor = SheetDark,
                    ),
                )
            }
        }

        // Font color, Background color, Background texture & Background opacity
        Text("Цвета и текстура фона", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = CardDefaults.cardColors(containerColor = Color.White),
            border = BorderStroke(1.dp, Color(0xFFD6C7AE)),
            shape = RoundedCornerShape(12.dp),
        ) {
            Column(
                modifier = Modifier.padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ColorCapsuleRow(
                    label = "Цвет шрифта",
                    hexText = settings.textColor.uppercase(),
                    color = parsedText,
                    onClick = { colorPickerTarget = 1 },
                )
                ColorCapsuleRow(
                    label = "Цвет фона",
                    hexText = settings.backgroundColor.uppercase(),
                    color = parsedBg,
                    onClick = { colorPickerTarget = 0 },
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("Изображение", color = SheetInk, fontSize = 13.sp, fontWeight = FontWeight.Medium)
                    Text(
                        text = describeBgImage(settings.backgroundImage),
                        color = SheetMuted,
                        fontSize = 12.sp,
                    )
                }

                val textureChoices = listOf(
                    "" to "Нет",
                    "builtin:slate" to "Сланец",
                    "builtin:parchment" to "Пергамент",
                    "builtin:leather" to "Кожа",
                    "builtin:warm_paper" to "Бумага",
                    "builtin:night_stone" to "Камень",
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    textureChoices.forEach { (key, label) ->
                        FilterChip(
                            selected = settings.backgroundImage == key,
                            onClick = {
                                onUpdateSettings { cur ->
                                    val curArgb = parseHexToArgb(cur.backgroundColor, android.graphics.Color.parseColor("#FBF8F1"))
                                    val curAlpha = android.graphics.Color.alpha(curArgb)
                                    val nextBg = if (key.isNotEmpty() && curAlpha == 255) {
                                        argbToHex((curArgb and 0x00FFFFFF))
                                    } else if (key.isEmpty() && curAlpha < 20) {
                                        argbToHex((0xFF shl 24) or (curArgb and 0x00FFFFFF))
                                    } else {
                                        cur.backgroundColor
                                    }
                                    cur.copy(backgroundImage = key, backgroundColor = nextBg)
                                }
                            },
                            label = { Text(label, fontSize = 11.5.sp) },
                            colors = FilterChipDefaults.filterChipColors(
                                selectedContainerColor = SheetGold,
                                selectedLabelColor = SheetDark,
                            ),
                        )
                    }
                    FilterChip(
                        selected = settings.backgroundImage.startsWith("custom:"),
                        onClick = onPickBackgroundImage,
                        label = { Text("+ Из галереи", fontSize = 11.5.sp) },
                        colors = FilterChipDefaults.filterChipColors(
                            selectedContainerColor = SheetGold,
                            selectedLabelColor = SheetDark,
                        ),
                    )
                }

                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("Прозрачность цвета фона", color = SheetInk, fontSize = 12.5.sp)
                        Text("${(bgAlphaByte * 100 / 255f).roundToInt()}%", color = SheetMuted, fontSize = 12.sp)
                    }
                    Slider(
                        value = bgAlphaByte.toFloat(),
                        onValueChange = { v ->
                            val newAlpha = v.roundToInt().coerceIn(0, 255)
                            val updatedArgb = (newAlpha shl 24) or (bgArgb and 0x00FFFFFF)
                            onUpdateSettings { it.copy(backgroundColor = argbToHex(updatedArgb)) }
                        },
                        valueRange = 0f..255f,
                        colors = SliderDefaults.colors(thumbColor = SheetGold, activeTrackColor = SheetGold),
                    )
                }
            }
        }

        // Fonts
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("Шрифт", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
            TextButton(onClick = onPickFontFile) {
                Text("+ Импорт шрифта", color = Color(0xFF7A5A2B), fontSize = 12.sp)
            }
        }
        val fontChoices = listOf(
            "Georgia, serif" to "Georgia",
            "serif" to "Serif",
            "sans-serif" to "Sans",
        ) + customFonts.map { "\"${it.family}\", serif" to it.name }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            fontChoices.forEach { (family, label) ->
                FilterChip(
                    selected = settings.fontFamily == family,
                    onClick = { onUpdateSettings { it.copy(fontFamily = family) } },
                    label = { Text(label, fontSize = 12.sp) },
                )
            }
        }

        // Font size & Line height
        Text("Размер шрифта: ${settings.fontSize} px", fontSize = 13.sp)
        Slider(
            value = settings.fontSize.toFloat(),
            onValueChange = { v -> onUpdateSettings { it.copy(fontSize = v.toInt()) } },
            valueRange = 12f..32f,
            colors = SliderDefaults.colors(thumbColor = SheetGold, activeTrackColor = SheetGold),
        )

        Text("Межстрочный интервал: ${String.format(Locale.US, "%.2f", settings.lineHeight)}", fontSize = 13.sp)
        Slider(
            value = settings.lineHeight.toFloat(),
            onValueChange = { v ->
                val rounded = Math.round(v * 20f) / 20.0
                onUpdateSettings { it.copy(lineHeight = rounded) }
            },
            valueRange = 1.2f..2.2f,
            colors = SliderDefaults.colors(thumbColor = SheetGold, activeTrackColor = SheetGold),
        )

        // Brightness
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val brLabel = if (settings.brightness < 0f) "Авто" else "${(settings.brightness * 100).toInt()}%"
            Text("Яркость экрана: $brLabel", fontSize = 13.sp)
            TextButton(onClick = { onUpdateSettings { it.copy(brightness = -1f) } }) {
                Text("Сброс (Авто)", color = Color(0xFF7A5A2B), fontSize = 12.sp)
            }
        }
        Slider(
            value = if (settings.brightness < 0f) 0.5f else settings.brightness,
            onValueChange = { v -> onUpdateSettings { it.copy(brightness = v.coerceIn(0.05f, 1f)) } },
            valueRange = 0.05f..1f,
            colors = SliderDefaults.colors(thumbColor = SheetGold, activeTrackColor = SheetGold),
        )

        // Volume keys & Reading ruler
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("Листать кнопками громкости", fontSize = 14.sp)
            Switch(
                checked = settings.volumeKeysPaging,
                onCheckedChange = { checked -> onUpdateSettings { it.copy(volumeKeysPaging = checked) } },
            )
        }
        if (settings.readingMode == "ribbon") {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Линейка чтения", fontSize = 14.sp)
                Switch(
                    checked = settings.readingRuler,
                    onCheckedChange = { checked -> onUpdateSettings { it.copy(readingRuler = checked) } },
                )
            }
        }

        HorizontalDivider(color = SheetGold.copy(alpha = 0.4f))

        LanguageSettingsSection(
            languageSettings = languageSettings,
            bookLayerStatus = bookLayerStatus,
            bookLayerEntriesCount = bookLayerEntriesCount,
            ttsVoices = ttsVoices,
            ttsAvailable = ttsAvailable,
            ttsStatusMessage = ttsStatusMessage,
            onUpdateLanguageSettings = onUpdateLanguageSettings,
            onSpeakSample = onSpeakSample,
            onRefreshTtsVoices = onRefreshTtsVoices,
        )
    }

    colorPickerTarget?.let { target ->
        val title = if (target == 0) "Цвет фона" else "Цвет шрифта"
        val initialArgb = if (target == 0) bgArgb else fgArgb
        RgbaColorPickerDialog(
            title = title,
            initialArgb = initialArgb,
            onDismiss = { colorPickerTarget = null },
            onConfirm = { chosenArgb ->
                val hex = argbToHex(chosenArgb)
                if (target == 0) {
                    onUpdateSettings { it.copy(backgroundColor = hex) }
                } else {
                    onUpdateSettings { it.copy(textColor = hex) }
                }
                colorPickerTarget = null
            },
        )
    }

    if (saveDialogOpen) {
        AlertDialog(
            onDismissRequest = { saveDialogOpen = false },
            containerColor = SheetBg,
            title = {
                Text("Сохранить тему", color = SheetInk, fontFamily = FontFamily.Serif, fontWeight = FontWeight.Bold)
            },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (selectedPreset != null) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            FilterChip(
                                selected = saveAsNew,
                                onClick = {
                                    saveAsNew = true
                                    val nextNum = (presets.maxOfOrNull { it.slot } ?: 0) + 1
                                    saveDialogName = "Моя тема $nextNum"
                                },
                                label = { Text("Новая тема", fontSize = 12.sp) },
                                colors = FilterChipDefaults.filterChipColors(
                                    selectedContainerColor = SheetGold,
                                    selectedLabelColor = SheetDark,
                                ),
                            )
                            FilterChip(
                                selected = !saveAsNew,
                                onClick = {
                                    saveAsNew = false
                                    saveDialogName = selectedPreset.name
                                },
                                label = {
                                    Text(
                                        text = "Обновить «${selectedPreset.name}»",
                                        fontSize = 12.sp,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                },
                                colors = FilterChipDefaults.filterChipColors(
                                    selectedContainerColor = SheetGold,
                                    selectedLabelColor = SheetDark,
                                ),
                            )
                        }
                    }
                    OutlinedTextField(
                        value = saveDialogName,
                        onValueChange = { saveDialogName = it },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("Название темы") },
                        trailingIcon = {
                            if (saveDialogName.isNotEmpty()) {
                                TextButton(onClick = { saveDialogName = "" }) {
                                    Text("✕", color = SheetMuted, fontSize = 13.sp)
                                }
                            }
                        },
                    )
                }
            },
            confirmButton = {
                Button(
                    onClick = {
                        if (!saveAsNew && selectedPreset != null) {
                            val label = saveDialogName.trim().ifEmpty { selectedPreset.name }
                            onSavePreset(selectedPreset.slot, label)
                        } else {
                            val usedSlots = presets.map { it.slot }.toSet()
                            val nextFreeSlot = (1..30).firstOrNull { it !in usedSlots } ?: (presets.maxOfOrNull { it.slot } ?: 0) + 1
                            val label = saveDialogName.trim().ifEmpty { "Моя тема $nextFreeSlot" }
                            onSavePreset(nextFreeSlot, label)
                            selectedSlot = nextFreeSlot
                        }
                        saveDialogOpen = false
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                ) {
                    Text("Сохранить", fontWeight = FontWeight.Bold)
                }
            },
            dismissButton = {
                TextButton(onClick = { saveDialogOpen = false }) {
                    Text("Отмена", color = SheetMuted)
                }
            },
        )
    }

    deleteConfirmPreset?.let { target ->
        AlertDialog(
            onDismissRequest = { deleteConfirmPreset = null },
            containerColor = SheetBg,
            title = {
                Text("Удалить тему?", color = SheetInk, fontFamily = FontFamily.Serif, fontWeight = FontWeight.Bold)
            },
            text = {
                Text("Тема «${target.name}» будет удалена без возможности восстановления.", color = SheetInk)
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        onDeletePreset(target.slot)
                        if (selectedSlot == target.slot) {
                            selectedSlot = presets.firstOrNull { it.slot != target.slot }?.slot
                        }
                        deleteConfirmPreset = null
                    },
                ) {
                    Text("Удалить", color = Color(0xFFB3261E), fontWeight = FontWeight.Bold)
                }
            },
            dismissButton = {
                TextButton(onClick = { deleteConfirmPreset = null }) {
                    Text("Отмена", color = SheetMuted)
                }
            },
        )
    }
}

@Composable
private fun LiveReaderPreviewCard(
    settings: AppearanceSettings,
    bgColor: Color,
    textColor: Color,
) {
    val context = LocalContext.current
    val customBitmap = remember(settings.backgroundImage) {
        if (settings.backgroundImage.startsWith("custom:")) {
            val fileName = settings.backgroundImage.removePrefix("custom:").trim()
            val app = context.applicationContext as? MyReaderApplication
            val file = app?.container?.storage?.backgroundFile(fileName)
            if (file != null && file.isFile) {
                runCatching { BitmapFactory.decodeFile(file.absolutePath)?.asImageBitmap() }.getOrNull()
            } else {
                null
            }
        } else {
            null
        }
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(86.dp)
            .clip(RoundedCornerShape(10.dp))
            .border(1.dp, Color(0xFFB59B72), RoundedCornerShape(10.dp)),
    ) {
        when (settings.backgroundImage) {
            "" -> {
                Box(modifier = Modifier.fillMaxSize().background(Color.Black))
            }
            "builtin:slate" -> {
                Box(
                    modifier = Modifier.fillMaxSize().background(
                        Brush.verticalGradient(listOf(Color(0xFF36414B), Color(0xFF2B343C), Color(0xFF232B32))),
                    ),
                )
            }
            "builtin:night_stone" -> {
                Box(
                    modifier = Modifier.fillMaxSize().background(
                        Brush.verticalGradient(listOf(Color(0xFF1E2024), Color(0xFF14161A))),
                    ),
                )
            }
            "builtin:warm_paper" -> {
                Box(
                    modifier = Modifier.fillMaxSize().background(
                        Brush.verticalGradient(listOf(Color(0xFFF7F1E3), Color(0xFFEFE5CF))),
                    ),
                )
            }
            "builtin:leather" -> {
                Image(
                    painter = painterResource(R.drawable.bg_leather_texture),
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            }
            "builtin:parchment" -> {
                Image(
                    painter = painterResource(R.drawable.bg_parchment_paper),
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            }
            else -> {
                if (customBitmap != null) {
                    Image(
                        bitmap = customBitmap,
                        contentDescription = null,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    Box(modifier = Modifier.fillMaxSize().background(Color(0xFF2B343C)))
                }
            }
        }
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(bgColor)
                .padding(horizontal = 14.dp, vertical = 10.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            Text(
                text = "Закон джунглей гласит: кто сильнее, тот прав! Так живут звери...",
                color = textColor,
                fontSize = 14.sp,
                lineHeight = 19.sp,
                fontFamily = FontFamily.Serif,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun PresetColorMiniSwatch(settingsJson: String) {
    val parsed = remember(settingsJson) {
        runCatching {
            com.myreader.app.data.repository.LibraryRepository.defaultJson
                .decodeFromString<AppearanceSettings>(settingsJson)
        }.getOrNull()
    }
    val bg = remember(parsed?.backgroundColor) {
        parseHexToColor(parsed?.backgroundColor ?: "#FBF8F1", Color(0xFFFBF8F1))
    }
    val fg = remember(parsed?.textColor) {
        parseHexToColor(parsed?.textColor ?: "#24211E", Color(0xFF24211E))
    }
    Box(
        modifier = Modifier
            .size(16.dp)
            .clip(CircleShape)
            .background(bg.copy(alpha = 1f))
            .border(1.dp, Color(0xFF8B7355), CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(6.dp)
                .clip(CircleShape)
                .background(fg.copy(alpha = 1f)),
        )
    }
}

@Composable
private fun ColorCapsuleRow(
    label: String,
    hexText: String,
    color: Color,
    onClick: () -> Unit,
) {
    val luminance = 0.2126f * color.red + 0.7152f * color.green + 0.0722f * color.blue
    val textOnSwatch = if (color.alpha < 0.45f || luminance < 0.45f) Color.White else Color(0xFF24211E)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(vertical = 2.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(text = label, color = SheetInk, fontSize = 13.5.sp, fontWeight = FontWeight.Medium)
        Box(
            modifier = Modifier
                .width(136.dp)
                .height(34.dp)
                .clip(RoundedCornerShape(8.dp))
                .border(1.dp, Color(0xFFB59B72), RoundedCornerShape(8.dp)),
            contentAlignment = Alignment.Center,
        ) {
            CheckerboardCanvas(modifier = Modifier.fillMaxSize())
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(color),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = hexText,
                    color = textOnSwatch,
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}

private fun describeBgImage(bgImage: String): String {
    return when {
        bgImage.isBlank() -> "Сплошной цвет"
        bgImage == "builtin:slate" -> "Сланец"
        bgImage == "builtin:parchment" -> "Пергамент"
        bgImage == "builtin:leather" -> "Кожа"
        bgImage == "builtin:warm_paper" -> "Бумага"
        bgImage == "builtin:night_stone" -> "Камень"
        bgImage.startsWith("custom:") -> "Своё фото"
        else -> bgImage
    }
}
