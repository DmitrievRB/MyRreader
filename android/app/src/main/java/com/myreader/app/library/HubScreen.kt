package com.myreader.app.library

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.R
import com.myreader.app.opds.DefaultOpdsCatalogs
import com.myreader.app.opds.OpdsCatalogConfig
import com.myreader.app.sync.DriveSyncSheet
import com.myreader.app.ui.ArchivistColors
import com.myreader.app.ui.ArchivistGoldBorderBox
import com.myreader.app.ui.BookWithBookmarkIcon
import com.myreader.app.ui.CopperRivet
import com.myreader.app.ui.FlourishSIcon
import com.myreader.app.ui.GoldDriveIcon
import com.myreader.app.ui.LeatherBackground
import com.myreader.app.ui.LeatherClasp
import com.myreader.app.ui.OpenBookIcon
import com.myreader.app.ui.QuillIcon
import kotlinx.coroutines.launch

@Composable
fun HubScreen(
    app: MyReaderApplication,
    usingSharedBooks: Boolean,
    onRequestBooksAccess: () -> Unit,
    onOpenLocalLibrary: () -> Unit,
    onOpenOpdsCatalog: (OpdsCatalogConfig) -> Unit,
    onPickBookFile: () -> Unit,
    onShowSyncShowcase: () -> Unit,
    importError: String?,
) {
    val scope = rememberCoroutineScope()
    val bookCount by app.container.repository.observeBookCount().collectAsState(initial = 0)
    val pendingQueue by app.container.repository.observePendingSyncQueue().collectAsState(initial = emptyList())
    val driveStatus by app.container.syncCoordinator.driveStatus.collectAsState()

    var catalogs by remember { mutableStateOf(DefaultOpdsCatalogs.presets) }
    var driveSheetOpen by remember { mutableStateOf(false) }
    var addCatalogOpen by remember { mutableStateOf(false) }
    var scanNotice by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(Unit) {
        catalogs = app.container.opdsClient.getCatalogs()
    }

    LeatherBackground(modifier = Modifier.fillMaxSize()) {
        // Outer double gold border + 4 copper rivets
        Box(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .navigationBarsPadding()
                .padding(8.dp)
                .drawBehind {
                    val r = 14.dp.toPx()
                    drawRoundRect(
                        color = ArchivistColors.GoldBorder,
                        cornerRadius = CornerRadius(r, r),
                        style = Stroke(width = 1.2.dp.toPx()),
                    )
                    val inset = 4.dp.toPx()
                    drawRoundRect(
                        color = ArchivistColors.GoldBorderMuted.copy(alpha = 0.75f),
                        topLeft = Offset(inset, inset),
                        size = Size(size.width - inset * 2, size.height - inset * 2),
                        cornerRadius = CornerRadius(11.dp.toPx()),
                        style = Stroke(width = 0.9.dp.toPx()),
                    )
                },
        ) {
            CopperRivet(size = 10.dp, modifier = Modifier.align(Alignment.TopStart).padding(6.dp))
            CopperRivet(size = 10.dp, modifier = Modifier.align(Alignment.TopEnd).padding(6.dp))
            CopperRivet(size = 10.dp, modifier = Modifier.align(Alignment.BottomStart).padding(6.dp))
            CopperRivet(size = 10.dp, modifier = Modifier.align(Alignment.BottomEnd).padding(6.dp))

            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(horizontal = 14.dp, vertical = 14.dp),
            ) {
                // Header directly on leather
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 4.dp, vertical = 2.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Image(
                            painter = painterResource(id = R.drawable.ic_brand_emblem),
                            contentDescription = null,
                            modifier = Modifier.size(38.dp),
                            contentScale = ContentScale.Fit,
                        )
                        Text(
                            text = stringResource(R.string.app_name),
                            color = ArchivistColors.Gold,
                            fontSize = 27.sp,
                            fontWeight = FontWeight.Bold,
                            fontFamily = FontFamily.Serif,
                        )
                    }
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(
                            modifier = Modifier
                                .clickable { driveSheetOpen = true }
                                .padding(4.dp),
                        ) {
                            GoldDriveIcon(modifier = Modifier.size(26.dp))
                            val dotColor = when {
                                driveStatus.needsReconnect || pendingQueue.isNotEmpty() -> ArchivistColors.StatusAmber
                                driveStatus.connected -> ArchivistColors.StatusGreen
                                else -> ArchivistColors.MutedCream.copy(alpha = 0.55f)
                            }
                            Box(
                                modifier = Modifier
                                    .size(9.dp)
                                    .align(Alignment.BottomEnd)
                                    .clip(CircleShape)
                                    .background(dotColor)
                                    .border(1.dp, ArchivistColors.DarkLeather, CircleShape),
                            )
                        }
                        TextButton(
                            onClick = {
                                if (!driveStatus.connected) {
                                    driveSheetOpen = true
                                } else {
                                    onShowSyncShowcase()
                                    scope.launch {
                                        app.container.syncCoordinator.syncNow()
                                    }
                                }
                            },
                            contentPadding = PaddingValues(horizontal = 6.dp, vertical = 2.dp),
                        ) {
                            Text(
                                text = "↻",
                                color = ArchivistColors.Gold,
                                fontSize = 22.sp,
                                fontWeight = FontWeight.Bold,
                            )
                        }
                    }
                }

                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(ArchivistColors.GoldBorder.copy(alpha = 0.55f)),
                )

                Spacer(Modifier.height(12.dp))

                // "Мои библиотеки" leather plaque header (Reading Corner style)
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .border(1.5.dp, Color(0xFF24130A), RoundedCornerShape(10.dp)),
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
                                    listOf(Color(0x22FFE0B4), Color(0x881C0F08))
                                )
                            )
                            .drawBehind {
                                val inset = 4.dp.toPx()
                                drawRoundRect(
                                    color = Color(0x94D4A86C),
                                    topLeft = Offset(inset, inset),
                                    size = Size(size.width - inset * 2, size.height - inset * 2),
                                    cornerRadius = CornerRadius(7.dp.toPx()),
                                    style = Stroke(
                                        width = 1.4.dp.toPx(),
                                        pathEffect = PathEffect.dashPathEffect(floatArrayOf(6f, 5f)),
                                    ),
                                )
                            },
                    )
                    CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.TopStart).padding(7.dp))
                    CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.TopEnd).padding(7.dp))
                    CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.BottomStart).padding(7.dp))
                    CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.BottomEnd).padding(7.dp))

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 18.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        QuillIcon(modifier = Modifier.size(22.dp))
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = "Мои библиотеки",
                                color = Color(0xFFECC47B),
                                fontSize = 18.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Serif,
                            )
                            FlourishSIcon()
                        }
                        Text(
                            text = "≡",
                            color = ArchivistColors.Gold,
                            fontSize = 20.sp,
                            fontWeight = FontWeight.Bold,
                            modifier = Modifier.clickable {
                                scope.launch {
                                    val found = app.container.bookImporter.scanBooksDirectory()
                                    scanNotice = if (found > 0) {
                                        "Найдено новых книг в Books/MyReader: $found"
                                    } else {
                                        "Папка ${app.container.storage.displayRootPath} проверена"
                                    }
                                }
                            },
                        )
                    }
                }

                if (!usingSharedBooks) {
                    Spacer(Modifier.height(8.dp))
                    ArchivistGoldBorderBox(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(onClick = onRequestBooksAccess),
                        showCornerRivets = false,
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                text = "Разрешите доступ к общей папке Books/, чтобы книги сохранялись при переустановке",
                                color = ArchivistColors.Cream,
                                fontSize = 11.sp,
                                modifier = Modifier.weight(1f),
                            )
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = "Разрешить ›",
                                color = ArchivistColors.Gold,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Bold,
                            )
                        }
                    }
                }

                importError?.let { err ->
                    Spacer(Modifier.height(6.dp))
                    Text(text = err, color = Color(0xFFFF8A80), fontSize = 12.sp)
                }
                scanNotice?.let { note ->
                    Spacer(Modifier.height(6.dp))
                    Text(text = note, color = Color(0xFF86EFAC), fontSize = 12.sp)
                }

                Spacer(Modifier.height(12.dp))

                Column(
                    modifier = Modifier
                        .weight(1f)
                        .verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    // Local Library card with leather clasp
                    Box(modifier = Modifier.fillMaxWidth()) {
                        ArchivistGoldBorderBox(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(top = 6.dp)
                                .clickable(onClick = onOpenLocalLibrary),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(start = 14.dp, end = 14.dp, top = 18.dp, bottom = 14.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    BookWithBookmarkIcon(modifier = Modifier.size(38.dp))
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = "Локальная библиотека",
                                            color = Color(0xFFECC47B),
                                            fontSize = 19.sp,
                                            fontWeight = FontWeight.Bold,
                                            fontFamily = FontFamily.Serif,
                                        )
                                        Text(
                                            text = "${app.container.storage.displayRootPath} • $bookCount кн.",
                                            color = ArchivistColors.Cream,
                                            fontSize = 12.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }

                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Button(
                                        onClick = {
                                            if (bookCount == 0) onPickBookFile() else onOpenLocalLibrary()
                                        },
                                        modifier = Modifier.weight(1f),
                                        colors = ButtonDefaults.buttonColors(
                                            containerColor = ArchivistColors.Gold,
                                            contentColor = ArchivistColors.DarkLeather,
                                        ),
                                        shape = RoundedCornerShape(8.dp),
                                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 9.dp),
                                    ) {
                                        Text(
                                            text = if (bookCount == 0) "Импорт / Путь" else "Открыть полки",
                                            fontSize = 12.sp,
                                            fontWeight = FontWeight.Bold,
                                            maxLines = 1,
                                        )
                                    }
                                    OutlinedButton(
                                        onClick = {
                                            if (!driveStatus.connected) {
                                                driveSheetOpen = true
                                            } else {
                                                onShowSyncShowcase()
                                                scope.launch { app.container.syncCoordinator.syncNow() }
                                            }
                                        },
                                        modifier = Modifier.weight(1f),
                                        border = BorderStroke(1.dp, ArchivistColors.GoldBorder),
                                        shape = RoundedCornerShape(8.dp),
                                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 9.dp),
                                    ) {
                                        Text(
                                            text = "Синхронизация",
                                            color = ArchivistColors.Cream,
                                            fontSize = 11.5.sp,
                                            fontWeight = FontWeight.Medium,
                                            maxLines = 1,
                                        )
                                    }
                                }
                            }
                        }

                        LeatherClasp(
                            modifier = Modifier
                                .align(Alignment.TopCenter)
                                .offset(y = 0.dp),
                        )
                    }

                    Text(
                        text = "ПОДКЛЮЧЁННЫЕ БИБЛИОТЕКИ (OPDS)",
                        color = ArchivistColors.Gold,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                        letterSpacing = 0.8.sp,
                        modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp),
                    )

                    catalogs.forEach { cat ->
                        ArchivistGoldBorderBox(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable { onOpenOpdsCatalog(cat) },
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 14.dp, vertical = 14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                OpenBookIcon(modifier = Modifier.size(30.dp))
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = cat.name,
                                        color = Color(0xFFECC47B),
                                        fontSize = 18.sp,
                                        fontWeight = FontWeight.Bold,
                                        fontFamily = FontFamily.Serif,
                                    )
                                    Text(
                                        text = "OPDS-каталог • Подключено",
                                        color = ArchivistColors.MutedCream,
                                        fontSize = 12.sp,
                                    )
                                }
                                Text(
                                    text = "›",
                                    color = ArchivistColors.Gold,
                                    fontSize = 22.sp,
                                    fontWeight = FontWeight.Light,
                                )
                            }
                        }
                    }
                }

                Spacer(Modifier.height(10.dp))

                Button(
                    onClick = { addCatalogOpen = true },
                    modifier = Modifier.fillMaxWidth(),
                    colors = ButtonDefaults.buttonColors(
                        containerColor = ArchivistColors.Gold,
                        contentColor = ArchivistColors.DarkLeather,
                    ),
                    shape = RoundedCornerShape(10.dp),
                    contentPadding = PaddingValues(vertical = 12.dp),
                ) {
                    Text(
                        text = "+ Подключить библиотеку",
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Bold,
                    )
                }
            }
        }
    }

    if (driveSheetOpen) {
        DriveSyncSheet(
            app = app,
            onDismiss = { driveSheetOpen = false },
        )
    }

    if (addCatalogOpen) {
        AddOpdsCatalogDialog(
            onDismiss = { addCatalogOpen = false },
            onAdd = { name, url, user, pass ->
                addCatalogOpen = false
                scope.launch {
                    catalogs = app.container.opdsClient.addCatalog(name, url, user, pass)
                }
            },
        )
    }
}

@Composable
private fun AddOpdsCatalogDialog(
    onDismiss: () -> Unit,
    onAdd: (name: String, url: String, username: String, password: String) -> Unit,
) {
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    var username by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = ArchivistColors.ParchmentBg,
        title = {
            Text(
                text = "Подключить OPDS-библиотеку",
                color = ArchivistColors.InkText,
                fontFamily = FontFamily.Serif,
                fontWeight = FontWeight.Bold,
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text("Название") },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    label = { Text("URL OPDS (https://...)") },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it },
                    label = { Text("Логин (необязательно)") },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = password,
                    onValueChange = { password = it },
                    label = { Text("Пароль (необязательно)") },
                    singleLine = true,
                )
            }
        },
        confirmButton = {
            TextButton(
                enabled = url.isNotBlank(),
                onClick = { onAdd(name, url, username, password) },
            ) {
                Text("Добавить", color = Color(0xFF7A5A2B), fontWeight = FontWeight.Bold)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("Отмена", color = Color(0xFF6B5D4D))
            }
        },
    )
}
