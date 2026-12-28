package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.parser.TocItem

@Composable
internal fun TocPanelContent(
    toc: List<TocItem>,
    currentChapterIdx: Int,
    onSelect: (TocItem) -> Unit,
) {
    if (toc.isEmpty()) {
        Text("Оглавление отсутствует", color = SheetMuted, fontSize = 14.sp)
        return
    }
    LazyColumn(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(max = 420.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        items(toc) { item ->
            val isActive = item.chapterIdx == currentChapterIdx
            Card(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = (item.level.coerceAtMost(3) * 14).dp)
                    .clickable { onSelect(item) },
                colors = CardDefaults.cardColors(
                    containerColor = if (isActive) SheetGold.copy(alpha = 0.25f) else Color.White,
                ),
                border = if (isActive) BorderStroke(1.dp, SheetGold) else null,
            ) {
                Text(
                    text = item.title,
                    color = SheetInk,
                    fontSize = 14.sp,
                    fontWeight = if (isActive) FontWeight.SemiBold else FontWeight.Normal,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                )
            }
        }
    }
}
