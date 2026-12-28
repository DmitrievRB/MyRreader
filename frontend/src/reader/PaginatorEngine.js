import flourishLeftUrl from '../assets/images/series-flourish-left.png';
import flourishRightUrl from '../assets/images/series-flourish-right.png';
import { drawPageBackground, getPageBackgroundVersion } from './theme.js';
import { resolveQuoteRangeInChapter } from '../textAnchor.js';

const SOFT_HYPHEN = '\u00AD';
const SOFT_HYPHEN_CP = 0x00ad;
const MAX_CACHE_ENTRIES = 18;
const MAX_WIDTH_CACHE_ENTRIES = 8000;
const LANG_MVP_MAX_STAGE = 2;
const LANG_MIN_LEMMA_GAP_CHARS = 350;
const LANG_DENSITY_RATIOS = {
    light: 0.01,
    base: 0.02,
    dense: 0.035,
};

function normalizeLangDensity(preset) {
    if (preset === 'light' || preset === 'dense') return preset;
    return 'base';
}

function normalizeLangLemma(entry, displayText) {
    return String(entry?.lemma || displayText || '')
        .replace(/\u00AD/g, '')
        .trim()
        .toLowerCase();
}

function matchSourceCapitalization(sourceText, displayText) {
    const src = String(sourceText || '').trim();
    const dst = String(displayText || '');
    if (!src || !dst) return dst;
    const srcFirst = Array.from(src)[0];
    const dstFirst = Array.from(dst)[0];
    if (!srcFirst || !dstFirst) return dst;
    const srcIsUpper =
        srcFirst !== srcFirst.toLocaleLowerCase('ru-RU') &&
        srcFirst === srcFirst.toLocaleUpperCase('ru-RU');
    if (srcIsUpper) {
        return dstFirst.toLocaleUpperCase('en-US') + dst.slice(dstFirst.length);
    }
    return dst;
}

function countChapterWords(cleanText) {
    if (!cleanText) return 0;
    const matches = cleanText.match(/[\p{L}\p{N}]+/gu);
    return matches ? matches.length : 0;
}

function rangesOverlap(aStart, aEnd, bStart, bEnd) {
    return aStart < bEnd && aEnd > bStart;
}

function sliceRawByCleanRange(raw, segCleanStart, fromClean, toClean) {
    if (!raw || toClean <= fromClean) return '';
    let cleanPos = segCleanStart;
    let out = '';
    for (let i = 0; i < raw.length; ) {
        const cp = raw.codePointAt(i);
        const step = cp > 0xffff ? 2 : 1;
        const ch = raw.slice(i, i + step);
        if (cp === SOFT_HYPHEN_CP) {
            if (cleanPos > fromClean && cleanPos < toClean) {
                out += ch;
            }
        } else {
            if (cleanPos >= fromClean && cleanPos < toClean) {
                out += ch;
            }
            cleanPos++;
            if (cleanPos >= toClean) break;
        }
        i += step;
    }
    return out;
}

export class PaginatorEngine {
    constructor({ onAssetLoaded, onBackgroundLoaded, maxCacheEntries } = {}) {
        this.onAssetLoaded = onAssetLoaded || null;
        this.onBackgroundLoaded = onBackgroundLoaded || null;
        this.maxCacheEntries = maxCacheEntries || MAX_CACHE_ENTRIES;
        this.chapter = null;
        this.bookTitle = '';
        this.blocks = [];
        this.cleanCodePoints = [];
        this.cleanText = '';
        this.pages = [];
        this.layout = null;
        this.settings = null;
        this.imageMap = new Map();
        this.annotations = [];
        this.languageEntries = [];
        this.languageDensity = 'base';
        this.activeLanguageSpans = [];
        this._languageVersion = 0;
        this._chapterWordCount = 0;
        this._footnoteRanges = [];
        this._headingRanges = [];
        this.canvasCache = new Map(); // key -> OffscreenCanvas | HTMLCanvasElement
        this.widthCache = new Map(); // `${font}|${word}` -> number
        this._measureCanvas = document.createElement('canvas');
        this._measureCtx = this._measureCanvas.getContext('2d');
        this._destroyed = false;
        this._flourishes = this._initFlourishes();
        this._tintedFlourishes = new Map();
    }

    _getTintedFlourish(key, color) {
        const img = this._flourishes?.[key];
        if (!img || !img.naturalWidth || !img.naturalHeight) return null;
        if (typeof document === 'undefined') return img;
        const cacheKey = `${key}:${color}`;
        if (this._tintedFlourishes.has(cacheKey)) {
            return this._tintedFlourishes.get(cacheKey);
        }
        const c = document.createElement('canvas');
        c.width = img.naturalWidth;
        c.height = img.naturalHeight;
        const cctx = c.getContext('2d');
        if (!cctx) return img;
        cctx.drawImage(img, 0, 0);
        cctx.globalCompositeOperation = 'source-in';
        cctx.fillStyle = color;
        cctx.fillRect(0, 0, c.width, c.height);
        if (this._tintedFlourishes.size >= 16) {
            this._tintedFlourishes.clear();
        }
        this._tintedFlourishes.set(cacheKey, c);
        return c;
    }

    _initFlourishes() {
        const res = { left: null, right: null };
        if (typeof Image === 'undefined') return res;
        const loadOne = (url, key) => {
            const img = new Image();
            img.onload = () => {
                res[key] = img;
                if (!this._destroyed) {
                    this.invalidateCache();
                    if (typeof this.onAssetLoaded === 'function') {
                        this.onAssetLoaded();
                    }
                }
            };
            img.src = url;
        };
        loadOne(flourishLeftUrl, 'left');
        loadOne(flourishRightUrl, 'right');
        return res;
    }

    setChapter(chapter, bookTitle = '') {
        this.chapter = chapter || null;
        this.bookTitle = bookTitle || '';
        this.invalidateCache();
        this.imageMap.clear();
        this.annotations = [];
        this.languageEntries = [];
        this.activeLanguageSpans = [];
        this._languageVersion++;
        this._chapterWordCount = 0;
        this._footnoteRanges = [];
        this._headingRanges = [];
        this.blocks = [];
        this.cleanCodePoints = [];
        this.cleanText = '';
        this.pages = [];
        if (!chapter || !chapter.html) {
            return;
        }
        const parsed = this._parseChapterBlocks(chapter.html);
        this.blocks = parsed.blocks;
        this.cleanCodePoints = parsed.cleanCodePoints;
        this.cleanText = parsed.cleanCodePoints.join('');
        this._chapterWordCount = countChapterWords(this.cleanText);
        this._footnoteRanges = parsed.footnoteRanges || [];
        this._headingRanges = parsed.headingRanges || [];
    }

    setAnnotations(annotations = []) {
        this.annotations = Array.isArray(annotations)
            ? annotations
                  .filter((a) => a && Number.isFinite(a.startChar) && Number.isFinite(a.endChar) && a.endChar > a.startChar)
                  .slice()
                  .sort((a, b) => a.startChar - b.startChar || (a.endChar - a.startChar) - (b.endChar - b.startChar))
            : [];
        this._rebuildActiveLanguageSpans();
        this.invalidateCache();
    }

    setLanguageEntries(entries = [], densityPreset = this.languageDensity) {
        this.languageEntries = Array.isArray(entries) ? entries.slice() : [];
        this.languageDensity = normalizeLangDensity(densityPreset);
        this._rebuildActiveLanguageSpans();
        this.invalidateCache();
        return this.activeLanguageSpans;
    }

    setLanguageDensity(densityPreset) {
        const next = normalizeLangDensity(densityPreset);
        if (next === this.languageDensity) return this.activeLanguageSpans;
        this.languageDensity = next;
        this._rebuildActiveLanguageSpans();
        this.invalidateCache();
        return this.activeLanguageSpans;
    }

