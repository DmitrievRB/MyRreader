import { api } from '../api.js';
import { state, normalizeReadingMode, normalizeLanguageSettings } from '../state.js';
import { renderAppearancePanel } from './appearancePanel.js';
import {
    buildTextQuoteSelector,
    buildSelectionTextQuoteSelector,
    extractExcerptAroundOffset,
    extractSentenceContext,
    resolveQuoteRangeInChapter,
    resolveRestoreCharOffset,
} from '../textAnchor.js';
import { createQuotePopover } from './quotePopover.js';
import { createVocabPopover } from './vocabPopover.js';
import { createWordMeaningCard } from './wordMeaningCard.js';
import { PaginatorEngine } from '../reader/PaginatorEngine.js';
import { VocabExposureTracker } from '../reader/vocabExposureTracker.js';
import { WordCheckWindowTracker, WORD_CHECK_MIN_ITEMS } from '../reader/wordCheckLogic.js';
import { SpreadRenderer } from '../reader/SpreadRenderer.js';
import { DeskRenderer } from '../reader/DeskRenderer.js';
import { RibbonRenderer } from '../reader/RibbonRenderer.js';
import { resolveReaderTheme } from '../reader/theme.js';
import { resolveRemotePositionUpdate } from './readerPositionSync.js';

let saveTimer = null;
let activeContext = null;

export async function cleanupReader() {
    clearTimeout(saveTimer);
    if (activeContext) {
        const pos = getCurrentPosition(activeContext);
        if (pos && state.currentBook) {
            try {
                await api.saveProgress(
                    state.currentBook.book.id,
                    pos.chapterIdx,
                    pos.charOffset,
                    pos.progressPercent,
                    pos.textAnchor
                );
            } catch (_) {
                // ignore on exit
            }
        }
        activeContext.destroy();
    }
    activeContext = null;
}

function createRenderer(mode) {
    if (mode === 'desk') return new DeskRenderer();
    if (mode === 'ribbon') return new RibbonRenderer();
    return new SpreadRenderer();
}

function getCurrentPosition(ctx) {
    if (!ctx || !ctx.currentChapter || !ctx.paginator || !ctx.renderer) {
        return null;
    }
    const pageIdx = ctx.renderer.getCurrentPageIndex();
    const page = ctx.paginator.getPage(pageIdx);
    const totalPages = ctx.paginator.getPageCount();
    const cleanIdx = ctx.paginator.getCleanTextIndex();
    const charOffset = page ? page.startChar : 0;
    const textAnchor = buildTextQuoteSelector(cleanIdx.cleanCodePoints, charOffset);

    const chapterCount = (ctx.manifest.chapters && ctx.manifest.chapters.length) || 1;
    const atLastPageOfLastChapter =
        ctx.currentChapter.index >= chapterCount - 1 && pageIdx >= totalPages - 1;

    let progressPercent = 0;
    if (atLastPageOfLastChapter) {
        progressPercent = 100;
    } else if (ctx.manifest.totalChars > 0) {
        progressPercent = Math.max(
            0,
            Math.min(100, ((ctx.currentChapter.startChar + charOffset) / ctx.manifest.totalChars) * 100)
        );
    } else {
        progressPercent = Math.max(0, Math.min(100, ((pageIdx + 1) / Math.max(1, totalPages)) * 100));
    }

    return {
        chapterIdx: ctx.currentChapter.index,
        charOffset,
        textAnchor,
        progressPercent: Number(progressPercent.toFixed(2)),
    };
}

