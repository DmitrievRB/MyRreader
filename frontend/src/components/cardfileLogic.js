import { normalizeSearchText } from '../libraryCatalog.js';
import { normalizeTagName } from '../textAnchor.js';

export const ROLE_INFO = {
    yellow: { icon: '🟡', label: 'Цитата / Контекст', short: 'Цитата' },
    green: { icon: '🟢', label: 'Факт / Аргумент «За»', short: 'Факт/За' },
    red: { icon: '🔴', label: 'Спорно / «Против»', short: 'Спорно' },
};

export const STATUS_INFO = {
    inbox: { label: 'Входящие', cls: 'inbox' },
    processed: { label: 'Обработана', cls: 'processed' },
    repository: { label: 'Выводы', cls: 'repository' },
    archive: { label: 'Архив', cls: 'archive' },
};

export function parseNoteTags(tagsJson) {
    if (!tagsJson) return [];
    try {
        const arr = JSON.parse(tagsJson);
        return Array.isArray(arr) ? arr.filter(Boolean) : [];
    } catch (_) {
        return [];
    }
}

export function getCardfileSummaryCounts(cf) {
    const quotes = (cf?.quotes || []).filter((q) => q.kind === 'quote');
    const inboxCount = quotes.filter((q) => q.status === 'inbox').length;
    const tagAnchorsCount = (cf?.tags || []).filter((t) => t.isAnchor).length;
    const bookmarksCount = (cf?.bookmarks || []).length;
    const archiveQuotesCount = quotes.filter((q) => q.status === 'repository' || q.status === 'archive').length;
    const notesCount = (cf?.notes || []).length;
    return {
        inboxCount,
        totalQuotesCount: quotes.length,
        bookmarksCount,
        tagAnchorsCount,
        anchorsTotalCount: bookmarksCount + tagAnchorsCount,
        archiveCount: archiveQuotesCount + notesCount,
        totalBadgeCount: quotes.length + bookmarksCount + tagAnchorsCount,
    };
}

export function resolveBookForEntry(entry, books = []) {
    const bid = Number(entry?.bookId || entry?.anchorBookId || 0);
    if (bid > 0) {
        const byId = books.find((b) => Number(b.id) === bid);
        if (byId) return byId;
    }
    const md5 = String(entry?.bookFileMd5 || entry?.anchorBookMd5 || '').trim().toLowerCase();
    if (md5) {
        const byMd5 = books.find((b) => String(b.fileMd5 || '').trim().toLowerCase() === md5);
        if (byMd5) return byMd5;
    }
    const fname = String(entry?.bookFilename || '').trim().toLowerCase();
    if (fname) {
        const byName = books.find((b) => String(b.filename || '').trim().toLowerCase() === fname);
        if (byName) return byName;
    }
    return null;
}

export function getEntryBookFilterKey(entry, books = []) {
    const resolved = resolveBookForEntry(entry, books);
    if (resolved) return `id:${resolved.id}`;
    const bid = Number(entry?.bookId || entry?.anchorBookId || 0);
    if (bid > 0) return `id:${bid}`;
    const md5 = String(entry?.bookFileMd5 || entry?.anchorBookMd5 || '').trim().toLowerCase();
    if (md5) return `md5:${md5}`;
    const title = String(entry?.bookTitle || '').trim();
    if (title) return `title:${title.toLowerCase()}`;
    return '';
}

export function getEntryBookMeta(entry, books = []) {
    const resolved = resolveBookForEntry(entry, books);
    const title =
        (resolved?.title || '').trim() ||
        (entry?.bookTitle || '').trim() ||
        (entry?.bookFilename || '').trim() ||
        'Книга не привязана';
    const author = (resolved?.author || '').trim() || (entry?.bookAuthor || '').trim();
    return { book: resolved, title, author };
}

export function buildBookFilterOptions(cf, books = []) {
    const map = new Map();
    const addEntry = (entry) => {
        const key = getEntryBookFilterKey(entry, books);
        if (!key || map.has(key)) return;
        const meta = getEntryBookMeta(entry, books);
        map.set(key, {
            key,
            label: meta.author ? `${meta.title} — ${meta.author}` : meta.title,
            title: meta.title,
        });
    };
    for (const q of cf?.quotes || []) addEntry(q);
    for (const b of cf?.bookmarks || []) addEntry(b);
    for (const t of cf?.tags || []) {
        if (t.isAnchor) addEntry(t);
    }
    return Array.from(map.values()).sort((a, b) => a.title.localeCompare(b.title, 'ru'));
}