    getActiveLanguageSpans() {
        return this.activeLanguageSpans;
    }

    _rebuildActiveLanguageSpans() {
        this.activeLanguageSpans = [];
        this._languageVersion++;
        if (!this.cleanCodePoints.length || !this.languageEntries.length) {
            return;
        }
        const ratio = LANG_DENSITY_RATIOS[this.languageDensity] ?? LANG_DENSITY_RATIOS.base;
        const cap = this._chapterWordCount >= 6 ? Math.max(1, Math.round(this._chapterWordCount * ratio)) : 0;
        if (cap <= 0) {
            return;
        }

        const cleanIdx = this.getCleanTextIndex();
        const candidates = [];
        for (const entry of this.languageEntries) {
            if (!entry || !entry.entryId) continue;
            const stage = Number(entry.stage ?? 1);
            if (!Number.isFinite(stage) || stage > LANG_MVP_MAX_STAGE) continue;

            const rawDisplay = String(entry.targetText || '').replace(/\u00AD/g, '').trim();
            if (!rawDisplay) continue;
            const displayText = matchSourceCapitalization(entry.sourceText, rawDisplay);

            // Strict anchor resolution: reject approx: true entries
            const range = resolveQuoteRangeInChapter(cleanIdx, entry, { strict: true });
            if (!range || range.approx || range.endChar <= range.startChar) continue;

            // Strict layer priority: footnotes/headings > quotes > tag_anchor > language layer
            if (this._footnoteRanges.some((r) => rangesOverlap(range.startChar, range.endChar, r.startChar, r.endChar))) {
                continue;
            }
            if (this._headingRanges.some((r) => rangesOverlap(range.startChar, range.endChar, r.startChar, r.endChar))) {
                continue;
            }
            if (this.annotations.some((a) => rangesOverlap(range.startChar, range.endChar, a.startChar, a.endChar))) {
                continue;
            }

            candidates.push({
                ...entry,
                startChar: range.startChar,
                endChar: range.endChar,
                displayText,
                priority: Number.isFinite(Number(entry.priority)) ? Number(entry.priority) : 0,
            });
        }

        candidates.sort((a, b) => {
            if (b.priority !== a.priority) return b.priority - a.priority;
            return a.startChar - b.startChar;
        });

        const selected = [];
        const selectedByLemma = new Map();
        for (const cand of candidates) {
            if (selected.length >= cap) break;
            if (selected.some((s) => rangesOverlap(cand.startChar, cand.endChar, s.startChar, s.endChar))) {
                continue;
            }
            const normLemma = normalizeLangLemma(cand, cand.displayText);
            if (normLemma) {
                const prevSpans = selectedByLemma.get(normLemma) || [];
                const tooClose = prevSpans.some((s) => {
                    const gap = cand.startChar >= s.startChar ? cand.startChar - s.endChar : s.startChar - cand.endChar;
                    return gap < LANG_MIN_LEMMA_GAP_CHARS;
                });
                if (tooClose) continue;
                prevSpans.push({ startChar: cand.startChar, endChar: cand.endChar });
                selectedByLemma.set(normLemma, prevSpans);
            }
            selected.push(cand);
        }

        selected.sort((a, b) => a.startChar - b.startChar);
        this.activeLanguageSpans = selected;
    }

    getCleanTextIndex() {
        return {
            cleanText: this.cleanText,
            cleanCodePoints: this.cleanCodePoints,
            totalCleanLen: this.cleanCodePoints.length,
            nodes: [],
        };
    }

    getPageCount() {
        return Math.max(1, this.pages.length);
    }

    getPage(index) {
        if (this.pages.length === 0) return null;
        const idx = Math.max(0, Math.min(this.pages.length - 1, index));
        return this.pages[idx];
    }

    findPageByCharOffset(offset) {
        if (this.pages.length === 0) return 0;
        const target = Math.max(0, offset || 0);
        for (let i = 0; i < this.pages.length; i++) {
            const p = this.pages[i];
            if (target < p.endChar || i === this.pages.length - 1) {
                return i;
            }
        }
        return 0;
    }

    findPageByElementId(elementId) {
        if (!elementId || this.pages.length === 0) return -1;
        for (let i = 0; i < this.pages.length; i++) {
            if (this.pages[i].elementIds.has(elementId)) {
                return i;
            }
        }
        return -1;
    }

    hitTestFootnote(pageIndex, localX, localY) {
        const page = this.pages[pageIndex];
        if (!page || !page.footnotes || page.footnotes.length === 0) return null;
        for (const fn of page.footnotes) {
            if (
                localX >= fn.x - 4 &&
                localX <= fn.x + fn.w + 4 &&
                localY >= fn.y - 4 &&
                localY <= fn.y + fn.h + 4
            ) {
                return fn;
            }
        }
        return null;
    }

    hitTestAnnotation(pageIndex, localX, localY) {
        const page = this.pages[pageIndex];
        if (!page || !page.annotationHits || page.annotationHits.length === 0) return null;
        const matches = [];
        for (const hit of page.annotationHits) {
            if (
                localX >= hit.x - 2 &&
                localX <= hit.x + hit.w + 2 &&
                localY >= hit.y - 2 &&
                localY <= hit.y + hit.h + 3
            ) {
                matches.push(hit.ann);
            }
        }
        if (matches.length === 0) return null;
        // Prefer tag_anchor over quote if overlapping, or shortest span
        matches.sort((a, b) => {
            if (a.kind !== b.kind) {
                if (a.kind === 'tag_anchor') return -1;
                if (b.kind === 'tag_anchor') return 1;
            }
            return (a.endChar - a.startChar) - (b.endChar - b.startChar);
        });
        return matches[0];
    }

    hitTestVocab(pageIndex, localX, localY) {
        const page = this.pages[pageIndex];
        if (!page || !page.vocabHits || page.vocabHits.length === 0) return null;
        for (const hit of page.vocabHits) {
            if (
                localX >= hit.x - 2 &&
                localX <= hit.x + hit.w + 2 &&
                localY >= hit.y - 2 &&
                localY <= hit.y + hit.h + 3
            ) {
                return hit;
            }
        }
        return null;
    }

    getPageVocabEntries(pageIndex) {
        const page = this.pages[pageIndex];
        if (!page || !page.lines || page.lines.length === 0) return [];
        const seen = new Set();
        const out = [];
        for (const line of page.lines) {
            for (const run of line.runs) {
                if (run.vocabEntry && !seen.has(run.vocabEntry.entryId)) {
                    seen.add(run.vocabEntry.entryId);
                    out.push(run.vocabEntry);
                }
            }
        }
        return out;
    }

    _releaseCanvas(canvas) {
        if (!canvas) return;
        try {
            canvas.width = 0;
            canvas.height = 0;
        } catch (_) {
            // ignore
        }
    }

    invalidateCache() {
        for (const canvas of this.canvasCache.values()) {
            this._releaseCanvas(canvas);
        }
        this.canvasCache.clear();
    }

    clearMetricsCache() {
        this.widthCache.clear();
        this.invalidateCache();
    }

    trimMemory() {
        this.invalidateCache();
        this.widthCache.clear();
    }

    async ensureFontsLoaded(settings = {}) {
        if (typeof document === 'undefined' || !document.fonts || !document.fonts.load) return;
        const family = settings.fontFamily || 'Georgia, serif';
        const size = settings.fontSize || 18;
        const specs = [
            `normal 400 ${size}px ${family}`,
            `italic 400 ${size}px ${family}`,
            `normal 700 ${size}px ${family}`,
        ];
        try {
            await Promise.allSettled(specs.map((s) => document.fonts.load(s)));
        } catch (_) {
            // ignore font load errors for system fallbacks
        }
        this.widthCache.clear();
    }

