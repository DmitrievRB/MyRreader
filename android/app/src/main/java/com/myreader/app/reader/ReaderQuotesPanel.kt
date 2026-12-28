package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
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
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.data.db.BookmarkEntity
import com.myreader.app.data.db.QuoteTagEntity
import com.myreader.app.data.model.QuoteKind
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteWithTags
import java.util.Locale

private sealed interface BookQuoteListEntry {
    val chapterIdx: Int
    val charOffset: Int

    data class QuoteEntry(val item: QuoteWithTags) : BookQuoteListEntry {
        override val chapterIdx: Int get() = item.quote.chapterIdx
        override val charOffset: Int get() = item.quote.charOffset
    }

    data class TagAnchorEntry(val item: QuoteTagEntity) : BookQuoteListEntry {
        override val chapterIdx: Int get() = item.anchorChapterIdx
        override val charOffset: Int get() = item.anchorCharOffset
    }

    data class BookmarkEntry(val item: BookmarkEntity) : BookQuoteListEntry {
        override val chapterIdx: Int get() = item.chapterIdx
        override val charOffset: Int get() = item.charOffset
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun QuotesPanelContent(
    quotes: List<QuoteWithTags>,
    tagAnchors: List<QuoteTagEntity>,
    bookmarks: List<BookmarkEntity> = emptyList(),
    onSelectQuote: (QuoteWithTags) -> Unit,
    onEditQuote: (QuoteWithTags) -> Unit,
    onDeleteQuote: (Long) -> Unit,
    onSelectTagAnchor: (QuoteTagEntity) -> Unit,
    onSelectBookmark: (BookmarkEntity) -> Unit = {},
    onDeleteBookmark: (Long) -> Unit = {},
) {
    var quoteFilter by remember { mutableStateOf("all") }

    val activeQuoteItems = remember(quotes) {
        quotes.filter { it.quote.kind == QuoteKind.QUOTE }
    }
    val orphanBookmarkQuotes = remember(quotes) {
        quotes.filter { it.quote.kind == QuoteKind.BOOKMARK }
    }

    run {
        val filterChoices = listOf(
            "all" to "Все",
            "bookmark" to "🔖 Закладки",
            QuoteRole.YELLOW to "🟡 Цитаты",
            QuoteRole.GREEN to "🟢 За",
            QuoteRole.RED to "🔴 Спорно",
            "tag_anchor" to "🏷️ Якоря",
        )
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            filterChoices.forEach { (key, label) ->
                FilterChip(
                    selected = quoteFilter == key,
                    onClick = { quoteFilter = key },
                    label = { Text(label, fontSize = 12.sp) },
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = SheetGold,
                        selectedLabelColor = SheetDark,
                    ),
                )
            }
        }

        val entries = remember(activeQuoteItems, orphanBookmarkQuotes, tagAnchors, bookmarks, quoteFilter) {
            val combined = buildList<BookQuoteListEntry> {
                if (quoteFilter == "all" || quoteFilter == "bookmark") {
                    bookmarks.forEach { add(BookQuoteListEntry.BookmarkEntry(it)) }
                    orphanBookmarkQuotes.forEach { add(BookQuoteListEntry.QuoteEntry(it)) }
                }
                if (quoteFilter != "tag_anchor" && quoteFilter != "bookmark") {
                    activeQuoteItems
                        .filter { quoteFilter == "all" || it.quote.role == quoteFilter }
                        .forEach { add(BookQuoteListEntry.QuoteEntry(it)) }
                }
                if (quoteFilter == "all" || quoteFilter == "tag_anchor") {
                    tagAnchors.forEach { add(BookQuoteListEntry.TagAnchorEntry(it)) }
                }
            }
            combined.sortedWith(compareBy<BookQuoteListEntry> { it.chapterIdx }.thenBy { it.charOffset })
        }

