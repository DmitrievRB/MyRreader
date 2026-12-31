package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.R
import com.myreader.app.data.db.QuoteTagEntity
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteWithTags
import com.myreader.app.data.model.cleanTagDisplay
import com.myreader.app.data.model.normalizeTagName
import com.myreader.app.lookup.WikiLookupClient

private val CaptureBg = Color(0xFFFBF8F1)
private val CaptureInk = Color(0xFF24211E)
private val CaptureMuted = Color(0xFF6B5D4D)
private val CaptureGold = Color(0xFFC9A25B)
private val CaptureGoldDark = Color(0xFF7A5A2B)
private val CaptureDark = Color(0xFF1E1813)
private val CaptureDanger = Color(0xFFB3261E)

internal data class RoleUiMeta(
    val key: String,
    val icon: String,
    val shortLabel: String,
    val fullTitle: String,
    val fill: Color,
    val border: Color,
)

internal val QUOTE_ROLES_META = listOf(
    RoleUiMeta(
        key = QuoteRole.YELLOW,
        icon = "🟡",
        shortLabel = "Цитата",
        fullTitle = "Цитата / Контекст",
        fill = Color(0xFFFDF3D6),
        border = Color(0xFFD9A528),
    ),
    RoleUiMeta(
        key = QuoteRole.GREEN,
        icon = "🟢",
        shortLabel = "Факт/За",
        fullTitle = "Факт / Аргумент «За»",
        fill = Color(0xFFE6F4EA),
        border = Color(0xFF2E8A4A),
    ),
    RoleUiMeta(
        key = QuoteRole.RED,
        icon = "🔴",
        shortLabel = "Спорно",
        fullTitle = "Спорно / «Против»",
        fill = Color(0xFFFCE8E8),
        border = Color(0xFFB83434),
    ),
)

internal fun roleMetaFor(role: String): RoleUiMeta =
    QUOTE_ROLES_META.firstOrNull { it.key == role } ?: QUOTE_ROLES_META.first()

/**
 * Compact floating action bar shown when text is selected on the Canvas
 * without dimming or blocking touch drag handles.
 */