    destroy() {
        this._destroyed = true;
        this.invalidateCache();
        this.widthCache.clear();
        this.imageMap.clear();
        this.pages = [];
        this.blocks = [];
    }

    _loadImage(src) {
        if (!src) return null;
        if (this.imageMap.has(src)) {
            return this.imageMap.get(src);
        }
        const entry = { img: new Image(), loaded: false, failed: false };
        entry.img.onload = () => {
            entry.loaded = true;
            if (!this._destroyed) {
                this.invalidateCache();
                if (typeof this.onAssetLoaded === 'function') {
                    this.onAssetLoaded();
                }
            }
        };
        entry.img.onerror = () => {
            entry.failed = true;
        };
        entry.img.src = src;
        this.imageMap.set(src, entry);
        return entry;
    }

    _parseChapterBlocks(html) {
        const container = document.createElement('div');
        container.innerHTML = html;

        const blocks = [];
        const cleanCodePoints = [];
        const footnoteRanges = [];
        const headingRanges = [];

        const appendCleanText = (str) => {
            const start = cleanCodePoints.length;
            for (let i = 0; i < str.length; ) {
                const cp = str.codePointAt(i);
                const step = cp > 0xffff ? 2 : 1;
                if (cp !== SOFT_HYPHEN_CP) {
                    cleanCodePoints.push(String.fromCodePoint(cp));
                }
                i += step;
            }
            return { start, end: cleanCodePoints.length };
        };

        const collectInline = (node, style, outSegments) => {
            if (node.nodeType === Node.TEXT_NODE) {
                const raw = node.nodeValue || '';
                if (!raw) return;
                const { start, end } = appendCleanText(raw);
                if (style.noteId && end > start) {
                    footnoteRanges.push({ startChar: start, endChar: end, noteId: style.noteId });
                }
                outSegments.push({
                    text: raw,
                    bold: style.bold,
                    italic: style.italic,
                    noteId: style.noteId,
                    href: style.href,
                    cleanStart: start,
                    cleanEnd: end,
                });
                return;
            }
            if (node.nodeType !== Node.ELEMENT_NODE) return;

            const tag = node.tagName.toLowerCase();
            if (tag === 'br') {
                outSegments.push({ text: '\n', bold: style.bold, italic: style.italic, noteId: '', href: '', cleanStart: cleanCodePoints.length, cleanEnd: cleanCodePoints.length });
                return;
            }
            if (tag === 'img') {
                const src = node.getAttribute('src') || '';
                if (src) {
                    this._loadImage(src);
                    outSegments.push({ isInlineImage: true, src, alt: node.getAttribute('alt') || '' });
                }
                return;
            }

            const nextStyle = {
                bold: style.bold || tag === 'strong' || tag === 'b' || tag === 'th',
                italic: style.italic || tag === 'em' || tag === 'i' || tag === 'cite',
                noteId: style.noteId || node.dataset?.noteId || '',
                href: style.href || (tag === 'a' ? node.getAttribute('href') || '' : ''),
            };

            if (tag === 'a' && !nextStyle.noteId && nextStyle.href.startsWith('#')) {
                if (node.classList.contains('fb2-note-link')) {
                    nextStyle.noteId = nextStyle.href.slice(1);
                }
            }

            for (const child of node.childNodes) {
                collectInline(child, nextStyle, outSegments);
            }
        };

        const processElement = (el, inheritedIds = []) => {
            const tag = el.tagName.toLowerCase();
            const ids = el.id ? [...inheritedIds, el.id] : inheritedIds;

            if (tag === 'img') {
                const src = el.getAttribute('src') || '';
                if (src) {
                    this._loadImage(src);
                    blocks.push({ type: 'image', src, alt: el.getAttribute('alt') || '', ids, startChar: cleanCodePoints.length, endChar: cleanCodePoints.length });
                }
                return;
            }

            if (el.classList.contains('fb2-empty-line')) {
                blocks.push({ type: 'spacer', ids, startChar: cleanCodePoints.length, endChar: cleanCodePoints.length });
                return;
            }

            const isHeading = /^h[1-6]$/.test(tag);
            const isLeafBlock =
                isHeading ||
                tag === 'p' ||
                tag === 'li' ||
                tag === 'pre' ||
                el.classList.contains('fb2-verse') ||
                el.classList.contains('fb2-text-author');

            if (isLeafBlock) {
                const segments = [];
                const blockStart = cleanCodePoints.length;
                collectInline(
                    el,
                    {
                        bold: isHeading,
                        italic: tag === 'em' || el.classList.contains('fb2-text-author'),
                        noteId: '',
                        href: '',
                    },
                    segments
                );

                // Extract standalone images if any, and text segments
                const textSegments = [];
                for (const seg of segments) {
                    if (seg.isInlineImage) {
                        if (textSegments.length > 0) {
                            blocks.push({
                                type: isHeading ? tag : el.classList.contains('fb2-text-author') ? 'author' : 'p',
                                segments: textSegments.splice(0),
                                ids,
                                startChar: blockStart,
                                endChar: cleanCodePoints.length,
                            });
                        }
                        blocks.push({ type: 'image', src: seg.src, alt: seg.alt, ids, startChar: cleanCodePoints.length, endChar: cleanCodePoints.length });
                    } else {
                        textSegments.push(seg);
                    }
                }

                if (textSegments.length > 0) {
                    let type = 'p';
                    if (isHeading) type = tag;
                    else if (el.classList.contains('fb2-text-author')) type = 'author';
                    else if (el.classList.contains('fb2-verse')) type = 'verse';
                    else if (tag === 'li') type = 'li';
                    else if (el.closest('blockquote, .fb2-epigraph, .fb2-cite')) type = 'quote';

                    if (isHeading && cleanCodePoints.length > blockStart) {
                        headingRanges.push({ startChar: blockStart, endChar: cleanCodePoints.length });
                    }
                    blocks.push({
                        type,
                        segments: textSegments,
                        ids,
                        startChar: blockStart,
                        endChar: cleanCodePoints.length,
                    });
                }
                return;
            }

            if (tag === 'table') {
                const rows = el.querySelectorAll('tr');
                rows.forEach((tr) => {
                    const rowStart = cleanCodePoints.length;
                    const segments = [];
                    collectInline(tr, { bold: false, italic: false, noteId: '', href: '' }, segments);
                    if (segments.length > 0) {
                        blocks.push({
                            type: 'quote',
                            segments,
                            ids,
                            startChar: rowStart,
                            endChar: cleanCodePoints.length,
                        });
                    }
                });
                return;
            }

            // Container element (div, section, blockquote, figure, ul, ol, etc.)
            let handledChildren = false;
            for (const child of el.childNodes) {
                if (child.nodeType === Node.ELEMENT_NODE) {
                    handledChildren = true;
                    processElement(child, ids);
                } else if (child.nodeType === Node.TEXT_NODE && (child.nodeValue || '').trim().length > 0) {
                    handledChildren = true;
                    const start = cleanCodePoints.length;
                    const raw = child.nodeValue || '';
                    appendCleanText(raw);
                    blocks.push({
                        type: el.closest('blockquote, .fb2-epigraph, .fb2-cite') ? 'quote' : 'p',
                        segments: [{ text: raw, bold: false, italic: false, noteId: '', href: '', cleanStart: start }],
                        ids,
                        startChar: start,
                        endChar: cleanCodePoints.length,
                    });
                }
            }

            if (!handledChildren && ids.length > 0) {
                blocks.push({ type: 'anchor', ids, startChar: cleanCodePoints.length, endChar: cleanCodePoints.length });
            }
        };

        for (const child of container.childNodes) {
            if (child.nodeType === Node.ELEMENT_NODE) {
                processElement(child, []);
            } else if (child.nodeType === Node.TEXT_NODE && (child.nodeValue || '').trim().length > 0) {
                const raw = child.nodeValue || '';
                const start = cleanCodePoints.length;
                appendCleanText(raw);
                blocks.push({
                    type: 'p',
                    segments: [{ text: raw, bold: false, italic: false, noteId: '', href: '', cleanStart: start }],
                    ids: [],
                    startChar: start,
                    endChar: cleanCodePoints.length,
                });
            }
        }

        return { blocks, cleanCodePoints, footnoteRanges, headingRanges };
    }

