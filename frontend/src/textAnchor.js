const SOFT_HYPHEN_CP = 0x00ad;
const PREFIX_LEN = 24;
const ANCHOR_LEN = 48;
const SUFFIX_LEN = 24;

/**
 * Builds a clean-text index over articleEl excluding soft hyphens (\u00AD)
 * and UI navigation elements (.chapter-nav-footer).
 */
export function buildChapterTextIndex(articleEl) {
    const cleanCodePoints = [];
    const nodes = [];
    if (!articleEl) {
        return { cleanText: '', cleanCodePoints, totalCleanLen: 0, nodes };
    }

    const walker = document.createTreeWalker(articleEl, NodeFilter.SHOW_TEXT, {
        acceptNode(node) {
            const parent = node.parentElement;
            if (parent && parent.closest('.chapter-nav-footer')) {
                return NodeFilter.FILTER_REJECT;
            }
            return NodeFilter.FILTER_ACCEPT;
        },
    });

    let cur;
    while ((cur = walker.nextNode())) {
        const raw = cur.nodeValue || '';
        const cleanStart = cleanCodePoints.length;
        for (let i = 0; i < raw.length; ) {
            const cp = raw.codePointAt(i);
            const step = cp > 0xffff ? 2 : 1;
            if (cp !== SOFT_HYPHEN_CP) {
                cleanCodePoints.push(String.fromCodePoint(cp));
            }
            i += step;
        }
        const cleanEnd = cleanCodePoints.length;
        if (cleanEnd > cleanStart) {
            nodes.push({ node: cur, cleanStart, cleanEnd });
        }
    }

    return {
        cleanText: cleanCodePoints.join(''),
        cleanCodePoints,
        totalCleanLen: cleanCodePoints.length,
        nodes,
    };
}

function domPointToCleanOffset(index, targetNode, utf16Offset) {
    if (!targetNode || !index || index.nodes.length === 0) return 0;

    if (targetNode.nodeType === Node.TEXT_NODE) {
        for (const entry of index.nodes) {
            if (entry.node === targetNode) {
                const raw = entry.node.nodeValue || '';
                const limit = Math.min(utf16Offset || 0, raw.length);
                let count = 0;
                for (let i = 0; i < limit; ) {
                    const cp = raw.codePointAt(i);
                    const step = cp > 0xffff ? 2 : 1;
                    if (cp !== SOFT_HYPHEN_CP) count++;
                    i += step;
                }
                return entry.cleanStart + count;
            }
        }
    }

    if (targetNode.nodeType === Node.ELEMENT_NODE) {
        const children = targetNode.childNodes;
        const startChild = children && utf16Offset < children.length ? children[utf16Offset] : targetNode;
        for (const entry of index.nodes) {
            if (startChild.contains(entry.node) || targetNode.contains(entry.node)) {
                return entry.cleanStart;
            }
        }
    }

    return 0;
}

function cleanOffsetToDomPoint(index, targetOffset) {
    if (!index || index.nodes.length === 0) return null;
    const clamped = Math.max(0, Math.min(index.totalCleanLen, targetOffset));

    let chosen = index.nodes[index.nodes.length - 1];
    for (const entry of index.nodes) {
        if (clamped < entry.cleanEnd) {
            chosen = entry;
            break;
        }
    }

    const relTarget = Math.max(0, Math.min(chosen.cleanEnd - chosen.cleanStart, clamped - chosen.cleanStart));
    const raw = chosen.node.nodeValue || '';
    let count = 0;
    let utf16 = 0;
    while (utf16 < raw.length && count < relTarget) {
        const cp = raw.codePointAt(utf16);
        const step = cp > 0xffff ? 2 : 1;
        if (cp !== SOFT_HYPHEN_CP) {
            count++;
        }
        utf16 += step;
    }
    // Advance past any soft hyphen right at the target boundary
    while (utf16 < raw.length && raw.codePointAt(utf16) === SOFT_HYPHEN_CP) {
        utf16++;
    }
    return { node: chosen.node, utf16Offset: utf16 };
}

