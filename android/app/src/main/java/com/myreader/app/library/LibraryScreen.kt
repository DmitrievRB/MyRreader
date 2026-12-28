package com.myreader.app.library

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.scale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.R
import com.myreader.app.data.db.BookEntity
import com.myreader.app.data.db.BookmarkEntity
import com.myreader.app.data.db.RemoteBookEntity
import com.myreader.app.data.model.QuoteKind
import com.myreader.app.data.model.QuoteRole
import com.myreader.app.data.model.QuoteWithTags
import com.myreader.app.reader.ReaderJumpTarget
import com.myreader.app.sync.BookMatcher
import com.myreader.app.sync.DriveSyncSheet
import com.myreader.app.ui.ArchivistColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.io.File
import java.text.Normalizer
import java.util.Locale
import kotlin.math.abs

private val LeatherBg = Color(0xFF1E1813)
private val ParchmentCard = Color(0xFFFBF8F1)
private val InkText = Color(0xFF24160B)
private val MutedInk = Color(0xFF6B5D4D)
private val CreamText = Color(0xFFEFE6D5)
private val GoldAccent = Color(0xFFDFB36B)

private enum class LibraryFilterSheet {
    AUTHORS,
    SERIES,
    TAGS,
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LibraryScreen(
    app: MyReaderApplication,
    onBackToHub: () -> Unit,
    onOpenBook: (Long) -> Unit,
    onPickBookFile: () -> Unit,
    onShowSyncShowcase: () -> Unit,
    importError: String?,
    onOpenBookAt: (Long, ReaderJumpTarget) -> Unit = { id, _ -> onOpenBook(id) },
) {
    val scope = rememberCoroutineScope()
    val books by app.container.repository.observeBooks().collectAsState(initial = emptyList())
    val remoteBooks by app.container.repository.observeRemoteBooks().collectAsState(initial = emptyList())
    val pendingQueue by app.container.repository.observePendingSyncQueue().collectAsState(initial = emptyList())
    val allQuotes by app.container.quotesRepository.observeAllActiveQuotes().collectAsState(initial = emptyList())
    val allBookmarks by app.container.repository.observeAllBookmarks().collectAsState(initial = emptyList())
    val driveStatus by app.container.syncCoordinator.driveStatus.collectAsState()

    var searchVisible by remember { mutableStateOf(false) }
    var searchQuery by remember { mutableStateOf("") }
    var groupMode by remember { mutableStateOf(LibraryGroupMode.BY_AUTHOR) }
    var selectedAuthor by remember { mutableStateOf<String?>(null) }
    var selectedSeries by remember { mutableStateOf<String?>(null) }
    var includedTags by remember { mutableStateOf<Set<String>>(emptySet()) }
    var excludedTags by remember { mutableStateOf<Set<String>>(emptySet()) }
    var tagMatchAll by remember { mutableStateOf(true) }
    var activeFilterSheet by remember { mutableStateOf<LibraryFilterSheet?>(null) }
    var bookmarksSheetOpen by remember { mutableStateOf(false) }
    var bookToDelete by remember { mutableStateOf<BookEntity?>(null) }
    var driveSheetOpen by remember { mutableStateOf(false) }
    var downloadingDriveId by remember { mutableStateOf<String?>(null) }
    var syncNoticeError by remember { mutableStateOf<String?>(null) }

    BackHandler(onBack = onBackToHub)

    val filterState = remember(searchQuery, selectedAuthor, selectedSeries, includedTags, excludedTags, tagMatchAll) {
        LibraryFilterState(
            query = searchQuery,
            selectedAuthor = selectedAuthor,
            selectedSeries = selectedSeries,
            includedTags = includedTags,
            excludedTags = excludedTags,
            tagMatchAll = tagMatchAll,
        )
    }
    val filteredBooks = remember(books, filterState) {
        LibraryCatalogHelper.applyFilters(books, filterState)
    }
    val authorOptions = remember(books) { LibraryCatalogHelper.extractAuthors(books) }
    val seriesOptions = remember(books) { LibraryCatalogHelper.extractSeries(books) }
    val tagOptions = remember(books, filteredBooks, includedTags, excludedTags, tagMatchAll, selectedAuthor, selectedSeries, searchQuery) {
        LibraryCatalogHelper.extractTagFacets(
            allBooks = books,
            filteredBooks = filteredBooks,
            includedTags = includedTags,
            excludedTags = excludedTags,
            tagMatchAll = tagMatchAll,
            hasOtherFilters = selectedAuthor != null || selectedSeries != null || searchQuery.isNotBlank(),
        )
    }

    val filteredRemoteBooks = remember(remoteBooks, searchQuery) {
        val q = searchQuery.trim()
        if (q.isEmpty()) remoteBooks
        else remoteBooks.filter { it.name.contains(q, ignoreCase = true) }
    }
    val groups = remember(filteredBooks, groupMode) {
        LibraryCatalogHelper.groupBooks(filteredBooks, groupMode)
    }
    val continueReading = remember(books, searchQuery, filterState) {
        if (searchQuery.isNotBlank() || filterState.hasActiveFacets) null
        else LibraryCatalogHelper.pickContinueBook(books)
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(LeatherBg),
    ) {
        // ==================== TOP LEATHER SECTION ====================
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .statusBarsPadding(),
        ) {
            Image(
                painter = painterResource(R.drawable.bg_leather_texture),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.matchParentSize(),
            )
            Box(
                modifier = Modifier
                    .matchParentSize()
                    .background(
                        Brush.verticalGradient(
                            listOf(Color(0x0DFFE0B4), Color(0x730E0703))
                        )
                    ),
            )

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 12.dp, end = 12.dp, top = 10.dp, bottom = 18.dp),
            ) {
                // Header row with dashed stitching
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .drawBehind {
                            drawLine(
                                color = Color(0x73D4A86C),
                                start = Offset(0f, size.height),
                                end = Offset(size.width, size.height),
                                strokeWidth = 1.dp.toPx(),
                                pathEffect = PathEffect.dashPathEffect(floatArrayOf(6f, 5f)),
                            )
                        }
                        .padding(bottom = 10.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.weight(1f),
                    ) {
                        Text(
                            text = "←",
                            color = GoldAccent,
                            fontSize = 22.sp,
                            fontWeight = FontWeight.Bold,
                            modifier = Modifier
                                .clickable(onClick = onBackToHub)
                                .padding(horizontal = 6.dp, vertical = 4.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Column {
                            Text(
                                text = "Локальная\nбиблиотека",
                                color = Color(0xFFECC47B),
                                fontSize = 18.sp,
                                lineHeight = 20.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Serif,
                            )
                        }
                    }

                    Row(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val dotColor = when {
                            driveStatus.needsReconnect || pendingQueue.isNotEmpty() -> ArchivistColors.StatusAmber
                            driveStatus.connected -> ArchivistColors.StatusGreen
                            else -> CreamText.copy(alpha = 0.45f)
                        }
                        Box(
                            modifier = Modifier
                                .clickable { driveSheetOpen = true }
                                .padding(4.dp),
                        ) {
                            Text(text = "☁", color = GoldAccent, fontSize = 20.sp)
                            Box(
                                modifier = Modifier
                                    .size(7.dp)
                                    .align(Alignment.BottomEnd)
                                    .clip(CircleShape)
                                    .background(dotColor),
                            )
                        }
                        if (driveStatus.connected) {
                            Text(
                                text = "↻",
                                color = GoldAccent,
                                fontSize = 20.sp,
                                fontWeight = FontWeight.Bold,
                                modifier = Modifier
                                    .clickable {
                                        syncNoticeError = null
                                        onShowSyncShowcase()
                                        scope.launch {
                                            app.container.syncCoordinator.syncNow()
                                                .onFailure { err -> syncNoticeError = err.message ?: "Ошибка синхронизации" }
                                        }
                                    }
                                    .padding(horizontal = 4.dp, vertical = 2.dp),
                            )
                        }
                        Text(
                            text = if (searchVisible) "✕" else "🔍",
                            color = GoldAccent,
                            fontSize = 16.sp,
                            modifier = Modifier
                                .clickable {
                                    searchVisible = !searchVisible
                                    if (!searchVisible) searchQuery = ""
                                }
                                .padding(horizontal = 4.dp, vertical = 2.dp),
                        )
                        Button(
                            onClick = onPickBookFile,
                            colors = ButtonDefaults.buttonColors(
                                containerColor = GoldAccent,
                                contentColor = ArchivistColors.DarkLeather,
                            ),
                            shape = CircleShape,
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Text(text = "+ Книга", fontWeight = FontWeight.Bold, fontSize = 12.sp)
                        }
                    }
                }

                if (searchVisible) {
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(
                        value = searchQuery,
                        onValueChange = { searchQuery = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        placeholder = { Text("Название, автор или серия...", color = CreamText.copy(alpha = 0.55f), fontSize = 13.sp) },
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedTextColor = CreamText,
                            unfocusedTextColor = CreamText,
                            focusedBorderColor = GoldAccent,
                            unfocusedBorderColor = GoldAccent.copy(alpha = 0.45f),
                            cursorColor = GoldAccent,
                        ),
                    )
                }

                Spacer(Modifier.height(10.dp))

                // Filter & grouping chips
                val tagFilterCount = includedTags.size + excludedTags.size
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    FilterPillChip(
                        label = selectedAuthor?.let { "Автор: $it" } ?: "Авторы ▾",
                        selected = groupMode == LibraryGroupMode.BY_AUTHOR || selectedAuthor != null,
                        onClick = { activeFilterSheet = LibraryFilterSheet.AUTHORS },
                    )
                    FilterPillChip(
                        label = selectedSeries?.let { "Серия: $it" } ?: "Серии ▾",
                        selected = groupMode == LibraryGroupMode.BY_SERIES || selectedSeries != null,
                        onClick = { activeFilterSheet = LibraryFilterSheet.SERIES },
                    )
                    FilterPillChip(
                        label = if (tagFilterCount > 0) "Теги ($tagFilterCount) ▾" else "Теги ▾",
                        selected = tagFilterCount > 0,
                        onClick = { activeFilterSheet = LibraryFilterSheet.TAGS },
                    )
                    val totalSavedCount = allQuotes.size + allBookmarks.size
                    FilterPillChip(
                        label = if (totalSavedCount > 0) "Закладки ($totalSavedCount)" else "Закладки",
                        selected = bookmarksSheetOpen,
                        onClick = { bookmarksSheetOpen = true },
                    )
                    if (filterState.hasActiveFacets) {
                        FilterPillChip(
                            label = "Сброс ✕",
                            selected = false,
                            onClick = {
                                selectedAuthor = null
                                selectedSeries = null
                                includedTags = emptySet()
                                excludedTags = emptySet()
                            },
                        )
                    }
                }

                importError?.let { err ->
                    Spacer(Modifier.height(6.dp))
                    Text(text = err, color = Color(0xFFFF8A80), fontSize = 12.sp)
                }
                syncNoticeError?.let { err ->
                    Spacer(Modifier.height(6.dp))
                    Text(text = err, color = Color(0xFFFF8A80), fontSize = 12.sp)
                }

                if (continueReading != null) {
                    Spacer(Modifier.height(10.dp))
                    ContinueReadingCard(
                        book = continueReading,
                        onOpen = { onOpenBook(continueReading.id) },
                    )
                }
            }
        }

        // ==================== BOTTOM WALNUT BOOKCASE ====================
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .navigationBarsPadding(),
        ) {
            Image(
                painter = painterResource(R.drawable.bg_wood_walnut),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(
                        Brush.verticalGradient(
                            listOf(Color(0x7A100602), Color(0x592C1206), Color(0xB80C0401))
                        )
                    ),
            )

            // Walnut side upright posts
            Image(
                painter = painterResource(R.drawable.img_shelf_upright_post),
                contentDescription = null,
                contentScale = ContentScale.FillBounds,
                modifier = Modifier
                    .align(Alignment.CenterStart)
                    .fillMaxHeight()
                    .width(16.dp),
            )
            Image(
                painter = painterResource(R.drawable.img_shelf_upright_post),
                contentDescription = null,
                contentScale = ContentScale.FillBounds,
                modifier = Modifier
                    .align(Alignment.CenterEnd)
                    .fillMaxHeight()
                    .width(16.dp)
                    .scale(scaleX = -1f, scaleY = 1f),
            )

            if (books.isEmpty() && filteredRemoteBooks.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = 24.dp, vertical = 20.dp),
                ) {
                    EmptyLibraryState(
                        onPickBookFile = onPickBookFile,
                        onOpenDrive = { driveSheetOpen = true },
                        onOpenSample = {
                            scope.launch {
                                val id = app.container.bookImporter.ensureSampleBook()
                                onOpenBook(id)
                            }
                        },
                    )
                }
            } else {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = 16.dp),
                    contentPadding = PaddingValues(top = 24.dp, bottom = 18.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    groups.forEach { group ->
                        if (groupMode != LibraryGroupMode.ALL || selectedAuthor != null || selectedSeries != null) {
                            item(key = "scroll_${group.title}") {
                                SeriesScrollHeader(title = "${group.title} (${group.books.size})")
                            }
                        }

                        group.subGroups.forEachIndexed { subIdx, subGroup ->
                            if (subGroup.title != null) {
                                item(key = "sub_${group.title}_${subIdx}_${subGroup.title}") {
                                    SubSeriesHeader(title = "${subGroup.title} (${subGroup.books.size})")
                                }
                            }
                            val rows = subGroup.books.chunked(3)
                            items(rows, key = { row -> "${group.title}_${subIdx}_${row.first().id}" }) { rowBooks ->
                                Column(modifier = Modifier.fillMaxWidth()) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 4.dp),
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                        verticalAlignment = Alignment.Bottom,
                                    ) {
                                        rowBooks.forEach { book ->
                                            ShelfBookItem(
                                                book = book,
                                                modifier = Modifier.weight(1f),
                                                onClick = { onOpenBook(book.id) },
                                                onLongDeleteClick = { bookToDelete = book },
                                            )
                                        }
                                        repeat(3 - rowBooks.size) {
                                            Spacer(modifier = Modifier.weight(1f))
                                        }
                                    }
                                    Image(
                                        painter = painterResource(R.drawable.img_shelf_plank_3d),
                                        contentDescription = null,
                                        contentScale = ContentScale.FillBounds,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height(20.dp)
                                            .offset(y = (-4).dp),
                                    )
                                }
                            }
                        }
                    }

                    if (filteredRemoteBooks.isNotEmpty()) {
                        item(key = "header_remote_books") {
                            SeriesScrollHeader(title = "В облаке (${filteredRemoteBooks.size})")
                        }
                        items(filteredRemoteBooks, key = { "remote_${it.driveFileId}" }) { remote ->
                            RemoteCloudBookCard(
                                remote = remote,
                                isDownloading = downloadingDriveId == remote.driveFileId,
                                onDownloadClick = {
                                    if (downloadingDriveId != null) return@RemoteCloudBookCard
                                    downloadingDriveId = remote.driveFileId
                                    syncNoticeError = null
                                    scope.launch {
                                        app.container.syncCoordinator.downloadRemoteBook(remote.driveFileId)
                                            .onFailure { err ->
                                                syncNoticeError = err.message ?: "Не удалось скачать книгу"
                                            }
                                        downloadingDriveId = null
                                    }
                                },
                            )
                        }
                    }
                }
            }

            // Series scroll badge overlapping top walnut border
            if (groupMode == LibraryGroupMode.ALL && selectedAuthor == null && selectedSeries == null && books.isNotEmpty()) {
                Box(
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .offset(y = (-14).dp),
                ) {
                    SeriesScrollHeader(
                        title = if (includedTags.isNotEmpty() || excludedTags.isNotEmpty()) {
                            "Найдено: ${filteredBooks.size}"
                        } else {
                            "Собрание библиотеки"
                        },
                    )
                }
            }
        }
    }

    if (bookmarksSheetOpen) {
        LaunchedEffect(bookmarksSheetOpen) {
            scope.launch(Dispatchers.IO) {
                runCatching { app.container.quotesRepository.relinkOrphanQuotesAndAnchors() }
            }
        }
        LibraryBookmarksBottomSheet(
            quotes = allQuotes,
            bookmarks = allBookmarks,
            books = books,
            onOpenBookAt = { bookId, target ->
                bookmarksSheetOpen = false
                onOpenBookAt(bookId, target)
            },
            onDeleteQuote = { quoteId ->
                scope.launch(Dispatchers.IO) {
                    app.container.quotesRepository.deleteQuote(quoteId)
                    app.container.syncCoordinator.onQuoteMutation()
                }
            },
            onDeleteBookmark = { bookmarkId ->
                scope.launch(Dispatchers.IO) {
                    app.container.repository.deleteBookmark(bookmarkId)
                    app.container.syncCoordinator.onQuoteMutation()
                }
            },
            onDismiss = { bookmarksSheetOpen = false },
        )
    }

    activeFilterSheet?.let { sheet ->
        LibraryFilterBottomSheet(
            sheet = sheet,
            authorOptions = authorOptions,
            seriesOptions = seriesOptions,
            tagOptions = tagOptions,
            hasOtherFilters = selectedAuthor != null || selectedSeries != null || searchQuery.isNotBlank(),
            selectedAuthor = selectedAuthor,
            selectedSeries = selectedSeries,
            includedTags = includedTags,
            excludedTags = excludedTags,
            tagMatchAll = tagMatchAll,
            onSelectAllAuthors = {
                selectedAuthor = null
                groupMode = LibraryGroupMode.BY_AUTHOR
                activeFilterSheet = null
            },
            onSelectAuthor = { author ->
                selectedAuthor = author
                groupMode = LibraryGroupMode.BY_AUTHOR
                activeFilterSheet = null
            },
            onSelectAllSeries = {
                selectedSeries = null
                groupMode = LibraryGroupMode.BY_SERIES
                activeFilterSheet = null
            },
            onSelectSeries = { series ->
                selectedSeries = series
                groupMode = LibraryGroupMode.BY_SERIES
                activeFilterSheet = null
            },
            onToggleTagInclude = { tag ->
                excludedTags = excludedTags - tag
                includedTags = if (tag in includedTags) includedTags - tag else includedTags + tag
            },
            onToggleTagExclude = { tag ->
                includedTags = includedTags - tag
                excludedTags = if (tag in excludedTags) excludedTags - tag else excludedTags + tag
            },
            onChangeTagMatchAll = { tagMatchAll = it },
            onResetTags = {
                includedTags = emptySet()
                excludedTags = emptySet()
            },
            onDismiss = { activeFilterSheet = null },
        )
    }

    if (driveSheetOpen) {
        DriveSyncSheet(
            app = app,
            onDismiss = { driveSheetOpen = false },
        )
    }

    bookToDelete?.let { target ->
        AlertDialog(
            onDismissRequest = { bookToDelete = null },
            containerColor = ParchmentCard,
            title = {
                Text(
                    text = "Удалить книгу?",
                    color = InkText,
                    fontFamily = FontFamily.Serif,
                    fontWeight = FontWeight.SemiBold,
                )
            },
            text = {
                Text(
                    text = "Книга «${target.title}» будет удалена из библиотеки и папки Books/MyReader.",
                    color = InkText,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        bookToDelete = null
                        scope.launch(Dispatchers.IO) {
                            app.container.sessionManager.evictBook(target.id)
                            app.container.storage.clearMediaCache(target.id)
                            runCatching { File(target.filePath).delete() }
                            if (target.coverPath.isNotEmpty()) {
                                runCatching { File(target.coverPath).delete() }
                            }
                            app.container.repository.deleteBook(target.id)
                        }
                    },
                ) {
                    Text("Удалить", color = Color(0xFFB3261E), fontWeight = FontWeight.SemiBold)
                }
            },
            dismissButton = {
                TextButton(onClick = { bookToDelete = null }) {
                    Text("Отмена", color = MutedInk)
                }
            },
        )
    }
}