    _fontString(fontFamily, sizePx, bold = false, italic = false) {
        const weight = bold ? '700' : '400';
        const style = italic ? 'italic' : 'normal';
        return `${style} ${weight} ${sizePx}px ${fontFamily}`;
    }

    _measureWord(font, text) {
        const key = `${font}|${text}`;
        let w = this.widthCache.get(key);
        if (w !== undefined) return w;
        this._measureCtx.font = font;
        w = this._measureCtx.measureText(text).width;
        if (this.widthCache.size >= MAX_WIDTH_CACHE_ENTRIES) {
            this.widthCache.clear();
        }
        this.widthCache.set(key, w);
        return w;
    }

    _tokenizeBlock(block, fontFamily, baseSize) {
        const isHeading = /^h[1-6]$/.test(block.type);
        let size = baseSize;
        if (block.type === 'h1') size = Math.round(baseSize * 1.48);
        else if (block.type === 'h2') size = Math.round(baseSize * 1.3);
        else if (block.type === 'h3') size = Math.round(baseSize * 1.15);
        else if (block.type === 'h4' || block.type === 'h5' || block.type === 'h6') size = Math.round(baseSize * 1.06);
        else if (block.type === 'quote' || block.type === 'author') size = Math.round(baseSize * 0.94);

        const emitSegmentText = (raw, startCursor, seg, tokensOut) => {
            let cleanCursor = startCursor;
            const parts = raw.split(/(\n|[ \t\r\u00A0\u2002\u2003\u2009]+)/);
            for (const part of parts) {
                if (!part) continue;
                if (part === '\n') {
                    tokensOut.push({ isNewline: true, cleanStart: cleanCursor, cleanEnd: cleanCursor, size });
                    continue;
                }
                const cpLen = [...part].filter((c) => c !== SOFT_HYPHEN).length;
                if (/^[ \t\r\u00A0\u2002\u2003\u2009]+$/.test(part)) {
                    tokensOut.push({
                        isSpace: true,
                        text: ' ',
                        font: this._fontString(fontFamily, size, seg.bold, seg.italic),
                        size,
                        cleanStart: cleanCursor,
                        cleanEnd: cleanCursor + cpLen,
                    });
                } else {
                    tokensOut.push({
                        isSpace: false,
                        text: part,
                        bold: seg.bold || isHeading,
                        italic: seg.italic,
                        noteId: seg.noteId,
                        href: seg.href,
                        isHeading,
                        font: this._fontString(fontFamily, size, seg.bold || isHeading, seg.italic),
                        size,
                        cleanStart: cleanCursor,
                        cleanEnd: cleanCursor + cpLen,
                    });
                }
                cleanCursor += cpLen;
            }
        };

        const tokens = [];
        const blockSpans =
            !isHeading && this.activeLanguageSpans.length > 0
                ? this.activeLanguageSpans.filter((sp) => rangesOverlap(sp.startChar, sp.endChar, block.startChar, block.endChar))
                : [];

        if (blockSpans.length === 0) {
            for (const seg of block.segments) {
                emitSegmentText(seg.text, seg.cleanStart, seg, tokens);
            }
            return { tokens, size, isHeading };
        }

        const emitRangeFromSegments = (fromClean, toClean) => {
            if (toClean <= fromClean) return;
            for (const seg of block.segments) {
                if (seg.text === '\n') {
                    if (seg.cleanStart >= fromClean && seg.cleanStart < toClean) {
                        tokens.push({ isNewline: true, cleanStart: seg.cleanStart, cleanEnd: seg.cleanStart, size });
                    }
                    continue;
                }
                const segEnd = seg.cleanEnd ?? (seg.cleanStart + [...seg.text].filter((c) => c !== SOFT_HYPHEN).length);
                const ovStart = Math.max(fromClean, seg.cleanStart);
                const ovEnd = Math.min(toClean, segEnd);
                if (ovEnd <= ovStart) continue;
                const slice = sliceRawByCleanRange(seg.text, seg.cleanStart, ovStart, ovEnd);
                if (slice) {
                    emitSegmentText(slice, ovStart, seg, tokens);
                }
            }
        };

        const findStyleAt = (cleanPos) => {
            for (const seg of block.segments) {
                if (seg.text === '\n') continue;
                const segEnd = seg.cleanEnd ?? (seg.cleanStart + [...seg.text].filter((c) => c !== SOFT_HYPHEN).length);
                if (cleanPos >= seg.cleanStart && cleanPos < segEnd) {
                    return seg;
                }
            }
            return block.segments[0] || { bold: false, italic: false };
        };

        let cursor = block.startChar;
        for (const span of blockSpans) {
            const spStart = Math.max(block.startChar, span.startChar);
            const spEnd = Math.min(block.endChar, span.endChar);
            if (spEnd <= spStart || spStart < cursor) continue;
            emitRangeFromSegments(cursor, spStart);

            const st = findStyleAt(spStart);
            const cleanDisplay = span.displayText;
            tokens.push({
                isSpace: false,
                isVocab: true,
                vocabEntry: span,
                text: cleanDisplay,
                displayText: cleanDisplay,
                bold: st.bold || isHeading,
                italic: st.italic,
                noteId: '',
                href: '',
                isHeading,
                font: this._fontString(fontFamily, size, st.bold || isHeading, st.italic),
                size,
                cleanStart: spStart,
                cleanEnd: spEnd,
            });
            cursor = spEnd;
        }
        emitRangeFromSegments(cursor, block.endChar);
        return { tokens, size, isHeading };
    }

