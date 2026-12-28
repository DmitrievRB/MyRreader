import { PaginatorEngine } from './PaginatorEngine.js';
import { SpreadRenderer } from './SpreadRenderer.js';
import { DeskRenderer } from './DeskRenderer.js';
import { RibbonRenderer } from './RibbonRenderer.js';
import { MobilePageRenderer } from './MobilePageRenderer.js';
import { resolveReaderTheme } from './theme.js';
import { VocabExposureTracker } from './vocabExposureTracker.js';
import {
    buildTextQuoteSelector,
    buildSelectionTextQuoteSelector,
    extractSentenceContext,
    resolveRestoreCharOffset,
    resolveQuoteRangeInChapter,
} from '../textAnchor.js';

export class AndroidReaderHost {
    constructor(canvas) {
        this.canvas = canvas;
        this.paginator = new PaginatorEngine({
            onAssetLoaded: () => this._handleAssetLoaded(),
            onBackgroundLoaded: () => this._handleBackgroundLoaded(),
            maxCacheEntries: 6,
        });
        this.renderer = null;
        this.rendererKey = '';
        this.chapter = null;
        this.bookQuotes = [];
        this.bookTagAnchors = [];
        this.chapterLanguageEntries = [];
        this.languageEnabled = true;
        this.languageDensity = 'base';
        this.bookFileHash = '';
        this.bookFileMd5 = '';
        this.exposureTracker = null;
        this._activePointerId = null;
        this.settings = {
            backgroundColor: '#FBF8F1',
            textColor: '#24211E',
            backgroundImage: '',
            fontFamily: 'Georgia, serif',
            fontSize: 18,
            lineHeight: 1.65,
            columnWidth: 720,
            readingMode: 'spread',
            readingRuler: false,
        };
        this.theme = resolveReaderTheme(this.settings);
        this._rafId = null;
        this._lastFrameTs = 0;
        this._resizeTimer = null;
        this._isReady = false;
        this._paused = false;
        this._lastViewportKey = '';
        this._lastClockLabel = this._formatClock();
        this._clockTimer = null;
        this._onVisibilityChange = () => {
            if (typeof document !== 'undefined' && document.hidden) {
                this.pause();
                this.trimMemory();
            } else {
                this.resume();
            }
        };
        if (typeof document !== 'undefined') {
            document.addEventListener('visibilitychange', this._onVisibilityChange);
        }

        this._bindPointerEvents();
        this._bindResizeEvent();
        this._startClockTimer();
    }

    _formatClock() {
        const d = new Date();
        const hh = String(d.getHours()).padStart(2, '0');
        const mm = String(d.getMinutes()).padStart(2, '0');
        return `${hh}:${mm}`;
    }

    _startClockTimer() {
        if (this._clockTimer !== null) return;
        this._clockTimer = setInterval(() => {
            if (this._paused) return;
            const next = this._formatClock();
            if (next !== this._lastClockLabel) {
                this._lastClockLabel = next;
                if (this.renderer && '_dirty' in this.renderer) {
                    this.renderer._dirty = true;
                }
                this._scheduleRender();
            }
        }, 20000);
    }

    _stopClockTimer() {
        if (this._clockTimer !== null) {
            clearInterval(this._clockTimer);
            this._clockTimer = null;
        }
    }

    _notifyBridge(method, ...args) {
        const bridge = typeof window !== 'undefined' ? window.AndroidBridge : null;
        if (bridge && typeof bridge[method] === 'function') {
            bridge[method](...args);
        }
    }

    _selectRendererKey(width, mode) {
        if (mode === 'ribbon' || mode === 'scroll') return 'ribbon';
        if (width < 680) return 'mobile';
        if (mode === 'desk') return 'desk';
        return 'spread';
    }