@Composable
fun SelectionActionBar(
    selection: SelectionPayload,
    onPickRole: (String) -> Unit,
    onPickTagAnchor: () -> Unit,
    onCopyText: (String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onLookupMeaning: (() -> Unit)? = null,
) {
    val showLookup = onLookupMeaning != null && WikiLookupClient.isEligible(selection.text)
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 10.dp, vertical = 6.dp),
        shape = RoundedCornerShape(16.dp),
        color = Color(0xF524140B),
        border = BorderStroke(1.2.dp, CaptureGold),
        shadowElevation = 10.dp,
    ) {
        Box(modifier = Modifier.fillMaxWidth()) {
            Image(
                painter = painterResource(R.drawable.bg_leather_texture),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.matchParentSize(),
                alpha = 0.55f,
            )
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 8.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    QUOTE_ROLES_META.forEach { role ->
                        SelectionBarButton(
                            text = "${role.icon} ${role.shortLabel}",
                            onClick = { onPickRole(role.key) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SelectionBarButton(
                        text = "🏷️ В тег",
                        onClick = onPickTagAnchor,
                        modifier = Modifier.weight(if (showLookup) 0.9f else 1.2f),
                        compact = showLookup,
                    )
                    if (showLookup) {
                        SelectionBarButton(
                            text = "📖 Значение",
                            onClick = { onLookupMeaning?.invoke() },
                            modifier = Modifier.weight(1.1f),
                            compact = true,
                        )
                    }
                    SelectionBarButton(
                        text = "📋 Копировать",
                        onClick = { onCopyText(selection.text) },
                        modifier = Modifier.weight(if (showLookup) 1.2f else 1.2f),
                        compact = showLookup,
                    )
                    Surface(
                        onClick = onDismiss,
                        shape = RoundedCornerShape(10.dp),
                        color = Color(0xFF3A2416),
                        border = BorderStroke(1.dp, CaptureGold.copy(alpha = 0.45f)),
                        modifier = Modifier.heightIn(min = 38.dp),
                    ) {
                        Box(
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = "✕",
                                color = CaptureGold,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Bold,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SelectionBarButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    compact: Boolean = false,
) {
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(10.dp),
        color = Color(0xFF2F1C10),
        border = BorderStroke(1.dp, CaptureGold.copy(alpha = 0.55f)),
        modifier = modifier.heightIn(min = 38.dp),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = if (compact) 4.dp else 6.dp, vertical = 8.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = text,
                color = CaptureBg,
                fontSize = if (compact) 11.sp else 12.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun QuoteCaptureSheet(
    state: QuoteCaptureUiState,
    allTags: List<QuoteTagEntity>,
    tagQuoteCounts: Map<Long, Int>,
    onSubmitQuote: (role: String, tags: List<String>, comment: String) -> Unit,
    onUpdateQuote: (quoteId: Long, role: String, tags: List<String>, comment: String, status: String) -> Unit,
    onDeleteQuote: (quoteId: Long) -> Unit,
    onSubmitTagAnchor: (name: String, excerpt: String) -> Unit,
    onCopyText: (String) -> Unit,
    onOpenQuotesPanel: () -> Unit,
    onDismiss: (clearSelection: Boolean) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    var mode by remember(state) { mutableStateOf(state.mode) }
    var selectedRole by remember(state) {
        mutableStateOf(
            state.inspectedQuote?.quote?.role?.ifBlank { QuoteRole.YELLOW }
                ?: state.initialRole.ifBlank { QuoteRole.YELLOW }
        )
    }
    var selectedTags by remember(state) {
        mutableStateOf(
            state.inspectedQuote?.tags?.map { it.name }.orEmpty()
        )
    }
    var tagInput by remember(state) { mutableStateOf("") }
    var anchorTagInput by remember(state) {
        mutableStateOf(cleanTagDisplay(state.selection?.text.orEmpty()))
    }
    var commentText by remember(state) {
        mutableStateOf(state.inspectedQuote?.quote?.comment.orEmpty())
    }
    var commentExpanded by remember(state) {
        mutableStateOf(state.inspectedQuote?.quote?.comment?.isNotBlank() == true)
    }
    var contextExpanded by remember(state) { mutableStateOf(false) }
    var confirmDelete by remember(state) { mutableStateOf(false) }
    var excerptExpanded by remember(state) { mutableStateOf(false) }
    var submitting by remember(state) { mutableStateOf(false) }

    fun addTag(raw: String): Boolean {
        val display = cleanTagDisplay(raw)
        val norm = normalizeTagName(display)
        if (norm.isEmpty()) return false
        if (selectedTags.none { normalizeTagName(it) == norm }) {
            val canonical = allTags.firstOrNull { it.normalizedName == norm }?.name ?: display
            selectedTags = selectedTags + canonical
        }
        tagInput = ""
        return true
    }

    ModalBottomSheet(
        onDismissRequest = { onDismiss(true) },
        sheetState = sheetState,
        containerColor = CaptureBg,
        contentColor = CaptureInk,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            when (mode) {
                CaptureMode.REASON -> {
                    val excerpt = state.selection?.text.orEmpty()
                    SheetHeaderRow(
                        title = "Действие с фрагментом",
                        onBack = null,
                        onClose = { onDismiss(true) },
                    )
                    ExcerptCard(text = excerpt, expanded = excerptExpanded, onToggleExpand = { excerptExpanded = !excerptExpanded })
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        QUOTE_ROLES_META.forEach { role ->
                            Button(
                                onClick = {
                                    selectedRole = role.key
                                    mode = CaptureMode.QUOTE
                                },
                                modifier = Modifier
                                    .weight(1f)
                                    .heightIn(min = 48.dp),
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = role.fill,
                                    contentColor = CaptureInk,
                                ),
                                border = BorderStroke(1.2.dp, role.border),
                                contentPadding = PaddingValues(horizontal = 6.dp, vertical = 10.dp),
                            ) {
                                Text(
                                    text = "${role.icon} ${role.shortLabel}",
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                )
                            }
                        }
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = {
                                anchorTagInput = cleanTagDisplay(excerpt)
                                mode = CaptureMode.TAG_ANCHOR
                            },
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 46.dp),
                            border = BorderStroke(1.dp, CaptureGoldDark),
                        ) {
                            Text("🏷️ В тег-якорь", color = CaptureGoldDark, fontWeight = FontWeight.SemiBold)
                        }
                        OutlinedButton(
                            onClick = {
                                onCopyText(excerpt)
                                onDismiss(true)
                            },
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 46.dp),
                        ) {
                            Text("📋 Копировать", color = CaptureInk)
                        }
                    }
                }

                CaptureMode.TAG_ANCHOR -> {
                    val excerpt = state.selection?.text.orEmpty()
                    val norm = normalizeTagName(anchorTagInput)
                    val existing = if (norm.isNotEmpty()) allTags.firstOrNull { it.normalizedName == norm } else null

                    SheetHeaderRow(
                        title = "🏷️ Новый тег-якорь",
                        onBack = { mode = CaptureMode.REASON },
                        onClose = { onDismiss(true) },
                    )
                    if (excerpt.isNotBlank()) {
                        ExcerptCard(text = excerpt, expanded = false, onToggleExpand = {})
                    }
                    OutlinedTextField(
                        value = anchorTagInput,
                        onValueChange = { anchorTagInput = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text("Название тега") },
                        placeholder = { Text("Например: агорафобия") },
                        keyboardOptions = KeyboardOptions(
                            capitalization = KeyboardCapitalization.None,
                            imeAction = ImeAction.Done,
                        ),
                        keyboardActions = KeyboardActions(
                            onDone = {
                                val cleaned = cleanTagDisplay(anchorTagInput)
                                if (normalizeTagName(cleaned).isNotEmpty() && !submitting) {
                                    submitting = true
                                    onSubmitTagAnchor(cleaned, excerpt)
                                }
                            }
                        ),
                    )
                    Text(
                        text = if (norm.isNotEmpty()) {
                            "Нормализованный тег: #$norm" +
                                if (existing != null) " · уже есть (привяжет якорь сюда)" else ""
                        } else {
                            "Введите слово или короткую фразу"
                        },
                        color = if (norm.isNotEmpty()) CaptureGoldDark else CaptureMuted,
                        fontSize = 12.5.sp,
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        OutlinedButton(
                            onClick = { onDismiss(true) },
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 48.dp),
                        ) {
                            Text("Отмена", color = CaptureMuted)
                        }
                        Button(
                            enabled = norm.isNotEmpty() && !submitting,
                            onClick = {
                                val cleaned = cleanTagDisplay(anchorTagInput)
                                if (normalizeTagName(cleaned).isNotEmpty() && !submitting) {
                                    submitting = true
                                    onSubmitTagAnchor(cleaned, excerpt)
                                }
                            },
                            modifier = Modifier
                                .weight(1.4f)
                                .heightIn(min = 48.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = CaptureGold,
                                contentColor = CaptureDark,
                            ),
                        ) {
                            Text("Создать якорь", fontWeight = FontWeight.Bold)
                        }
                    }
                }

                CaptureMode.QUOTE, CaptureMode.EDIT -> {
                    val isEdit = mode == CaptureMode.EDIT
                    val previewText = if (isEdit) state.inspectedQuote?.quote?.text.orEmpty() else state.selection?.text.orEmpty()

                    SheetHeaderRow(
                        title = if (isEdit) "Редактировать цитату" else "Сохранить цитату",
                        onBack = {
                            if (isEdit) {
                                mode = CaptureMode.INSPECT
                            } else {
                                mode = CaptureMode.REASON
                            }
                        },
                        onClose = { onDismiss(!isEdit) },
                    )

                    // Role selector under one thumb
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        QUOTE_ROLES_META.forEach { role ->
                            val selected = selectedRole == role.key
                            Surface(
                                onClick = { selectedRole = role.key },
                                modifier = Modifier
                                    .weight(1f)
                                    .heightIn(min = 44.dp),
                                shape = RoundedCornerShape(10.dp),
                                color = if (selected) role.fill else Color.White,
                                border = BorderStroke(
                                    width = if (selected) 1.8.dp else 1.dp,
                                    color = if (selected) role.border else Color(0xFFD6C7AE),
                                ),
                            ) {
                                Box(
                                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 10.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = "${role.icon} ${role.shortLabel}",
                                        color = CaptureInk,
                                        fontSize = 12.5.sp,
                                        fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
                                        maxLines = 1,
                                    )
                                }
                            }
                        }
                    }

                    ExcerptCard(
                        text = previewText,
                        expanded = excerptExpanded,
                        onToggleExpand = { excerptExpanded = !excerptExpanded },
                    )

                    // Mandatory tags block
                    QuoteTagsEditorBlock(
                        selectedTags = selectedTags,
                        tagInput = tagInput,
                        allTags = allTags,
                        tagQuoteCounts = tagQuoteCounts,
                        onTagInputChange = { next ->
                            if (next.contains(',')) {
                                val parts = next.split(',')
                                parts.dropLast(1).forEach { addTag(it) }
                                tagInput = parts.last()
                            } else {
                                tagInput = next
                            }
                        },
                        onAddTag = { raw -> addTag(raw) },
                        onRemoveTag = { idx ->
                            selectedTags = selectedTags.filterIndexed { i, _ -> i != idx }
                        },
                    )

                    // Collapsible comment field (supports system voice keyboard dictation without audio storage)
                    if (commentExpanded) {
                        OutlinedTextField(
                            value = commentText,
                            onValueChange = { commentText = it },
                            modifier = Modifier.fillMaxWidth(),
                            minLines = 2,
                            maxLines = 4,
                            label = { Text("Комментарий (текст или голос с клавиатуры)") },
                            keyboardOptions = KeyboardOptions(
                                capitalization = KeyboardCapitalization.Sentences,
                                imeAction = ImeAction.Default,
                            ),
                        )
                    } else {
                        OutlinedButton(
                            onClick = { commentExpanded = true },
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 44.dp),
                            border = BorderStroke(1.dp, Color(0xFFD6C7AE)),
                        ) {
                            Text("💬 Добавить комментарий (текст / голос)", color = CaptureGoldDark, fontSize = 13.sp)
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        OutlinedButton(
                            onClick = { onDismiss(!isEdit) },
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 48.dp),
                        ) {
                            Text("Отмена", color = CaptureMuted)
                        }
                        Button(
                            enabled = selectedTags.isNotEmpty() && !submitting,
                            onClick = {
                                if (selectedTags.isEmpty() || submitting) return@Button
                                submitting = true
                                if (isEdit) {
                                    val q = state.inspectedQuote?.quote
                                    if (q != null) {
                                        onUpdateQuote(
                                            q.id,
                                            selectedRole,
                                            selectedTags,
                                            commentText.trim(),
                                            q.status,
                                        )
                                    }
                                } else {
                                    onSubmitQuote(selectedRole, selectedTags, commentText.trim())
                                }
                            },
                            modifier = Modifier
                                .weight(1.4f)
                                .heightIn(min = 48.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = CaptureGold,
                                contentColor = CaptureDark,
                            ),
                        ) {
                            Text(
                                text = if (isEdit) "Сохранить" else "Отправить",
                                fontWeight = FontWeight.Bold,
                            )
                        }
                    }
                }

                CaptureMode.INSPECT -> {
                    val tagAnchor = state.inspectedTagAnchor
                    val quoteWithTags = state.inspectedQuote
                    if (tagAnchor != null) {
                        SheetHeaderRow(
                            title = "🏷️ Тег-якорь #${tagAnchor.name}",
                            onBack = null,
                            onClose = { onDismiss(false) },
                        )
                        if (tagAnchor.anchorExcerpt.isNotBlank()) {
                            ExcerptCard(
                                text = tagAnchor.anchorExcerpt,
                                expanded = true,
                                onToggleExpand = {},
                            )
                        }
                        val count = tagQuoteCounts[tagAnchor.id] ?: 0
                        Text(
                            text = "Глава ${tagAnchor.anchorChapterIdx + 1} • Связанных цитат: $count",
                            color = CaptureMuted,
                            fontSize = 13.sp,
                        )
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            OutlinedButton(
                                onClick = {
                                    onDismiss(false)
                                    onOpenQuotesPanel()
                                },
                                modifier = Modifier
                                    .weight(1f)
                                    .heightIn(min = 46.dp),
                            ) {
                                Text("К списку цитат", color = CaptureGoldDark)
                            }
                            Button(
                                onClick = { onDismiss(false) },
                                modifier = Modifier
                                    .weight(1f)
                                    .heightIn(min = 46.dp),
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = CaptureGold,
                                    contentColor = CaptureDark,
                                ),
                            ) {
                                Text("Закрыть", fontWeight = FontWeight.Bold)
                            }
                        }
                    } else if (quoteWithTags != null) {
                        val q = quoteWithTags.quote
                        val roleInfo = roleMetaFor(q.role)
                        val hasContext = q.contextBefore.isNotBlank() || q.contextAfter.isNotBlank()

                        SheetHeaderRow(
                            title = "${roleInfo.icon} ${roleInfo.fullTitle}",
                            onBack = null,
                            onClose = { onDismiss(false) },
                        )
                        ExcerptCard(
                            text = q.text,
                            expanded = true,
                            onToggleExpand = {},
                            containerColor = roleInfo.fill.copy(alpha = 0.6f),
                            borderColor = roleInfo.border,
                        )
                        if (hasContext) {
                            if (contextExpanded) {
                                Card(
                                    modifier = Modifier.fillMaxWidth(),
                                    colors = CardDefaults.cardColors(containerColor = Color.White),
                                    border = BorderStroke(1.dp, Color(0xFFD6C7AE)),
                                ) {
                                    Column(
                                        modifier = Modifier.padding(12.dp),
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        if (q.contextBefore.isNotBlank()) {
                                            Text(
                                                text = "До: ${q.contextBefore}",
                                                color = CaptureMuted,
                                                fontSize = 12.5.sp,
                                            )
                                        }
                                        if (q.contextAfter.isNotBlank()) {
                                            Text(
                                                text = "После: ${q.contextAfter}",
                                                color = CaptureMuted,
                                                fontSize = 12.5.sp,
                                            )
                                        }
                                    }
                                }
                            } else {
                                TextButton(onClick = { contextExpanded = true }) {
                                    Text("👁 Показать контекст (до / после)", color = CaptureGoldDark, fontSize = 13.sp)
                                }
                            }
                        }

                        if (quoteWithTags.tags.isNotEmpty()) {
                            TagChipsRow(tags = quoteWithTags.tags.map { it.name })
                        }

                        if (q.comment.isNotBlank()) {
                            Card(
                                modifier = Modifier.fillMaxWidth(),
                                colors = CardDefaults.cardColors(containerColor = Color.White),
                                border = BorderStroke(1.dp, Color(0xFFE5D8C1)),
                            ) {
                                Text(
                                    text = q.comment,
                                    color = CaptureInk,
                                    fontSize = 13.5.sp,
                                    modifier = Modifier.padding(12.dp),
                                )
                            }
                        }

                        if (confirmDelete) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                OutlinedButton(
                                    onClick = { confirmDelete = false },
                                    modifier = Modifier
                                        .weight(1f)
                                        .heightIn(min = 46.dp),
                                ) {
                                    Text("Отмена", color = CaptureMuted)
                                }
                                Button(
                                    enabled = !submitting,
                                    onClick = {
                                        submitting = true
                                        onDeleteQuote(q.id)
                                    },
                                    modifier = Modifier
                                        .weight(1.2f)
                                        .heightIn(min = 46.dp),
                                    colors = ButtonDefaults.buttonColors(
                                        containerColor = CaptureDanger,
                                        contentColor = Color.White,
                                    ),
                                ) {
                                    Text("Точно удалить?", fontWeight = FontWeight.Bold)
                                }
                            }
                        } else {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                OutlinedButton(
                                    onClick = { confirmDelete = true },
                                    modifier = Modifier.heightIn(min = 46.dp),
                                    border = BorderStroke(1.dp, CaptureDanger.copy(alpha = 0.6f)),
                                    contentPadding = PaddingValues(horizontal = 12.dp),
                                ) {
                                    Text("🗑️", fontSize = 16.sp)
                                }
                                OutlinedButton(
                                    onClick = {
                                        onCopyText(q.text)
                                        onDismiss(false)
                                    },
                                    modifier = Modifier
                                        .weight(1f)
                                        .heightIn(min = 46.dp),
                                ) {
                                    Text("📋 Копия", color = CaptureInk, fontSize = 13.sp)
                                }
                                Button(
                                    onClick = { mode = CaptureMode.EDIT },
                                    modifier = Modifier
                                        .weight(1.2f)
                                        .heightIn(min = 46.dp),
                                    colors = ButtonDefaults.buttonColors(
                                        containerColor = CaptureGold,
                                        contentColor = CaptureDark,
                                    ),
                                ) {
                                    Text("✏️ Изменить", fontWeight = FontWeight.Bold)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SheetHeaderRow(
    title: String,
    onBack: (() -> Unit)?,
    onClose: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.weight(1f),
        ) {
            if (onBack != null) {
                TextButton(
                    onClick = onBack,
                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 2.dp),
                ) {
                    Text("←", color = CaptureGoldDark, fontSize = 20.sp, fontWeight = FontWeight.Bold)
                }
                Spacer(modifier = Modifier.width(4.dp))
            }
            Text(
                text = title,
                color = CaptureInk,
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Serif,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        TextButton(
            onClick = onClose,
            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
        ) {
            Text("✕", color = CaptureMuted, fontSize = 16.sp, fontWeight = FontWeight.Bold)
        }
    }
}

@Composable
private fun ExcerptCard(
    text: String,
    expanded: Boolean,
    onToggleExpand: () -> Unit,
    containerColor: Color = Color.White,
    borderColor: Color = Color(0xFFD6C7AE),
) {
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onToggleExpand() },
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = BorderStroke(1.dp, borderColor),
    ) {
        Text(
            text = "«$text»",
            color = CaptureInk,
            fontSize = 14.sp,
            fontStyle = FontStyle.Italic,
            fontFamily = FontFamily.Serif,
            maxLines = if (expanded) Int.MAX_VALUE else 3,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(12.dp),
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TagChipsRow(tags: List<String>) {
    FlowRow(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        tags.forEach { tag ->
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(16.dp))
                    .background(CaptureGold.copy(alpha = 0.22f))
                    .border(1.dp, CaptureGold, RoundedCornerShape(16.dp))
                    .padding(horizontal = 10.dp, vertical = 5.dp),
            ) {
                Text(
                    text = "#$tag",
                    color = CaptureInk,
                    fontSize = 12.5.sp,
                    fontWeight = FontWeight.Medium,
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun QuoteTagsEditorBlock(
    selectedTags: List<String>,
    tagInput: String,
    allTags: List<QuoteTagEntity>,
    tagQuoteCounts: Map<Long, Int>,
    onTagInputChange: (String) -> Unit,
    onAddTag: (String) -> Unit,
    onRemoveTag: (Int) -> Unit,
) {
    val selectedNorms = remember(selectedTags) {
        selectedTags.map { normalizeTagName(it) }.toSet()
    }
    val queryNorm = normalizeTagName(tagInput)
    val suggestions = remember(allTags, selectedNorms, queryNorm) {
        allTags
            .filter { !selectedNorms.contains(it.normalizedName) }
            .filter { queryNorm.isEmpty() || it.normalizedName.contains(queryNorm) }
            .take(10)
    }
    val canCreateFromInput = queryNorm.isNotEmpty() &&
        !selectedNorms.contains(queryNorm) &&
        allTags.none { it.normalizedName == queryNorm }

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "Теги (обязательно)",
                color = CaptureInk,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Text(
                text = if (selectedTags.isNotEmpty()) "выбрано: ${selectedTags.size}" else "нужен минимум 1",
                color = if (selectedTags.isNotEmpty()) Color(0xFF2E8A4A) else CaptureDanger,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }

        if (selectedTags.isNotEmpty()) {
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                selectedTags.forEachIndexed { idx, tagName ->
                    Surface(
                        onClick = { onRemoveTag(idx) },
                        shape = RoundedCornerShape(16.dp),
                        color = CaptureGold.copy(alpha = 0.25f),
                        border = BorderStroke(1.dp, CaptureGold),
                    ) {
                        Text(
                            text = "#$tagName ×",
                            color = CaptureInk,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.Medium,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        )
                    }
                }
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            OutlinedTextField(
                value = tagInput,
                onValueChange = onTagInputChange,
                modifier = Modifier.weight(1f),
                singleLine = true,
                label = { Text("Введите тег…") },
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.None,
                    imeAction = ImeAction.Done,
                ),
                keyboardActions = KeyboardActions(
                    onDone = { onAddTag(tagInput) }
                ),
            )
            Button(
                enabled = queryNorm.isNotEmpty(),
                onClick = { onAddTag(tagInput) },
                modifier = Modifier.height(52.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = CaptureGold,
                    contentColor = CaptureDark,
                ),
                contentPadding = PaddingValues(horizontal = 16.dp),
            ) {
                Text("+", fontSize = 18.sp, fontWeight = FontWeight.Bold)
            }
        }

        if (canCreateFromInput || suggestions.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (canCreateFromInput) {
                    val clean = cleanTagDisplay(tagInput)
                    Surface(
                        onClick = { onAddTag(clean) },
                        shape = RoundedCornerShape(16.dp),
                        color = Color(0xFFE6F4EA),
                        border = BorderStroke(1.dp, Color(0xFF2E8A4A)),
                    ) {
                        Text(
                            text = "+ Создать #$clean",
                            color = Color(0xFF1B5E2E),
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        )
                    }
                }
                suggestions.forEach { tag ->
                    val cnt = tagQuoteCounts[tag.id] ?: 0
                    Surface(
                        onClick = { onAddTag(tag.name) },
                        shape = RoundedCornerShape(16.dp),
                        color = Color.White,
                        border = BorderStroke(1.dp, Color(0xFFD6C7AE)),
                    ) {
                        Text(
                            text = if (cnt > 0) "#${tag.name} ($cnt)" else "#${tag.name}",
                            color = CaptureInk,
                            fontSize = 12.5.sp,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        )
                    }
                }
            }
        }
    }
}