function caretRangeAt(x, y) {
    if (document.caretRangeFromPoint) {
        return document.caretRangeFromPoint(x, y);
    }
    if (document.caretPositionFromPoint) {
        const pos = document.caretPositionFromPoint(x, y);
        if (pos && pos.offsetNode) {
            const r = document.createRange();
            r.setStart(pos.offsetNode, pos.offset);
            r.collapse(true);
            return r;
        }
    }
    return null;
}

function findTopVisibleCleanOffset(viewport, articleEl, index) {
    if (!viewport || !articleEl || index.totalCleanLen === 0 || viewport.scrollTop <= 4) {
        return 0;
    }

    const vpRect = viewport.getBoundingClientRect();
    const artRect = articleEl.getBoundingClientRect();
    const leftEdge = Math.max(vpRect.left + 8, artRect.left + 20);
    const rightEdge = Math.min(vpRect.right - 8, artRect.right - 20);
    const width = Math.max(40, rightEdge - leftEdge);

    const probeXs = [
        leftEdge + Math.min(36, width * 0.15),
        leftEdge + width * 0.4,
        leftEdge + width * 0.7,
    ];
    const probeYs = [vpRect.top + 16, vpRect.top + 34];

    for (const py of probeYs) {
        for (const px of probeXs) {
            const range = caretRangeAt(px, py);
            if (!range || !range.startContainer) continue;
            const containerEl =
                range.startContainer.nodeType === Node.ELEMENT_NODE
                    ? range.startContainer
                    : range.startContainer.parentElement;
            if (!containerEl || !articleEl.contains(containerEl) || containerEl.closest('.chapter-nav-footer')) {
                continue;
            }
            const rect = range.getBoundingClientRect();
            if (rect && rect.bottom >= vpRect.top - 4) {
                return domPointToCleanOffset(index, range.startContainer, range.startOffset);
            }
        }
    }

    // Fallback: locate first visible block element inside articleEl
    const blocks = articleEl.querySelectorAll('p, h1, h2, h3, h4, blockquote, .fb2-verse, li');
    for (const blk of blocks) {
        if (blk.closest('.chapter-nav-footer')) continue;
        const rect = blk.getBoundingClientRect();
        if (rect.bottom > vpRect.top + 8) {
            let firstEntry = null;
            let lastEntry = null;
            for (const entry of index.nodes) {
                if (blk.contains(entry.node)) {
                    if (!firstEntry) firstEntry = entry;
                    lastEntry = entry;
                }
            }
            if (firstEntry && lastEntry) {
                if (rect.top >= vpRect.top - 4) {
                    return firstEntry.cleanStart;
                }
                const ratio = Math.max(0, Math.min(1, (vpRect.top + 12 - rect.top) / Math.max(1, rect.height)));
                const span = lastEntry.cleanEnd - firstEntry.cleanStart;
                return firstEntry.cleanStart + Math.round(ratio * span);
            }
        }
    }

    const maxScroll = Math.max(1, viewport.scrollHeight - viewport.clientHeight);
    return Math.round((viewport.scrollTop / maxScroll) * index.totalCleanLen);
}

export function buildTextQuoteSelector(cleanCodePoints, offset) {
    const len = cleanCodePoints.length;
    if (len === 0) return '';
    const pos = Math.max(0, Math.min(len, offset));

    // If right at the very end, shift anchor window slightly back so anchor is non-empty
    const anchorStart = pos >= len ? Math.max(0, len - ANCHOR_LEN) : pos;
    const prefixStart = Math.max(0, anchorStart - PREFIX_LEN);
    const anchorEnd = Math.min(len, anchorStart + ANCHOR_LEN);
    const suffixEnd = Math.min(len, anchorEnd + SUFFIX_LEN);

    const selector = {
        prefix: cleanCodePoints.slice(prefixStart, anchorStart).join(''),
        anchor: cleanCodePoints.slice(anchorStart, anchorEnd).join(''),
        suffix: cleanCodePoints.slice(anchorEnd, suffixEnd).join(''),
    };
    if (!selector.anchor) return '';
    return JSON.stringify(selector);
}

