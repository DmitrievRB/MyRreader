import { api } from '../api.js';
import { state } from '../state.js';
import { applyReflectionWorkspaceData } from './reflectionBadge.js';

let loadSeq = 0;

export async function loadCardfileData({ silent = false, onUpdated } = {}) {
    const seq = ++loadSeq;
    const cf = state.cardfile;
    if (!silent) {
        cf.loading = true;
        onUpdated?.();
    }
    try {
        const [quotes, tags, metaTags, bookmarks, notes, reflectionData] = await Promise.all([
            api.listQuotes({ kind: 'quote' }).catch(() => []),
            api.listQuoteTags().catch(() => []),
            api.listMetaTags().catch(() => []),
            api.listAllBookmarks().catch(() => []),
            api.listReflectionNotes('').catch(() => []),
            api.getReflectionState().catch(() => null),
        ]);
        if (seq !== loadSeq) return;
        cf.quotes = Array.isArray(quotes) ? quotes : [];
        cf.tags = Array.isArray(tags) ? tags : [];
        cf.metaTags = Array.isArray(metaTags) ? metaTags : [];
        cf.bookmarks = Array.isArray(bookmarks) ? bookmarks : [];
        cf.notes = Array.isArray(notes) ? notes : [];
        if (reflectionData) {
            applyReflectionWorkspaceData(reflectionData);
        }
        cf.loaded = true;
    } finally {
        if (seq === loadSeq) {
            cf.loading = false;
            onUpdated?.();
        }
    }
}