    _ensureRenderer(width, height, dpr) {
        const nextKey = this._selectRendererKey(width, this.settings.readingMode);
        if (this.renderer && this.rendererKey === nextKey) {
            this.renderer.setTheme(this.theme);
            if (typeof this.renderer.setPageMode === 'function') {
                this.renderer.setPageMode(this.settings.readingMode);
            }
            if (typeof this.renderer.setReadingRuler === 'function') {
                this.renderer.setReadingRuler(!!this.settings.readingRuler);
            }
            this.renderer.onResize(width, height, dpr);
            return;
        }

        if (this.renderer && typeof this.renderer.destroy === 'function') {
            this.renderer.destroy();
        }

        if (nextKey === 'ribbon') this.renderer = new RibbonRenderer();
        else if (nextKey === 'desk') this.renderer = new DeskRenderer();
        else if (nextKey === 'spread') this.renderer = new SpreadRenderer();
        else this.renderer = new MobilePageRenderer();

        this.rendererKey = nextKey;
        this.renderer.mount(this.canvas, this.paginator, this.theme, {
            onPageChange: () => {
                this._syncVisibleVocab();
                this._emitPosition();
            },
            onChapterEdge: (dir) => {
                this.flushVocabExposures();
                this._notifyBridge('onChapterEdge', dir);
            },
            onFootnoteClick: (fn) => {
                const id = typeof fn === 'string' ? fn : (fn?.noteId || '');
                this._notifyBridge('onFootnoteClick', id);
            },
            onToggleChrome: () => this._notifyBridge('onToggleChrome'),
            onNeedRender: () => this._scheduleRender(),
            onSelectionComplete: (payload) => this._emitSelection(payload),
            onSelectionClear: () => this._notifyBridge('onSelectionChanged', ''),
            onAnnotationClick: (ann) => this._emitAnnotationClick(ann),
            onVocabClick: (hit) => this._emitVocabSpotClick(hit),
            onSelectionHaptic: () => this._notifyBridge('onSelectionHaptic'),
        });
        if (typeof this.renderer.setPageMode === 'function') {
            this.renderer.setPageMode(this.settings.readingMode);
        }
        if (typeof this.renderer.setReadingRuler === 'function') {
            this.renderer.setReadingRuler(!!this.settings.readingRuler);
        }
        this.renderer.onResize(width, height, dpr);
    }

    _viewportMetrics() {
        const rect = this.canvas.getBoundingClientRect();
        const width = Math.max(300, Math.round(rect.width || window.innerWidth || 360));
        const height = Math.max(360, Math.round(rect.height || window.innerHeight || 640));
        const dpr = Math.max(1, Math.min(2.5, window.devicePixelRatio || 1));

        const targetW = Math.round(width * dpr);
        const targetH = Math.round(height * dpr);
        if (this.canvas.width !== targetW || this.canvas.height !== targetH) {
            this.canvas.width = targetW;
            this.canvas.height = targetH;
        }
        return { width, height, dpr };
    }