export function matchesSearch(haystackParts, searchFilterQuery) {
    const q = normalizeSearchText(searchFilterQuery || '');
    if (!q) return true;
    const combined = normalizeSearchText(haystackParts.filter(Boolean).join(' '));
    return combined.includes(q);
}

export function matchesBookFilter(entry, bookFilter, books = []) {
    if (!bookFilter || bookFilter === '0' || bookFilter === 0) return true;
    return getEntryBookFilterKey(entry, books) === String(bookFilter);
}

export function getTagsIndex(cf) {
    const quotes = (cf?.quotes || []).filter((q) => q.kind === 'quote');
    const byNorm = new Map();

    for (const t of cf?.tags || []) {
        byNorm.set(t.normalizedName, {
            id: t.id,
            name: t.name,
            normalizedName: t.normalizedName,
            isAnchor: Boolean(t.isAnchor),
            tagObj: t,
            total: 0,
            yellow: 0,
            green: 0,
            red: 0,
        });
    }

    for (const q of quotes) {
        for (const qt of q.tags || []) {
            const norm = qt.normalizedName || normalizeTagName(qt.name);
            if (!norm) continue;
            let rec = byNorm.get(norm);
            if (!rec) {
                rec = {
                    id: qt.id || 0,
                    name: qt.name,
                    normalizedName: norm,
                    isAnchor: Boolean(qt.isAnchor),
                    tagObj: qt,
                    total: 0,
                    yellow: 0,
                    green: 0,
                    red: 0,
                };
                byNorm.set(norm, rec);
            }
            rec.total += 1;
            if (q.role === 'green') rec.green += 1;
            else if (q.role === 'red') rec.red += 1;
            else rec.yellow += 1;
        }
    }

    return Array.from(byNorm.values())
        .filter((it) => it.total > 0 || it.isAnchor)
        .sort((a, b) => b.total - a.total || a.name.localeCompare(b.name, 'ru'));
}

export function filterQuoteList(
    quotes,
    { status = '', statusSet = null, tagNorm = '', memberNormSet = null, role = '', bookFilter = '0', searchQuery = '' } = {},
    books = []
) {
    return (quotes || []).filter((q) => {
        if (q.kind !== 'quote') return false;
        if (status && q.status !== status) return false;
        if (statusSet && !statusSet.has(q.status)) return false;
        if (role && q.role !== role) return false;
        if (!matchesBookFilter(q, bookFilter, books)) return false;
        if (tagNorm && tagNorm !== '__all__') {
            const hasTag = (q.tags || []).some((t) => (t.normalizedName || normalizeTagName(t.name)) === tagNorm);
            if (!hasTag) return false;
        }
        if (memberNormSet && memberNormSet.size > 0) {
            const hasAny = (q.tags || []).some((t) => memberNormSet.has(t.normalizedName || normalizeTagName(t.name)));
            if (!hasAny) return false;
        }
        const meta = getEntryBookMeta(q, books);
        return matchesSearch(
            [
                q.text,
                q.contextBefore,
                q.contextAfter,
                q.comment,
                meta.title,
                meta.author,
                ...(q.tags || []).map((t) => t.name),
            ],
            searchQuery
        );
    });
}

export function filterBookmarksList(bookmarks, { bookFilter = '0', searchQuery = '' } = {}, books = []) {
    return (bookmarks || []).filter((bm) => {
        if (!matchesBookFilter(bm, bookFilter, books)) return false;
        const bMeta = getEntryBookMeta(bm, books);
        return matchesSearch([bm.excerpt, bm.note, bMeta.title, bMeta.author], searchQuery);
    });
}

export function filterTagAnchorsList(tags, { bookFilter = '0', searchQuery = '' } = {}, books = []) {
    return (tags || [])
        .filter((t) => t.isAnchor)
        .filter((t) => {
            if (!matchesBookFilter(t, bookFilter, books)) return false;
            const bMeta = getEntryBookMeta(t, books);
            return matchesSearch([t.name, t.anchorExcerpt, bMeta.title, bMeta.author], searchQuery);
        });
}

export function filterNotesList(notes, { statusSet = null, searchQuery = '' } = {}) {
    return (notes || []).filter((n) => {
        if (statusSet && !statusSet.has(n.status)) return false;
        const nTags = parseNoteTags(n.tagsJson);
        return matchesSearch([n.title, n.body, ...nTags], searchQuery);
    });
}
