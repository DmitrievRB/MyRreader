export const LOOKUP_MAX_QUERY_RUNES = 120;

const TRIM_EDGE_CHARS = new Set(Array.from(' \t\r\n«»"\'„“”‚‘.,:;!?()[]{}—–-…'));

/**
 * Normalizes selected text identically to the Go lookup backend:
 * trims outer punctuation/whitespace, collapses internal whitespace,
 * and measures length in Unicode code points.
 */
export function normalizeLookupText(raw) {
    const chars = Array.from(String(raw ?? ''));
    let start = 0;
    let end = chars.length;
    while (start < end && TRIM_EDGE_CHARS.has(chars[start])) {
        start++;
    }
    while (end > start && TRIM_EDGE_CHARS.has(chars[end - 1])) {
        end--;
    }
    const collapsed = chars.slice(start, end).join('').replace(/\s+/g, ' ').trim();
    const length = Array.from(collapsed).length;
    return {
        text: collapsed,
        length,
        tooLong: length > LOOKUP_MAX_QUERY_RUNES,
        valid: length > 0 && length <= LOOKUP_MAX_QUERY_RUNES,
    };
}

/**
 * Builds a Russian Wikipedia search URL for fallback navigation.
 */
export function buildWikipediaSearchUrl(query) {
    const clean = String(query ?? '').trim();
    if (!clean) return 'https://ru.wikipedia.org';
    return `https://ru.wikipedia.org/w/index.php?search=${encodeURIComponent(clean)}`;
}

/**
 * Formats lookup result into a plain text snippet suitable for clipboard copying.
 */
export function formatLookupCopyText(result) {
    if (!result) return '';
    const title = String(result.title || result.query || '').trim();
    const desc = String(result.description || '').trim();
    const extract = String(result.extract || '').trim();
    const header = [title, desc].filter(Boolean).join(' — ');
    if (header && extract) return `${header}\n\n${extract}`;
    return header || extract;
}

/**
 * Formats a human-readable error message for network/offline lookup failures.
 */
export function formatLookupErrorMessage(err, isOnline = true) {
    if (isOnline === false) {
        return 'Нет подключения к интернету. Карточка работает в офлайн-режиме только для слов из кэша.';
    }
    const msg = String(err?.message ?? err ?? '').trim();
    const lower = msg.toLowerCase();
    if (
        !msg ||
        lower.includes('deadline') ||
        lower.includes('timeout') ||
        lower.includes('dial') ||
        lower.includes('no such host') ||
        lower.includes('network') ||
        lower.includes('connection') ||
        lower.includes('eof') ||
        lower.includes('http 5') ||
        lower.includes('http 429')
    ) {
        return 'Не удалось связаться с русской Википедией. Проверьте подключение к интернету и попробуйте снова.';
    }
    return msg;
}

/**
 * Builds a normalized view-model for wordMeaningCard from async lookup state.
 */
export function buildMeaningViewState({ status, query, result = null, error = null, isOnline = true }) {
    const cleanQuery = String(query || '').trim();

    if (status === 'loading') {
        return {
            status: 'loading',
            title: cleanQuery || 'Значение',
            description: '',
            extract: '',
            isDisambiguation: false,
            fromCache: false,
            url: '',
            copyText: '',
            message: 'Поиск в русской Википедии…',
        };
    }

    if (status === 'error') {
        return {
            status: 'error',
            title: cleanQuery || 'Значение',
            description: '',
            extract: '',
            isDisambiguation: false,
            fromCache: false,
            url: buildWikipediaSearchUrl(cleanQuery),
            copyText: '',
            message: formatLookupErrorMessage(error, isOnline),
        };
    }

    if (!result || result.type === 'not_found') {
        const displayQuery = String(result?.query || cleanQuery || 'Запрос').trim();
        return {
            status: 'not_found',
            title: displayQuery,
            description: '',
            extract: '',
            isDisambiguation: false,
            fromCache: Boolean(result?.fromCache),
            url: String(result?.url || '').trim() || buildWikipediaSearchUrl(displayQuery),
            copyText: '',
            message: 'Не найдено в русской Википедии',
        };
    }

    const title = String(result.title || cleanQuery).trim();
    const description = String(result.description || '').trim();
    const extract = String(result.extract || '').trim();
    const url = String(result.url || '').trim() || buildWikipediaSearchUrl(title);
    const copyText = formatLookupCopyText({ ...result, title, description, extract });

    return {
        status: 'result',
        title,
        description,
        extract,
        isDisambiguation: result.type === 'disambiguation',
        fromCache: Boolean(result.fromCache),
        url,
        copyText,
        message: '',
    };
}

/**
 * Guards async lookup completions against stale responses after close or new selection.
 */
export function createLookupRequestGuard() {
    let seq = 0;
    let activeToken = 0;

    return {
        next() {
            seq += 1;
            activeToken = seq;
            return activeToken;
        },
        invalidate() {
            activeToken = 0;
        },
        isCurrent(token) {
            return token > 0 && token === activeToken;
        },
    };
}

/**
 * Computes popover coordinates clamped inside the reader viewport container.
 */
export function computePopoverPosition(containerRect, anchorRect, cardWidth = 360, cardHeight = 240, margin = 10) {
    const cWidth = Math.max(240, Number(containerRect?.width || 800));
    const cHeight = Math.max(200, Number(containerRect?.height || 600));
    const cLeft = Number(containerRect?.left || 0);
    const cTop = Number(containerRect?.top || 0);
    const cBottom = Number(containerRect?.bottom ?? cTop + cHeight);

    const aLeft = Number(anchorRect?.left ?? cLeft + cWidth * 0.5);
    const aRight = Number(anchorRect?.right ?? aLeft);
    const aTop = Number(anchorRect?.top ?? cTop + cHeight * 0.35);
    const aBottom = Number(anchorRect?.bottom ?? aTop);

    const targetCenterX = (aLeft + aRight) * 0.5 - cLeft;
    let left = targetCenterX - cardWidth * 0.5;
    left = Math.max(margin, Math.min(cWidth - cardWidth - margin, left));

    const spaceAbove = aTop - cTop;
    const spaceBelow = cBottom - aBottom;

    let top;
    if (spaceBelow >= cardHeight + 14 || spaceBelow >= spaceAbove) {
        top = aBottom - cTop + 8;
    } else {
        top = aTop - cTop - cardHeight - 8;
    }
    top = Math.max(margin, Math.min(cHeight - cardHeight - margin, top));

    return {
        left: Math.round(left),
        top: Math.round(top),
    };
}