export function renderReaderView(root, { onExit, showToast, applyAppearanceToDOM, injectCustomFonts }) {
    if (activeContext) {
        activeContext.destroy();
        activeContext = null;
    }

    const manifest = state.currentBook;
    const { book, toc, chapters } = manifest;
    const chapterCount = (chapters && chapters.length) || 0;
    const initialMode = normalizeReadingMode(state.settings.readingMode);
    state.settings.readingMode = initialMode;

    root.innerHTML = `
        <div class="reader-shell" id="reader-shell">
            <header class="reader-topbar" id="reader-topbar">
                <div class="reader-topbar__left">
                    <button id="back-to-lib-btn" class="reader-btn" title="Вернуться в библиотеку">← Библиотека</button>
                    <button id="toggle-toc-btn" class="reader-btn" title="Оглавление">☰ Оглавление</button>
                </div>
                <div class="reader-topbar__title" title="${escapeAttr(book.title)}">${escapeHtml(book.title)}</div>
                <div class="reader-topbar__right">
                    <button id="toggle-search-btn" class="reader-btn ${state.searchOpen ? 'reader-btn--active' : ''}" title="Поиск по книге (Ctrl+F)">🔍 Поиск</button>
                    <button id="toggle-settings-btn" class="reader-btn ${state.settingsOpen ? 'reader-btn--active' : ''}" title="Настройки внешнего вида">Aa Оформление</button>
                </div>
            </header>

            <div class="reader-main">
                <aside class="reader-toc ${state.tocOpen ? 'reader-toc--open' : ''}" id="reader-toc">
                    <div class="reader-toc__plaque" aria-hidden="true"></div>
                    <div class="reader-toc__header">
                        <span class="reader-toc__title">Оглавление</span>
                        <button id="close-toc-btn" class="icon-btn" title="Закрыть">✕</button>
                    </div>
                    <nav class="reader-toc__list" id="reader-toc-list">
                        ${renderTOC(toc)}
                    </nav>
                </aside>

                <div class="reader-viewport reader-viewport--canvas" id="reader-viewport">
                    <canvas id="reader-canvas" class="reader-canvas"></canvas>
                    <div class="reader-loading-overlay" id="reader-loading">Загрузка главы…</div>
                </div>

                <aside class="reader-sidepanel ${state.searchOpen ? 'reader-sidepanel--open' : ''}" id="search-panel">
                    <div class="reader-sidepanel__header">
                        <h2>Поиск по книге</h2>
                        <button id="close-search-btn" class="icon-btn" title="Закрыть">✕</button>
                    </div>
                    <div class="reader-sidepanel__controls">
                        <input type="search" id="book-search-input" class="sidepanel-input" placeholder="Слово или фраза (от 2 букв)..." />
                        <div class="sidepanel-hint" id="search-status">Введите запрос для поиска по всей книге</div>
                    </div>
                    <div class="reader-sidepanel__body" id="search-results"></div>
                </aside>

                <aside class="settings-panel ${state.settingsOpen ? 'settings-panel--open' : ''}" id="settings-panel"></aside>

                <div class="footnote-popover" id="footnote-popover" hidden>
                    <div class="footnote-popover__header">
                        <span class="footnote-popover__title" id="footnote-title">Примечание</span>
                        <button id="close-footnote-btn" class="icon-btn" title="Закрыть">✕</button>
                    </div>
                    <div class="footnote-popover__body" id="footnote-body"></div>
                </div>
            </div>

            <footer class="reader-statusbar">
                <div class="reader-statusbar__left">
                    <button id="status-prev-ch" class="status-ch-btn" title="Предыдущая глава">‹</button>
                    <span class="reader-statusbar__chapter" id="status-chapter"></span>
                    <button id="status-next-ch" class="status-ch-btn" title="Следующая глава">›</button>
                </div>
                <div class="reader-statusbar__progress">
                    <span class="reader-statusbar__page" id="status-page"></span>
                    <div class="reader-statusbar__bar">
                        <div class="reader-statusbar__fill" id="status-fill" style="width: ${(book.progressPercent || 0).toFixed(1)}%"></div>
                    </div>
                    <span id="status-percent">${(book.progressPercent || 0).toFixed(1)}%</span>
                </div>
            </footer>
        </div>
    `;

    const viewport = document.getElementById('reader-viewport');
    const canvas = document.getElementById('reader-canvas');
    const loadingEl = document.getElementById('reader-loading');
    const tocDrawer = document.getElementById('reader-toc');
    const settingsPanel = document.getElementById('settings-panel');
    const searchPanel = document.getElementById('search-panel');
    const footnotePopover = document.getElementById('footnote-popover');

    const ctx = {
        mode: initialMode,
        manifest,
        viewport,
        canvas,
        tocDrawer,
        chapterCache: new Map(),
        inFlight: new Map(),
        currentChapter: null,
        paginator: null,
        renderer: null,
        theme: resolveReaderTheme(state.settings),
        loadToken: 0,
        pendingAnchorOnRelayout: null,
        pendingFlashTarget: null,
        quotes: [],
        allTags: [],
        activeSelection: null,
        quotePopover: null,
        vocabPopover: null,
        wordMeaningCard: null,
        wordCheckModal: null,
        wordCheckTracker: null,
        pendingExposureFlushes: [],
        chapterLangCache: new Map(),
        layerStatus: null,
        layerMetaPromise: null,
        exposureTracker: null,
        lastSearchQuery: '',
        userHasNavigated: false,
        openedWithExplicitJump: Boolean(state.pendingReaderTarget),
        destroyed: false,
        rafId: 0,
        destroy: () => {},
    };
    activeContext = ctx;

    ctx.paginator = new PaginatorEngine({
        onAssetLoaded: () => {
            if (ctx.destroyed || !ctx.currentChapter || !ctx.renderer) return;
            const pos = getCurrentPosition(ctx);
            relayoutCurrentChapter(pos ? pos.charOffset : 0);
        },
    });

    function getRendererCallbacks() {
        return {
            onPageChange: () => {
                if (ctx.destroyed) return;
                ctx.userHasNavigated = true;
                ctx.vocabPopover?.close(false);
                ctx.wordMeaningCard?.close(false);
                syncVisibleVocab();
                const pos = getCurrentPosition(ctx);
                updateStatusBar(pos, ctx.currentChapter, toc, ctx);
                scheduleSaveProgress();
            },
            onFootnoteClick: (noteId, clientX, clientY) => {
                ctx.vocabPopover?.close(false);
                ctx.wordMeaningCard?.close(false);
                showFootnotePopoverAt(noteId, clientX, clientY);
            },
            onChapterEdge: (dir) => {
                if (!ctx.currentChapter) return;
                ctx.userHasNavigated = true;
                const nextCh = ctx.currentChapter.index + dir;
                if (nextCh >= 0 && nextCh < chapterCount) {
                    loadChapter(nextCh, { startAtEnd: dir < 0, saveImmediately: true });
                }
            },
            onSelectionComplete: (payload) => {
                if (ctx.destroyed || !payload) return;
                closeFootnote();
                ctx.vocabPopover?.close(false);
                ctx.wordMeaningCard?.close(false);
                ctx.activeSelection = payload;
                ctx.quotePopover?.openForSelection(payload);
            },
            onSelectionClear: () => {
                ctx.activeSelection = null;
                ctx.quotePopover?.close(false);
                ctx.wordMeaningCard?.close(false);
            },
            onAnnotationClick: (ann, clientX, clientY) => {
                if (ctx.destroyed || !ann) return;
                closeFootnote();
                ctx.vocabPopover?.close(false);
                ctx.wordMeaningCard?.close(false);
                ctx.activeSelection = null;
                ctx.renderer?.clearSelection?.();
                ctx.quotePopover?.openForAnnotation(ann, clientX, clientY);
            },
            onVocabClick: (hit, clientX, clientY) => {
                if (ctx.destroyed || !hit || !hit.entry) return;
                closeFootnote();
                ctx.activeSelection = null;
                ctx.renderer?.clearSelection?.();
                ctx.quotePopover?.close(false);
                ctx.wordMeaningCard?.close(false);
                ctx.vocabPopover?.open(hit.entry, clientX, clientY);
                ctx.exposureTracker?.markHintUsed(hit.entry.entryId);
                api.recordVocabEvent({
                    lemma: String(hit.entry.lemma || '').trim().toLowerCase(),
                    displayText: String(hit.entry.displayText || hit.entry.targetText || '').trim(),
                    bookFileHash: String(book.fileHash || '').trim().toLowerCase(),
                    bookFileMd5: String(book.fileMd5 || '').trim().toLowerCase(),
                    entryId: String(hit.entry.entryId || '').trim(),
                    type: 'hint_used',
                    timestampMs: Date.now(),
                }).catch(() => {});
            },
        };
    }

    function computeProgressAt(chapter, charOffset) {
        if (!chapter) return 0;
        if (manifest.totalChars > 0) {
            return Number(Math.max(0, Math.min(100, ((chapter.startChar + (charOffset || 0)) / manifest.totalChars) * 100)).toFixed(2));
        }
        return getCurrentPosition(ctx)?.progressPercent || 0;
    }

    function getBookTagAnchors() {
        return (ctx.allTags || []).filter((t) => {
            if (!t || !t.isAnchor) return false;
            if (t.anchorBookId && t.anchorBookId === book.id) return true;
            if (book.fileMd5 && t.anchorBookMd5 && t.anchorBookMd5 === book.fileMd5) return true;
            return false;
        });
    }

    function syncChapterAnnotations() {
        if (!ctx.currentChapter || !ctx.paginator) return;
        const cleanIdx = ctx.paginator.getCleanTextIndex();
        const chIdx = ctx.currentChapter.index;
        const annotations = [];

        for (const q of ctx.quotes || []) {
            if (q.chapterIdx !== chIdx || q.kind !== 'quote') continue;
            const range = resolveQuoteRangeInChapter(cleanIdx, q);
            if (range && range.endChar > range.startChar) {
                annotations.push({
                    id: `q:${q.id}`,
                    kind: 'quote',
                    role: q.role || 'yellow',
                    startChar: range.startChar,
                    endChar: range.endChar,
                    item: q,
                });
            }
        }

        for (const t of getBookTagAnchors()) {
            if (t.anchorChapterIdx !== chIdx) continue;
            const range = resolveQuoteRangeInChapter(cleanIdx, t);
            if (range && range.endChar > range.startChar) {
                annotations.push({
                    id: `t:${t.id}`,
                    kind: 'tag_anchor',
                    role: '',
                    startChar: range.startChar,
                    endChar: range.endChar,
                    label: t.name,
                    item: t,
                });
            }
        }

        ctx.paginator.setAnnotations(annotations);
        if (ctx.renderer) {
            ctx.renderer._dirty = true;
        }
    }

    async function loadBookAnnotationsData() {
        try {
            const [quotesRes, tagsRes] = await Promise.all([
                api.getBookQuotes(book.id),
                api.listQuoteTags(),
            ]);
            if (ctx.destroyed) return;
            ctx.quotes = quotesRes || [];
            ctx.allTags = tagsRes || [];
            syncChapterAnnotations();
        } catch (_) {
            // keep reader responsive if quote load fails
        }
    }

    ctx.exposureTracker = new VocabExposureTracker({
        bookFileHash: book.fileHash || '',
        bookFileMd5: book.fileMd5 || '',
        onFlush: (events) => {
            if (!events || events.length === 0) return;
            const p = api
                .recordVocabExposures(events)
                .catch(() => {})
                .finally(() => {
                    ctx.pendingExposureFlushes = ctx.pendingExposureFlushes.filter((item) => item !== p);
                });
            ctx.pendingExposureFlushes.push(p);
        },
    });

    async function awaitPendingExposureFlushes() {
        while (ctx.pendingExposureFlushes.length > 0) {
            const snapshot = ctx.pendingExposureFlushes.slice();
            await Promise.allSettled(snapshot);
        }
    }

    ctx.wordCheckTracker = new WordCheckWindowTracker({
        windowChapters: normalizeLanguageSettings(state.languageSettings).checkWindowChapters,
    });

    function syncVisibleVocab() {
        if (ctx.destroyed || !ctx.renderer || !ctx.paginator || !ctx.exposureTracker) return;
        const langCfg = normalizeLanguageSettings(state.languageSettings);
        if (!langCfg.enabled) {
            ctx.exposureTracker.flushAll(Date.now());
            return;
        }
        const visiblePages =
            typeof ctx.renderer.getVisiblePageIndices === 'function'
                ? ctx.renderer.getVisiblePageIndices()
                : [ctx.renderer.getCurrentPageIndex()];
        const entries = [];
        const seen = new Set();
        for (const pIdx of visiblePages) {
            for (const entry of ctx.paginator.getPageVocabEntries(pIdx)) {
                if (entry && entry.entryId && !seen.has(entry.entryId)) {
                    seen.add(entry.entryId);
                    entries.push(entry);
                }
            }
        }
        ctx.exposureTracker.setVisibleEntries(entries, Date.now());
    }

    function applyCurrentChapterLanguageEntries() {
        if (!ctx.currentChapter || !ctx.paginator) return;
        const langCfg = normalizeLanguageSettings(state.languageSettings);
        const entries = langCfg.enabled ? ctx.chapterLangCache.get(ctx.currentChapter.index) || [] : [];
        ctx.paginator.setLanguageEntries(entries, langCfg.densityPreset);
        if (ctx.renderer) {
            ctx.renderer._dirty = true;
        }
    }

    async function ensureLanguageMetaLoaded() {
        if (ctx.layerMetaPromise) return ctx.layerMetaPromise;
        ctx.layerMetaPromise = (async () => {
            try {
                const [cfg, layer] = await Promise.all([
                    api.getLanguageSettings().catch(() => state.languageSettings),
                    api.getBookLayerStatus(book.id).catch(() => null),
                ]);
                if (ctx.destroyed) return;
                state.languageSettings = normalizeLanguageSettings(cfg || state.languageSettings);
                ctx.wordCheckTracker?.setWindowChapters(state.languageSettings.checkWindowChapters);
                ctx.layerStatus = layer || null;
                if (layer && layer.bookId) {
                    state.bookLayers = { ...(state.bookLayers || {}), [layer.bookId]: layer };
                }
            } catch (_) {
                // keep reader functional without language layer
            }
        })();
        return ctx.layerMetaPromise;
    }

    async function loadChapterLanguageEntries(chapterIdx) {
        await ensureLanguageMetaLoaded();
        if (ctx.destroyed) return [];
        const layer = ctx.layerStatus;
        if (!layer || (!layer.localPath && layer.status !== 'ready')) {
            return [];
        }
        if (ctx.chapterLangCache.has(chapterIdx)) {
            return ctx.chapterLangCache.get(chapterIdx);
        }
        try {
            const entries = await api.getChapterLanguageEntries(book.id, chapterIdx);
            const list = Array.isArray(entries) ? entries : [];
            ctx.chapterLangCache.set(chapterIdx, list);
            return list;
        } catch (_) {
            return [];
        }
    }

    ctx.vocabPopover = createVocabPopover(viewport.parentElement, {
        getProfile: () => normalizeLanguageSettings(state.languageSettings).profile,
        getVoiceUri: () => normalizeLanguageSettings(state.languageSettings).ttsVoiceUri,
        showToast,
    });

    let wordCheckModalPromise = null;
    function ensureWordCheckModal() {
        if (ctx.wordCheckModal) return Promise.resolve(ctx.wordCheckModal);
        if (!wordCheckModalPromise) {
            wordCheckModalPromise = import('./wordCheckModal.js')
                .then(({ createWordCheckModal }) => {
                    if (ctx.destroyed || activeContext !== ctx) return null;
                    ctx.wordCheckModal = createWordCheckModal(document.getElementById('reader-shell') || root, {
                        getLanguageSettings: () => normalizeLanguageSettings(state.languageSettings),
                        getBookSettings: () => state.settings,
                        onRecordResult: (input) => api.recordWordCheckResult(input),
                        showToast,
                    });
                    return ctx.wordCheckModal;
                })
                .catch((err) => {
                    wordCheckModalPromise = null;
                    throw err;
                });
        }
        return wordCheckModalPromise;
    }

    async function maybeTriggerWordCheck(prevChapterIdx, nextChapterIdx, loadToken) {
        if (ctx.destroyed || activeContext !== ctx || !ctx.wordCheckTracker) return;
        const langCfg = normalizeLanguageSettings(state.languageSettings);
        if (!langCfg.enabled) return;
        const layer = ctx.layerStatus;
        if (!layer || (!layer.localPath && layer.status !== 'ready')) return;

        ctx.wordCheckTracker.setWindowChapters(langCfg.checkWindowChapters);
        const windowChapters = ctx.wordCheckTracker.recordChapterTransition(prevChapterIdx, nextChapterIdx);
        if (!windowChapters) return;

        ctx.wordCheckTracker.inFlight = true;
        try {
            await awaitPendingExposureFlushes();
            if (ctx.destroyed || activeContext !== ctx || loadToken !== ctx.loadToken) return;
            const latestCfg = normalizeLanguageSettings(state.languageSettings);
            if (!latestCfg.enabled) return;
            const batch = await api.getWordCheckBatch(book.id, windowChapters);
            if (ctx.destroyed || activeContext !== ctx || loadToken !== ctx.loadToken) return;
            if (batch && Array.isArray(batch.items) && batch.items.length >= WORD_CHECK_MIN_ITEMS) {
                const modal = await ensureWordCheckModal();
                if (ctx.destroyed || activeContext !== ctx || loadToken !== ctx.loadToken || !modal) return;
                ctx.wordCheckTracker.markWindowShown(windowChapters);
                ctx.vocabPopover?.close(false);
                ctx.quotePopover?.close(false);
                ctx.wordMeaningCard?.close(false);
                closeFootnote();
                modal.open(batch);
            } else {
                ctx.wordCheckTracker.trimToWindowSize();
            }
        } catch (_) {
            ctx.wordCheckTracker.trimToWindowSize();
        } finally {
            ctx.wordCheckTracker.inFlight = false;
        }
    }

    async function copyTextToClipboard(text) {
        try {
            if (navigator.clipboard?.writeText) {
                await navigator.clipboard.writeText(text);
            }
            showToast('Текст скопирован в буфер');
        } catch (_) {
            showToast('Не удалось скопировать текст', true);
        }
    }

    ctx.wordMeaningCard = createWordMeaningCard(viewport.parentElement, {
        lookupWord: (word) => api.lookupWord(word),
        getBookSettings: () => state.settings,
        onCopyText: copyTextToClipboard,
        onOpenUrl: (url) => api.openExternalURL(url),
        onClose: () => {
            ctx.activeSelection = null;
            ctx.renderer?.clearSelection?.();
        },
    });

    ctx.quotePopover = createQuotePopover(viewport.parentElement, {
        getAvailableTags: () => ctx.allTags || [],
        onCopyText: copyTextToClipboard,
        onLookupWord: (payload) => {
            closeFootnote();
            ctx.vocabPopover?.close(false);
            ctx.wordMeaningCard?.openForSelection(payload);
        },
        onSubmitTagAnchor: async ({ name, excerpt }) => {
            const sel = ctx.activeSelection;
            if (!sel || !ctx.currentChapter) return;
            const cleanIdx = ctx.paginator.getCleanTextIndex();
            const textAnchorJson = buildSelectionTextQuoteSelector(cleanIdx.cleanCodePoints, sel.startChar, sel.endChar);
            try {
                const tag = await api.createTagAnchor({
                    name,
                    anchorBookId: book.id,
                    anchorBookMd5: book.fileMd5 || '',
                    anchorChapterIdx: ctx.currentChapter.index,
                    anchorCharOffset: sel.startChar,
                    anchorTextAnchorJson: textAnchorJson,
                    anchorExcerpt: excerpt || sel.text.slice(0, 120),
                });
                ctx.activeSelection = null;
                ctx.renderer?.clearSelection?.();
                await loadBookAnnotationsData();
                ctx.renderer?.flashRange?.(sel.startChar, sel.endChar);
                showToast(`Тег-якорь #${tag?.name || name} создан`);
            } catch (err) {
                showToast(`Ошибка создания тега-якоря: ${err}`, true);
                throw err;
            }
        },
        onSubmitQuote: async ({ role, tags, comment }) => {
            const sel = ctx.activeSelection;
            if (!sel || !ctx.currentChapter) return;
            const cleanIdx = ctx.paginator.getCleanTextIndex();
            const textAnchorJson = buildSelectionTextQuoteSelector(cleanIdx.cleanCodePoints, sel.startChar, sel.endChar);
            const { contextBefore, contextAfter } = extractSentenceContext(cleanIdx.cleanCodePoints, sel.startChar, sel.endChar);
            const progressPercent = computeProgressAt(ctx.currentChapter, sel.startChar);
            try {
                await api.createQuote({
                    bookId: book.id,
                    bookFileMd5: book.fileMd5 || '',
                    bookFilename: book.filename || '',
                    bookTitle: book.title || '',
                    bookAuthor: book.author || '',
                    kind: 'quote',
                    role,
                    text: sel.text,
                    contextBefore,
                    contextAfter,
                    comment: comment || '',
                    chapterIdx: ctx.currentChapter.index,
                    charOffset: sel.startChar,
                    textAnchorJson,
                    progressPercent,
                    status: 'inbox',
                    tags,
                });
                ctx.activeSelection = null;
                ctx.renderer?.clearSelection?.();
                await loadBookAnnotationsData();
                ctx.renderer?.flashRange?.(sel.startChar, sel.endChar);
                showToast('Цитата сохранена');
            } catch (err) {
                showToast(`Ошибка сохранения цитаты: ${err}`, true);
                throw err;
            }
        },
        onUpdateQuote: async (payload) => {
            try {
                await api.updateQuote(payload);
                await loadBookAnnotationsData();
                showToast('Цитата обновлена');
            } catch (err) {
                showToast(`Ошибка обновления цитаты: ${err}`, true);
                throw err;
            }
        },
        onDeleteQuote: async (id) => {
            try {
                await api.deleteQuote(id);
                await loadBookAnnotationsData();
                showToast('Цитата удалена');
            } catch (err) {
                showToast(`Ошибка удаления цитаты: ${err}`, true);
                throw err;
            }
        },
        onClose: () => {
            ctx.activeSelection = null;
            ctx.renderer?.clearSelection?.();
        },
    });

    function syncCanvasSize() {
        const w = Math.max(320, viewport.clientWidth);
        const h = Math.max(240, viewport.clientHeight);
        const dpr = Math.max(1, Math.min(2.5, window.devicePixelRatio || 1));
        canvas.width = Math.ceil(w * dpr);
        canvas.height = Math.ceil(h * dpr);
        canvas.style.width = `${w}px`;
        canvas.style.height = `${h}px`;
        return { w, h, dpr };
    }

    function mountRenderer(mode) {
        if (ctx.renderer) {
            ctx.renderer.destroy();
        }
        const { w, h, dpr } = syncCanvasSize();
        ctx.mode = mode;
        ctx.renderer = createRenderer(mode);
        ctx.renderer.mount(canvas, ctx.paginator, ctx.theme, getRendererCallbacks());
        ctx.renderer.onResize(w, h, dpr);
        if (mode === 'ribbon' && typeof ctx.renderer.setReadingRuler === 'function') {
            ctx.renderer.setReadingRuler(!!state.settings.readingRuler);
        }
    }

    function relayoutCurrentChapter(targetCharOffset = 0, { startAtEnd = false, targetElementId = null } = {}) {
        if (!ctx.currentChapter || !ctx.renderer || !ctx.paginator) return;
        const { w, h, dpr } = syncCanvasSize();
        ctx.renderer.onResize(w, h, dpr);
        const layout = ctx.renderer.getPageLayout(w, h, state.settings);
        ctx.paginator.paginate(ctx.currentChapter, layout, state.settings, book.title);

        let pageIdx = 0;
        if (startAtEnd) {
            pageIdx = Math.max(0, ctx.paginator.getPageCount() - 1);
        } else if (targetElementId) {
            const byId = ctx.paginator.findPageByElementId(targetElementId);
            pageIdx = byId >= 0 ? byId : ctx.paginator.findPageByCharOffset(targetCharOffset);
        } else {
            pageIdx = ctx.paginator.findPageByCharOffset(targetCharOffset);
        }

        ctx.renderer.goToPage(pageIdx);
        syncVisibleVocab();
        updateChapterButtons();
        updateStatusBar(getCurrentPosition(ctx), ctx.currentChapter, toc, ctx);
    }

    function scheduleSaveProgress() {
        clearTimeout(saveTimer);
        saveTimer = setTimeout(() => {
            if (ctx.destroyed) return;
            const pos = getCurrentPosition(ctx);
            if (pos) savePositionToBackend(book, pos);
        }, 380);
    }

    function updateChapterButtons() {
        const chIdx = ctx.currentChapter ? ctx.currentChapter.index : 0;
        const prevBtn = document.getElementById('status-prev-ch');
        const nextBtn = document.getElementById('status-next-ch');
        if (prevBtn) prevBtn.disabled = chIdx <= 0;
        if (nextBtn) nextBtn.disabled = chIdx >= chapterCount - 1;
    }

    function closeFootnote() {
        footnotePopover.hidden = true;
    }

    async function showFootnotePopoverAt(noteId, clientX, clientY) {
        try {
            const fn = await api.getFootnote(book.id, noteId);
            if (!fn || ctx.destroyed) return;
            document.getElementById('footnote-title').textContent = fn.title ? `Примечание ${fn.title}` : 'Примечание';
            document.getElementById('footnote-body').innerHTML = fn.html || `<p>${escapeHtml(fn.text)}</p>`;
            footnotePopover.hidden = false;

            const mainRect = viewport.parentElement.getBoundingClientRect();
            const popW = Math.min(360, mainRect.width - 24);
            const left = Math.max(12, Math.min(mainRect.width - popW - 12, clientX - mainRect.left - popW * 0.5));
            const spaceBelow = mainRect.bottom - clientY;
            footnotePopover.style.width = `${popW}px`;
            footnotePopover.style.left = `${left}px`;
            if (spaceBelow >= 170) {
                footnotePopover.style.top = `${Math.max(8, clientY - mainRect.top + 12)}px`;
                footnotePopover.style.bottom = 'auto';
            } else {
                footnotePopover.style.bottom = `${Math.max(8, mainRect.bottom - clientY + 12)}px`;
                footnotePopover.style.top = 'auto';
            }
        } catch (_) {
            // ignore missing footnote
        }
    }

    function syncRightPanels(activePanel) {
        state.settingsOpen = activePanel === 'settings';
        state.searchOpen = activePanel === 'search';

        settingsPanel.classList.toggle('settings-panel--open', state.settingsOpen);
        searchPanel.classList.toggle('reader-sidepanel--open', state.searchOpen);

        document.getElementById('toggle-settings-btn').classList.toggle('reader-btn--active', state.settingsOpen);
        document.getElementById('toggle-search-btn').classList.toggle('reader-btn--active', state.searchOpen);
    }

    function syncModeButtons(activeMode) {
        settingsPanel.querySelectorAll('#reading-mode-toggle .segmented-btn').forEach((b) => {
            b.classList.toggle('segmented-btn--active', b.dataset.mode === activeMode);
        });
        const rulerRow = settingsPanel.querySelector('#reading-ruler-row');
        if (rulerRow) {
            rulerRow.style.display = activeMode === 'ribbon' ? 'flex' : 'none';
        }
        const rulerCheckbox = settingsPanel.querySelector('#reading-ruler-checkbox');
        if (rulerCheckbox) {
            rulerCheckbox.checked = !!state.settings.readingRuler;
        }
    }

    function switchReadingMode(nextMode) {
        const normalized = normalizeReadingMode(nextMode);
        if (ctx.mode === normalized) return;
        ctx.exposureTracker?.flushAll(Date.now());
        ctx.vocabPopover?.close(false);
        ctx.quotePopover?.close(true);
        ctx.wordMeaningCard?.close(false);
        const pos = getCurrentPosition(ctx);
        if (pos) {
            savePositionToBackend(book, pos);
        }
        state.settings.readingMode = normalized;
        localStorage.setItem('myrreader_appearance', JSON.stringify(state.settings));
        api.saveSettings(state.settings).catch(() => {});

        syncModeButtons(normalized);
        mountRenderer(normalized);
        relayoutCurrentChapter(pos ? pos.charOffset : 0);
    }

    renderAppearancePanel(settingsPanel, {
        applyAppearanceToDOM,
        injectCustomFonts,
        showToast,
        onClose: () => syncRightPanels(null),
        onReadingModeChange: (nextMode) => switchReadingMode(nextMode),
        onReadingRulerChange: (enabled) => {
            if (ctx.mode === 'ribbon' && ctx.renderer?.setReadingRuler) {
                ctx.renderer.setReadingRuler(!!enabled);
            }
        },
        onLanguageSettingsChange: (next) => {
            if (ctx.destroyed) return;
            state.languageSettings = normalizeLanguageSettings(next);
            ctx.wordCheckTracker?.setWindowChapters(state.languageSettings.checkWindowChapters);
            if (!state.languageSettings.enabled) {
                ctx.wordCheckModal?.close();
            }
            ctx.vocabPopover?.close(false);
            ctx.exposureTracker?.flushAll(Date.now());
            const pos = getCurrentPosition(ctx);
            applyCurrentChapterLanguageEntries();
            relayoutCurrentChapter(pos ? pos.charOffset : 0);
        },
    });

    document.getElementById('back-to-lib-btn').addEventListener('click', onExit);
    document.getElementById('toggle-toc-btn').addEventListener('click', () => {
        state.tocOpen = !state.tocOpen;
        tocDrawer.classList.toggle('reader-toc--open', state.tocOpen);
    });
    document.getElementById('close-toc-btn').addEventListener('click', () => {
        state.tocOpen = false;
        tocDrawer.classList.remove('reader-toc--open');
    });

    document.getElementById('status-prev-ch')?.addEventListener('click', () => {
        if (ctx.currentChapter && ctx.currentChapter.index > 0) {
            ctx.userHasNavigated = true;
            loadChapter(ctx.currentChapter.index - 1, { saveImmediately: true });
        }
    });
    document.getElementById('status-next-ch')?.addEventListener('click', () => {
        if (ctx.currentChapter && ctx.currentChapter.index < chapterCount - 1) {
            ctx.userHasNavigated = true;
            loadChapter(ctx.currentChapter.index + 1, { saveImmediately: true });
        }
    });

    document.getElementById('toggle-settings-btn').addEventListener('click', () => {
        syncRightPanels(state.settingsOpen ? null : 'settings');
    });
    document.getElementById('toggle-search-btn').addEventListener('click', () => {
        const opening = !state.searchOpen;
        syncRightPanels(opening ? 'search' : null);
        if (opening) setTimeout(() => document.getElementById('book-search-input')?.focus(), 30);
    });
    document.getElementById('close-search-btn').addEventListener('click', () => syncRightPanels(null));
    document.getElementById('close-footnote-btn').addEventListener('click', closeFootnote);

    // --- Chapter fetching & preloading ---
    async function fetchChapter(chapterIdx) {
        if (ctx.chapterCache.has(chapterIdx)) return ctx.chapterCache.get(chapterIdx);
        if (ctx.inFlight.has(chapterIdx)) return ctx.inFlight.get(chapterIdx);
        const p = api
            .getChapter(book.id, chapterIdx)
            .then((ch) => {
                ctx.chapterCache.set(chapterIdx, ch);
                ctx.inFlight.delete(chapterIdx);
                return ch;
            })
            .catch((err) => {
                ctx.inFlight.delete(chapterIdx);
                throw err;
            });
        ctx.inFlight.set(chapterIdx, p);
        return p;
    }

    function preloadAdjacent(chapterIdx) {
        const nextIdx = chapterIdx + 1;
        if (nextIdx < chapterCount && !ctx.chapterCache.has(nextIdx) && !ctx.inFlight.has(nextIdx)) {
            setTimeout(() => {
                if (!ctx.destroyed && activeContext === ctx) {
                    fetchChapter(nextIdx).catch(() => {});
                }
            }, 40);
        }
    }

    async function loadChapter(
        targetIdx,
        { restoreSaved = null, targetElementId = null, startAtEnd = false, saveImmediately = false } = {}
    ) {
        const clampedIdx = chapterCount > 0 ? Math.max(0, Math.min(chapterCount - 1, targetIdx)) : 0;
        const token = ++ctx.loadToken;
        ctx.exposureTracker?.flushAll(Date.now());
        ctx.vocabPopover?.close(false);
        ctx.wordMeaningCard?.close(false);
        closeFootnote();

        if (!ctx.chapterCache.has(clampedIdx) && loadingEl) {
            loadingEl.hidden = false;
        }

        let ch;
        let chLangEntries = [];
        try {
            const [loadedCh, loadedLang] = await Promise.all([
                fetchChapter(clampedIdx),
                loadChapterLanguageEntries(clampedIdx),
            ]);
            ch = loadedCh;
            chLangEntries = Array.isArray(loadedLang) ? loadedLang : [];
        } catch (err) {
            if (token === ctx.loadToken) {
                if (loadingEl) loadingEl.hidden = true;
                showToast(`Не удалось загрузить главу: ${err}`, true);
            }
            return;
        }
        if (token !== ctx.loadToken || ctx.destroyed || activeContext !== ctx) return;
        if (loadingEl) loadingEl.hidden = true;

        const prevChapterIdx = ctx.currentChapter ? ctx.currentChapter.index : null;
        ctx.currentChapter = ch;
        ctx.activeSelection = null;
        ctx.quotePopover?.close(false);
        ctx.paginator.setChapter(ch, book.title);
        syncChapterAnnotations();
        if (chLangEntries.length > 0) {
            ctx.chapterLangCache.set(ch.index, chLangEntries);
        }
        applyCurrentChapterLanguageEntries();
        highlightActiveTOC(tocDrawer, ch.index);

        await ctx.paginator.ensureFontsLoaded(state.settings);
        if (token !== ctx.loadToken || ctx.destroyed || activeContext !== ctx) return;

        let targetCharOffset = 0;
        const flashTarget = ctx.pendingFlashTarget;
        ctx.pendingFlashTarget = null;
        let flashRange = null;
        if (flashTarget && (flashTarget.chapterIdx ?? flashTarget.anchorChapterIdx) === ch.index) {
            flashRange = resolveQuoteRangeInChapter(ctx.paginator.getCleanTextIndex(), flashTarget);
            if (flashRange) {
                targetCharOffset = flashRange.startChar;
            }
        } else if (restoreSaved) {
            targetCharOffset = resolveRestoreCharOffset(
                ctx.paginator.getCleanTextIndex(),
                restoreSaved,
                ch,
                manifest.totalChars
            );
        }

        relayoutCurrentChapter(targetCharOffset, { startAtEnd, targetElementId });
        if (flashRange && flashRange.endChar > flashRange.startChar) {
            ctx.renderer?.flashRange?.(flashRange.startChar, flashRange.endChar);
        }
        if (saveImmediately) {
            const pos = getCurrentPosition(ctx);
            if (pos) savePositionToBackend(book, pos);
        }
        preloadAdjacent(ch.index);
        if (prevChapterIdx !== null && ch.index > prevChapterIdx) {
            maybeTriggerWordCheck(prevChapterIdx, ch.index, token);
        }
    }

    // --- TOC clicks ---
    tocDrawer.querySelectorAll('.toc-item').forEach((item) => {
        item.addEventListener('click', () => {
            ctx.userHasNavigated = true;
            const targetIdx = Number(item.dataset.chapterIdx || 0);
            const targetId = item.dataset.targetId || null;
            if (ctx.currentChapter && ctx.currentChapter.index === targetIdx) {
                const pageIdx = targetId ? ctx.paginator.findPageByElementId(targetId) : 0;
                ctx.renderer.goToPage(pageIdx >= 0 ? pageIdx : 0);
                const pos = getCurrentPosition(ctx);
                updateStatusBar(pos, ctx.currentChapter, toc, ctx);
                if (pos) savePositionToBackend(book, pos);
            } else {
                loadChapter(targetIdx, { targetElementId: targetId, saveImmediately: true });
            }
        });
    });

    // --- Search panel ---
    const searchInput = document.getElementById('book-search-input');
    const searchResultsEl = document.getElementById('search-results');
    const searchStatusEl = document.getElementById('search-status');
    let searchDebounce = null;

    async function runBookSearch() {
        const q = searchInput.value.trim();
        ctx.lastSearchQuery = q;
        if (q.length < 2) {
            searchStatusEl.textContent = 'Введите минимум 2 символа';
            searchResultsEl.innerHTML = '';
            return;
        }
        searchStatusEl.textContent = 'Поиск…';
        try {
            const hits = (await api.searchBook(book.id, q)) || [];
            if (ctx.destroyed || q !== ctx.lastSearchQuery) return;
            searchStatusEl.textContent = hits.length === 0 ? 'Совпадений не найдено' : `Найдено совпадений: ${hits.length}`;
            searchResultsEl.innerHTML = hits
                .map(
                    (m, idx) => `
                <button type="button" class="sidepanel-item" data-hit-idx="${idx}">
                    <div class="sidepanel-item__meta">${escapeHtml(m.chapterTitle || `Глава ${m.chapterIdx + 1}`)}</div>
                    <div class="sidepanel-item__text">${highlightSnippet(m.snippet, m.matchText)}</div>
                </button>`
                )
                .join('');
            searchResultsEl.querySelectorAll('.sidepanel-item').forEach((btn) => {
                btn.addEventListener('click', () => {
                    const hit = hits[Number(btn.dataset.hitIdx)];
                    if (!hit) return;
                    ctx.userHasNavigated = true;
                    const savedTarget = {
                        chapterIdx: hit.chapterIdx,
                        charOffset: hit.charOffset,
                        textAnchor: hit.textAnchor,
                        progressPercent: 0,
                    };
                    if (ctx.currentChapter && ctx.currentChapter.index === hit.chapterIdx) {
                        const off = resolveRestoreCharOffset(
                            ctx.paginator.getCleanTextIndex(),
                            savedTarget,
                            ctx.currentChapter,
                            manifest.totalChars
                        );
                        ctx.renderer.goToPage(ctx.paginator.findPageByCharOffset(off));
                        const pos = getCurrentPosition(ctx);
                        updateStatusBar(pos, ctx.currentChapter, toc, ctx);
                        if (pos) savePositionToBackend(book, pos);
                    } else {
                        loadChapter(hit.chapterIdx, { restoreSaved: savedTarget, saveImmediately: true });
                    }
                });
            });
        } catch (err) {
            searchStatusEl.textContent = `Ошибка поиска: ${err}`;
        }
    }

    searchInput.addEventListener('input', () => {
        clearTimeout(searchDebounce);
        searchDebounce = setTimeout(runBookSearch, 250);
    });
    searchInput.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
            clearTimeout(searchDebounce);
            runBookSearch();
        }
    });

    // --- Canvas pointer & wheel events ---
    const onPointerDown = (e) => {
        closeFootnote();
        if (ctx.quotePopover?.isOpen() && !ctx.quotePopover.contains(e.target)) {
            ctx.quotePopover.close(false);
        }
        if (ctx.wordMeaningCard?.isOpen() && !ctx.wordMeaningCard.contains(e.target)) {
            ctx.wordMeaningCard.close(false);
        }
        ctx.renderer?.onPointerDown(e);
    };
    const onPointerMove = (e) => ctx.renderer?.onPointerMove(e);
    const onPointerUp = (e) => ctx.renderer?.onPointerUp(e);
    const onDoubleClick = (e) => {
        closeFootnote();
        ctx.renderer?.onDoubleClick?.(e);
    };
    const onPointerLeave = () => ctx.renderer?.onPointerLeave();
    const onWheel = (e) => {
        if (ctx.quotePopover?.isOpen()) {
            ctx.quotePopover.close(true);
        }
        if (ctx.wordMeaningCard?.isOpen()) {
            ctx.wordMeaningCard.close(false);
        }
        ctx.renderer?.onWheel(e);
    };

    canvas.addEventListener('pointerdown', onPointerDown);
    canvas.addEventListener('pointermove', onPointerMove);
    canvas.addEventListener('pointerup', onPointerUp);
    canvas.addEventListener('dblclick', onDoubleClick);
    canvas.addEventListener('pointerleave', onPointerLeave);
    canvas.addEventListener('wheel', onWheel, { passive: false });

    const onDocumentClick = (e) => {
        const path = e.composedPath?.() || [];
        if (!footnotePopover.hidden && !footnotePopover.contains(e.target) && !path.includes(footnotePopover) && e.target !== canvas) {
            closeFootnote();
        }
        if (ctx.vocabPopover?.isOpen() && !ctx.vocabPopover.contains(e.target) && !(ctx.vocabPopover.el && path.includes(ctx.vocabPopover.el)) && e.target !== canvas) {
            ctx.vocabPopover.close(false);
        }
        if (ctx.quotePopover?.isOpen() && !ctx.quotePopover.contains(e.target) && !(ctx.quotePopover.el && path.includes(ctx.quotePopover.el)) && e.target !== canvas) {
            ctx.quotePopover.close(true);
        }
        if (ctx.wordMeaningCard?.isOpen() && !ctx.wordMeaningCard.contains(e.target) && !(ctx.wordMeaningCard.el && path.includes(ctx.wordMeaningCard.el)) && e.target !== canvas) {
            ctx.wordMeaningCard.close(true);
        }
    };
    document.addEventListener('click', onDocumentClick);

    // --- Keyboard navigation across all 3 modes ---
    const onKeyDown = async (e) => {
        if (ctx.destroyed) return;
        const activeTag = document.activeElement ? document.activeElement.tagName : '';
        const inInput = activeTag === 'INPUT' || activeTag === 'TEXTAREA' || activeTag === 'SELECT';

        if (e.code === 'Escape') {
            if (ctx.wordCheckModal?.handleEscape()) return;
            if (ctx.wordMeaningCard?.isOpen()) { ctx.wordMeaningCard.close(true); return; }
            if (ctx.vocabPopover?.isOpen()) { ctx.vocabPopover.close(false); return; }
            if (ctx.quotePopover?.isOpen()) { ctx.quotePopover.close(true); return; }
            if (!footnotePopover.hidden) { closeFootnote(); return; }
            if (state.searchOpen || state.settingsOpen || state.tocOpen) {
                syncRightPanels(null);
                state.tocOpen = false;
                tocDrawer.classList.remove('reader-toc--open');
                return;
            }
            if (state.isFullscreen) {
                try { state.isFullscreen = await api.toggleFullscreen(); } catch (_) { state.isFullscreen = false; }
            }
            return;
        }

        if ((e.ctrlKey || e.metaKey) && e.code === 'KeyF') {
            e.preventDefault();
            syncRightPanels('search');
            setTimeout(() => searchInput.focus(), 20);
            return;
        }

        if (inInput || ctx.wordCheckModal?.isOpen()) return;

        if (e.code === 'F11') {
            e.preventDefault();
            try {
                state.isFullscreen = await api.toggleFullscreen();
            } catch (_) {}
            return;
        }

        if (!ctx.renderer) return;
        if (e.code === 'ArrowRight' || e.code === 'PageDown' || (e.code === 'Space' && !e.shiftKey)) {
            e.preventDefault();
            ctx.userHasNavigated = true;
            ctx.renderer.nextPage();
        } else if (e.code === 'ArrowLeft' || e.code === 'PageUp' || (e.code === 'Space' && e.shiftKey)) {
            e.preventDefault();
            ctx.userHasNavigated = true;
            ctx.renderer.prevPage();
        } else if (e.code === 'ArrowDown' && ctx.mode === 'ribbon' && ctx.renderer.scrollBy) {
            e.preventDefault();
            ctx.userHasNavigated = true;
            ctx.renderer.scrollBy(110);
        } else if (e.code === 'ArrowUp' && ctx.mode === 'ribbon' && ctx.renderer.scrollBy) {
            e.preventDefault();
            ctx.userHasNavigated = true;
            ctx.renderer.scrollBy(-110);
        }
    };
    window.addEventListener('keydown', onKeyDown);

    // --- Appearance changes & window resize ---
    const onWillChange = () => {
        if (ctx.destroyed || !ctx.currentChapter) return;
        ctx.pendingAnchorOnRelayout = getCurrentPosition(ctx);
    };
    const onChanged = async (e) => {
        if (ctx.destroyed || !ctx.currentChapter) return;
        const relayout = e?.detail?.relayout !== false;
        ctx.theme = resolveReaderTheme(state.settings);
        ctx.paginator.invalidateCache();
        ctx.renderer?.setTheme(ctx.theme);
        ctx.wordMeaningCard?.refreshTheme?.();

        if (!relayout) {
            ctx.pendingAnchorOnRelayout = null;
            return;
        }

        const saved = ctx.pendingAnchorOnRelayout || getCurrentPosition(ctx);
        ctx.pendingAnchorOnRelayout = null;
        await ctx.paginator.ensureFontsLoaded(state.settings);
        if (!ctx.destroyed) {
            relayoutCurrentChapter(saved ? saved.charOffset : 0);
        }
    };
    window.addEventListener('myrreader:appearance-will-change', onWillChange);
    window.addEventListener('myrreader:appearance-changed', onChanged);

    let resizeTimer = null;
    let resizeObserver = null;
    if (typeof ResizeObserver !== 'undefined') {
        let lastW = viewport.clientWidth;
        let lastH = viewport.clientHeight;
        resizeObserver = new ResizeObserver(() => {
            if (ctx.destroyed || !ctx.currentChapter) return;
            if (viewport.clientWidth === lastW && viewport.clientHeight === lastH) return;
            lastW = viewport.clientWidth;
            lastH = viewport.clientHeight;
            const saved = getCurrentPosition(ctx);
            clearTimeout(resizeTimer);
            resizeTimer = setTimeout(() => {
                if (!ctx.destroyed && ctx.currentChapter) {
                    relayoutCurrentChapter(saved ? saved.charOffset : 0);
                }
            }, 60);
        });
        resizeObserver.observe(viewport);
    }

    const onFontsLoaded = () => {
        if (ctx.destroyed || !ctx.currentChapter || !ctx.paginator) return;
        const pos = getCurrentPosition(ctx);
        ctx.paginator.clearMetricsCache();
        relayoutCurrentChapter(pos ? pos.charOffset : 0);
    };
    if (document.fonts && document.fonts.addEventListener) {
        document.fonts.addEventListener('loadingdone', onFontsLoaded);
    }

    const onBeforeUnload = () => {
        ctx.exposureTracker?.flushAll(Date.now());
        const pos = getCurrentPosition(ctx);
        if (pos) savePositionToBackend(book, pos);
    };
    window.addEventListener('beforeunload', onBeforeUnload);

    const onVisibilityChange = () => {
        if (document.hidden) {
            ctx.exposureTracker?.flushAll(Date.now());
        } else {
            syncVisibleVocab();
        }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);

    const onQuotesUpdated = () => {
        if (ctx.destroyed) return;
        loadBookAnnotationsData();
    };
    window.addEventListener('myrreader:quotes-updated', onQuotesUpdated);

    const onBookPositionUpdated = (e) => {
        if (ctx.destroyed || activeContext !== ctx) return;
        const ev = e?.detail || null;
        const decision = resolveRemotePositionUpdate({
            event: ev,
            activeBookId: book.id,
            currentPos: getCurrentPosition(ctx),
            userHasNavigated: ctx.userHasNavigated,
            openedWithExplicitJump: ctx.openedWithExplicitJump,
            chapterCount,
        });
        if (decision.action !== 'prompt' || !decision.target) return;

        showToast(decision.message, {
            actionLabel: 'Перейти',
            durationMs: 10000,
            onAction: () => {
                if (ctx.destroyed || activeContext !== ctx) return;
                const target = decision.target;
                book.chapterIdx = target.chapterIdx;
                book.charOffset = target.charOffset;
                book.textAnchor = target.textAnchor;
                book.progressPercent = target.progressPercent;
                loadChapter(target.chapterIdx, { restoreSaved: target, saveImmediately: true });
            },
        });
    };
    window.addEventListener('myrreader:book-position-updated', onBookPositionUpdated);

    // --- Animation loop ---
    mountRenderer(initialMode);
    let lastTime = performance.now();
    const tick = (now) => {
        if (ctx.destroyed) return;
        const dt = Math.min(0.05, Math.max(0.001, (now - lastTime) / 1000));
        lastTime = now;
        ctx.renderer?.render(dt);
        ctx.rafId = requestAnimationFrame(tick);
    };
    ctx.rafId = requestAnimationFrame(tick);

    ctx.destroy = () => {
        ctx.destroyed = true;
        cancelAnimationFrame(ctx.rafId);
        clearTimeout(saveTimer);
        clearTimeout(searchDebounce);
        clearTimeout(resizeTimer);
        canvas.removeEventListener('pointerdown', onPointerDown);
        canvas.removeEventListener('pointermove', onPointerMove);
        canvas.removeEventListener('pointerup', onPointerUp);
        canvas.removeEventListener('dblclick', onDoubleClick);
        canvas.removeEventListener('pointerleave', onPointerLeave);
        canvas.removeEventListener('wheel', onWheel);
        document.removeEventListener('click', onDocumentClick);
        window.removeEventListener('keydown', onKeyDown);
        window.removeEventListener('myrreader:appearance-will-change', onWillChange);
        window.removeEventListener('myrreader:appearance-changed', onChanged);
        window.removeEventListener('beforeunload', onBeforeUnload);
        document.removeEventListener('visibilitychange', onVisibilityChange);
        window.removeEventListener('myrreader:quotes-updated', onQuotesUpdated);
        window.removeEventListener('myrreader:book-position-updated', onBookPositionUpdated);
        if (document.fonts && document.fonts.removeEventListener) {
            document.fonts.removeEventListener('loadingdone', onFontsLoaded);
        }
        if (resizeObserver) resizeObserver.disconnect();
        ctx.exposureTracker?.flushAll(Date.now());
        ctx.wordCheckModal?.destroy();
        ctx.vocabPopover?.destroy();
        ctx.quotePopover?.destroy();
        ctx.wordMeaningCard?.destroy();
        ctx.renderer?.destroy();
        ctx.paginator?.destroy();
    };

    loadBookAnnotationsData();

    const jumpTarget = state.pendingReaderTarget;
    state.pendingReaderTarget = null;
    if (jumpTarget) {
        ctx.pendingFlashTarget = jumpTarget;
    }
    const targetChapterRaw = jumpTarget
        ? Number(jumpTarget.chapterIdx ?? jumpTarget.anchorChapterIdx ?? 0)
        : Number(book.chapterIdx || 0);
    const initialChapter = chapterCount > 0 ? Math.max(0, Math.min(chapterCount - 1, targetChapterRaw)) : 0;
    const initialRestore = jumpTarget
        ? {
              chapterIdx: initialChapter,
              charOffset: Number(jumpTarget.charOffset ?? jumpTarget.anchorCharOffset ?? 0),
              textAnchor:
                  jumpTarget.textAnchorJson ||
                  jumpTarget.anchorTextAnchorJson ||
                  jumpTarget.textAnchor ||
                  '',
              progressPercent: Number(jumpTarget.progressPercent || 0),
          }
        : {
              chapterIdx: book.chapterIdx || 0,
              charOffset: book.charOffset || 0,
              textAnchor: book.textAnchor || '',
              progressPercent: book.progressPercent || 0,
          };
    loadChapter(initialChapter, {
        restoreSaved: initialRestore,
    });
}