        if (entries.isEmpty()) {
            Text(
                text = "Удерживайте палец на слове в тексте, чтобы выделить цитату или создать тег-якорь, либо нажмите 🔖 внизу экрана для закладки",
                color = SheetMuted,
                fontSize = 13.5.sp,
            )
        } else {
            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 380.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(
                    items = entries,
                    key = { entry ->
                        when (entry) {
                            is BookQuoteListEntry.BookmarkEntry -> "b:${entry.item.id}"
                            is BookQuoteListEntry.QuoteEntry -> "q:${entry.item.quote.id}"
                            is BookQuoteListEntry.TagAnchorEntry -> "t:${entry.item.id}"
                        }
                    },
                ) { entry ->
                    when (entry) {
                        is BookQuoteListEntry.BookmarkEntry -> {
                            val bm = entry.item
                            var confirmDel by remember(bm.id) { mutableStateOf(false) }
                            Card(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable { onSelectBookmark(bm) },
                                colors = CardDefaults.cardColors(containerColor = Color(0xFFFFFBF0)),
                                border = BorderStroke(1.2.dp, SheetGold.copy(alpha = 0.75f)),
                            ) {
                                Column(
                                    modifier = Modifier.padding(12.dp),
                                    verticalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            text = "🔖 Закладка • Глава ${bm.chapterIdx + 1} • ${String.format(Locale.US, "%.1f%%", bm.progressPercent)}",
                                            color = Color(0xFF7A5A2B),
                                            fontSize = 12.sp,
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                                            if (confirmDel) {
                                                TextButton(
                                                    onClick = { confirmDel = false },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("Нет", color = SheetMuted, fontSize = 11.5.sp)
                                                }
                                                TextButton(
                                                    onClick = { onDeleteBookmark(bm.id) },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("Удалить?", color = Color(0xFFB3261E), fontSize = 11.5.sp, fontWeight = FontWeight.Bold)
                                                }
                                            } else {
                                                TextButton(
                                                    onClick = { confirmDel = true },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("🗑️", fontSize = 13.sp)
                                                }
                                            }
                                        }
                                    }
                                    if (bm.excerpt.isNotBlank()) {
                                        Text(
                                            text = "«${bm.excerpt}»",
                                            color = SheetInk,
                                            fontSize = 13.5.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (bm.note.isNotBlank()) {
                                        Text(
                                            text = bm.note,
                                            color = Color(0xFF7A5A2B),
                                            fontSize = 12.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                        }

                        is BookQuoteListEntry.TagAnchorEntry -> {
                            val tag = entry.item
                            Card(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable { onSelectTagAnchor(tag) },
                                colors = CardDefaults.cardColors(containerColor = Color(0xFFEFF8F6)),
                                border = BorderStroke(1.dp, Color(0xFF1B7F70).copy(alpha = 0.5f)),
                            ) {
                                Column(
                                    modifier = Modifier.padding(12.dp),
                                    verticalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    Text(
                                        text = "🏷️ #${tag.name} • Глава ${tag.anchorChapterIdx + 1}",
                                        color = Color(0xFF145C51),
                                        fontSize = 12.5.sp,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                    if (tag.anchorExcerpt.isNotBlank()) {
                                        Text(
                                            text = "«${tag.anchorExcerpt}»",
                                            color = SheetInk,
                                            fontSize = 13.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                        }

                        is BookQuoteListEntry.QuoteEntry -> {
                            val qwt = entry.item
                            val q = qwt.quote
                            val roleInfo = roleMetaFor(q.role)
                            var confirmDel by remember(q.id) { mutableStateOf(false) }

                            Card(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable { onSelectQuote(qwt) },
                                colors = CardDefaults.cardColors(containerColor = Color.White),
                                border = BorderStroke(1.2.dp, roleInfo.border.copy(alpha = 0.65f)),
                            ) {
                                Column(
                                    modifier = Modifier.padding(12.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            text = "${roleInfo.icon} Глава ${q.chapterIdx + 1} • ${String.format(Locale.US, "%.1f%%", q.progressPercent)}",
                                            color = Color(0xFF7A5A2B),
                                            fontSize = 12.sp,
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                                            if (confirmDel) {
                                                TextButton(
                                                    onClick = { confirmDel = false },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("Нет", color = SheetMuted, fontSize = 11.5.sp)
                                                }
                                                TextButton(
                                                    onClick = { onDeleteQuote(q.id) },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("Удалить?", color = Color(0xFFB3261E), fontSize = 11.5.sp, fontWeight = FontWeight.Bold)
                                                }
                                            } else {
                                                TextButton(
                                                    onClick = { onEditQuote(qwt) },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("✏️", fontSize = 13.sp)
                                                }
                                                TextButton(
                                                    onClick = { confirmDel = true },
                                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                                ) {
                                                    Text("🗑️", fontSize = 13.sp)
                                                }
                                            }
                                        }
                                    }

                                    Text(
                                        text = "«${q.text}»",
                                        color = SheetInk,
                                        fontSize = 13.5.sp,
                                        maxLines = 3,
                                        overflow = TextOverflow.Ellipsis,
                                    )

                                    if (qwt.tags.isNotEmpty()) {
                                        FlowRow(
                                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                                            verticalArrangement = Arrangement.spacedBy(4.dp),
                                        ) {
                                            qwt.tags.forEach { t ->
                                                Box(
                                                    modifier = Modifier
                                                        .clip(RoundedCornerShape(12.dp))
                                                        .background(roleInfo.fill)
                                                        .border(0.8.dp, roleInfo.border.copy(alpha = 0.6f), RoundedCornerShape(12.dp))
                                                        .padding(horizontal = 7.dp, vertical = 2.dp),
                                                ) {
                                                    Text(
                                                        text = "#${t.name}",
                                                        color = SheetInk,
                                                        fontSize = 11.5.sp,
                                                    )
                                                }
                                            }
                                        }
                                    }

                                    if (q.comment.isNotBlank()) {
                                        Text(
                                            text = q.comment,
                                            color = Color(0xFF7A5A2B),
                                            fontSize = 12.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