    _layoutParagraphLines(block, maxWidth, fontFamily, baseSize, lineHeightRatio) {
        const { tokens, size, isHeading } = this._tokenizeBlock(block, fontFamily, baseSize);
        const lineH = Math.round(size * lineHeightRatio * (isHeading ? 0.9 : 1));
        const indentX = block.type === 'p' ? Math.round(baseSize * 1.45) : 0;
        const leftPad = block.type === 'quote' ? Math.round(baseSize * 1.4) : block.type === 'li' ? Math.round(baseSize * 1.1) : 0;
        const availFirst = Math.max(80, maxWidth - leftPad - indentX);
        const availRest = Math.max(80, maxWidth - leftPad);

        const lines = [];
        let curRuns = [];
        let curWidth = 0;
        let isFirstLine = true;
        let pendingSpace = null;

        const flushLine = (isLastInPara) => {
            lines.push({
                runs: curRuns,
                width: curWidth,
                maxWidth: isFirstLine ? availFirst : availRest,
                leftOffset: leftPad + (isFirstLine ? indentX : 0),
                lineH,
                size,
                isHeading,
                align: block.type === 'author' ? 'right' : isHeading ? 'left' : !isLastInPara && block.type === 'p' ? 'justify' : 'left',
            });
            curRuns = [];
            curWidth = 0;
            isFirstLine = false;
            pendingSpace = null;
        };

        const addWordToken = (tok) => {
            const limit = isFirstLine ? availFirst : availRest;
            const spaceW = pendingSpace && curRuns.length > 0 ? this._measureWord(pendingSpace.font, ' ') : 0;
            const displayWord = tok.text.replace(/\u00AD/g, '');
            const wordW = this._measureWord(tok.font, displayWord);

            if (curRuns.length === 0 || curWidth + spaceW + wordW <= limit) {
                if (pendingSpace && curRuns.length > 0) {
                    curRuns.push({ ...pendingSpace, width: spaceW, text: ' ' });
                    curWidth += spaceW;
                }
                pendingSpace = null;

                if (curRuns.length === 0 && wordW > limit) {
                    // Word wider than entire line: split by soft hyphen or chars
                    this._pushSplitWord(tok, limit, curRuns, (runs, w) => {
                        curWidth = w;
                        flushLine(false);
                    });
                    return;
                }

                curRuns.push({ ...tok, text: displayWord, width: wordW });
                curWidth += wordW;
                return;
            }

            // Try soft-hyphenation split into remaining space (never split vocab displayText)
            const remain = limit - curWidth - spaceW;
            if (!tok.isVocab && tok.text.includes(SOFT_HYPHEN) && remain > size * 1.5) {
                const parts = tok.text.split(SOFT_HYPHEN);
                let bestIdx = -1;
                let bestHead = '';
                let bestHeadW = 0;
                for (let i = 1; i < parts.length; i++) {
                    const candidate = parts.slice(0, i).join('') + '-';
                    const cw = this._measureWord(tok.font, candidate);
                    if (cw <= remain) {
                        bestIdx = i;
                        bestHead = candidate;
                        bestHeadW = cw;
                    } else {
                        break;
                    }
                }
                if (bestIdx > 0) {
                    if (pendingSpace && curRuns.length > 0) {
                        curRuns.push({ ...pendingSpace, width: spaceW, text: ' ' });
                        curWidth += spaceW;
                    }
                    pendingSpace = null;
                    const headCleanLen = parts.slice(0, bestIdx).join('').length;
                    curRuns.push({
                        ...tok,
                        text: bestHead,
                        width: bestHeadW,
                        cleanEnd: tok.cleanStart + headCleanLen,
                    });
                    curWidth += bestHeadW;
                    flushLine(false);

                    const tailRaw = parts.slice(bestIdx).join(SOFT_HYPHEN);
                    addWordToken({
                        ...tok,
                        text: tailRaw,
                        cleanStart: tok.cleanStart + headCleanLen,
                    });
                    return;
                }
            }

            flushLine(false);
            pendingSpace = null;
            addWordToken(tok);
        };

        for (const tok of tokens) {
            if (tok.isNewline) {
                flushLine(true);
            } else if (tok.isSpace) {
                pendingSpace = tok;
            } else {
                addWordToken(tok);
            }
        }

        if (curRuns.length > 0) {
            flushLine(true);
        }
        return lines;
    }

    _pushSplitWord(tok, limit, initialRuns, onFlush) {
        const cleanChars = [...tok.text.replace(/\u00AD/g, '')];
        let buf = '';
        let bufStart = tok.cleanStart;
        for (let i = 0; i < cleanChars.length; i++) {
            const next = buf + cleanChars[i];
            const nw = this._measureWord(tok.font, next);
            if (nw > limit && buf.length > 0) {
                const bw = this._measureWord(tok.font, buf);
                initialRuns.push({ ...tok, text: buf, width: bw, cleanStart: bufStart, cleanEnd: bufStart + [...buf].length });
                onFlush(initialRuns, bw);
                initialRuns.length = 0;
                bufStart += [...buf].length;
                buf = cleanChars[i];
            } else {
                buf = next;
            }
        }
        if (buf.length > 0) {
            const bw = this._measureWord(tok.font, buf);
            initialRuns.push({ ...tok, text: buf, width: bw, cleanStart: bufStart, cleanEnd: tok.cleanEnd });
        }
    }

    paginate(chapter, layout, settings, bookTitle = '') {
        if (chapter && chapter !== this.chapter) {
            this.setChapter(chapter, bookTitle);
        } else if (bookTitle) {
            this.bookTitle = bookTitle;
        }
        this.layout = layout;
        this.settings = settings;
        this.invalidateCache();

        const {
            pageW,
            pageH,
            paddingTop = 48,
            paddingBottom = 44,
            paddingX = 40,
        } = layout;
        const contentW = Math.max(120, pageW - paddingX * 2);
        const contentBottom = pageH - paddingBottom;
        const fontFamily = settings.fontFamily || 'Georgia, serif';
        const fontSize = settings.fontSize || 18;
        const lineHeight = settings.lineHeight || 1.65;
        const paraSpacing = Math.round(fontSize * 0.45);

        const pages = [];
        let curPage = this._newPage(0);
        let cursorY = paddingTop;

        const commitPage = () => {
            if (curPage.lines.length > 0 || curPage.images.length > 0 || pages.length === 0) {
                if (curPage.endChar < curPage.startChar) {
                    curPage.endChar = curPage.startChar;
                }
                pages.push(curPage);
                curPage = this._newPage(pages.length);
            }
            cursorY = paddingTop;
        };

        const addIdsToPage = (ids) => {
            if (!ids) return;
            for (const id of ids) {
                curPage.elementIds.add(id);
            }
        };

        for (let bIdx = 0; bIdx < this.blocks.length; bIdx++) {
            const block = this.blocks[bIdx];

            if (block.type === 'anchor') {
                addIdsToPage(block.ids);
                continue;
            }

            if (block.type === 'spacer') {
                cursorY += Math.round(fontSize * 0.9);
                if (cursorY >= contentBottom) {
                    commitPage();
                }
                continue;
            }

            if (block.type === 'image') {
                const imgEntry = this.imageMap.get(block.src);
                const availH = Math.max(80, contentBottom - paddingTop);
                let drawW = Math.min(contentW, 360);
                let drawH = 180;
                if (imgEntry && imgEntry.loaded && imgEntry.img.naturalWidth > 0) {
                    const nw = imgEntry.img.naturalWidth;
                    const nh = imgEntry.img.naturalHeight;
                    const scale = Math.min(1, contentW / nw, (availH * 0.85) / nh);
                    drawW = Math.round(nw * scale);
                    drawH = Math.round(nh * scale);
                }
                if (cursorY + drawH > contentBottom && (curPage.lines.length > 0 || curPage.images.length > 0)) {
                    commitPage();
                }
                addIdsToPage(block.ids);
                const imgX = paddingX + Math.round((contentW - drawW) / 2);
                curPage.images.push({
                    src: block.src,
                    x: imgX,
                    y: cursorY,
                    w: drawW,
                    h: drawH,
                });
                cursorY += drawH + paraSpacing;
                continue;
            }

            const lines = this._layoutParagraphLines(block, contentW, fontFamily, fontSize, lineHeight);
            if (lines.length === 0) {
                addIdsToPage(block.ids);
                continue;
            }

            const isHeading = /^h[1-6]$/.test(block.type);
            if (isHeading) {
                cursorY += Math.round(fontSize * 0.55);
                const neededH = lines.reduce((acc, l) => acc + l.lineH, 0) + Math.round(fontSize * lineHeight * 1.5);
                if (cursorY + neededH > contentBottom && (curPage.lines.length > 0 || curPage.images.length > 0)) {
                    commitPage();
                }
            }

            addIdsToPage(block.ids);

            for (let li = 0; li < lines.length; li++) {
                const line = lines[li];
                if (cursorY + line.lineH > contentBottom && (curPage.lines.length > 0 || curPage.images.length > 0)) {
                    commitPage();
                    addIdsToPage(block.ids);
                }

                // Compute start/end clean char on this line
                let lineStart = null;
                let lineEnd = null;
                for (const r of line.runs) {
                    if (r.cleanStart !== undefined) {
                        if (lineStart === null) lineStart = r.cleanStart;
                        lineEnd = r.cleanEnd;
                    }
                }
                if (lineStart !== null) {
                    if (curPage.startChar === null) curPage.startChar = lineStart;
                    curPage.endChar = Math.max(curPage.endChar ?? 0, lineEnd ?? lineStart);
                }

                curPage.lines.push({
                    ...line,
                    x: paddingX + line.leftOffset,
                    y: cursorY,
                    _startChar: lineStart,
                    _endChar: lineEnd,
                });
                cursorY += line.lineH;
            }

            cursorY += isHeading ? Math.round(fontSize * 0.45) : paraSpacing;
        }

        if (curPage.lines.length > 0 || curPage.images.length > 0 || pages.length === 0) {
            if (curPage.startChar === null) curPage.startChar = 0;
            if (curPage.endChar === null) curPage.endChar = this.cleanCodePoints.length;
            pages.push(curPage);
        }

        // Normalize startChar/endChar
        for (const p of pages) {
            if (p.startChar === null) p.startChar = 0;
            if (p.endChar === null) p.endChar = p.startChar;
        }

        this.pages = pages;
        return pages;
    }