export function captureReadingPosition(viewport, articleEl, index, chapterMeta, chapterCount, totalBookChars) {
    const charOffset = findTopVisibleCleanOffset(viewport, articleEl, index);
    const textAnchor = buildTextQuoteSelector(index.cleanCodePoints, charOffset);

    const atBottom = viewport.scrollTop + viewport.clientHeight >= viewport.scrollHeight - 4;
    let progressPercent = 0;
    if (atBottom && chapterMeta.index === chapterCount - 1) {
        progressPercent = 100;
    } else if (totalBookChars > 0) {
        const effectiveLocal = atBottom ? chapterMeta.charLength : charOffset;
        progressPercent = Math.max(0, Math.min(100, ((chapterMeta.startChar + effectiveLocal) / totalBookChars) * 100));
    } else {
        const maxScroll = Math.max(1, viewport.scrollHeight - viewport.clientHeight);
        progressPercent = Math.max(0, Math.min(100, (viewport.scrollTop / maxScroll) * 100));
    }

    return {
        chapterIdx: chapterMeta.index,
        charOffset,
        textAnchor,
        progressPercent: Number(progressPercent.toFixed(2)),
    };
}

function utf16IndexToCodePointOffset(str, utf16Target) {
    let cpCount = 0;
    for (let i = 0; i < utf16Target && i < str.length; ) {
        const cp = str.codePointAt(i);
        i += cp > 0xffff ? 2 : 1;
        cpCount++;
    }
    return cpCount;
}

function findBestAnchorOffset(index, textAnchorJson, fallbackCharOffset) {
    if (!textAnchorJson || !index.cleanText) return null;
    let sel;
    if (typeof textAnchorJson === 'string') {
        try {
            sel = JSON.parse(textAnchorJson);
        } catch (_) {
            return null;
        }
    } else if (typeof textAnchorJson === 'object') {
        sel = textAnchorJson;
    } else {
        return null;
    }
    if (!sel || !sel.anchor) return null;

    const clean = index.cleanText;
    const anchor = sel.anchor;
    const prefix = sel.prefix || '';
    const suffix = sel.suffix || '';
    const anchorCpLen = Array.from(anchor).length;

    const candidates = [];
    let searchFrom = 0;
    while (searchFrom <= clean.length - anchor.length) {
        const foundUtf16 = clean.indexOf(anchor, searchFrom);
        if (foundUtf16 < 0) break;
        const cpIdx = utf16IndexToCodePointOffset(clean, foundUtf16);
        let score = 0;
        if (prefix) {
            const actualPrefix = index.cleanCodePoints.slice(Math.max(0, cpIdx - prefix.length), cpIdx).join('');
            if (actualPrefix === prefix) {
                score += 4;
            } else if (prefix.length >= 8 && actualPrefix.endsWith(prefix.slice(-8))) {
                score += 2;
            }
        }
        if (suffix) {
            const after = cpIdx + anchorCpLen;
            const actualSuffix = index.cleanCodePoints.slice(after, Math.min(index.totalCleanLen, after + suffix.length)).join('');
            if (actualSuffix === suffix) {
                score += 4;
            } else if (suffix.length >= 8 && actualSuffix.startsWith(suffix.slice(0, 8))) {
                score += 2;
            }
        }
        candidates.push({ cpIdx, score });
        searchFrom = foundUtf16 + Math.max(1, anchor.length);
    }

    if (candidates.length === 0) return null;
    candidates.sort((a, b) => {
        if (b.score !== a.score) return b.score - a.score;
        return Math.abs(a.cpIdx - (fallbackCharOffset || 0)) - Math.abs(b.cpIdx - (fallbackCharOffset || 0));
    });
    return candidates[0].cpIdx;
}