function savePositionToBackend(book, pos) {
    book.chapterIdx = pos.chapterIdx;
    book.charOffset = pos.charOffset;
    book.textAnchor = pos.textAnchor;
    book.progressPercent = pos.progressPercent;
    api.saveProgress(book.id, pos.chapterIdx, pos.charOffset, pos.progressPercent, pos.textAnchor).catch(() => {});
}

function renderTOC(toc) {
    if (!toc || toc.length === 0) {
        return '<div class="reader-toc__empty">Оглавление отсутствует</div>';
    }
    return toc
        .map(
            (item) =>
                `<button class="toc-item" data-target-id="${escapeAttr(item.id)}" data-chapter-idx="${item.chapterIdx}" style="padding-left: ${14 + (item.level || 0) * 14}px">
                    ${escapeHtml(item.title)}
                </button>`
        )
        .join('');
}

function highlightActiveTOC(tocDrawer, chapterIdx) {
    if (!tocDrawer) return;
    const items = tocDrawer.querySelectorAll('.toc-item');
    let activeBtn = null;
    for (const btn of items) {
        btn.classList.remove('toc-item--active');
        if (Number(btn.dataset.chapterIdx || 0) <= chapterIdx) {
            activeBtn = btn;
        }
    }
    if (activeBtn) activeBtn.classList.add('toc-item--active');
}

