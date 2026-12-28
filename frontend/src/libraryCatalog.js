const PATRONYMIC_RE = /^[а-я]{3,}(?:ович|евич|ьевич|ич|овна|евна|ьевна|ична|инична)$/;

export function getBookDisplayTitle(book) {
    if (!book) return '';
    return String(book.catalogTitle || '').trim() || String(book.title || '').trim();
}

export function getBookSeriesName(book) {
    if (!book) return '';
    return String(book.sequenceName || '').trim() || String(book.series || '').trim();
}

export function getBookSeriesNum(book) {
    if (!book) return 0;
    const fromCat = parseInt(String(book.sequenceNum || '').trim(), 10);
    if (Number.isFinite(fromCat) && fromCat > 0) return fromCat;
    const fromIdx = Number(book.seriesIndex || 0);
    return Number.isFinite(fromIdx) && fromIdx > 0 ? fromIdx : 0;
}

export function normalizeSearchText(str) {
    return String(str || '')
        .toLowerCase()
        .replace(/ё/g, 'е')
        .replace(/\s+/g, ' ')
        .trim();
}

export function cleanSeriesDisplay(rawSeries) {
    return String(rawSeries || '')
        .trim()
        .replace(/^[«"„']+|[»"“']+$/g, '')
        .replace(/\s+/g, ' ')
        .trim();
}

export function normalizeSeriesKey(rawSeries) {
    let s = cleanSeriesDisplay(rawSeries)
        .toLowerCase()
        .replace(/ё/g, 'е');
    if (!s) return '';
    s = s
        .replace(/^(?:серия|цикл)\s*:\s*/i, '')
        .replace(/\s*\((?:серия|цикл|трилогия|дилогия|тетралогия|пенталогия)\)\s*$/i, '')
        .replace(/[-–—:.,«»""''„“()]+/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();
    return s;
}

export function isRussianPatronymic(token) {
    const norm = String(token || '').toLowerCase().replace(/ё/g, 'е');
    return PATRONYMIC_RE.test(norm);
}

function parseSinglePerson(segment) {
    const rawWords = String(segment || '')
        .replace(/[.]+/g, ' ')
        .replace(/\s+/g, ' ')
        .trim()
        .split(' ')
        .map((w) => w.trim())
        .filter((w) => w.length > 0 && /[\p{L}\p{N}]/u.test(w));

    if (rawWords.length === 0) return null;

    let cleanWords = rawWords;
    if (rawWords.length >= 3) {
        const filtered = rawWords.filter((w) => !isRussianPatronymic(w));
        if (filtered.length >= 2) {
            cleanWords = filtered;
        }
    }

    const tokens = cleanWords
        .map((w) => w.toLowerCase().replace(/ё/g, 'е'))
        .sort();

    return {
        key: tokens.join(' '),
        tokens,
        display: rawWords.join(' '),
        displayClean: cleanWords.join(' '),
        hadPatronymic: cleanWords.length < rawWords.length,
        hasInitial: cleanWords.some((w) => w.length === 1),
    };
}

export function parseAuthorString(rawAuthor) {
    const trimmed = String(rawAuthor || '').trim();
    if (!trimmed) {
        return {
            persons: [],
            authorKey: 'a:__unknown__',
            isUnknown: true,
            displayClean: 'Неизвестный автор',
            hadPatronymic: false,
            hasInitial: false,
        };
    }

    const segments = trimmed
        .split(/[,;/&]+|\s+и\s+/i)
        .map((s) => s.trim())
        .filter(Boolean);

    const persons = [];
    const seenKeys = new Set();
    for (const seg of segments) {
        const p = parseSinglePerson(seg);
        if (p && !seenKeys.has(p.key)) {
            seenKeys.add(p.key);
            persons.push(p);
        }
    }

    if (persons.length === 0) {
        return {
            persons: [],
            authorKey: 'a:__unknown__',
            isUnknown: true,
            displayClean: 'Неизвестный автор',
            hadPatronymic: false,
            hasInitial: false,
        };
    }

    const sortedKeys = persons.map((p) => p.key).sort();
    return {
        persons,
        authorKey: `a:${sortedKeys.join('|')}`,
        isUnknown: false,
        displayClean: persons.map((p) => p.displayClean).join(', '),
        hadPatronymic: persons.some((p) => p.hadPatronymic),
        hasInitial: persons.some((p) => p.hasInitial),
    };
}

export function personsMatch(p1, p2) {
    if (!p1 || !p2) return false;
    if (p1.key === p2.key) return true;

    if (!p1.hasInitial && !p2.hasInitial) return false;

    const long1 = p1.tokens.filter((t) => t.length >= 3);
    const long2 = p2.tokens.filter((t) => t.length >= 3);
    const sharedSurname = long1.find((t) => long2.includes(t));
    if (!sharedSurname) return false;

    const rest1 = p1.tokens.filter((t) => t !== sharedSurname);
    const rest2 = p2.tokens.filter((t) => t !== sharedSurname);
    if (rest1.length === 0 || rest2.length === 0) return false;

    return rest1.some((a) => rest2.some((b) => a[0] === b[0] && (a.length === 1 || b.length === 1)));
}

export function authorsOverlap(personsA, personsB) {
    if ((!personsA || personsA.length === 0) && (!personsB || personsB.length === 0)) {
        return true;
    }
    if (!personsA || personsA.length === 0 || !personsB || personsB.length === 0) {
        return false;
    }
    for (const pa of personsA) {
        for (const pb of personsB) {
            if (personsMatch(pa, pb)) return true;
        }
    }
    return false;
}

function pickCanonicalAuthorDisplay(items) {
    if (!items || items.length === 0) return 'Неизвестный автор';
    const known = items.filter((it) => !it.parsed.isUnknown);
    if (known.length === 0) return 'Неизвестный автор';

    const stats = new Map();
    for (const it of known) {
        const label = it.parsed.displayClean;
        const entry = stats.get(label) || {
            label,
            count: 0,
            personCount: it.parsed.persons.length,
            hasInitial: it.parsed.hasInitial,
            hadPatronymic: it.parsed.hadPatronymic,
        };
        entry.count++;
        stats.set(label, entry);
    }

    const candidates = Array.from(stats.values()).sort((a, b) => {
        if (a.hasInitial !== b.hasInitial) return a.hasInitial ? 1 : -1;
        if (a.personCount !== b.personCount) return b.personCount - a.personCount;
        if (a.hadPatronymic !== b.hadPatronymic) return a.hadPatronymic ? 1 : -1;
        if (a.count !== b.count) return b.count - a.count;
        return a.label.localeCompare(b.label, 'ru');
    });

    return candidates[0]?.label || 'Неизвестный автор';
}

function pickCanonicalSeriesDisplay(items) {
    const stats = new Map();
    for (const it of items) {
        const label = cleanSeriesDisplay(getBookSeriesName(it.book));
        if (!label) continue;
        const entry = stats.get(label) || { label, count: 0 };
        entry.count++;
        stats.set(label, entry);
    }
    const candidates = Array.from(stats.values()).sort((a, b) => {
        if (a.count !== b.count) return b.count - a.count;
        // Prefer title-cased over all-lowercase
        const aUpper = (a.label.match(/[А-ЯA-Z]/g) || []).length;
        const bUpper = (b.label.match(/[А-ЯA-Z]/g) || []).length;
        if (aUpper !== bUpper) return bUpper - aUpper;
        return a.label.localeCompare(b.label, 'ru');
    });
    return candidates[0]?.label || 'Вне серии';
}

export function compareBooksInSeries(a, b) {
    const aHasSeries = Boolean(normalizeSeriesKey(getBookSeriesName(a)));
    const bHasSeries = Boolean(normalizeSeriesKey(getBookSeriesName(b)));
    const aIdx = aHasSeries && getBookSeriesNum(a) > 0 ? getBookSeriesNum(a) : Number.MAX_SAFE_INTEGER;
    const bIdx = bHasSeries && getBookSeriesNum(b) > 0 ? getBookSeriesNum(b) : Number.MAX_SAFE_INTEGER;
    if (aIdx !== bIdx) return aIdx - bIdx;
    return getBookDisplayTitle(a).localeCompare(getBookDisplayTitle(b), 'ru') || a.id - b.id;
}

export function buildSeriesStats(books) {
    const byKey = new Map();
    let noSeriesCount = 0;

    for (const b of books || []) {
        const key = normalizeSeriesKey(getBookSeriesName(b));
        if (!key) {
            noSeriesCount++;
            continue;
        }
        let group = byKey.get(key);
        if (!group) {
            group = { key, count: 0, labels: new Map() };
            byKey.set(key, group);
        }
        group.count++;
        const lbl = cleanSeriesDisplay(getBookSeriesName(b));
        if (lbl) {
            group.labels.set(lbl, (group.labels.get(lbl) || 0) + 1);
        }
    }

    const items = Array.from(byKey.values())
        .map((g) => {
            const bestLabel =
                Array.from(g.labels.entries()).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'ru'))[0]?.[0] ||
                g.key;
            return { key: g.key, label: bestLabel, count: g.count };
        })
        .sort((a, b) => a.label.localeCompare(b.label, 'ru'));

    return {
        items,
        hasNoSeries: noSeriesCount > 0,
        noSeriesCount,
    };
}

export function buildLibraryHierarchy(books, sortMode = 'author') {
    let secCounter = 0;

    const annotated = (books || []).map((book) => ({
        book,
        parsed: parseAuthorString(book.author),
        seriesKey: normalizeSeriesKey(getBookSeriesName(book)),
    }));

    if (sortMode === 'series') {
        const seriesMap = new Map();
        for (const item of annotated) {
            const key = item.seriesKey ? `s:${item.seriesKey}` : 's:__standalone__';
            if (!seriesMap.has(key)) {
                seriesMap.set(key, {
                    key,
                    seriesKey: item.seriesKey,
                    isStandalone: !item.seriesKey,
                    items: [],
                });
            }
            seriesMap.get(key).items.push(item);
        }

        const groups = Array.from(seriesMap.values()).sort((a, b) => {
            if (a.isStandalone !== b.isStandalone) return a.isStandalone ? 1 : -1;
            return pickCanonicalSeriesDisplay(a.items).localeCompare(pickCanonicalSeriesDisplay(b.items), 'ru');
        });

        const sections = groups.map((g) => {
            g.items.sort((x, y) => compareBooksInSeries(x.book, y.book));
            const seriesLabel = g.isStandalone ? 'Вне серии' : pickCanonicalSeriesDisplay(g.items);

            // Group distinct canonical authors within the series
            const authorKeys = new Map();
            for (const it of g.items) {
                if (!authorKeys.has(it.parsed.authorKey)) {
                    authorKeys.set(it.parsed.authorKey, []);
                }
                authorKeys.get(it.parsed.authorKey).push(it);
            }
            const authorLabels = Array.from(authorKeys.values()).map((arr) => pickCanonicalAuthorDisplay(arr));
            const authorLabel =
                authorLabels.length === 1
                    ? authorLabels[0]
                    : authorLabels.length <= 3
                      ? authorLabels.join(', ')
                      : 'Разные авторы';

            return {
                sectionId: `catalog-sec-${secCounter++}`,
                treeKey: g.key,
                author: authorLabel,
                series: seriesLabel,
                isStandalone: g.isStandalone,
                books: g.items.map((it) => it.book),
            };
        });

        return { mode: 'series', authors: [], sections };
    }

    // --- Default mode: Author -> Series -> seriesIndex asc ---

    // 1. Collect full-name authors for resolving standalone books written with initials (e.g. "А. Вольт")
    const fullAuthorRegistry = new Map();
    for (const item of annotated) {
        if (!item.parsed.isUnknown && !item.parsed.hasInitial) {
            if (!fullAuthorRegistry.has(item.parsed.authorKey)) {
                fullAuthorRegistry.set(item.parsed.authorKey, item.parsed.persons);
            }
        }
    }

    // 2. For books within the same seriesKey, cluster by overlapping authors (fixes missing patronymics / co-authors / initials)
    const seriesBuckets = new Map();
    for (const item of annotated) {
        item.canonicalAuthorKey = item.parsed.authorKey;
        if (item.seriesKey) {
            if (!seriesBuckets.has(item.seriesKey)) {
                seriesBuckets.set(item.seriesKey, []);
            }
            seriesBuckets.get(item.seriesKey).push(item);
        } else if (item.parsed.hasInitial && !item.parsed.isUnknown) {
            const matches = [];
            for (const [fullKey, fullPersons] of fullAuthorRegistry.entries()) {
                if (
                    fullPersons.length === item.parsed.persons.length &&
                    authorsOverlap(item.parsed.persons, fullPersons)
                ) {
                    matches.push(fullKey);
                }
            }
            if (matches.length === 1) {
                item.canonicalAuthorKey = matches[0];
            }
        }
    }

    for (const bucket of seriesBuckets.values()) {
        if (bucket.length <= 1) continue;

        // Union-find clustering within the same normalized series
        const parent = bucket.map((_, idx) => idx);
        const find = (x) => {
            while (parent[x] !== x) {
                parent[x] = parent[parent[x]];
                x = parent[x];
            }
            return x;
        };
        const unite = (a, b) => {
            const ra = find(a);
            const rb = find(b);
            if (ra !== rb) parent[rb] = ra;
        };

        for (let i = 0; i < bucket.length; i++) {
            for (let j = i + 1; j < bucket.length; j++) {
                if (
                    bucket[i].parsed.authorKey === bucket[j].parsed.authorKey ||
                    authorsOverlap(bucket[i].parsed.persons, bucket[j].parsed.persons)
                ) {
                    unite(i, j);
                }
            }
        }

        const clusters = new Map();
        for (let i = 0; i < bucket.length; i++) {
            const root = find(i);
            if (!clusters.has(root)) clusters.set(root, []);
            clusters.get(root).push(bucket[i]);
        }

        for (const cluster of clusters.values()) {
            // Choose the richest/most frequent authorKey in the cluster
            const keyStats = new Map();
            for (const it of cluster) {
                if (it.parsed.isUnknown) continue;
                const st = keyStats.get(it.parsed.authorKey) || {
                    key: it.parsed.authorKey,
                    count: 0,
                    personCount: it.parsed.persons.length,
                    hasInitial: it.parsed.hasInitial,
                };
                st.count++;
                keyStats.set(it.parsed.authorKey, st);
            }
            const best = Array.from(keyStats.values()).sort((a, b) => {
                if (a.hasInitial !== b.hasInitial) return a.hasInitial ? 1 : -1;
                if (a.personCount !== b.personCount) return b.personCount - a.personCount;
                return b.count - a.count;
            })[0];

            if (best) {
                for (const it of cluster) {
                    it.canonicalAuthorKey = best.key;
                }
            }
        }
    }

    // 3. Build Author -> Series hierarchy
    const authorMap = new Map();
    for (const item of annotated) {
        const aKey = item.canonicalAuthorKey;
        const isUnknown = aKey === 'a:__unknown__';
        if (!authorMap.has(aKey)) {
            authorMap.set(aKey, {
                key: aKey,
                isUnknown,
                items: [],
                seriesMap: new Map(),
            });
        }
        const aEntry = authorMap.get(aKey);
        aEntry.items.push(item);

        const sKey = item.seriesKey ? `${aKey}|s:${item.seriesKey}` : `${aKey}|s:__standalone__`;
        if (!aEntry.seriesMap.has(sKey)) {
            aEntry.seriesMap.set(sKey, {
                key: sKey,
                isStandalone: !item.seriesKey,
                items: [],
            });
        }
        aEntry.seriesMap.get(sKey).items.push(item);
    }

    const authors = Array.from(authorMap.values())
        .map((aEntry) => {
            const authorLabel = pickCanonicalAuthorDisplay(aEntry.items);
            const seriesList = Array.from(aEntry.seriesMap.values())
                .map((sEntry) => {
                    sEntry.items.sort((x, y) => compareBooksInSeries(x.book, y.book));
                    const seriesLabel = sEntry.isStandalone ? 'Вне серии' : pickCanonicalSeriesDisplay(sEntry.items);
                    return {
                        sectionId: `catalog-sec-${secCounter++}`,
                        treeKey: sEntry.key,
                        author: authorLabel,
                        series: seriesLabel,
                        isStandalone: sEntry.isStandalone,
                        books: sEntry.items.map((it) => it.book),
                    };
                })
                .sort((a, b) => {
                    if (a.isStandalone !== b.isStandalone) return a.isStandalone ? 1 : -1;
                    return a.series.localeCompare(b.series, 'ru');
                });

            return {
                key: aEntry.key,
                author: authorLabel,
                isUnknown: aEntry.isUnknown,
                totalBooks: aEntry.items.length,
                seriesList,
            };
        })
        .sort((a, b) => {
            if (a.isUnknown !== b.isUnknown) return a.isUnknown ? 1 : -1;
            return a.author.localeCompare(b.author, 'ru');
        });

    const sections = authors.flatMap((a) => a.seriesList);
    return { mode: 'author', authors, sections };
}

export function buildCanonicalBookIndex(books) {
    const hierarchy = buildLibraryHierarchy(books, 'author');
    const bookToAuthorKey = new Map();
    const authorStats = [];

    for (const a of hierarchy.authors) {
        authorStats.push({
            key: a.key,
            label: a.author,
            count: a.totalBooks,
            isUnknown: a.isUnknown,
        });
        for (const s of a.seriesList) {
            for (const b of s.books) {
                bookToAuthorKey.set(b.id, a.key);
            }
        }
    }

    return { bookToAuthorKey, authorStats };
}

export function buildAuthorStats(books) {
    return buildCanonicalBookIndex(books).authorStats;
}