    _newPage(index) {
        return {
            index,
            startChar: null,
            endChar: null,
            lines: [],
            images: [],
            elementIds: new Set(),
            footnotes: [],
            annotationHits: [],
            vocabHits: [],
            metricsReady: false,
        };
    }

    _ensurePageMetrics(page) {
        if (!page || page.metricsReady) return;
        const mctx = this._measureCtx;
        for (const line of page.lines) {
            let drawX = line.x;
            let extraSpace = 0;
            if (line.align === 'right') {
                drawX = line.x + Math.max(0, line.maxWidth - line.width);
            } else if (line.align === 'justify') {
                const spaceRuns = line.runs.filter((r) => r.isSpace);
                if (spaceRuns.length > 0) {
                    const gap = line.maxWidth - line.width;
                    const avgSpace = spaceRuns[0].width || 5;
                    const add = gap / spaceRuns.length;
                    if (add > 0 && add <= avgSpace * 1.8) {
                        extraSpace = add;
                    }
                }
            }
            line._startX = drawX;
            for (const run of line.runs) {
                if (run.isSpace) {
                    const spW = Math.max(run.width, line.size * 0.25);
                    run._x = drawX;
                    run._w = spW + extraSpace;
                    run._cpArray = [' '];
                    run._cleanLen = Math.max(0, (run.cleanEnd ?? 0) - (run.cleanStart ?? 0));
                    drawX += run._w;
                    continue;
                }
                mctx.font = run.font;
                const actualW = mctx.measureText(run.text).width;
                const advanceW = Math.max(run.width, actualW);
                run._x = drawX;
                run._w = advanceW;
                run._cpArray = Array.from(run.text);
                run._cleanLen = Math.max(0, (run.cleanEnd ?? 0) - (run.cleanStart ?? 0));
                drawX += advanceW;
            }
            line._endX = drawX;
        }
        page.metricsReady = true;
    }

    _xAtCleanOffset(run, cleanOff) {
        if (cleanOff <= run.cleanStart) return run._x;
        if (cleanOff >= run.cleanEnd) return run._x + run._w;
        const rel = cleanOff - run.cleanStart;
        if (run.isSpace || run.isVocab) {
            const frac = rel / Math.max(1, run._cleanLen);
            return run._x + run._w * frac;
        }
        const limit = Math.min(rel, run._cpArray.length);
        if (limit <= 0) return run._x;
        const sub = run._cpArray.slice(0, limit).join('');
        this._measureCtx.font = run.font;
        const w = this._measureCtx.measureText(sub).width;
        return run._x + Math.min(run._w, w);
    }

    _cleanOffsetAtX(run, x) {
        if (x <= run._x) return run.cleanStart;
        if (x >= run._x + run._w) return run.cleanEnd;
        const cleanLen = run._cleanLen;
        if (cleanLen <= 0) return run.cleanStart;
        if (run.isSpace || run.isVocab) {
            const ratio = Math.max(0, Math.min(1, (x - run._x) / Math.max(1, run._w)));
            return run.cleanStart + Math.round(ratio * cleanLen);
        }
        const relX = x - run._x;
        this._measureCtx.font = run.font;
        let prevW = 0;
        let prefix = '';
        for (let i = 0; i < cleanLen && i < run._cpArray.length; i++) {
            prefix += run._cpArray[i];
            const nextW = this._measureCtx.measureText(prefix).width;
            const mid = (prevW + nextW) * 0.5;
            if (relX < mid) {
                return run.cleanStart + i;
            }
            prevW = nextW;
        }
        return run.cleanEnd;
    }

    _computeLineRangeRect(line, segStart, segEnd) {
        if (!line || line._startChar === null || line._endChar === null) return null;
        if (segEnd <= line._startChar || segStart >= line._endChar) return null;
        let minX = Infinity;
        let maxX = -Infinity;
        for (const run of line.runs) {
            if (run.cleanStart === undefined || run.cleanEnd === undefined) continue;
            if (run.cleanEnd <= segStart || run.cleanStart >= segEnd) continue;
            const s = Math.max(run.cleanStart, segStart);
            const e = Math.min(run.cleanEnd, segEnd);
            const x1 = this._xAtCleanOffset(run, s);
            const x2 = this._xAtCleanOffset(run, e);
            if (x1 < minX) minX = x1;
            if (x2 > maxX) maxX = x2;
        }
        if (!Number.isFinite(minX) || !Number.isFinite(maxX) || maxX <= minX) {
            return null;
        }
        return {
            x: minX,
            y: line.y,
            w: maxX - minX,
            h: line.lineH,
            size: line.size,
        };
    }

    getRangeRectsOnPage(pageIndex, startChar, endChar) {
        const page = this.pages[pageIndex];
        if (!page || !page.lines || page.lines.length === 0) return [];
        const s = Math.min(startChar, endChar);
        const e = Math.max(startChar, endChar);
        if (e <= s) return [];
        if (page.endChar <= s || page.startChar >= e) return [];
        this._ensurePageMetrics(page);
        const rects = [];
        for (const line of page.lines) {
            const r = this._computeLineRangeRect(line, s, e);
            if (r) rects.push(r);
        }
        return rects;
    }

    hitTestPosition(pageIndex, localX, localY) {
        const page = this.pages[pageIndex];
        if (!page || !page.lines || page.lines.length === 0) return null;
        this._ensurePageMetrics(page);

        let targetLine = null;
        let exactY = false;
        let bestDist = Infinity;
        for (const line of page.lines) {
            if (line._startChar === null) continue;
            if (localY >= line.y - 3 && localY <= line.y + line.lineH + 3) {
                targetLine = line;
                exactY = true;
                break;
            }
            const midY = line.y + line.lineH * 0.5;
            const d = Math.abs(localY - midY);
            if (d < bestDist) {
                bestDist = d;
                targetLine = line;
            }
        }
        if (!targetLine || targetLine.runs.length === 0) return null;

        const exactX = localX >= targetLine._startX - 8 && localX <= targetLine._endX + 8;
        const exact = exactY && exactX;

        if (localX <= targetLine._startX) {
            return { charOffset: targetLine._startChar, exact, pageIndex, line: targetLine };
        }
        if (localX >= targetLine._endX) {
            return { charOffset: targetLine._endChar, exact, pageIndex, line: targetLine };
        }

        for (const run of targetLine.runs) {
            if (run.cleanStart === undefined) continue;
            if (localX <= run._x + run._w) {
                return {
                    charOffset: this._cleanOffsetAtX(run, localX),
                    exact,
                    pageIndex,
                    line: targetLine,
                };
            }
        }
        return { charOffset: targetLine._endChar, exact, pageIndex, line: targetLine };
    }

