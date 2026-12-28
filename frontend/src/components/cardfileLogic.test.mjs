import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
    getCardfileSummaryCounts,
    getTagsIndex,
    filterQuoteList,
    filterBookmarksList,
    filterTagAnchorsList,
    filterNotesList,
    resolveBookForEntry,
} from './cardfileLogic.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '..', '..', '..');

function loadFixtureCardfile() {
    const seedPath = path.join(repoRoot, 'testdata', 'quotes_fixture', 'quotes_seed.json');
    const seed = JSON.parse(fs.readFileSync(seedPath, 'utf8'));

    const book = {
        id: 1,
        title: seed.bookTitle,
        author: seed.bookAuthor,
        filename: seed.bookFile,
        fileMd5: 'fixture-md5-001',
    };

    const tagMap = new Map();
    let tagId = 1;
    const ensureTag = (name) => {
        const norm = name.trim().toLowerCase();
        if (!tagMap.has(norm)) {
            tagMap.set(norm, {
                id: tagId++,
                name,
                normalizedName: norm,
                isAnchor: false,
                anchorBookId: 0,
                anchorBookMd5: '',
                anchorChapterIdx: 0,
                anchorCharOffset: 0,
                anchorExcerpt: '',
            });
        }
        return tagMap.get(norm);
    };

    const quotes = seed.quotes.map((q, idx) => ({
        id: idx + 1,
        uuid: q.uuid,
        bookId: 1,
        bookFileMd5: book.fileMd5,
        bookFilename: book.filename,
        bookTitle: book.title,
        bookAuthor: book.author,
        kind: q.kind,
        role: q.role,
        text: q.text,
        contextBefore: q.contextBefore,
        contextAfter: q.contextAfter,
        comment: q.comment,
        chapterIdx: q.chapterIdx,
        charOffset: q.charOffset,
        progressPercent: q.progressPercent,
        status: q.status,
        tags: q.tags.map((t) => ensureTag(t)),
    }));

    for (const ta of seed.tagAnchors) {
        const tag = ensureTag(ta.name);
        tag.isAnchor = true;
        tag.anchorBookId = 1;
        tag.anchorBookMd5 = book.fileMd5;
        tag.anchorChapterIdx = ta.chapterIdx;
        tag.anchorCharOffset = ta.charOffset;
        tag.anchorExcerpt = ta.anchorExcerpt;
    }

    const bookmarks = seed.bookmarks.map((bm, idx) => ({
        id: idx + 1,
        syncId: bm.uuid,
        bookId: 1,
        bookTitle: book.title,
        bookAuthor: book.author,
        bookFilename: book.filename,
        bookFileMd5: book.fileMd5,
        chapterIdx: bm.chapterIdx,
        charOffset: bm.charOffset,
        excerpt: bm.excerpt,
        note: bm.note,
        progressPercent: bm.progressPercent,
        isOrphan: false,
    }));

    const notes = [
        {
            id: 1,
            title: 'Проверка временем',
            body: 'Сквозная ось надёжности',
            status: 'repository',
            tagsJson: JSON.stringify(['уважение', 'успех']),
        },
        {
            id: 2,
            title: 'Старая заметка',
            body: 'Архивный материал',
            status: 'archive',
            tagsJson: JSON.stringify(['дружба']),
        },
    ];

    return {
        book,
        cf: {
            quotes,
            tags: Array.from(tagMap.values()),
            metaTags: [],
            bookmarks,
            notes,
        },
    };
}

test('cardfile counts, tabs, and solitaire role balance match quotes_seed.json', () => {
    const { book, cf } = loadFixtureCardfile();
    const counts = getCardfileSummaryCounts(cf);

    assert.equal(counts.totalQuotesCount, 26);
    assert.equal(counts.bookmarksCount, 3);
    assert.equal(counts.tagAnchorsCount, 1);
    assert.equal(counts.anchorsTotalCount, 4);
    assert.ok(counts.inboxCount >= 20, `expected >= 20 inbox quotes, got ${counts.inboxCount}`);
    assert.equal(counts.archiveCount, 3); // 1 repository quote + 2 notes

    const tagsIdx = getTagsIndex(cf);
    const respect = tagsIdx.find((t) => t.normalizedName === 'уважение');
    const friendship = tagsIdx.find((t) => t.normalizedName === 'дружба');
    const agora = tagsIdx.find((t) => t.normalizedName === 'агорафобия');

    assert.ok(respect && respect.yellow > 0 && respect.green > 0 && respect.red > 0);
    assert.ok(friendship && friendship.total === 7 && friendship.red === 0);
    assert.ok(agora && agora.isAnchor && agora.total === 1);

    // Filter inbox tab
    const inboxOnly = filterQuoteList(cf.quotes, { status: 'inbox' }, [book]);
    assert.equal(inboxOnly.length, counts.inboxCount);

    // Filter solitaire by tag + search query matching hidden context
    const byHiddenContext = filterQuoteList(
        cf.quotes,
        { tagNorm: 'агорафобия', searchQuery: 'просторных площадях' },
        [book]
    );
    assert.equal(byHiddenContext.length, 1);

    // Anchors and bookmarks filtering
    assert.equal(filterTagAnchorsList(cf.tags, { searchQuery: 'агорафобия' }, [book]).length, 1);
    assert.equal(filterBookmarksList(cf.bookmarks, { searchQuery: 'доверия' }, [book]).length, 1);

    // Archive / repository notes filtering
    assert.equal(filterNotesList(cf.notes, { statusSet: new Set(['repository']) }).length, 1);
    assert.equal(filterNotesList(cf.notes, { statusSet: new Set(['repository', 'archive']) }).length, 2);
});

test('resolveBookForEntry falls back to MD5 or filename when bookId is missing', () => {
    const books = [{ id: 42, title: 'Том 1', fileMd5: 'ABC123', filename: 'tom1.fb2.zip' }];
    assert.equal(resolveBookForEntry({ bookId: 0, bookFileMd5: 'abc123' }, books)?.id, 42);
    assert.equal(resolveBookForEntry({ bookId: 0, bookFilename: 'TOM1.FB2.ZIP' }, books)?.id, 42);
    assert.equal(resolveBookForEntry({ bookId: 0, bookFileMd5: 'missing' }, books), null);
});