export function resolveRestoreCharOffset(index, saved, chapterMeta, totalBookChars) {
    if (!index || index.totalCleanLen === 0) return 0;

    // 1. Resilient TextQuoteSelector match
    const byQuote = findBestAnchorOffset(index, saved.textAnchor, saved.charOffset);
    if (byQuote !== null) {
        return byQuote;
    }

    // 2. Numeric charOffset with >3% global progress sanity check (ADR-003 & Stage 1 migration)
    const rawOffset = Number(saved.charOffset || 0);
    const savedPct = Number(saved.progressPercent || 0);
    const chapterSpanPct = Math.max(0, (chapterMeta.endPct || 0) - (chapterMeta.startPct || 0));
    const offsetPct = totalBookChars > 0 ? ((chapterMeta.startChar + rawOffset) / totalBookChars) * 100 : 0;

    const outOfRange = rawOffset < 0 || rawOffset > index.totalCleanLen;
    const divergesFromPct = savedPct > 0 && chapterSpanPct > 0.5 && Math.abs(offsetPct - savedPct) > 3.0;

    if (outOfRange || divergesFromPct) {
        if (chapterSpanPct > 0 && savedPct > 0) {
            const localRatio = Math.max(0, Math.min(1, (savedPct - chapterMeta.startPct) / chapterSpanPct));
            return Math.round(localRatio * index.totalCleanLen);
        }
        return 0;
    }
    return Math.max(0, Math.min(index.totalCleanLen, rawOffset));
}

export function scrollToCleanOffset(viewport, index, targetOffset) {
    if (!viewport) return;
    if (!index || index.totalCleanLen === 0 || targetOffset <= 0) {
        viewport.scrollTop = 0;
        return;
    }

    const pt = cleanOffsetToDomPoint(index, targetOffset);
    if (!pt) {
        viewport.scrollTop = 0;
        return;
    }

    const rawLen = (pt.node.nodeValue || '').length;
    const range = document.createRange();
    range.setStart(pt.node, Math.min(pt.utf16Offset, rawLen));
    range.setEnd(pt.node, Math.min(pt.utf16Offset + 1, rawLen));

    const rect = range.getBoundingClientRect();
    const vpRect = viewport.getBoundingClientRect();
    if (rect && (rect.height > 0 || rect.width > 0)) {
        viewport.scrollTop = Math.max(0, viewport.scrollTop + (rect.top - vpRect.top) - 16);
        return;
    }

    // Fallback to parent element rect or proportional scroll
    const parentEl = pt.node.parentElement;
    if (parentEl) {
        const pRect = parentEl.getBoundingClientRect();
        viewport.scrollTop = Math.max(0, viewport.scrollTop + (pRect.top - vpRect.top) - 16);
        return;
    }
    const maxScroll = Math.max(0, viewport.scrollHeight - viewport.clientHeight);
    viewport.scrollTop = (targetOffset / Math.max(1, index.totalCleanLen)) * maxScroll;
}

export function extractExcerptAroundOffset(index, offset, maxLen = 72) {
    if (!index || !index.cleanCodePoints || index.cleanCodePoints.length === 0) return '';
    const start = Math.max(0, Math.min(index.totalCleanLen, offset || 0));
    const slice = index.cleanCodePoints.slice(start, start + maxLen).join('');
    return slice.replace(/\s+/g, ' ').trim();
}