    setCustomFonts(fontsJson) {
        let fonts = [];
        try {
            fonts = typeof fontsJson === 'string' ? JSON.parse(fontsJson) : fontsJson;
        } catch (_) {
            fonts = [];
        }
        let styleEl = document.getElementById('custom-fonts-style');
        if (!styleEl) {
            styleEl = document.createElement('style');
            styleEl.id = 'custom-fonts-style';
            document.head.appendChild(styleEl);
        }
        if (!Array.isArray(fonts) || fonts.length === 0) {
            styleEl.textContent = '';
            return;
        }
        styleEl.textContent = fonts
            .map((f) => {
                const fam = String(f.family || f.name || '').replace(/["\\]/g, '');
                const url = String(f.url || '');
                const fmt = f.format ? ` format('${f.format}')` : '';
                if (!fam || !url) return '';
                return `@font-face { font-family: "${fam}"; src: url("${url}")${fmt}; font-display: swap; }`;
            })
            .filter(Boolean)
            .join('\n');
        this.paginator.clearMetricsCache();
    }

    _parseAnnotationsPayload(annotationsJson) {
        if (!annotationsJson) return;
        try {
            const parsed = typeof annotationsJson === 'string' ? JSON.parse(annotationsJson) : annotationsJson;
            if (parsed && typeof parsed === 'object') {
                if (Array.isArray(parsed.quotes)) {
                    this.bookQuotes = parsed.quotes;
                }
                if (Array.isArray(parsed.tagAnchors)) {
                    this.bookTagAnchors = parsed.tagAnchors;
                }
            }
        } catch (err) {
            console.error('AndroidReaderHost._parseAnnotationsPayload failed:', err);
        }
    }

    _syncChapterAnnotations() {
        if (!this.chapter || !this.paginator) return;
        const cleanIdx = this.paginator.getCleanTextIndex();
        const chIdx = this.chapter.index || 0;
        const annotations = [];

        for (const q of this.bookQuotes || []) {
            if (!q || q.chapterIdx !== chIdx || (q.kind && q.kind !== 'quote')) continue;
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

        for (const t of this.bookTagAnchors || []) {
            if (!t || t.anchorChapterIdx !== chIdx) continue;
            const range = resolveQuoteRangeInChapter(cleanIdx, t);
            if (range && range.endChar > range.startChar) {
                annotations.push({
                    id: `t:${t.id}`,
                    kind: 'tag_anchor',
                    role: '',
                    startChar: range.startChar,
                    endChar: range.endChar,
                    label: t.name || '',
                    item: t,
                });
            }
        }

        this.paginator.setAnnotations(annotations);
        if (this.renderer && '_dirty' in this.renderer) {
            this.renderer._dirty = true;
        }
    }

    _ensureExposureTracker(bookFileHash, bookFileMd5) {
        const nextHash = String(bookFileHash || '').trim().toLowerCase();
        const nextMd5 = String(bookFileMd5 || '').trim().toLowerCase();
        if (
            this.exposureTracker &&
            this.exposureTracker.bookFileHash === nextHash &&
            this.exposureTracker.bookFileMd5 === nextMd5
        ) {
            return;
        }
        if (this.exposureTracker) {
            this.exposureTracker.flushAll(Date.now());
        }
        this.bookFileHash = nextHash;
        this.bookFileMd5 = nextMd5;
        this.exposureTracker = new VocabExposureTracker({
            bookFileHash: nextHash,
            bookFileMd5: nextMd5,
            onFlush: (events) => this._emitVocabExposures(events),
        });
    }

    _parseLanguagePayload(languageJson) {
        if (languageJson === undefined || languageJson === null || languageJson === '') return;
        try {
            const parsed = typeof languageJson === 'string' ? JSON.parse(languageJson) : languageJson;
            if (!parsed || typeof parsed !== 'object') return;
            if (typeof parsed.enabled === 'boolean') {
                this.languageEnabled = parsed.enabled;
            }
            if (typeof parsed.densityPreset === 'string' && parsed.densityPreset.trim()) {
                this.languageDensity = parsed.densityPreset.trim().toLowerCase();
            }
            const nextHash = parsed.bookFileHash !== undefined ? parsed.bookFileHash : this.bookFileHash;
            const nextMd5 = parsed.bookFileMd5 !== undefined ? parsed.bookFileMd5 : this.bookFileMd5;
            this._ensureExposureTracker(nextHash, nextMd5);
            if (Array.isArray(parsed.entries)) {
                this.chapterLanguageEntries = parsed.entries;
            }
        } catch (err) {
            console.error('AndroidReaderHost._parseLanguagePayload failed:', err);
        }
    }

    _applyChapterLanguageEntries() {
        if (!this.paginator) return;
        const entries = this.languageEnabled ? (this.chapterLanguageEntries || []) : [];
        this.paginator.setLanguageEntries(entries, this.languageDensity);
        if (this.renderer && '_dirty' in this.renderer) {
            this.renderer._dirty = true;
        }
    }

    _syncVisibleVocab() {
        if (!this.exposureTracker || !this.paginator || !this.renderer) return;
        if (!this.languageEnabled) {
            this.exposureTracker.flushAll(Date.now());
            return;
        }
        const visiblePages =
            typeof this.renderer.getVisiblePageIndices === 'function'
                ? this.renderer.getVisiblePageIndices()
                : [this.renderer.getCurrentPageIndex()];
        const entries = [];
        const seen = new Set();
        for (const pIdx of visiblePages) {
            if (typeof this.paginator.getPageVocabEntries !== 'function') continue;
            for (const entry of this.paginator.getPageVocabEntries(pIdx)) {
                if (entry && entry.entryId && !seen.has(entry.entryId)) {
                    seen.add(entry.entryId);
                    entries.push(entry);
                }
            }
        }
        this.exposureTracker.setVisibleEntries(entries, Date.now());
    }

    flushVocabExposures() {
        if (!this.exposureTracker) return;
        this.exposureTracker.flushAll(Date.now());
    }

    async setLanguageConfig(configJson) {
        try {
            const saved = this.chapter && this.renderer ? this._captureSavedPosition() : null;
            this._parseLanguagePayload(configJson);
            if (!this.chapter || !this.renderer) return;
            this._applyChapterLanguageEntries();
            const { width, height, dpr } = this._viewportMetrics();
            this._ensureRenderer(width, height, dpr);
            const layout = this.renderer.getPageLayout(width, height, this.settings);
            this.paginator.paginate(this.chapter, layout, this.settings, this.chapter?.bookTitle || '');
            const offset = saved
                ? resolveRestoreCharOffset(
                    this.paginator.getCleanTextIndex(),
                    saved,
                    this.chapter,
                    this.chapter?.totalChars || 0
                )
                : 0;
            this.renderer.goToPage(this.paginator.findPageByCharOffset(offset));
            this._syncVisibleVocab();
            this._scheduleRender();
            this._emitPosition();
        } catch (err) {
            console.error('AndroidReaderHost.setLanguageConfig failed:', err);
        }
    }

    async setChapterLanguageLayer(layerJson) {
        return this.setLanguageConfig(layerJson);
    }

    setBookAnnotations(annotationsJson) {
        this._parseAnnotationsPayload(annotationsJson);
        this._syncChapterAnnotations();
        if (this.chapter && this.renderer) {
            const saved = this._captureSavedPosition();
            const { width, height, dpr } = this._viewportMetrics();
            this._ensureRenderer(width, height, dpr);
            const layout = this.renderer.getPageLayout(width, height, this.settings);
            this.paginator.paginate(this.chapter, layout, this.settings, this.chapter?.bookTitle || '');
            const offset = resolveRestoreCharOffset(
                this.paginator.getCleanTextIndex(),
                saved,
                this.chapter,
                this.chapter?.totalChars || 0
            );
            this.renderer.goToPage(this.paginator.findPageByCharOffset(offset));
        }
        this._syncVisibleVocab();
        this._scheduleRender();
    }

    clearSelection() {
        if (!this.renderer) return;
        this.renderer.clearSelection?.();
        this._scheduleRender();
    }

    flashRange(startChar, endChar) {
        if (!this.renderer) return;
        this.renderer.flashRange?.(startChar, endChar);
        this._scheduleRender();
    }

    jumpToTarget(targetJson) {
        if (!this.chapter || !this.paginator || !this.renderer || !targetJson) return;
        let target;
        try {
            target = typeof targetJson === 'string' ? JSON.parse(targetJson) : targetJson;
        } catch (_) {
            return;
        }
        if (!target) return;
        this.renderer.clearSelection?.();
        const cleanIdx = this.paginator.getCleanTextIndex();
        const range = resolveQuoteRangeInChapter(cleanIdx, target);
        const offset = range ? range.startChar : Number(target.charOffset || 0);
        const pageIdx = this.paginator.findPageByCharOffset(offset);
        this.renderer.goToPage(pageIdx);
        if (range && range.endChar > range.startChar) {
            this.renderer.flashRange?.(range.startChar, range.endChar);
        }
        this._syncVisibleVocab();
        this._scheduleRender();
        this._emitPosition();
    }

    async loadChapter(chapterJson, settingsJson, restoreJson, annotationsJson, languageJson) {
        try {
            this.flushVocabExposures();
            const chapter = typeof chapterJson === 'string' ? JSON.parse(chapterJson) : chapterJson;
            if (settingsJson) {
                const parsedSettings = typeof settingsJson === 'string' ? JSON.parse(settingsJson) : settingsJson;
                this.settings = { ...this.settings, ...parsedSettings };
            }
            if (annotationsJson) {
                this._parseAnnotationsPayload(annotationsJson);
            }
            if (languageJson !== undefined && languageJson !== null && languageJson !== '') {
                this._parseLanguagePayload(languageJson);
            } else {
                this.chapterLanguageEntries = [];
            }
            const restore = restoreJson
                ? (typeof restoreJson === 'string' ? JSON.parse(restoreJson) : restoreJson)
                : null;

            this.chapter = chapter;
            this.theme = resolveReaderTheme(this.settings);
            this.paginator.setChapter(chapter, chapter?.bookTitle || '');
            this._syncChapterAnnotations();
            this._applyChapterLanguageEntries();

            const { width, height, dpr } = this._viewportMetrics();
            this._lastViewportKey = `${width}x${height}@${dpr}`;
            this._ensureRenderer(width, height, dpr);
            await this.paginator.ensureFontsLoaded(this.settings);

            const layout = this.renderer.getPageLayout(width, height, this.settings);
            this.paginator.paginate(this.chapter, layout, this.settings, this.chapter?.bookTitle || '');

            const totalPages = this.paginator.getPageCount();
            let targetPage = 0;
            let flashRange = null;
            if (restore?.flashTarget) {
                const index = this.paginator.getCleanTextIndex();
                flashRange = resolveQuoteRangeInChapter(index, restore.flashTarget);
                if (flashRange) {
                    targetPage = this.paginator.findPageByCharOffset(flashRange.startChar);
                }
            } else if (restore?.goToEnd) {
                targetPage = Math.max(0, totalPages - 1);
            } else if (restore) {
                const index = this.paginator.getCleanTextIndex();
                const offset = resolveRestoreCharOffset(index, restore, chapter, chapter?.totalChars || 0);
                targetPage = this.paginator.findPageByCharOffset(offset);
            }

            this.renderer.goToPage(targetPage);
            if (flashRange && flashRange.endChar > flashRange.startChar) {
                this.renderer.flashRange?.(flashRange.startChar, flashRange.endChar);
            }
            this._syncVisibleVocab();
            this._scheduleRender();
            this._emitPosition();
        } catch (err) {
            console.error('AndroidReaderHost.loadChapter failed:', err);
        }
    }

    async applySettings(settingsJson) {
        try {
            const parsed = typeof settingsJson === 'string' ? JSON.parse(settingsJson) : settingsJson;
            const saved = this._captureSavedPosition();
            this.settings = { ...this.settings, ...parsed };
            this.theme = resolveReaderTheme(this.settings);
            this.paginator.clearMetricsCache();

            if (!this.chapter) return;

            const { width, height, dpr } = this._viewportMetrics();
            this._lastViewportKey = `${width}x${height}@${dpr}`;
            this._ensureRenderer(width, height, dpr);
            await this.paginator.ensureFontsLoaded(this.settings);

            const layout = this.renderer.getPageLayout(width, height, this.settings);
            this.paginator.paginate(this.chapter, layout, this.settings, this.chapter?.bookTitle || '');

            const offset = resolveRestoreCharOffset(
                this.paginator.getCleanTextIndex(),
                saved,
                this.chapter,
                this.chapter?.totalChars || 0
            );
            const pageIdx = this.paginator.findPageByCharOffset(offset);
            this.renderer.goToPage(pageIdx);
            this._syncVisibleVocab();
            this._scheduleRender();
            this._emitPosition();
        } catch (err) {
            console.error('AndroidReaderHost.applySettings failed:', err);
        }
    }

    nextPage() {
        if (!this.renderer) return;
        this.renderer.nextPage();
        this._scheduleRender();
    }

    prevPage() {
        if (!this.renderer) return;
        this.renderer.prevPage();
        this._scheduleRender();
    }

    goToPage(pageIdx) {
        if (!this.renderer) return;
        this.renderer.goToPage(pageIdx);
        this._syncVisibleVocab();
        this._scheduleRender();
        this._emitPosition();
    }

    goToCharOffset(offset) {
        if (!this.renderer) return;
        const pageIdx = this.paginator.findPageByCharOffset(offset || 0);
        this.renderer.goToPage(pageIdx);
        this._syncVisibleVocab();
        this._scheduleRender();
        this._emitPosition();
    }

    _captureSavedPosition() {
        if (!this.chapter || !this.renderer) {
            return { chapterIdx: 0, charOffset: 0, textAnchor: null, progressPercent: 0 };
        }
        const pageIdx = this.renderer.getCurrentPageIndex();
        const page = this.paginator.getPage(pageIdx);
        const charOffset = page?.startChar ?? 0;
        const selector = buildTextQuoteSelector(this.paginator.cleanCodePoints, charOffset);
        const chapterLen = Math.max(1, this.paginator.cleanCodePoints.length);
        const totalChars = Math.max(1, this.chapter.totalChars || chapterLen);
        const absChar = (this.chapter.startChar || 0) + charOffset;
        const progressPercent = Math.max(0, Math.min(100, (absChar * 100) / totalChars));

        return {
            chapterIdx: this.chapter.index || 0,
            charOffset,
            textAnchor: selector,
            progressPercent,
            pageIndex: pageIdx,
            totalPages: this.paginator.getPageCount(),
            statusLabel: this.renderer.getStatusLabel(),
        };
    }

    capturePositionJson() {
        return JSON.stringify(this._captureSavedPosition());
    }

    _emitPosition() {
        this._notifyBridge('onPositionChanged', this.capturePositionJson());
    }

    _emitSelection(payload) {
        if (!payload || !payload.text || !this.chapter) {
            this._notifyBridge('onSelectionChanged', '');
            return;
        }
        const cleanIdx = this.paginator.getCleanTextIndex();
        const textAnchorJson = buildSelectionTextQuoteSelector(
            cleanIdx.cleanCodePoints,
            payload.startChar,
            payload.endChar
        );
        const { contextBefore, contextAfter } = extractSentenceContext(
            cleanIdx.cleanCodePoints,
            payload.startChar,
            payload.endChar
        );
        const chapterLen = Math.max(1, cleanIdx.totalCleanLen);
        const totalChars = Math.max(1, this.chapter.totalChars || chapterLen);
        const absChar = (this.chapter.startChar || 0) + payload.startChar;
        const progressPercent = Number(Math.max(0, Math.min(100, (absChar * 100) / totalChars)).toFixed(2));

        const canvasRect = this.canvas.getBoundingClientRect();
        const cTop = canvasRect.top || 0;
        const cHeight = Math.max(1, canvasRect.height || window.innerHeight || 1);
        const topRatio = payload.clientRect
            ? Math.max(0, Math.min(1, (payload.clientRect.top - cTop) / cHeight))
            : 0.4;
        const bottomRatio = payload.clientRect
            ? Math.max(0, Math.min(1, (payload.clientRect.bottom - cTop) / cHeight))
            : 0.5;

        this._notifyBridge(
            'onSelectionChanged',
            JSON.stringify({
                chapterIdx: this.chapter.index || 0,
                startChar: payload.startChar,
                endChar: payload.endChar,
                text: payload.text,
                textAnchorJson,
                contextBefore,
                contextAfter,
                progressPercent,
                topRatio,
                bottomRatio,
            })
        );
    }

    _emitAnnotationClick(ann) {
        if (!ann || !ann.item) return;
        this._notifyBridge(
            'onAnnotationClick',
            JSON.stringify({
                kind: ann.kind || 'quote',
                id: Number(ann.item.id || 0),
                chapterIdx: this.chapter?.index || 0,
                startChar: ann.startChar || 0,
                endChar: ann.endChar || 0,
            })
        );
    }

    _emitVocabSpotClick(hit) {
        if (!hit || !hit.entry) return;
        const entry = hit.entry;
        const entryId = String(entry.entryId || '').trim();
        if (entryId && this.exposureTracker) {
            this.exposureTracker.markHintUsed(entryId);
        }
        const targetText = String(entry.targetText || '').replace(/\u00AD/g, '').trim();
        const displayText = String(entry.displayText || targetText).replace(/\u00AD/g, '').trim();
        const gloss = entry.gloss || {};
        this._notifyBridge(
            'onVocabSpotClick',
            JSON.stringify({
                entryId,
                lemma: String(entry.lemma || '').trim().toLowerCase(),
                displayText,
                targetText,
                sourceText: String(entry.sourceText || '').trim(),
                ru: String(gloss.ru || entry.sourceText || '').trim(),
                hint: String(gloss.hint || '').trim(),
                ipa: String(gloss.ipa || '').trim(),
                bookFileHash: this.bookFileHash,
                bookFileMd5: this.bookFileMd5,
                chapterIdx: this.chapter?.index || 0,
            })
        );
    }

    _emitVocabExposures(events) {
        if (!Array.isArray(events) || events.length === 0) return;
        this._notifyBridge('onVocabExposures', JSON.stringify(events));
    }

    _handleBackgroundLoaded() {
        if (!this.renderer) return;
        if ('_dirty' in this.renderer) {
            this.renderer._dirty = true;
        }
        this._scheduleRender();
    }

    async _handleAssetLoaded() {
        if (!this.chapter || !this.renderer) return;
        const saved = this._captureSavedPosition();
        const { width, height } = this._viewportMetrics();
        const layout = this.renderer.getPageLayout(width, height, this.settings);
        this.paginator.paginate(this.chapter, layout, this.settings, this.chapter?.bookTitle || '');
        const offset = resolveRestoreCharOffset(
            this.paginator.getCleanTextIndex(),
            saved,
            this.chapter,
            this.chapter?.totalChars || 0
        );
        this.renderer.goToPage(this.paginator.findPageByCharOffset(offset));
        this._syncVisibleVocab();
        this._scheduleRender();
    }

    _isRendererDirty() {
        if (!this.renderer) return false;
        return typeof this.renderer.isDirty === 'function'
            ? this.renderer.isDirty()
            : !!this.renderer._dirty;
    }

    _scheduleRender() {
        if (this._paused) return;
        if (this._rafId !== null) return;
        this._lastFrameTs = performance.now();
        const tick = (now) => {
            const dt = Math.min(0.05, Math.max(0.001, (now - this._lastFrameTs) / 1000));
            this._lastFrameTs = now;
            try {
                if (this.renderer) {
                    if (typeof this.renderer.update === 'function') {
                        this.renderer.update(dt);
                    }
                    this.renderer.render(dt);
                    if (this._isRendererDirty()) {
                        this._rafId = requestAnimationFrame(tick);
                        return;
                    }
                }
            } catch (err) {
                console.error('AndroidReaderHost render tick failed:', err);
                this._rafId = null;
                return;
            }
            this._rafId = null;
        };
        this._rafId = requestAnimationFrame(tick);
    }

    pause() {
        this._paused = true;
        this.flushVocabExposures();
        this._stopClockTimer();
        if (this._rafId !== null) {
            cancelAnimationFrame(this._rafId);
            this._rafId = null;
        }
        if (this._resizeTimer !== null) {
            clearTimeout(this._resizeTimer);
            this._resizeTimer = null;
        }
    }

    resume() {
        this._paused = false;
        this._lastClockLabel = this._formatClock();
        this._startClockTimer();
        if (this.chapter && this.renderer) {
            if ('_dirty' in this.renderer) {
                this.renderer._dirty = true;
            }
            this._syncVisibleVocab();
            this._scheduleRender();
        }
    }

    trimMemory() {
        if (this.paginator) {
            this.paginator.trimMemory();
        }
    }

    destroy() {
        this.pause();
        this.trimMemory();
        if (typeof document !== 'undefined' && this._onVisibilityChange) {
            document.removeEventListener('visibilitychange', this._onVisibilityChange);
        }
        if (typeof window !== 'undefined' && this._onResize) {
            window.removeEventListener('resize', this._onResize);
        }
        if (this.paginator) {
            this.paginator.destroy();
        }
    }

    _bindPointerEvents() {
        const toLocal = (clientX, clientY) => {
            const rect = this.canvas.getBoundingClientRect();
            return { x: clientX - rect.left, y: clientY - rect.top };
        };

        this.canvas.addEventListener('pointerdown', (e) => {
            if (!this.renderer) return;
            if (this._activePointerId !== null && this._activePointerId !== e.pointerId) return;
            this._activePointerId = e.pointerId;
            try {
                this.canvas.setPointerCapture?.(e.pointerId);
            } catch (_) {}
            if (this.rendererKey === 'mobile') {
                const pt = toLocal(e.clientX, e.clientY);
                this.renderer.onPointerDown(pt.x, pt.y);
            } else {
                this.renderer.onPointerDown(e);
            }
            if (this._isRendererDirty()) this._scheduleRender();
        });

        this.canvas.addEventListener('pointermove', (e) => {
            if (!this.renderer) return;
            if (this._activePointerId !== null && e.pointerId !== this._activePointerId) return;
            if (this.rendererKey === 'mobile') {
                const pt = toLocal(e.clientX, e.clientY);
                this.renderer.onPointerMove(pt.x, pt.y);
            } else {
                this.renderer.onPointerMove(e);
            }
            if (this._isRendererDirty()) this._scheduleRender();
        });

        const finishPointer = (e, isCancel) => {
            if (!this.renderer) return;
            if (this._activePointerId !== null && e.pointerId !== this._activePointerId) return;
            this._activePointerId = null;
            try {
                if (this.canvas.hasPointerCapture?.(e.pointerId)) {
                    this.canvas.releasePointerCapture(e.pointerId);
                }
            } catch (_) {}
            if (isCancel && typeof this.renderer.onPointerCancel === 'function') {
                this.renderer.onPointerCancel();
            } else if (this.rendererKey === 'mobile') {
                const pt = toLocal(e.clientX, e.clientY);
                this.renderer.onPointerUp(pt.x, pt.y);
            } else {
                this.renderer.onPointerUp(e);
            }
            this._scheduleRender();
        };
        this.canvas.addEventListener('pointerup', (e) => finishPointer(e, false));
        this.canvas.addEventListener('pointercancel', (e) => finishPointer(e, true));
    }

    _bindResizeEvent() {
        this._onResize = () => {
            if (this._resizeTimer) clearTimeout(this._resizeTimer);
            this._resizeTimer = setTimeout(async () => {
                this._resizeTimer = null;
                if (!this.chapter || this._paused) return;
                const { width, height, dpr } = this._viewportMetrics();
                const viewportKey = `${width}x${height}@${dpr}`;
                if (viewportKey === this._lastViewportKey) return;
                this._lastViewportKey = viewportKey;

                const saved = this._captureSavedPosition();
                this._ensureRenderer(width, height, dpr);
                const layout = this.renderer.getPageLayout(width, height, this.settings);
                this.paginator.paginate(this.chapter, layout, this.settings, this.chapter?.bookTitle || '');
                const offset = resolveRestoreCharOffset(
                    this.paginator.getCleanTextIndex(),
                    saved,
                    this.chapter,
                    this.chapter?.totalChars || 0
                );
                this.renderer.goToPage(this.paginator.findPageByCharOffset(offset));
                this._syncVisibleVocab();
                this._scheduleRender();
                this._emitPosition();
            }, 90);
        };
        window.addEventListener('resize', this._onResize);
    }

    markReady() {
        if (this._isReady) return;
        this._isReady = true;
        this._notifyBridge('onReady');
    }
}

export function initAndroidReaderHost() {
    if (typeof document === 'undefined') return null;
    const canvas = document.getElementById('reader-canvas');
    if (!canvas) return null;
    const host = new AndroidReaderHost(canvas);
    window.MyReaderHost = host;
    host.markReady();
    return host;
}
