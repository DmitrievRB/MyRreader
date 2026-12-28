package com.myreader.app.opds

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.R
import kotlinx.coroutines.launch

private val OpdsGold = Color(0xFFDFB36B)
private val OpdsCream = Color(0xFFEFE4D2)
private val OpdsMuted = Color(0xFFC7B093)
private val OpdsDark = Color(0xFF211208)

@Composable
fun OpdsScreen(
    app: MyReaderApplication,
    catalog: OpdsCatalogConfig,
    onBack: () -> Unit,
    onOpenDownloadedBook: (Long) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val urlStack = remember(catalog.id) { mutableStateListOf(catalog.url) }
    var feed by remember { mutableStateOf<OpdsFeed?>(null) }
    var loading by remember { mutableStateOf(true) }
    var errorMsg by remember { mutableStateOf<String?>(null) }
    var searchQuery by remember { mutableStateOf("") }
    var downloadingId by remember { mutableStateOf<String?>(null) }
    var downloadNotice by remember { mutableStateOf<String?>(null) }
    var lastDownloadedBookId by remember { mutableStateOf<Long?>(null) }

    fun loadUrl(targetUrl: String, pushToStack: Boolean) {
        if (pushToStack) {
            urlStack.add(targetUrl)
        }
        loading = true
        errorMsg = null
        scope.launch {
            runCatching {
                app.container.opdsClient.fetchFeed(targetUrl, catalog)
            }.onSuccess { loaded ->
                feed = loaded
                loading = false
            }.onFailure { err ->
                errorMsg = err.message ?: "Не удалось загрузить каталог"
                loading = false
            }
        }
    }

    LaunchedEffect(catalog.id) {
        loadUrl(catalog.url, pushToStack = false)
    }

    BackHandler {
        if (urlStack.size > 1) {
            urlStack.removeAt(urlStack.lastIndex)
            loadUrl(urlStack.last(), pushToStack = false)
        } else {
            onBack()
        }
    }

    Box(modifier = Modifier.fillMaxSize()) {
        Image(
            painter = painterResource(R.drawable.bg_leather_texture),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.fillMaxSize(),
        )
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.verticalGradient(
                        listOf(
                            Color(0x66120905),
                            Color(0x88160B06),
                        )
                    )
                ),
        )

        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .navigationBarsPadding(),
        ) {
            // Header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.weight(1f),
                ) {
                    TextButton(
                        onClick = {
                            if (urlStack.size > 1) {
                                urlStack.removeAt(urlStack.lastIndex)
                                loadUrl(urlStack.last(), pushToStack = false)
                            } else {
                                onBack()
                            }
                        },
                        contentPadding = PaddingValues(horizontal = 6.dp, vertical = 4.dp),
                    ) {
                        Text("←", color = OpdsGold, fontSize = 20.sp, fontWeight = FontWeight.Bold)
                    }
                    Spacer(Modifier.width(4.dp))
                    Column {
                        Text(
                            text = catalog.name,
                            color = OpdsGold,
                            fontSize = 19.sp,
                            fontWeight = FontWeight.Bold,
                            fontFamily = FontFamily.Serif,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = feed?.title ?: catalog.url,
                            color = OpdsMuted,
                            fontSize = 11.sp,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                if (urlStack.size > 1) {
                    OutlinedButton(
                        onClick = {
                            while (urlStack.size > 1) urlStack.removeAt(urlStack.lastIndex)
                            loadUrl(catalog.url, pushToStack = false)
                        },
                        border = BorderStroke(1.dp, OpdsGold.copy(alpha = 0.6f)),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                    ) {
                        Text("В корень", color = OpdsGold, fontSize = 11.sp)
                    }
                }
            }

            // Search bar
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = searchQuery,
                    onValueChange = { searchQuery = it },
                    modifier = Modifier.weight(1f),
                    singleLine = true,
                    placeholder = { Text("Поиск по каталогу...", color = OpdsMuted.copy(alpha = 0.7f), fontSize = 13.sp) },
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedTextColor = OpdsCream,
                        unfocusedTextColor = OpdsCream,
                        focusedBorderColor = OpdsGold,
                        unfocusedBorderColor = OpdsGold.copy(alpha = 0.45f),
                        cursorColor = OpdsGold,
                    ),
                )
                Button(
                    enabled = searchQuery.isNotBlank() && !loading,
                    onClick = {
                        val searchTarget = feed?.searchHref ?: "${catalog.url.substringBefore('?').trimEnd('/')}/search"
                        val resolvedSearchUrl = OpdsClient.buildSearchUrl(searchTarget, searchQuery)
                        loading = true
                        errorMsg = null
                        scope.launch {
                            runCatching {
                                app.container.opdsClient.searchFeed(searchTarget, searchQuery, catalog)
                            }.onSuccess { res ->
                                urlStack.add(resolvedSearchUrl)
                                feed = res
                                loading = false
                            }.onFailure { err ->
                                errorMsg = err.message ?: "Ошибка поиска"
                                loading = false
                            }
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = OpdsGold, contentColor = OpdsDark),
                ) {
                    Text("Найти", fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                }
            }

            downloadNotice?.let { msg ->
                Card(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 6.dp),
                    colors = CardDefaults.cardColors(containerColor = Color(0xFF1F3524)),
                    border = BorderStroke(1.dp, Color(0xFF67C587)),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(text = msg, color = Color(0xFFD7F2DF), fontSize = 12.sp, modifier = Modifier.weight(1f))
                        lastDownloadedBookId?.let { id ->
                            TextButton(onClick = { onOpenDownloadedBook(id) }) {
                                Text("Читать", color = OpdsGold, fontWeight = FontWeight.Bold, fontSize = 12.sp)
                            }
                        }
                    }
                }
            }

            errorMsg?.let { err ->
                Card(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 6.dp),
                    colors = CardDefaults.cardColors(containerColor = Color(0xFF3A1A18)),
                    border = BorderStroke(1.dp, Color(0xFFE06B5E)),
                ) {
                    Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(text = err, color = Color(0xFFF8D3CF), fontSize = 13.sp)
                        OutlinedButton(
                            onClick = { loadUrl(urlStack.last(), pushToStack = false) },
                            border = BorderStroke(1.dp, OpdsGold),
                        ) {
                            Text("Повторить", color = OpdsGold, fontSize = 12.sp)
                        }
                    }
                }
            }

            if (loading) {
                Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(color = OpdsGold)
                }
            } else {
                val entries = feed?.entries.orEmpty()
                LazyColumn(
                    modifier = Modifier.weight(1f),
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    itemsIndexed(entries, key = { idx, entry -> "${idx}_${entry.id}" }) { _, entry ->
                        val isBook = entry.acquisitionHref != null
                        Card(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable(enabled = !isBook && entry.navigationHref != null) {
                                    entry.navigationHref?.let { loadUrl(it, pushToStack = true) }
                                },
                            shape = RoundedCornerShape(10.dp),
                            colors = CardDefaults.cardColors(containerColor = Color(0xCC291910)),
                            border = BorderStroke(1.dp, Color(0xFF8A653E).copy(alpha = 0.7f)),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(3.dp),
                                ) {
                                    Text(
                                        text = entry.title,
                                        color = OpdsGold,
                                        fontSize = 15.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        fontFamily = FontFamily.Serif,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    if (entry.author.isNotBlank()) {
                                        Text(
                                            text = entry.author,
                                            color = OpdsCream,
                                            fontSize = 12.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (entry.summary.isNotBlank()) {
                                        Text(
                                            text = entry.summary,
                                            color = OpdsMuted,
                                            fontSize = 11.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                                if (isBook) {
                                    if (downloadingId == entry.id) {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(22.dp),
                                            color = OpdsGold,
                                            strokeWidth = 2.dp,
                                        )
                                    } else {
                                        Button(
                                            onClick = {
                                                val href = entry.acquisitionHref ?: return@Button
                                                downloadingId = entry.id
                                                downloadNotice = null
                                                errorMsg = null
                                                scope.launch {
                                                    runCatching {
                                                        app.container.opdsClient.downloadBook(
                                                            url = href,
                                                            preferredName = entry.title,
                                                            mime = entry.acquisitionMime,
                                                            catalog = catalog,
                                                        )
                                                    }.onSuccess { bookId ->
                                                        lastDownloadedBookId = bookId
                                                        downloadNotice = "Сохранено в Books/MyReader: ${entry.title}"
                                                    }.onFailure { err ->
                                                        errorMsg = err.message ?: "Не удалось скачать книгу"
                                                    }
                                                    downloadingId = null
                                                }
                                            },
                                            colors = ButtonDefaults.buttonColors(
                                                containerColor = OpdsGold,
                                                contentColor = OpdsDark,
                                            ),
                                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                        ) {
                                            Text("Скачать", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                                        }
                                    }
                                } else if (entry.navigationHref != null) {
                                    Text("›", color = OpdsGold, fontSize = 20.sp)
                                }
                            }
                        }
                    }

                    feed?.nextHref?.let { nextUrl ->
                        item(key = "next_page") {
                            OutlinedButton(
                                onClick = { loadUrl(nextUrl, pushToStack = true) },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 6.dp),
                                border = BorderStroke(1.dp, OpdsGold),
                            ) {
                                Text("Следующая страница →", color = OpdsGold)
                            }
                        }
                    }
                }
            }
        }
    }
}