@Composable
private fun FilterPillChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(
                if (selected) {
                    Brush.verticalGradient(listOf(Color(0xFFE2B872), Color(0xFFBD8C42)))
                } else {
                    Brush.verticalGradient(listOf(Color(0xB822140C), Color(0xCC1A0F09)))
                },
            )
            .border(
                1.dp,
                if (selected) Color(0xFFF3D18E) else Color(0x73B98E56),
                CircleShape,
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 13.dp, vertical = 6.dp),
    ) {
        Text(
            text = label,
            color = if (selected) ArchivistColors.DarkLeather else CreamText,
            fontSize = 12.sp,
            fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun SeriesScrollHeader(title: String) {
    Box(
        modifier = Modifier.fillMaxWidth(),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth(0.94f)
                .height(IntrinsicSize.Min)
                .heightIn(min = 38.dp),
            contentAlignment = Alignment.Center,
        ) {
            Image(
                painter = painterResource(R.drawable.img_series_scroll_badge),
                contentDescription = null,
                contentScale = ContentScale.FillBounds,
                modifier = Modifier.matchParentSize(),
            )
            Text(
                text = title,
                color = InkText,
                fontSize = 12.sp,
                lineHeight = 14.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Serif,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 34.dp, vertical = 7.dp),
            )
        }
    }
}

