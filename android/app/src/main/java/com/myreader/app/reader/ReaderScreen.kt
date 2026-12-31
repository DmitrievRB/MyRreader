package com.myreader.app.reader

import android.annotation.SuppressLint
import android.app.Activity
import android.net.Uri
import android.os.Build
import android.view.HapticFeedbackConstants
import android.view.ViewGroup
import android.view.WindowManager
import android.webkit.WebSettings
import android.webkit.WebView
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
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
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.AnnotatedString
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import com.myreader.app.MyReaderApplication
import com.myreader.app.R
import com.myreader.app.data.model.QuoteRole
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.util.Locale

private val ChromeBg = Color(0xE61E1813)
private val GoldAccent = Color(0xFFC9A25B)
private val CreamText = Color(0xFFFBF8F1)

@SuppressLint("SetJavaScriptEnabled")
@Composable
fun ReaderScreen(
    bookId: Long,
    app: MyReaderApplication,
    volumePageEvents: SharedFlow<Int>,
    onVolumePagingEnabledChanged: (Boolean) -> Unit,
    onBack: () -> Unit,
    initialTarget: ReaderJumpTarget? = null,
) {
    val context = LocalContext.current
    val clipboardManager = LocalClipboardManager.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val view = LocalView.current
    val scope = rememberCoroutineScope()
    val ttsManager = remember(context, bookId) {
        AndroidTtsManager(context.applicationContext)
    }
    val controller = remember(bookId) {
        ReaderController(
            repository = app.container.repository,
            sessionManager = app.container.sessionManager,
            scope = scope,
            syncCoordinator = app.container.syncCoordinator,
            persistScope = app.container.appScope,
            quotesRepository = app.container.quotesRepository,
            languageRepository = app.container.languageRepository,
            storage = app.container.storage,
            ttsManager = ttsManager,
            wikiLookupClient = app.container.wikiLookupClient,
            isOnlineProvider = { isNetworkAvailable(context) },
        )
    }
    val uiState by controller.uiState.collectAsState()
    var webViewRef by remember { mutableStateOf<WebView?>(null) }
    var activePanel by remember { mutableStateOf<ReaderPanel?>(null) }

    val fontPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching {
                app.container.bookImporter.importFontFromUri(context, uri)
            }.onSuccess { imported ->
                controller.refreshCustomFonts()
                controller.updateAppearance { it.copy(fontFamily = "\"${imported.family}\", serif") }
            }
        }
    }

    val backgroundPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching {
                app.container.bookImporter.importBackgroundImageFromUri(context, uri)
            }.onSuccess { bgKey ->
                controller.updateAppearance { cur ->
                    val norm = com.myreader.app.library.LibraryCatalogHelper.normalizeHexColor(cur.backgroundColor)
                    val newBg = if (norm != null && norm.length == 7) {
                        "#00${norm.substring(1)}"
                    } else if (norm != null && norm.length == 9 && norm.substring(1, 3).equals("FF", ignoreCase = true)) {
                        "#00${norm.substring(3)}"
                    } else {
                        cur.backgroundColor
                    }
                    cur.copy(backgroundImage = bgKey, backgroundColor = newBg)
                }
            }
        }
    }

    LaunchedEffect(bookId, initialTarget) {
        controller.openBook(bookId, initialTarget)
    }

    LaunchedEffect(uiState.settings.volumeKeysPaging) {
        onVolumePagingEnabledChanged(uiState.settings.volumeKeysPaging)
    }

    // Apply brightness setting to window
    LaunchedEffect(uiState.settings.brightness) {
        val window = (context as? Activity)?.window ?: return@LaunchedEffect
        val lp = window.attributes
        lp.screenBrightness = if (uiState.settings.brightness < 0f) {
            WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
        } else {
            uiState.settings.brightness.coerceIn(0.05f, 1f)
        }
        window.attributes = lp
    }

    // Immersive fullscreen toggle (including rounded corners / display cutout)
    LaunchedEffect(
        uiState.chromeVisible,
        activePanel,
        uiState.captureSheetState,
        uiState.activeVocabSpot,
        uiState.activeWordCheckBatch,
    ) {
        val window = (context as? Activity)?.window ?: return@LaunchedEffect
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            val lp = window.attributes
            if (lp.layoutInDisplayCutoutMode != WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES) {
                lp.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
                window.attributes = lp
            }
        }
        val insetsController = WindowCompat.getInsetsController(window, view)
        insetsController.systemBarsBehavior =
            WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        if (
            uiState.chromeVisible ||
            activePanel != null ||
            uiState.captureSheetState != null ||
            uiState.activeVocabSpot != null ||
            uiState.activeWordCheckBatch != null
        ) {
            insetsController.show(WindowInsetsCompat.Type.systemBars())
        } else {
            insetsController.hide(WindowInsetsCompat.Type.systemBars())
        }
    }

    LaunchedEffect(controller) {
        controller.hapticEvents.collect {
            view.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS)
        }
    }

    // Volume key paging events
    LaunchedEffect(volumePageEvents) {
        volumePageEvents.collect { dir ->
            val wv = webViewRef ?: return@collect
            if (dir > 0) {
                wv.evaluateJavascript("if (window.MyReaderHost) window.MyReaderHost.nextPage();", null)
            } else if (dir < 0) {
                wv.evaluateJavascript("if (window.MyReaderHost) window.MyReaderHost.prevPage();", null)
            }
        }
    }

    DisposableEffect(lifecycleOwner, bookId) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_PAUSE -> {
                    ttsManager.stop()
                    webViewRef?.evaluateJavascript(
                        "if (window.MyReaderHost) { window.MyReaderHost.flushVocabExposures(); window.MyReaderHost.pause(); }",
                        null,
                    )
                    webViewRef?.onPause()
                    controller.flushProgress(recordHistory = false, syncOnClose = false)
                }
                Lifecycle.Event.ON_STOP -> {
                    controller.flushProgress(recordHistory = true, syncOnClose = true)
                }
                Lifecycle.Event.ON_RESUME -> {
                    controller.resetCloseSyncFlag()
                    webViewRef?.onResume()
                    webViewRef?.evaluateJavascript("if (window.MyReaderHost) window.MyReaderHost.resume();", null)
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    DisposableEffect(bookId) {
        val window = (context as? Activity)?.window
        window?.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        view.keepScreenOn = true
        onDispose {
            ttsManager.shutdown()
            controller.flushProgress(recordHistory = true, syncOnClose = true)
            if (app.container.sessionManager.activeBookId == bookId) {
                app.container.sessionManager.activeBookId = null
            }
            view.keepScreenOn = false
            if (window != null) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                val lp = window.attributes
                lp.screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
                window.attributes = lp
                WindowCompat.getInsetsController(window, view)
                    .show(WindowInsetsCompat.Type.systemBars())
            }
            webViewRef?.evaluateJavascript(
                "if (window.MyReaderHost) { window.MyReaderHost.flushVocabExposures(); window.MyReaderHost.destroy(); }",
                null,
            )
            webViewRef?.destroy()
            webViewRef = null
        }
    }

    BackHandler {
        when {
            uiState.activeWordCheckBatch != null -> controller.dismissWordCheck()
            uiState.activeVocabSpot != null -> controller.dismissVocabSpot()
            uiState.wordMeaningState != null -> controller.dismissWordMeaning()
            uiState.captureSheetState != null -> controller.closeCaptureSheet(clearSelection = true)
            uiState.activeSelection != null -> controller.clearActiveSelection()
            activePanel != null -> activePanel = null
            else -> {
                controller.flushProgress(recordHistory = true, syncOnClose = true)
                onBack()
            }
        }
    }

    LaunchedEffect(uiState.pendingRenderRequest, webViewRef) {
        val req = uiState.pendingRenderRequest ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        val fontsArg = JSONObject.quote(req.customFontsJson)
        val chArg = JSONObject.quote(req.chapterJson)
        val setArg = JSONObject.quote(req.settingsJson)
        val resArg = JSONObject.quote(req.restoreJson)
        val annArg = JSONObject.quote(req.annotationsJson)
        val langArg = JSONObject.quote(req.languageJson)
        wv.evaluateJavascript(
            """
            (function() {
                if (!window.MyReaderHost) return;
                window.MyReaderHost.setCustomFonts($fontsArg);
                window.MyReaderHost.loadChapter($chArg, $setArg, $resArg, $annArg, $langArg);
            })();
            """.trimIndent(),
            null,
        )
        controller.markRenderDispatched(req.requestId)
    }

    LaunchedEffect(uiState.pendingLanguageConfigVersion, webViewRef) {
        val langCfgJson = uiState.pendingLanguageConfigJson ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        val cfgArg = JSONObject.quote(langCfgJson)
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.setLanguageConfig($cfgArg);",
            null,
        )
        controller.markLanguageConfigDispatched()
    }

    LaunchedEffect(uiState.pendingFlushVocabVersion, webViewRef) {
        if (uiState.pendingFlushVocabVersion == 0L) return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.flushVocabExposures();",
            null,
        )
    }

    LaunchedEffect(uiState.pendingAnnotationsVersion, webViewRef) {
        val annJson = uiState.pendingAnnotationsJson ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        val annArg = JSONObject.quote(annJson)
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.setBookAnnotations($annArg);",
            null,
        )
        controller.markAnnotationsDispatched()
    }

    LaunchedEffect(uiState.pendingJumpTargetVersion, webViewRef) {
        val targetJson = uiState.pendingJumpTargetJson ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        val targetArg = JSONObject.quote(targetJson)
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.jumpToTarget($targetArg);",
            null,
        )
        controller.markJumpTargetDispatched()
    }

    LaunchedEffect(uiState.pendingFlashVersion, webViewRef) {
        val range = uiState.pendingFlashRange ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.flashRange(${range.first}, ${range.second});",
            null,
        )
        controller.markFlashDispatched()
    }

    LaunchedEffect(uiState.pendingClearSelectionVersion, webViewRef) {
        if (uiState.pendingClearSelectionVersion == 0L) return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.clearSelection();",
            null,
        )
    }

    LaunchedEffect(uiState.pendingFontsJson, webViewRef) {
        val fontsJson = uiState.pendingFontsJson ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        val fontsArg = JSONObject.quote(fontsJson)
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.setCustomFonts($fontsArg);",
            null,
        )
        controller.markFontsDispatched()
    }

    LaunchedEffect(uiState.pendingSettingsVersion, webViewRef) {
        val settingsJson = uiState.pendingSettingsJson ?: return@LaunchedEffect
        val wv = webViewRef ?: return@LaunchedEffect
        val setArg = JSONObject.quote(settingsJson)
        wv.evaluateJavascript(
            "if (window.MyReaderHost) window.MyReaderHost.applySettings($setArg);",
            null,
        )
        controller.markSettingsDispatched()
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xFF1E1813)),
    ) {
        AndroidView(
            modifier = Modifier.fillMaxSize(),
            factory = { ctx ->
                WebView(ctx).apply {
                    layoutParams = ViewGroup.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT,
                        ViewGroup.LayoutParams.MATCH_PARENT,
                    )
                    settings.javaScriptEnabled = true
                    settings.domStorageEnabled = true
                    settings.cacheMode = WebSettings.LOAD_NO_CACHE
                    settings.allowFileAccess = false
                    settings.allowContentAccess = false
                    overScrollMode = android.view.View.OVER_SCROLL_NEVER
                    isVerticalScrollBarEnabled = false
                    isHorizontalScrollBarEnabled = false
                    setOnLongClickListener { true }
                    setBackgroundColor(android.graphics.Color.parseColor("#1E1813"))
                    addJavascriptInterface(ReaderJsBridge(controller), "AndroidBridge")
                    webViewClient = ReaderAssetLoader.createWebViewClient(
                        context = context,
                        storage = app.container.storage,
                    )
                    loadUrl(ReaderAssetLoader.READER_INDEX_URL)
                    webViewRef = this
                }
            },
        )

        if (uiState.isLoading) {
            CircularProgressIndicator(
                modifier = Modifier.align(Alignment.Center),
                color = GoldAccent,
            )
        }

        uiState.errorMessage?.let { err ->
            Surface(
                modifier = Modifier
                    .align(Alignment.Center)
                    .padding(24.dp),
                color = ChromeBg,
            ) {
                Column(
                    modifier = Modifier.padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(text = err, color = CreamText, fontSize = 15.sp)
                    TextButton(onClick = onBack) {
                        Text(text = "Назад", color = GoldAccent)
                    }
                }
            }
        }

        // Top overlay (real leather texture + gold bottom border)
        AnimatedVisibility(
            visible = uiState.chromeVisible,
            enter = fadeIn(),
            exit = fadeOut(),
            modifier = Modifier.align(Alignment.TopCenter),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Color(0xF024140B)),
            ) {
                Image(
                    painter = painterResource(R.drawable.bg_leather_texture),
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.matchParentSize(),
                    alpha = 0.72f,
                )
                Column(modifier = Modifier.fillMaxWidth()) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .statusBarsPadding()
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        TextButton(
                            onClick = {
                                controller.flushProgress(recordHistory = true, syncOnClose = true)
                                onBack()
                            },
                            contentPadding = PaddingValues(horizontal = 6.dp, vertical = 2.dp),
                        ) {
                            Text(text = "←", color = GoldAccent, fontSize = 20.sp, fontWeight = FontWeight.Bold)
                        }

                        Column(
                            modifier = Modifier
                                .weight(1f)
                                .padding(horizontal = 6.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                        ) {
                            Text(
                                text = uiState.book?.title.orEmpty(),
                                color = GoldAccent,
                                fontSize = 15.sp,
                                fontWeight = FontWeight.SemiBold,
                                fontFamily = FontFamily.Serif,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            if (uiState.chapterTitle.isNotEmpty()) {
                                Text(
                                    text = uiState.chapterTitle,
                                    color = CreamText.copy(alpha = 0.78f),
                                    fontSize = 11.sp,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }

                        Text(
                            text = String.format(Locale.US, "%.0f%%", uiState.progressPercent),
                            color = GoldAccent,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.padding(end = 6.dp),
                        )
                    }
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.5.dp)
                            .background(GoldAccent),
                    )
                }
            }
        }

        // Bottom overlay (real leather texture + gold top border + 5 labeled buttons)
        AnimatedVisibility(
            visible = uiState.chromeVisible,
            enter = fadeIn(),
            exit = fadeOut(),
            modifier = Modifier.align(Alignment.BottomCenter),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Color(0xF024140B)),
            ) {
                Image(
                    painter = painterResource(R.drawable.bg_leather_texture),
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.matchParentSize(),
                    alpha = 0.72f,
                )
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .navigationBarsPadding(),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.5.dp)
                            .background(GoldAccent),
                    )
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.End,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                                TextButton(
                                    onClick = {
                                        controller.updateAppearance { s ->
                                            s.copy(fontSize = (s.fontSize - 1).coerceAtLeast(12))
                                        }
                                    },
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                                ) {
                                    Text(text = "A-", color = GoldAccent, fontWeight = FontWeight.Bold, fontSize = 12.sp)
                                }
                                TextButton(
                                    onClick = {
                                        controller.updateAppearance { s ->
                                            s.copy(fontSize = (s.fontSize + 1).coerceAtMost(32))
                                        }
                                    },
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                                ) {
                                    Text(text = "A+", color = GoldAccent, fontWeight = FontWeight.Bold, fontSize = 12.sp)
                                }
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            val toolbarItems = listOf(
                                Triple("☰", ReaderPanel.TOC.label) { activePanel = ReaderPanel.TOC },
                                Triple("🔍", ReaderPanel.SEARCH.label) { activePanel = ReaderPanel.SEARCH },
                                Triple("🔖", "Закладка") { controller.addCurrentBookmark() },
                                Triple("❝", "Цитаты") { activePanel = ReaderPanel.QUOTES },
                                Triple("Aa", ReaderPanel.APPEARANCE.label) { activePanel = ReaderPanel.APPEARANCE },
                            )
                            toolbarItems.forEach { (iconGlyph, label, action) ->
                                Column(
                                    modifier = Modifier
                                        .weight(1f)
                                        .clickable(onClick = action)
                                        .padding(vertical = 4.dp),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = iconGlyph,
                                        color = GoldAccent,
                                        fontSize = 15.sp,
                                        fontWeight = FontWeight.Bold,
                                        fontFamily = if (iconGlyph == "Aa") FontFamily.Serif else FontFamily.Default,
                                    )
                                    Text(
                                        text = label,
                                        color = GoldAccent,
                                        fontSize = 10.sp,
                                        maxLines = 1,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

        // Floating non-blocking action bar for active touch selection (keeps Canvas handles draggable)
        val activeSel = uiState.activeSelection
        if (activeSel != null && uiState.captureSheetState == null && uiState.wordMeaningState == null && activePanel == null) {
            val selCenter = (activeSel.topRatio + activeSel.bottomRatio) * 0.5f
            val placeAtTop = selCenter > 0.50f
            Box(
                modifier = Modifier
                    .align(if (placeAtTop) Alignment.TopCenter else Alignment.BottomCenter)
                    .then(if (placeAtTop) Modifier.statusBarsPadding() else Modifier.navigationBarsPadding()),
            ) {
                SelectionActionBar(
                    selection = activeSel,
                    onPickRole = { role -> controller.openCaptureMode(CaptureMode.QUOTE, role) },
                    onPickTagAnchor = { controller.openCaptureMode(CaptureMode.TAG_ANCHOR, QuoteRole.YELLOW) },
                    onLookupMeaning = { controller.lookupSelectionMeaning(activeSel.text) },
                    onCopyText = { text ->
                        clipboardManager.setText(AnnotatedString(text))
                        controller.clearActiveSelection()
                        controller.showStatusNotice("Текст скопирован")
                    },
                    onDismiss = { controller.clearActiveSelection() },
                )
            }
        }

        activePanel?.let { panel ->
            ReaderPanelSheet(
                panel = panel,
                uiState = uiState,
                controller = controller,
                onPickFontFile = { fontPickerLauncher.launch(arrayOf("*/*")) },
                onPickBackgroundImage = { backgroundPickerLauncher.launch(arrayOf("image/*")) },
                onDismiss = { activePanel = null },
            )
        }

        uiState.captureSheetState?.let { captureState ->
            QuoteCaptureSheet(
                state = captureState,
                allTags = uiState.allTags,
                tagQuoteCounts = uiState.tagQuoteCounts,
                onSubmitQuote = { role, tags, comment ->
                    controller.submitNewQuote(role = role, tags = tags, comment = comment)
                },
                onUpdateQuote = { quoteId, role, tags, comment, status ->
                    controller.updateExistingQuote(
                        quoteId = quoteId,
                        role = role,
                        tags = tags,
                        comment = comment,
                        status = status,
                    )
                },
                onDeleteQuote = { quoteId ->
                    controller.deleteExistingQuote(quoteId)
                },
                onSubmitTagAnchor = { name, excerpt ->
                    controller.submitNewTagAnchor(name = name, excerpt = excerpt)
                },
                onCopyText = { text ->
                    clipboardManager.setText(AnnotatedString(text))
                    controller.showStatusNotice("Текст скопирован")
                },
                onOpenQuotesPanel = {
                    activePanel = ReaderPanel.QUOTES
                },
                onDismiss = { clearSel ->
                    controller.closeCaptureSheet(clearSelection = clearSel)
                },
            )
        }

        uiState.statusNotice?.let { notice ->
            Surface(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .statusBarsPadding()
                    .padding(top = 12.dp, start = 20.dp, end = 20.dp),
                shape = RoundedCornerShape(20.dp),
                color = ChromeBg,
                border = BorderStroke(1.dp, GoldAccent),
                shadowElevation = 6.dp,
            ) {
                Text(
                    text = notice,
                    color = CreamText,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                )
            }
        }

        uiState.activeVocabSpot?.let { spot ->
            VocabSpotBottomSheet(
                spot = spot,
                profile = uiState.languageSettings.profile,
                bookBackgroundColor = uiState.settings.backgroundColor,
                bookTextColor = uiState.settings.textColor,
                bookBackgroundImage = uiState.settings.backgroundImage,
                ttsAvailable = uiState.ttsAvailable,
                ttsStatusMessage = uiState.ttsStatusMessage,
                onSpeak = { text -> controller.speakEnglish(text) },
                onDismiss = { controller.dismissVocabSpot() },
            )
        }

        uiState.wordMeaningState?.let { meaningState ->
            WordMeaningBottomSheet(
                state = meaningState,
                bookBackgroundColor = uiState.settings.backgroundColor,
                bookTextColor = uiState.settings.textColor,
                bookBackgroundImage = uiState.settings.backgroundImage,
                onCopyText = { text ->
                    clipboardManager.setText(AnnotatedString(text))
                    controller.showStatusNotice("Значение скопировано")
                },
                onOpenUrl = { url ->
                    openExternalWikipediaUrl(context, url) { errMsg ->
                        controller.showStatusNotice(errMsg)
                    }
                },
                onRetry = { controller.retryWordMeaning() },
                onDismiss = { controller.dismissWordMeaning() },
            )
        }

        uiState.activeWordCheckBatch?.let { batch ->
            WordCheckDialog(
                batch = batch,
                profile = uiState.languageSettings.profile,
                bookBackgroundColor = uiState.settings.backgroundColor,
                bookTextColor = uiState.settings.textColor,
                bookBackgroundImage = uiState.settings.backgroundImage,
                ttsAvailable = uiState.ttsAvailable,
                ttsStatusMessage = uiState.ttsStatusMessage,
                onSpeak = { text, rate -> controller.speakEnglish(text, rate) },
                onRecordOutcome = { item, eventType -> controller.recordWordCheckResult(item, eventType) },
                onSkipRemaining = { remaining -> controller.skipRemainingWordCheck(remaining) },
                onClose = { controller.dismissWordCheck() },
            )
        }

        uiState.activeFootnote?.let { note ->
            AlertDialog(
                onDismissRequest = { controller.dismissFootnote() },
                containerColor = CreamText,
                title = {
                    Text(
                        text = note.title.ifEmpty { "Примечание" },
                        color = Color(0xFF24211E),
                        fontFamily = FontFamily.Serif,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
                text = {
                    Text(
                        text = note.text,
                        color = Color(0xFF24211E),
                        fontSize = 15.sp,
                        modifier = Modifier.verticalScroll(rememberScrollState()),
                    )
                },
                confirmButton = {
                    TextButton(onClick = { controller.dismissFootnote() }) {
                        Text(text = "Закрыть", color = Color(0xFF7A5A2B))
                    }
                },
            )
        }
    }
}