    hitTestWord(pageIndex, localX, localY) {
        const hit = this.hitTestPosition(pageIndex, localX, localY);
        if (!hit || !hit.exact) return null;
        const cps = this.cleanCodePoints;
        const len = cps.length;
        if (len === 0) return null;
        const isWordChar = (ch) => /[\p{L}\p{N}_]/u.test(ch);
        let idx = Math.max(0, Math.min(len - 1, hit.charOffset));
        if (!isWordChar(cps[idx]) && idx > 0 && isWordChar(cps[idx - 1])) {
            idx--;
        }
        if (!isWordChar(cps[idx])) return null;
        let start = idx;
        let end = idx + 1;
        while (start > 0 && (isWordChar(cps[start - 1]) || (cps[start - 1] === '-' && start - 2 >= 0 && isWordChar(cps[start - 2])))) {
            start--;
        }
        while (end < len && (isWordChar(cps[end]) || (cps[end] === '-' && end + 1 < len && isWordChar(cps[end + 1])))) {
            end++;
        }
        return {
            startChar: start,
            endChar: end,
            text: cps.slice(start, end).join(''),
        };
    }

    trimSelectionRange(startChar, endChar) {
        const len = this.cleanCodePoints.length;
        let s = Math.max(0, Math.min(len, Math.min(startChar, endChar)));
        let e = Math.max(0, Math.min(len, Math.max(startChar, endChar)));
        while (s < e && /\s/.test(this.cleanCodePoints[s])) s++;
        while (e > s && /\s/.test(this.cleanCodePoints[e - 1])) e--;
        if (e <= s) return null;
        return {
            startChar: s,
            endChar: e,
            text: this.cleanCodePoints.slice(s, e).join(''),
        };
    }

    _drawRoundedRect(ctx, x, y, w, h, r) {
        const rad = Math.min(r, w * 0.5, h * 0.5);
        ctx.beginPath();
        ctx.moveTo(x + rad, y);
        ctx.lineTo(x + w - rad, y);
        ctx.quadraticCurveTo(x + w, y, x + w, y + rad);
        ctx.lineTo(x + w, y + h - rad);
        ctx.quadraticCurveTo(x + w, y + h, x + w - rad, y + h);
        ctx.lineTo(x + rad, y + h);
        ctx.quadraticCurveTo(x, y + h, x, y + h - rad);
        ctx.lineTo(x, y + rad);
        ctx.quadraticCurveTo(x, y, x + rad, y);
        ctx.closePath();
    }

    _annotationColors(role, isDark) {
        if (role === 'green') {
            return {
                fill: isDark ? 'rgba(78, 178, 110, 0.25)' : 'rgba(92, 186, 120, 0.28)',
                line: isDark ? 'rgba(104, 204, 134, 0.78)' : 'rgba(46, 138, 74, 0.78)',
            };
        }
        if (role === 'red') {
            return {
                fill: isDark ? 'rgba(216, 86, 86, 0.26)' : 'rgba(220, 82, 82, 0.24)',
                line: isDark ? 'rgba(232, 114, 114, 0.80)' : 'rgba(184, 52, 52, 0.78)',
            };
        }
        return {
            fill: isDark ? 'rgba(222, 178, 62, 0.25)' : 'rgba(242, 198, 68, 0.34)',
            line: isDark ? 'rgba(232, 192, 82, 0.80)' : 'rgba(196, 142, 24, 0.80)',
        };
    }

    _drawPageAnnotations(ctx, page, theme) {
        page.annotationHits = [];
        if (!this.annotations || this.annotations.length === 0) return;
        const pStart = page.startChar ?? 0;
        const pEnd = page.endChar ?? 0;
        const visible = this.annotations.filter((a) => a.endChar > pStart && a.startChar < pEnd);
        if (visible.length === 0) return;

        for (const ann of visible) {
            for (const line of page.lines) {
                if (line._startChar === null || line._endChar === null) continue;
                if (line._endChar <= ann.startChar || line._startChar >= ann.endChar) continue;
                const rect = this._computeLineRangeRect(line, Math.max(line._startChar, ann.startChar), Math.min(line._endChar, ann.endChar));
                if (!rect) continue;

                page.annotationHits.push({
                    ann,
                    x: rect.x,
                    y: rect.y,
                    w: rect.w,
                    h: rect.h,
                });

                ctx.save();
                if (ann.kind === 'quote') {
                    const colors = this._annotationColors(ann.role, theme.isDark);
                    ctx.fillStyle = colors.fill;
                    this._drawRoundedRect(ctx, rect.x - 1, rect.y + 1, rect.w + 2, rect.size + 3, 2.5);
                    ctx.fill();

                    ctx.strokeStyle = colors.line;
                    ctx.lineWidth = 1.3;
                    ctx.beginPath();
                    const ulY = rect.y + rect.size + 3.5;
                    ctx.moveTo(rect.x, ulY);
                    ctx.lineTo(rect.x + rect.w, ulY);
                    ctx.stroke();
                } else if (ann.kind === 'tag_anchor') {
                    const anchorColor = theme.isDark ? '#69c9b8' : '#1b7f70';
                    const ulY = rect.y + rect.size + 2.5;
                    ctx.strokeStyle = anchorColor;
                    ctx.lineWidth = 1.4;
                    ctx.setLineDash([3, 2]);
                    ctx.beginPath();
                    ctx.moveTo(rect.x, ulY);
                    ctx.lineTo(rect.x + rect.w, ulY);
                    ctx.stroke();
                    ctx.setLineDash([]);

                    if (line._startChar <= ann.startChar && ann.startChar < line._endChar) {
                        ctx.fillStyle = anchorColor;
                        const mx = Math.max(4, rect.x - 2);
                        const my = rect.y + rect.size * 0.45;
                        ctx.beginPath();
                        ctx.moveTo(mx, my - 3);
                        ctx.lineTo(mx + 3, my);
                        ctx.lineTo(mx, my + 3);
                        ctx.lineTo(mx - 3, my);
                        ctx.closePath();
                        ctx.fill();
                    }
                }
                ctx.restore();
            }
        }
    }