@Composable
private fun SubSeriesHeader(title: String) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 8.dp, vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            modifier = Modifier
                .weight(1f)
                .height(1.dp)
                .background(Color(0x55D7A75B)),
        )
        Text(
            text = title,
            color = GoldAccent,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
            fontFamily = FontFamily.Serif,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier
                .clip(RoundedCornerShape(10.dp))
                .background(Color(0xB31B110A))
                .border(1.dp, Color(0x66D7A75B), RoundedCornerShape(10.dp))
                .padding(horizontal = 10.dp, vertical = 3.dp),
        )
        Box(
            modifier = Modifier
                .weight(1f)
                .height(1.dp)
                .background(Color(0x55D7A75B)),
        )
    }
}

@Composable
private fun ContinueReadingCard(
    book: BookEntity,
    onOpen: () -> Unit,
) {
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .border(1.dp, Color(0x99D7A75B), RoundedCornerShape(10.dp))
            .clickable(onClick = onOpen),
    ) {
        Image(
            painter = painterResource(R.drawable.bg_leather_texture),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.matchParentSize(),
        )
        Box(
            modifier = Modifier
                .matchParentSize()
                .background(
                    Brush.verticalGradient(
                        listOf(Color(0x5522140C), Color(0xB8110804)),
                    ),
                ),
        )
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            BookCoverThumbnail(
                title = book.title,
                coverPath = book.coverPath,
                variantSeed = book.id.toInt(),
                modifier = Modifier.size(width = 48.dp, height = 68.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = "ПРОДОЛЖИТЬ ЧТЕНИЕ",
                    color = GoldAccent,
                    fontSize = 10.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 0.8.sp,
                )
                Text(
                    text = book.title,
                    color = CreamText,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Serif,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (book.author.isNotBlank()) {
                    Text(
                        text = book.author,
                        color = Color(0xFFC8AE8A),
                        fontSize = 12.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    modifier = Modifier.padding(top = 3.dp),
                ) {
                    LinearProgressIndicator(
                        progress = { (book.progressPercent.toFloat() / 100f).coerceIn(0f, 1f) },
                        modifier = Modifier
                            .weight(1f)
                            .height(5.dp)
                            .clip(RoundedCornerShape(3.dp)),
                        color = GoldAccent,
                        trackColor = Color(0x4DD7A75B),
                    )
                    Text(
                        text = String.format(Locale.US, "%.0f%%", book.progressPercent),
                        color = GoldAccent,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Composable
private fun ShelfBookItem(
    book: BookEntity,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
    onLongDeleteClick: () -> Unit,
) {
    val pct = book.progressPercent.coerceIn(0.0, 100.0)
    Column(
        modifier = modifier.clickable(onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth(0.90f)
                .aspectRatio(0.70f),
        ) {
            BookCoverThumbnail(
                title = book.title,
                coverPath = book.coverPath,
                variantSeed = book.id.toInt(),
                modifier = Modifier.fillMaxSize(),
            )
            // Tiny delete button on top-right corner
            Box(
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .padding(3.dp)
                    .size(18.dp)
                    .clip(CircleShape)
                    .background(Color(0xB3180F0A))
                    .clickable(onClick = onLongDeleteClick),
                contentAlignment = Alignment.Center,
            ) {
                Text("✕", color = GoldAccent, fontSize = 9.sp)
            }

            // Read progress bar + percentage badge along bottom edge of cover
            Box(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .fillMaxWidth()
                    .background(Color(0x99120A06)),
            ) {
                LinearProgressIndicator(
                    progress = { (pct / 100.0).toFloat() },
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(3.dp)
                        .align(Alignment.BottomCenter),
                    color = GoldAccent,
                    trackColor = Color(0x44D7A75B),
                )
            }
            Box(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(end = 3.dp, bottom = 5.dp)
                    .clip(RoundedCornerShape(4.dp))
                    .background(Color(0xCC1A100A))
                    .border(0.7.dp, Color(0x88D7A75B), RoundedCornerShape(4.dp))
                    .padding(horizontal = 4.dp, vertical = 1.dp),
            ) {
                Text(
                    text = String.format(Locale.US, "%.0f%%", pct),
                    color = if (pct > 0.5) GoldAccent else CreamText.copy(alpha = 0.78f),
                    fontSize = 8.sp,
                    fontWeight = FontWeight.Bold,
                )
            }
        }

        // Dark leather nameplate beneath book: Author top -> Title center -> Series bottom
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .offset(y = (-2).dp)
                .clip(RoundedCornerShape(4.dp))
                .background(Brush.verticalGradient(listOf(Color(0xEB382416), Color(0xF51C110A))))
                .border(1.dp, Color(0xFF9A7648), RoundedCornerShape(4.dp))
                .padding(horizontal = 4.dp, vertical = 4.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(1.dp),
        ) {
            Text(
                text = book.author.trim().ifEmpty { LibraryCatalogHelper.UNKNOWN_AUTHOR_LABEL },
                color = Color(0xFFC8AE8A),
                fontSize = 8.sp,
                lineHeight = 9.sp,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = book.title,
                color = Color(0xFFF5E6CC),
                fontSize = 9.5.sp,
                lineHeight = 11.sp,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (book.series.isNotBlank()) {
                val seriesText = if (book.seriesIndex > 0) {
                    "${book.series.trim()} #${book.seriesIndex}"
                } else {
                    book.series.trim()
                }
                Text(
                    text = seriesText,
                    color = GoldAccent,
                    fontSize = 8.sp,
                    lineHeight = 9.sp,
                    textAlign = TextAlign.Center,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LibraryFilterBottomSheet(
    sheet: LibraryFilterSheet,
    authorOptions: List<Pair<String, Int>>,
    seriesOptions: List<Pair<String, Int>>,
    tagOptions: List<TagFacetOption>,
    hasOtherFilters: Boolean,
    selectedAuthor: String?,
    selectedSeries: String?,
    includedTags: Set<String>,
    excludedTags: Set<String>,
    tagMatchAll: Boolean,
    onSelectAllAuthors: () -> Unit,
    onSelectAuthor: (String) -> Unit,
    onSelectAllSeries: () -> Unit,
    onSelectSeries: (String) -> Unit,
    onToggleTagInclude: (String) -> Unit,
    onToggleTagExclude: (String) -> Unit,
    onChangeTagMatchAll: (Boolean) -> Unit,
    onResetTags: () -> Unit,
    onDismiss: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = Color(0xFF23160E),
        contentColor = CreamText,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            val title = when (sheet) {
                LibraryFilterSheet.AUTHORS -> "Фильтр по авторам"
                LibraryFilterSheet.SERIES -> "Фильтр по сериям"
                LibraryFilterSheet.TAGS -> "Фасетный фильтр по тегам"
            }
            Text(
                text = title,
                color = GoldAccent,
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Serif,
            )

            when (sheet) {
                LibraryFilterSheet.AUTHORS -> {
                    var authorQuery by remember { mutableStateOf("") }
                    val visibleAuthors = remember(authorOptions, authorQuery) {
                        val needle = authorQuery.trim().lowercase().replace('ё', 'е')
                        if (needle.isEmpty()) authorOptions
                        else authorOptions.filter { it.first.lowercase().replace('ё', 'е').contains(needle) }
                    }
                    OutlinedTextField(
                        value = authorQuery,
                        onValueChange = { authorQuery = it },
                        placeholder = { Text("Поиск автора...", color = CreamText.copy(alpha = 0.55f), fontSize = 13.sp) },
                        singleLine = true,
                        trailingIcon = if (authorQuery.isNotEmpty()) {
                            {
                                TextButton(onClick = { authorQuery = "" }) {
                                    Text("✕", color = CreamText.copy(alpha = 0.75f), fontSize = 13.sp)
                                }
                            }
                        } else null,
                        modifier = Modifier.fillMaxWidth(),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedTextColor = CreamText,
                            unfocusedTextColor = CreamText,
                            focusedBorderColor = GoldAccent,
                            unfocusedBorderColor = Color(0x55D7A75B),
                            cursorColor = GoldAccent,
                        ),
                    )
                    if (authorQuery.isBlank()) {
                        FilterSheetOptionRow(
                            label = "Все авторы (с группировкой по сериям)",
                            count = authorOptions.sumOf { it.second },
                            selected = selectedAuthor == null,
                            onClick = onSelectAllAuthors,
                        )
                    }
                    if (visibleAuthors.isEmpty()) {
                        Text(
                            text = "Авторы не найдены",
                            color = CreamText.copy(alpha = 0.7f),
                            fontSize = 13.sp,
                        )
                    } else {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(max = 320.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            items(visibleAuthors, key = { it.first }) { (author, count) ->
                                FilterSheetOptionRow(
                                    label = author,
                                    count = count,
                                    selected = selectedAuthor == author,
                                    onClick = { onSelectAuthor(author) },
                                )
                            }
                        }
                    }
                }
                LibraryFilterSheet.SERIES -> {
                    var seriesQuery by remember { mutableStateOf("") }
                    val visibleSeries = remember(seriesOptions, seriesQuery) {
                        val needle = seriesQuery.trim().lowercase().replace('ё', 'е')
                        if (needle.isEmpty()) seriesOptions
                        else seriesOptions.filter { it.first.lowercase().replace('ё', 'е').contains(needle) }
                    }
                    OutlinedTextField(
                        value = seriesQuery,
                        onValueChange = { seriesQuery = it },
                        placeholder = { Text("Поиск серии...", color = CreamText.copy(alpha = 0.55f), fontSize = 13.sp) },
                        singleLine = true,
                        trailingIcon = if (seriesQuery.isNotEmpty()) {
                            {
                                TextButton(onClick = { seriesQuery = "" }) {
                                    Text("✕", color = CreamText.copy(alpha = 0.75f), fontSize = 13.sp)
                                }
                            }
                        } else null,
                        modifier = Modifier.fillMaxWidth(),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedTextColor = CreamText,
                            unfocusedTextColor = CreamText,
                            focusedBorderColor = GoldAccent,
                            unfocusedBorderColor = Color(0x55D7A75B),
                            cursorColor = GoldAccent,
                        ),
                    )
                    if (seriesQuery.isBlank()) {
                        FilterSheetOptionRow(
                            label = "Все серии (с группировкой)",
                            count = seriesOptions.sumOf { it.second },
                            selected = selectedSeries == null,
                            onClick = onSelectAllSeries,
                        )
                    }
                    if (visibleSeries.isEmpty()) {
                        Text(
                            text = "Серии не найдены",
                            color = CreamText.copy(alpha = 0.7f),
                            fontSize = 13.sp,
                        )
                    } else {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(max = 320.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            items(visibleSeries, key = { it.first }) { (series, count) ->
                                FilterSheetOptionRow(
                                    label = series,
                                    count = count,
                                    selected = selectedSeries == series,
                                    onClick = { onSelectSeries(series) },
                                )
                            }
                        }
                    }
                }
                LibraryFilterSheet.TAGS -> {
                    var tagQuery by remember { mutableStateOf("") }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            FilterPillChip(
                                label = "Все (И)",
                                selected = tagMatchAll,
                                onClick = { onChangeTagMatchAll(true) },
                            )
                            FilterPillChip(
                                label = "Любой (ИЛИ)",
                                selected = !tagMatchAll,
                                onClick = { onChangeTagMatchAll(false) },
                            )
                        }
                        if (includedTags.isNotEmpty() || excludedTags.isNotEmpty()) {
                            TextButton(onClick = onResetTags) {
                                Text("Сбросить", color = GoldAccent, fontSize = 12.sp)
                            }
                        }
                    }
                    if (tagOptions.size > 8) {
                        OutlinedTextField(
                            value = tagQuery,
                            onValueChange = { tagQuery = it },
                            placeholder = { Text("Поиск по тегам...", color = CreamText.copy(alpha = 0.55f), fontSize = 13.sp) },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth(),
                            colors = OutlinedTextFieldDefaults.colors(
                                focusedTextColor = CreamText,
                                unfocusedTextColor = CreamText,
                                focusedBorderColor = GoldAccent,
                                unfocusedBorderColor = Color(0x55D7A75B),
                                cursorColor = GoldAccent,
                            ),
                        )
                    }
                    val visibleTags = remember(tagOptions, tagQuery) {
                        val needle = tagQuery.trim().lowercase()
                        if (needle.isEmpty()) tagOptions
                        else tagOptions.filter { it.tag.lowercase().contains(needle) }
                    }
                    val showMatchedCount = (includedTags.isNotEmpty() || excludedTags.isNotEmpty() || hasOtherFilters) && tagMatchAll
                    if (visibleTags.isEmpty()) {
                        Text(
                            text = if (tagOptions.isEmpty()) {
                                "У загруженных книг пока нет тегов."
                            } else {
                                "Теги по запросу не найдены."
                            },
                            color = CreamText.copy(alpha = 0.7f),
                            fontSize = 13.sp,
                        )
                    } else {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(max = 340.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            items(visibleTags, key = { it.tag }) { item ->
                                val tag = item.tag
                                val count = if (showMatchedCount) item.matchedCount else item.totalCount
                                val isInc = tag in includedTags
                                val isExc = tag in excludedTags
                                val enabled = item.isAvailable
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .alpha(if (enabled) 1f else 0.38f)
                                        .clip(RoundedCornerShape(8.dp))
                                        .background(
                                            when {
                                                isInc -> Color(0x33DFB36B)
                                                isExc -> Color(0x33E06B5E)
                                                else -> Color(0x55140C07)
                                            },
                                        )
                                        .border(
                                            1.dp,
                                            when {
                                                isInc -> GoldAccent
                                                isExc -> Color(0xFFE06B5E)
                                                else -> Color(0x44D7A75B)
                                            },
                                            RoundedCornerShape(8.dp),
                                        )
                                        .clickable(enabled = enabled) { onToggleTagInclude(tag) }
                                        .padding(horizontal = 10.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Text(
                                        text = "$tag ($count)",
                                        color = CreamText,
                                        fontSize = 13.sp,
                                        modifier = Modifier.weight(1f),
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Box(
                                        modifier = Modifier
                                            .clip(CircleShape)
                                            .background(if (isInc) GoldAccent else Color(0xFF342216))
                                            .clickable(enabled = enabled) { onToggleTagInclude(tag) }
                                            .padding(horizontal = 10.dp, vertical = 4.dp),
                                    ) {
                                        Text(
                                            text = "+ Вкл",
                                            color = if (isInc) ArchivistColors.DarkLeather else CreamText,
                                            fontSize = 11.sp,
                                            fontWeight = FontWeight.Bold,
                                        )
                                    }
                                    Box(
                                        modifier = Modifier
                                            .clip(CircleShape)
                                            .background(if (isExc) Color(0xFFE06B5E) else Color(0xFF342216))
                                            .clickable(enabled = enabled || isExc) { onToggleTagExclude(tag) }
                                            .padding(horizontal = 10.dp, vertical = 4.dp),
                                    ) {
                                        Text(
                                            text = "− Искл",
                                            color = if (isExc) ArchivistColors.DarkLeather else CreamText,
                                            fontSize = 11.sp,
                                            fontWeight = FontWeight.Bold,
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

@Composable
private fun FilterSheetOptionRow(
    label: String,
    count: Int,
    selected: Boolean,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(if (selected) Color(0x33DFB36B) else Color(0x55140C07))
            .border(
                1.dp,
                if (selected) GoldAccent else Color(0x44D7A75B),
                RoundedCornerShape(8.dp),
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            color = if (selected) GoldAccent else CreamText,
            fontSize = 14.sp,
            fontWeight = if (selected) FontWeight.Bold else FontWeight.Normal,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = count.toString(),
            color = Color(0xFFC8AE8A),
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
        )
    }
}

@Composable
private fun BookCoverThumbnail(
    title: String,
    coverPath: String,
    variantSeed: Int,
    modifier: Modifier = Modifier,
) {
    val bitmap: Bitmap? = remember(coverPath) {
        if (coverPath.isEmpty()) null
        else runCatching {
            val file = File(coverPath)
            if (file.exists()) BitmapFactory.decodeFile(file.absolutePath) else null
        }.getOrNull()
    }

    if (bitmap != null) {
        Image(
            bitmap = bitmap.asImageBitmap(),
            contentDescription = title,
            contentScale = ContentScale.Crop,
            modifier = modifier
                .clip(RoundedCornerShape(topStart = 3.dp, topEnd = 5.dp, bottomStart = 3.dp, bottomEnd = 5.dp))
                .border(1.dp, Color(0x66DFB36B), RoundedCornerShape(topStart = 3.dp, topEnd = 5.dp, bottomStart = 3.dp, bottomEnd = 5.dp)),
        )
    } else {
        val palettes = listOf(
            Color(0xFF562328) to Color(0xFF331216),
            Color(0xFF214B4C) to Color(0xFF112A2B),
            Color(0xFF22375B) to Color(0xFF121E36),
            Color(0xFF2B4E37) to Color(0xFF172D1F),
            Color(0xFF742626) to Color(0xFF441313),
            Color(0xFF8A542B) to Color(0xFF522E14),
        )
        val (topC, botC) = palettes[abs(variantSeed) % palettes.size]
        Box(
            modifier = modifier
                .clip(RoundedCornerShape(topStart = 3.dp, topEnd = 5.dp, bottomStart = 3.dp, bottomEnd = 5.dp))
                .background(Brush.linearGradient(listOf(topC, botC)))
                .padding(5.dp)
                .border(1.dp, Color(0x8CE2B972), RoundedCornerShape(2.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = title,
                color = Color(0xFFF4E6CA),
                fontSize = 10.sp,
                lineHeight = 12.sp,
                fontFamily = FontFamily.Serif,
                fontWeight = FontWeight.Bold,
                textAlign = TextAlign.Center,
                maxLines = 4,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(4.dp),
            )
        }
    }
}

@Composable
private fun EmptyLibraryState(
    onPickBookFile: () -> Unit,
    onOpenDrive: () -> Unit,
    onOpenSample: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(14.dp),
        colors = CardDefaults.cardColors(containerColor = ParchmentCard),
        border = BorderStroke(1.5.dp, GoldAccent),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Полки пока пусты",
                color = InkText,
                fontSize = 18.sp,
                fontFamily = FontFamily.Serif,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = "Добавьте книгу (.fb2 / .fb2.zip / .epub) в папку Books/MyReader, загрузите из облака или откройте образец.",
                color = MutedInk,
                fontSize = 13.sp,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = onPickBookFile,
                    colors = ButtonDefaults.buttonColors(
                        containerColor = GoldAccent,
                        contentColor = ArchivistColors.DarkLeather,
                    ),
                ) {
                    Text("Выбрать файл", fontWeight = FontWeight.Bold, fontSize = 12.sp)
                }
                OutlinedButton(
                    onClick = onOpenDrive,
                    border = BorderStroke(1.dp, Color(0xFF7A5A2B)),
                ) {
                    Text("Облако", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                }
                OutlinedButton(
                    onClick = onOpenSample,
                    border = BorderStroke(1.dp, Color(0xFF7A5A2B)),
                ) {
                    Text("Образец", color = Color(0xFF7A5A2B), fontSize = 12.sp)
                }
            }
        }
    }
}

@Composable
private fun RemoteCloudBookCard(
    remote: RemoteBookEntity,
    isDownloading: Boolean,
    onDownloadClick: () -> Unit,
) {
    val canImport = BookMatcher.isAndroidImportableBookFile(remote.name)
    val sizeLabel = if (remote.size > 0L) {
        String.format(Locale.US, "%.1f МБ", remote.size / (1024.0 * 1024.0))
    } else {
        "Облако"
    }
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        colors = CardDefaults.cardColors(containerColor = Color(0xD92B221B)),
        border = BorderStroke(1.dp, GoldAccent.copy(alpha = 0.55f)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(width = 40.dp, height = 56.dp)
                    .clip(RoundedCornerShape(6.dp))
                    .background(Color(0xFF3C424E)),
                contentAlignment = Alignment.Center,
            ) {
                Text(text = "☁", color = GoldAccent, fontSize = 18.sp)
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = remote.name,
                    color = CreamText,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                val metaParts = buildList {
                    add(sizeLabel)
                    if (remote.poPercent > 0.0) {
                        add(String.format(Locale.US, ".po: %.1f%%", remote.poPercent))
                    }
                    if (!canImport) add("только ПК")
                }
                Text(
                    text = metaParts.joinToString(" • "),
                    color = CreamText.copy(alpha = 0.72f),
                    fontSize = 11.sp,
                )
            }
            if (isDownloading) {
                CircularProgressIndicator(
                    modifier = Modifier.size(22.dp),
                    color = GoldAccent,
                    strokeWidth = 2.dp,
                )
            } else {
                OutlinedButton(
                    enabled = canImport,
                    onClick = onDownloadClick,
                    border = BorderStroke(1.dp, GoldAccent.copy(alpha = if (canImport) 0.7f else 0.25f)),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Text(
                        text = if (canImport) "Скачать" else "EPUB",
                        color = if (canImport) GoldAccent else CreamText.copy(alpha = 0.4f),
                        fontSize = 11.sp,
                    )
                }
            }
        }
    }
}

private sealed interface LibrarySavedEntry {
    val key: String
    val updatedAt: Long

    data class QuoteEntry(val item: QuoteWithTags) : LibrarySavedEntry {
        override val key: String get() = "q:${item.quote.id}"
        override val updatedAt: Long get() = item.quote.updatedAt
    }

    data class BookmarkEntry(val item: BookmarkEntity) : LibrarySavedEntry {
        override val key: String get() = "b:${item.id}"
        override val updatedAt: Long get() = if (item.updatedAt > 0L) item.updatedAt else item.createdAt
    }
}

private fun resolveBookForSavedQuote(
    bookId: Long?,
    bookFileMd5: String,
    bookFilename: String,
    booksById: Map<Long, BookEntity>,
    booksByMd5: Map<String, BookEntity>,
    booksByFilename: Map<String, BookEntity>,
): BookEntity? {
    if (bookId != null) {
        booksById[bookId]?.let { return it }
    }
    val md5 = bookFileMd5.trim().lowercase(Locale.ROOT)
    if (md5.isNotEmpty()) {
        booksByMd5[md5]?.let { return it }
    }
    val fn = bookFilename.trim()
    if (fn.isNotEmpty()) {
        val normFn = Normalizer.normalize(fn, Normalizer.Form.NFC).lowercase(Locale.ROOT)
        booksByFilename[normFn]?.let { return it }
    }
    return null
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LibraryBookmarksBottomSheet(
    quotes: List<QuoteWithTags>,
    bookmarks: List<BookmarkEntity>,
    books: List<BookEntity>,
    onOpenBookAt: (Long, ReaderJumpTarget) -> Unit,
    onDeleteQuote: (Long) -> Unit,
    onDeleteBookmark: (Long) -> Unit,
    onDismiss: () -> Unit,
) {
    var search by remember { mutableStateOf("") }
    var selectedTagNorm by remember { mutableStateOf<String?>(null) }
    var selectedFilter by remember { mutableStateOf<String?>(null) }
    val booksById = remember(books) { books.associateBy { it.id } }
    val booksByMd5 = remember(books) {
        books.filter { it.fileMd5.isNotBlank() }
            .associateBy { it.fileMd5.trim().lowercase(Locale.ROOT) }
    }
    val booksByFilename = remember(books) {
        books.filter { it.filename.isNotBlank() }
            .associateBy { Normalizer.normalize(it.filename.trim(), Normalizer.Form.NFC).lowercase(Locale.ROOT) }
    }

    val allTags = remember(quotes) {
        quotes.flatMap { it.tags }
            .distinctBy { it.normalizedName }
            .sortedBy { it.name.lowercase() }
    }

    val totalCount = quotes.size + bookmarks.size

    val filtered = remember(quotes, bookmarks, booksById, search, selectedTagNorm, selectedFilter) {
        val needle = search.trim().lowercase()
        val entries = mutableListOf<LibrarySavedEntry>()

        for (bm in bookmarks) {
            if (selectedTagNorm != null) continue
            if (selectedFilter != null && selectedFilter != "bookmark") continue
            val b = booksById[bm.bookId]
            if (needle.isNotEmpty()) {
                val hay = "${bm.excerpt} ${bm.note} ${b?.title.orEmpty()} ${b?.author.orEmpty()}".lowercase()
                if (!hay.contains(needle)) continue
            }
            entries.add(LibrarySavedEntry.BookmarkEntry(bm))
        }

        for (item in quotes) {
            val q = item.quote
            val isBmQuote = q.kind == QuoteKind.BOOKMARK
            if (selectedTagNorm != null && item.tags.none { it.normalizedName == selectedTagNorm }) continue
            if (selectedFilter == "bookmark" && !isBmQuote) continue
            if (selectedFilter != null && selectedFilter != "bookmark" && q.role != selectedFilter) continue
            if (needle.isNotEmpty()) {
                val hay = "${q.text} ${q.comment} ${q.bookTitle} ${q.bookAuthor} ${item.tags.joinToString(" ") { it.name }}".lowercase()
                if (!hay.contains(needle)) continue
            }
            entries.add(LibrarySavedEntry.QuoteEntry(item))
        }

        entries.sortedByDescending { it.updatedAt }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = Color(0xFF23160E),
        contentColor = CreamText,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "Закладки и цитаты ($totalCount)",
                color = GoldAccent,
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Serif,
            )

            OutlinedTextField(
                value = search,
                onValueChange = { search = it },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                placeholder = { Text("Поиск по тексту, книге, тегу...", color = CreamText.copy(alpha = 0.55f), fontSize = 13.sp) },
                colors = OutlinedTextFieldDefaults.colors(
                    focusedTextColor = CreamText,
                    unfocusedTextColor = CreamText,
                    focusedBorderColor = GoldAccent,
                    unfocusedBorderColor = Color(0x55D7A75B),
                    cursorColor = GoldAccent,
                ),
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                FilterPillChip(
                    label = "Все",
                    selected = selectedFilter == null,
                    onClick = { selectedFilter = null },
                )
                FilterPillChip(
                    label = "🔖 Закладки",
                    selected = selectedFilter == "bookmark",
                    onClick = { selectedFilter = if (selectedFilter == "bookmark") null else "bookmark" },
                )
                listOf(
                    QuoteRole.YELLOW to "🟡 Контекст",
                    QuoteRole.GREEN to "🟢 Опора",
                    QuoteRole.RED to "🔴 Спор",
                ).forEach { (role, label) ->
                    FilterPillChip(
                        label = label,
                        selected = selectedFilter == role,
                        onClick = { selectedFilter = if (selectedFilter == role) null else role },
                    )
                }
            }

            if (allTags.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    FilterPillChip(
                        label = "Все теги",
                        selected = selectedTagNorm == null,
                        onClick = { selectedTagNorm = null },
                    )
                    allTags.forEach { tag ->
                        FilterPillChip(
                            label = "#${tag.name}",
                            selected = selectedTagNorm == tag.normalizedName,
                            onClick = { selectedTagNorm = if (selectedTagNorm == tag.normalizedName) null else tag.normalizedName },
                        )
                    }
                }
            }

            if (filtered.isEmpty()) {
                Text(
                    text = if (totalCount == 0) "Сохранённых закладок и цитат пока нет." else "По выбранному фильтру ничего не найдено.",
                    color = CreamText.copy(alpha = 0.7f),
                    fontSize = 13.sp,
                    modifier = Modifier.padding(vertical = 12.dp),
                )
            } else {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 380.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(filtered, key = { it.key }) { entry ->
                        when (entry) {
                            is LibrarySavedEntry.BookmarkEntry -> {
                                val bm = entry.item
                                val linkedBook = booksById[bm.bookId]
                                val title = linkedBook?.title?.ifBlank { linkedBook.filename } ?: "Без книги"
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(Color(0x66140C07))
                                        .border(1.dp, GoldAccent.copy(alpha = 0.65f), RoundedCornerShape(10.dp))
                                        .clickable(enabled = linkedBook != null) {
                                            if (linkedBook != null) {
                                                onOpenBookAt(
                                                    linkedBook.id,
                                                    ReaderJumpTarget(
                                                        chapterIdx = bm.chapterIdx,
                                                        charOffset = bm.charOffset,
                                                        textAnchorJson = bm.textAnchorJson,
                                                        text = bm.excerpt,
                                                        progressPercent = bm.progressPercent,
                                                    ),
                                                )
                                            }
                                        }
                                        .padding(10.dp),
                                    verticalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            text = "🔖 $title • гл. ${bm.chapterIdx + 1} (${String.format(Locale.US, "%.0f%%", bm.progressPercent)})",
                                            color = GoldAccent,
                                            fontSize = 11.5.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f),
                                        )
                                        Text(
                                            text = "✕",
                                            color = CreamText.copy(alpha = 0.6f),
                                            fontSize = 13.sp,
                                            modifier = Modifier
                                                .clickable { onDeleteBookmark(bm.id) }
                                                .padding(horizontal = 6.dp, vertical = 2.dp),
                                        )
                                    }
                                    if (bm.excerpt.isNotBlank()) {
                                        Text(
                                            text = bm.excerpt,
                                            color = CreamText,
                                            fontSize = 13.sp,
                                            maxLines = 3,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (bm.note.isNotBlank()) {
                                        Text(
                                            text = bm.note,
                                            color = CreamText.copy(alpha = 0.78f),
                                            fontSize = 11.5.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (linkedBook?.author?.isNotBlank() == true) {
                                        Text(
                                            text = linkedBook.author,
                                            color = CreamText.copy(alpha = 0.65f),
                                            fontSize = 11.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }

                            is LibrarySavedEntry.QuoteEntry -> {
                                val item = entry.item
                                val q = item.quote
                                val linkedBook = resolveBookForSavedQuote(
                                    bookId = q.bookId,
                                    bookFileMd5 = q.bookFileMd5,
                                    bookFilename = q.bookFilename,
                                    booksById = booksById,
                                    booksByMd5 = booksByMd5,
                                    booksByFilename = booksByFilename,
                                )
                                val roleBadge = when (q.role) {
                                    QuoteRole.YELLOW -> "🟡"
                                    QuoteRole.GREEN -> "🟢"
                                    QuoteRole.RED -> "🔴"
                                    else -> if (q.kind == QuoteKind.TAG_ANCHOR) "🏷" else "🔖"
                                }
                                val roleColor = when (q.role) {
                                    QuoteRole.YELLOW -> Color(0xFFE6C24B)
                                    QuoteRole.GREEN -> Color(0xFF5FB878)
                                    QuoteRole.RED -> Color(0xFFE06B5E)
                                    else -> GoldAccent
                                }
                                val headerTitle = q.bookTitle.ifBlank { linkedBook?.title ?: "Нет на устройстве" }
                                val headerSuffix = if (linkedBook == null && q.bookTitle.isNotBlank()) " • нет локально" else ""
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(Color(0x66140C07))
                                        .border(1.dp, roleColor.copy(alpha = 0.55f), RoundedCornerShape(10.dp))
                                        .clickable(enabled = linkedBook != null) {
                                            if (linkedBook != null) {
                                                onOpenBookAt(
                                                    linkedBook.id,
                                                    ReaderJumpTarget(
                                                        chapterIdx = q.chapterIdx,
                                                        charOffset = q.charOffset,
                                                        textAnchorJson = q.textAnchorJson,
                                                        text = q.text,
                                                        progressPercent = q.progressPercent,
                                                    ),
                                                )
                                            }
                                        }
                                        .padding(10.dp),
                                    verticalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            text = "$roleBadge $headerTitle$headerSuffix",
                                            color = GoldAccent,
                                            fontSize = 11.5.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f),
                                        )
                                        Text(
                                            text = "✕",
                                            color = CreamText.copy(alpha = 0.6f),
                                            fontSize = 13.sp,
                                            modifier = Modifier
                                                .clickable { onDeleteQuote(q.id) }
                                                .padding(horizontal = 6.dp, vertical = 2.dp),
                                        )
                                    }
                                    Text(
                                        text = q.text,
                                        color = CreamText,
                                        fontSize = 13.sp,
                                        maxLines = 4,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    if (q.comment.isNotBlank()) {
                                        Text(
                                            text = q.comment,
                                            color = CreamText.copy(alpha = 0.78f),
                                            fontSize = 11.5.sp,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (item.tags.isNotEmpty() || q.bookAuthor.isNotBlank()) {
                                        val tagsStr = item.tags.joinToString(" ") { "#${it.name}" }
                                        Text(
                                            text = listOf(q.bookAuthor, tagsStr).filter { it.isNotBlank() }.joinToString(" • "),
                                            color = CreamText.copy(alpha = 0.65f),
                                            fontSize = 11.sp,
                                            maxLines = 1,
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