function updateStatusBar(pos, chapter, toc, ctx) {
    if (!pos) return;
    const pctEl = document.getElementById('status-percent');
    const fillEl = document.getElementById('status-fill');
    const chapEl = document.getElementById('status-chapter');
    const pageEl = document.getElementById('status-page');

    if (pctEl) pctEl.textContent = `${pos.progressPercent.toFixed(1)}%`;
    if (fillEl) fillEl.style.width = `${pos.progressPercent.toFixed(1)}%`;

    if (pageEl && ctx?.renderer) {
        pageEl.textContent = ctx.renderer.getStatusLabel();
    }

    if (chapEl) {
        let title = chapter && chapter.title ? chapter.title : '';
        if (toc && toc.length > 0) {
            for (const item of toc) {
                if (item.chapterIdx <= pos.chapterIdx) {
                    title = item.title;
                }
            }
        }
        chapEl.textContent = title;
    }
}

function highlightSnippet(snippet, matchText) {
    if (!matchText) return escapeHtml(snippet);
    const lowerSnip = snippet.toLowerCase();
    const lowerMatch = matchText.toLowerCase();
    const idx = lowerSnip.indexOf(lowerMatch);
    if (idx < 0) return escapeHtml(snippet);
    const before = snippet.slice(0, idx);
    const hit = snippet.slice(idx, idx + matchText.length);
    const after = snippet.slice(idx + matchText.length);
    return `${escapeHtml(before)}<mark class="search-mark">${escapeHtml(hit)}</mark>${escapeHtml(after)}`;
}

function escapeHtml(str) {
    return String(str || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function escapeAttr(str) {
    return escapeHtml(str).replace(/'/g, '&#39;');
}