    getPageCanvas(pageIndex, theme, dpr = 1) {
        if (!this.layout || this.pages.length === 0) return null;
        if (pageIndex < 0 || pageIndex >= this.pages.length) return null;

        const {
            pageW,
            pageH,
            paddingX = 40,
            showHeader = true,
            showFooter = true,
            showClock = false,
            useFlourishes = false,
        } = this.layout;
        const safeDpr = Math.max(1, Math.min(2.5, dpr || 1));
        const clockText = showClock
            ? (() => {
                const now = new Date();
                return `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
            })()
            : '';
        const bgVer = getPageBackgroundVersion(theme);
        const annVer = this.annotations.length;
        const langVer = this._languageVersion;
        const key = `${pageIndex}:${theme.cacheKey}:${bgVer}:${annVer}:${langVer}:${Math.round(pageW)}x${Math.round(pageH)}@${safeDpr}${clockText ? `:${clockText}` : ''}`;

        if (this.canvasCache.has(key)) {
            const hit = this.canvasCache.get(key);
            // Refresh LRU order
            this.canvasCache.delete(key);
            this.canvasCache.set(key, hit);
            return hit;
        }

        const pw = Math.max(1, Math.ceil(pageW * safeDpr));
        const ph = Math.max(1, Math.ceil(pageH * safeDpr));
        const offscreen = Object.assign(document.createElement('canvas'), { width: pw, height: ph });

        const ctx = offscreen.getContext('2d');
        ctx.save();
        ctx.scale(safeDpr, safeDpr);

        // Page background (texture + ARGB color tint/fill without color distortion)
        drawPageBackground(ctx, pageW, pageH, theme, () => {
            if (!this._destroyed) {
                this.invalidateCache();
                if (typeof this.onBackgroundLoaded === 'function') {
                    this.onBackgroundLoaded();
                } else if (typeof this.onAssetLoaded === 'function') {
                    this.onAssetLoaded();
                }
            }
        });

        const page = this.pages[pageIndex];
        page.footnotes = [];
        page.vocabHits = [];
        this._ensurePageMetrics(page);

        // Running header
        if (showHeader) {
            const headerText = (this.chapter?.title || this.bookTitle || '').trim();
            if (showClock || headerText) {
                ctx.font = 'italic 11px Georgia, serif';
                ctx.fillStyle = theme.metaColor;
                ctx.textBaseline = 'top';

                if (showClock) {
                    ctx.fillStyle = theme.textColor;
                    ctx.textAlign = 'left';
                    ctx.fillText(clockText, paddingX, 18);

                    if (headerText) {
                        const fl = this._flourishes?.left;
                        const flH = 10;
                        const flW = fl && fl.naturalWidth > 0 ? Math.round((fl.naturalWidth / fl.naturalHeight) * flH) : 0;
                        const clockW = ctx.measureText(clockText).width + 14;
                        const maxHeaderW = Math.max(60, pageW - paddingX * 2 - clockW - (flW > 0 ? flW + 6 : 0));
                        const truncated = this._truncateText(ctx, headerText, maxHeaderW);

                        ctx.textAlign = 'right';
                        ctx.fillText(truncated, pageW - paddingX, 18);

                        if (flW > 0) {
                            const textW = ctx.measureText(truncated).width;
                            const tintedFl = this._getTintedFlourish('left', theme.textColor) || fl;
                            ctx.drawImage(tintedFl, pageW - paddingX - textW - flW - 6, 19, flW, flH);
                        }
                    }
                } else {
                    ctx.textAlign = pageIndex % 2 === 0 ? 'left' : 'right';
                    const tx = pageIndex % 2 === 0 ? paddingX : pageW - paddingX;
                    const maxHeaderW = Math.max(80, pageW - paddingX * 2);
                    ctx.fillText(this._truncateText(ctx, headerText, maxHeaderW), tx, 18);
                }

                ctx.strokeStyle = theme.isDark ? 'rgba(156,120,56,0.22)' : 'rgba(133,117,96,0.22)';
                ctx.lineWidth = 0.75;
                ctx.beginPath();
                ctx.moveTo(paddingX, 34);
                ctx.lineTo(pageW - paddingX, 34);
                ctx.stroke();
            }
        }

        // Images
        for (const im of page.images) {
            const entry = this.imageMap.get(im.src);
            if (entry && entry.loaded) {
                ctx.drawImage(entry.img, im.x, im.y, im.w, im.h);
            } else {
                ctx.strokeStyle = theme.metaColor;
                ctx.strokeRect(im.x, im.y, im.w, im.h);
            }
        }

        // Saved quote highlights & tag-anchor underlines (drawn beneath text)
        this._drawPageAnnotations(ctx, page, theme);

        // Text lines
        ctx.textBaseline = 'top';
        ctx.textAlign = 'left';
        for (const line of page.lines) {
            for (const run of line.runs) {
                if (run.isSpace) {
                    continue;
                }
                ctx.font = run.font;
                const isNote = Boolean(run.noteId);
                const isVocab = !isNote && Boolean(run.vocabEntry);
                ctx.fillStyle = isNote
                    ? theme.accentBright
                    : isVocab
                      ? theme.isDark
                          ? '#86C7D4'
                          : '#1F5D6B'
                      : line.isHeading
                        ? theme.headingColor
                        : theme.textColor;

                ctx.fillText(run.text, run._x, line.y);

                if (isNote) {
                    const ulY = line.y + line.size + 1;
                    ctx.strokeStyle = theme.accent;
                    ctx.lineWidth = 0.8;
                    ctx.beginPath();
                    ctx.moveTo(run._x, ulY);
                    ctx.lineTo(run._x + run._w, ulY);
                    ctx.stroke();
                    page.footnotes.push({
                        noteId: run.noteId,
                        x: run._x,
                        y: line.y,
                        w: run._w,
                        h: line.lineH,
                    });
                } else if (isVocab) {
                    const ulY = line.y + line.size + 1.5;
                    ctx.save();
                    ctx.strokeStyle = theme.isDark ? 'rgba(134, 199, 212, 0.52)' : 'rgba(31, 93, 107, 0.48)';
                    ctx.lineWidth = 1;
                    ctx.setLineDash([2, 2]);
                    ctx.beginPath();
                    ctx.moveTo(run._x, ulY);
                    ctx.lineTo(run._x + run._w, ulY);
                    ctx.stroke();
                    ctx.restore();
                    page.vocabHits.push({
                        entry: run.vocabEntry,
                        entryId: run.vocabEntry.entryId,
                        lemma: run.vocabEntry.lemma,
                        startChar: run.vocabEntry.startChar,
                        endChar: run.vocabEntry.endChar,
                        x: run._x,
                        y: line.y,
                        w: run._w,
                        h: line.lineH,
                    });
                }
            }
        }

        // Running footer (page number with flourishes)
        if (showFooter) {
            ctx.font = '11px Georgia, serif';
            ctx.fillStyle = theme.textColor;
            ctx.textAlign = 'center';
            ctx.textBaseline = 'bottom';
            const numLabel = `${pageIndex + 1}`;
            const flLeft = useFlourishes ? this._flourishes?.left : null;
            const flRight = useFlourishes ? this._flourishes?.right : null;
            if (useFlourishes && flLeft && flRight && flLeft.naturalHeight > 0 && flRight.naturalHeight > 0) {
                const centerX = pageW * 0.5;
                const bottomY = pageH - 16;
                const numW = ctx.measureText(numLabel).width;
                const flH = 11;
                const flLeftW = Math.round((flLeft.naturalWidth / flLeft.naturalHeight) * flH);
                const flRightW = Math.round((flRight.naturalWidth / flRight.naturalHeight) * flH);
                ctx.fillText(numLabel, centerX, bottomY);
                const tintedLeft = this._getTintedFlourish('left', theme.textColor) || flLeft;
                const tintedRight = this._getTintedFlourish('right', theme.textColor) || flRight;
                ctx.drawImage(tintedLeft, centerX - numW * 0.5 - flLeftW - 8, bottomY - flH - 1, flLeftW, flH);
                ctx.drawImage(tintedRight, centerX + numW * 0.5 + 8, bottomY - flH - 1, flRightW, flH);
            } else if (useFlourishes) {
                ctx.fillText(`· ${numLabel} ·`, pageW * 0.5, pageH - 16);
            } else {
                ctx.fillText(`— ${numLabel} —`, pageW * 0.5, pageH - 16);
            }
        }

        ctx.restore();

        // Store in LRU cache
        if (this.canvasCache.size >= this.maxCacheEntries) {
            const oldestKey = this.canvasCache.keys().next().value;
            const oldestCanvas = this.canvasCache.get(oldestKey);
            this._releaseCanvas(oldestCanvas);
            this.canvasCache.delete(oldestKey);
        }
        this.canvasCache.set(key, offscreen);
        return offscreen;
    }

    _truncateText(ctx, text, maxW) {
        if (ctx.measureText(text).width <= maxW) return text;
        let lo = 0;
        let hi = text.length;
        while (lo < hi) {
            const mid = Math.ceil((lo + hi) / 2);
            if (ctx.measureText(text.slice(0, mid) + '…').width <= maxW) {
                lo = mid;
            } else {
                hi = mid - 1;
            }
        }
        return text.slice(0, lo) + '…';
    }
}