export function cleanTagDisplay(raw) {
    let s = String(raw || '').trim();
    s = s.replace(/^#+/, '').trim();
    s = s.replace(/\s+/g, ' ').trim();
    return s;
}

export function normalizeTagName(raw) {
    const cleaned = cleanTagDisplay(raw);
    return cleaned ? cleaned.toLowerCase() : '';
}

export function buildSelectionTextQuoteSelector(cleanCodePoints, startOffset, endOffset) {
    const len = cleanCodePoints ? cleanCodePoints.length : 0;
    if (len === 0) return '';
    const start = Math.max(0, Math.min(len, startOffset || 0));
    const end = Math.max(start, Math.min(len, endOffset || start));
    const anchorEnd = Math.min(end, start + ANCHOR_LEN);
    const prefixStart = Math.max(0, start - PREFIX_LEN);
    const suffixEnd = Math.min(len, anchorEnd + SUFFIX_LEN);

    const selector = {
        prefix: cleanCodePoints.slice(prefixStart, start).join(''),
        anchor: cleanCodePoints.slice(start, anchorEnd).join(''),
        suffix: cleanCodePoints.slice(anchorEnd, suffixEnd).join(''),
    };
    if (!selector.anchor) return '';
    return JSON.stringify(selector);
}

function isSentenceEndChar(ch) {
    return ch === '.' || ch === '!' || ch === '?' || ch === '…';
}

function isClosingPunct(ch) {
    return ch === '»' || ch === '"' || ch === "'" || ch === ')' || ch === ']';
}

export function extractSentenceContext(cleanCodePoints, startOffset, endOffset, maxLen = 280) {
    if (!cleanCodePoints || cleanCodePoints.length === 0) {
        return { contextBefore: '', contextAfter: '' };
    }
    const len = cleanCodePoints.length;
    const start = Math.max(0, Math.min(len, startOffset || 0));
    const end = Math.max(start, Math.min(len, endOffset || start));

    // Context before: one sentence prior to start (or beginning of current sentence if mid-sentence)
    let beforeStart = start;
    const minBefore = Math.max(0, start - maxLen);
    let i = start - 1;
    while (i >= minBefore && /\s/.test(cleanCodePoints[i])) {
        i--;
    }
    if (i >= minBefore && isClosingPunct(cleanCodePoints[i]) && i > minBefore && isSentenceEndChar(cleanCodePoints[i - 1])) {
        i--;
    }
    if (i >= minBefore && isSentenceEndChar(cleanCodePoints[i])) {
        // Selection starts at a new sentence; step before sentence terminator to capture the previous sentence
        i--;
        while (i >= minBefore) {
            const ch = cleanCodePoints[i];
            if (ch === '\n' || isSentenceEndChar(ch)) {
                beforeStart = i + 1;
                break;
            }
            beforeStart = i;
            i--;
        }
    } else {
        while (i >= minBefore) {
            const ch = cleanCodePoints[i];
            if (ch === '\n' || isSentenceEndChar(ch)) {
                beforeStart = i + 1;
                break;
            }
            beforeStart = i;
            i--;
        }
    }
    const contextBefore = cleanCodePoints.slice(beforeStart, start).join('').replace(/\s+/g, ' ').trim();

    // Context after: rest of current sentence, or next sentence if selection ended a sentence
    let afterEnd = end;
    const maxAfter = Math.min(len, end + maxLen);
    let lastNonSpace = '';
    for (let k = end - 1; k >= start; k--) {
        if (!/\s/.test(cleanCodePoints[k])) {
            lastNonSpace = cleanCodePoints[k];
            break;
        }
    }
    let j = end;
    while (j < maxAfter && /\s/.test(cleanCodePoints[j])) {
        j++;
    }
    if (j < maxAfter && cleanCodePoints[j] !== '\n') {
        for (; j < maxAfter; j++) {
            const ch = cleanCodePoints[j];
            if (ch === '\n') {
                afterEnd = j;
                break;
            }
            afterEnd = j + 1;
            if (isSentenceEndChar(ch)) {
                if (afterEnd < maxAfter && isClosingPunct(cleanCodePoints[afterEnd])) {
                    afterEnd++;
                }
                break;
            }
            if (j === end && isSentenceEndChar(lastNonSpace) && isClosingPunct(ch)) {
                // Closing quote right after sentence end; continue to next sentence
                continue;
            }
        }
    }
    const contextAfter = cleanCodePoints.slice(end, afterEnd).join('').replace(/\s+/g, ' ').trim();

    return { contextBefore, contextAfter };
}

function findClosestTextMatch(cleanIndex, needle, fallbackOffset = 0) {
    const clean = cleanIndex?.cleanText || '';
    const trimmed = String(needle || '').trim();
    if (!clean || !trimmed) return null;

    const candidates = [];
    let searchFrom = 0;
    while (searchFrom <= clean.length - trimmed.length) {
        const idx = clean.indexOf(trimmed, searchFrom);
        if (idx < 0) break;
        const cpIdx = utf16IndexToCodePointOffset(clean, idx);
        candidates.push(cpIdx);
        searchFrom = idx + Math.max(1, trimmed.length);
    }
    if (candidates.length > 0) {
        candidates.sort((a, b) => Math.abs(a - (fallbackOffset || 0)) - Math.abs(b - (fallbackOffset || 0)));
        return { startChar: candidates[0], lengthCp: Array.from(trimmed).length };
    }

    // Try shorter prefix (up to 48 chars) if whitespace/punctuation near tail differs
    const needleCps = Array.from(trimmed);
    if (needleCps.length > 48) {
        const shortNeedle = needleCps.slice(0, 48).join('');
        const shortIdx = clean.indexOf(shortNeedle);
        if (shortIdx >= 0) {
            const cpIdx = utf16IndexToCodePointOffset(clean, shortIdx);
            return { startChar: cpIdx, lengthCp: needleCps.length };
        }
    }
    return null;
}

export function resolveQuoteRangeInChapter(cleanIndex, item, options = {}) {
    if (!cleanIndex || !cleanIndex.totalCleanLen || !item) return null;
    const strict = Boolean(options && options.strict);
    const total = cleanIndex.totalCleanLen;
    const targetText = String(item.text || item.sourceText || item.anchorExcerpt || item.excerpt || item.name || '').trim();
    const anchorJson = item.textAnchorJson || item.anchorTextAnchorJson || item.textAnchor || '';
    const fallbackOffset = Math.max(0, Math.min(total - 1, Number(item.charOffset ?? item.anchorCharOffset ?? 0)));
    const declaredLenCp = Number(item.lengthCp || 0);
    const targetCpLen = targetText ? Array.from(targetText).length : declaredLenCp > 0 ? declaredLenCp : 0;

    if (anchorJson) {
        const byAnchor = findBestAnchorOffset(cleanIndex, anchorJson, fallbackOffset);
        if (byAnchor !== null) {
            const span = targetCpLen > 0 ? targetCpLen : 24;
            return {
                startChar: byAnchor,
                endChar: Math.min(total, byAnchor + span),
                approx: false,
            };
        }
        if (strict) {
            return null;
        }
    }

    if (targetText) {
        const byText = findClosestTextMatch(cleanIndex, targetText, fallbackOffset);
        if (byText) {
            return {
                startChar: byText.startChar,
                endChar: Math.min(total, byText.startChar + byText.lengthCp),
                approx: false,
            };
        }
    }

    if (strict) {
        return null;
    }

    return {
        startChar: fallbackOffset,
        endChar: Math.min(total, fallbackOffset + Math.max(12, Math.min(48, targetCpLen || 24))),
        approx: true,
    };
}

export function captureSpreadPosition(
    frameEl,
    articleEl,
    index,
    chapterMeta,
    chapterCount,
    totalBookChars,
    spreadIdx,
    totalSpreads
) {
    let charOffset = 0;
    if (spreadIdx > 0 && frameEl && articleEl && index && index.totalCleanLen > 0) {
        const fRect = frameEl.getBoundingClientRect();
        const colProbeW = Math.max(120, Math.min(fRect.width * 0.45, 520));
        const probeXs = [fRect.left + 20, fRect.left + colProbeW * 0.35, fRect.left + colProbeW * 0.7];
        const probeYs = [fRect.top + 18, fRect.top + 38];
        let matched = null;

        for (const py of probeYs) {
            for (const px of probeXs) {
                const range = caretRangeAt(px, py);
                if (!range || !range.startContainer) continue;
                const el =
                    range.startContainer.nodeType === Node.ELEMENT_NODE
                        ? range.startContainer
                        : range.startContainer.parentElement;
                if (!el || !articleEl.contains(el)) continue;
                const r = range.getBoundingClientRect();
                if (r && r.left >= fRect.left - 8 && r.right <= fRect.right + 8 && r.bottom >= fRect.top - 4) {
                    matched = domPointToCleanOffset(index, range.startContainer, range.startOffset);
                    break;
                }
            }
            if (matched !== null) break;
        }

        if (matched === null) {
            const blocks = articleEl.querySelectorAll('p, h1, h2, h3, h4, blockquote, .fb2-verse, li');
            for (const blk of blocks) {
                const r = blk.getBoundingClientRect();
                if (r.right > fRect.left + 4 && r.left < fRect.left + colProbeW && r.bottom > fRect.top + 8) {
                    for (const entry of index.nodes) {
                        if (blk.contains(entry.node)) {
                            matched = entry.cleanStart;
                            break;
                        }
                    }
                    if (matched !== null) break;
                }
            }
        }

        if (matched === null) {
            matched = Math.round((spreadIdx / Math.max(1, totalSpreads)) * index.totalCleanLen);
        }
        charOffset = Math.max(0, Math.min(index.totalCleanLen, matched));
    }

    const textAnchor = index ? buildTextQuoteSelector(index.cleanCodePoints, charOffset) : '';
    const atLastSpread = spreadIdx >= totalSpreads - 1;
    let progressPercent = 0;
    if (atLastSpread && chapterMeta.index === chapterCount - 1) {
        progressPercent = 100;
    } else if (totalBookChars > 0) {
        const effectiveLocal = atLastSpread ? chapterMeta.charLength : charOffset;
        progressPercent = Math.max(0, Math.min(100, ((chapterMeta.startChar + effectiveLocal) / totalBookChars) * 100));
    }

    return {
        chapterIdx: chapterMeta.index,
        charOffset,
        textAnchor,
        progressPercent: Number(progressPercent.toFixed(2)),
    };
}

export function resolveSpreadForCleanOffset(frameEl, index, targetOffset, spreadStep, totalSpreads) {
    if (!frameEl || !index || index.totalCleanLen === 0 || targetOffset <= 0 || spreadStep <= 0) {
        return 0;
    }
    const pt = cleanOffsetToDomPoint(index, targetOffset);
    if (!pt) return 0;

    const rawLen = (pt.node.nodeValue || '').length;
    const range = document.createRange();
    range.setStart(pt.node, Math.min(pt.utf16Offset, rawLen));
    range.setEnd(pt.node, Math.min(pt.utf16Offset + 1, rawLen));

    let rect = range.getBoundingClientRect();
    if (!rect || (rect.width === 0 && rect.height === 0)) {
        const parentEl = pt.node.parentElement;
        if (parentEl) {
            rect = parentEl.getBoundingClientRect();
        }
    }
    if (!rect) {
        return Math.max(0, Math.min(totalSpreads - 1, Math.floor((targetOffset / index.totalCleanLen) * totalSpreads)));
    }

    const frameRect = frameEl.getBoundingClientRect();
    const relX = rect.left - frameRect.left + frameEl.scrollLeft;
    return Math.max(0, Math.min(totalSpreads - 1, Math.floor(relX / spreadStep)));
}
