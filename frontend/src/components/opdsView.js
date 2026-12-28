import { api } from '../api.js';
import { state } from '../state.js';
import { normalizeSearchText } from '../libraryCatalog.js';
import seriesFlourishLeft from '../assets/images/series-flourish-left.png';
import seriesFlourishRight from '../assets/images/series-flourish-right.png';
import { renderOPDSSourceList, closeOPDSModals } from './opdsSourceList.js';

export { renderOPDSSourceList, closeOPDSModals };

let opdsRequestSeq = 0;
let lastOpdsRequest = null;

const OPDS_PRESETS = [
    { name: 'Флибуста (OPDS)', url: 'https://flibusta.is/opds' },
    { name: 'Либрусек (OPDS)', url: 'http://lib.rus.ec/opds' },
    { name: 'Calibre (локальный)', url: 'http://localhost:8080/opds' },
    { name: 'Standard Ebooks', url: 'https://standardebooks.org/feeds/opds' },
    { name: 'Project Gutenberg', url: 'https://m.gutenberg.org/ebooks.opds/' },
];

export async function openOPDSCatalog(catalogId, { onRenderBookcase, onRenderSidebar }) {
    const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(catalogId));
    if (!cat) return;

    state.activeSourceType = 'opds';
    state.activeOpdsCatalogId = cat.id;
    state.opds.catalogId = cat.id;
    state.opds.feed = null;
    state.opds.error = '';
    state.opds.history = [];
    state.opds.searchQuery = '';
    state.opds.breadcrumbs = [{ title: cat.name, url: '' }];
    state.opds.loading = true;

    onRenderSidebar();
    onRenderBookcase();

    await loadOPDSFeed(cat.id, '', {
        pushHistory: false,
        title: cat.name,
        resetBreadcrumbs: true,
        onRenderBookcase,
    });
}

function matchSearchModeSection(sections, mode) {
    if (!Array.isArray(sections) || sections.length === 0) return null;
    if (mode === 'authors') {
        return sections.find((s) => /searchtype=authors/i.test(s.navigateUrl || '')) || null;
    }
    if (mode === 'sequences') {
        return (
            sections.find(
                (s) =>
                    /\/sequences\//i.test(s.navigateUrl || '') ||
                    /searchtype=sequences/i.test(s.navigateUrl || '') ||
                    /серий|серии/i.test(s.title || '')
            ) || null
        );
    }
    if (mode === 'books') {
        return sections.find((s) => /searchtype=books/i.test(s.navigateUrl || '')) || null;
    }
    return null;
}

function normalizeRus(str) {
    return String(str || '')
        .toLowerCase()
        .replace(/ё/g, 'е')
        .replace(/[^a-zа-я0-9]+/gi, ' ')
        .trim();
}

function tokenizeRussian(str) {
    const norm = normalizeRus(str);
    return norm ? norm.split(/\s+/).filter(Boolean) : [];
}

function stemPrefix(word) {
    if (word.length >= 6) return word.slice(0, word.length - 2);
    if (word.length === 5) return word.slice(0, 4);
    return word;
}

function scoreTextMatch(candidate, target) {
    const candNorm = normalizeRus(candidate);
    const targNorm = normalizeRus(target);
    if (!candNorm || !targNorm) return 0;
    if (candNorm === targNorm) return 100;
    if (candNorm.includes(targNorm) || targNorm.includes(candNorm)) return 80;

    const candTokens = tokenizeRussian(candNorm);
    const targTokens = tokenizeRussian(targNorm).filter((t) => t.length >= 3);
    if (targTokens.length === 0 || candTokens.length === 0) return 0;

    const candStems = candTokens.map(stemPrefix);
    const matched = targTokens.filter((t) => {
        const st = stemPrefix(t);
        return candTokens.some((ct, i) => ct === t || ct.startsWith(st) || candStems[i].startsWith(st));
    });
    if (matched.length === targTokens.length) return 60;
    return 0;
}

const COMMON_FIRST_NAMES = new Set([
    'александр', 'алексей', 'андрей', 'антон', 'артем', 'артур', 'борис', 'вадим', 'валентин',
    'валерий', 'василий', 'виктор', 'виталий', 'владимир', 'владислав', 'вячеслав', 'геннадий',
    'георгий', 'глеб', 'григорий', 'даниил', 'данил', 'денис', 'дмитрий', 'евгений', 'егор',
    'иван', 'игорь', 'илья', 'кирилл', 'константин', 'лев', 'леонид', 'максим', 'марат', 'марк',
    'матвей', 'михаил', 'никита', 'ник', 'николай', 'олег', 'павел', 'петр', 'роман', 'руслан',
    'семен', 'сергей', 'станислав', 'степан', 'тимур', 'федор', 'эдуард', 'юрий', 'ярослав',
    'анна', 'анастасия', 'валентина', 'валерия', 'вера', 'виктория', 'галина', 'дарья', 'екатерина',
    'елена', 'елизавета', 'жанна', 'зоя', 'инна', 'ирина', 'ксения', 'лариса', 'любовь', 'людмила',
    'маргарита', 'марина', 'мария', 'надежда', 'наталья', 'нина', 'оксана', 'ольга', 'полина',
    'светлана', 'софия', 'софья', 'тамара', 'татьяна', 'ульяна', 'юлия', 'яна',
]);

function orderAuthorSearchTokens(tokens) {
    if (!Array.isArray(tokens) || tokens.length <= 1) return tokens || [];
    const nonNames = tokens.filter((t) => t.length >= 2 && !COMMON_FIRST_NAMES.has(t));
    const names = tokens.filter((t) => t.length >= 2 && COMMON_FIRST_NAMES.has(t));
    if (nonNames.length > 0) {
        return [...nonNames, ...names];
    }
    return [tokens[tokens.length - 1], ...tokens.slice(0, -1)];
}

function findBestAuthorSection(sections, authorTokens) {
    if (!Array.isArray(sections) || sections.length === 0 || authorTokens.length === 0) return null;
    let bestSec = null;
    let bestScore = 0;

    for (const sec of sections) {
        const candTokens = tokenizeRussian(sec.title);
        if (candTokens.length === 0) continue;

        let exactHits = 0;
        let stemHits = 0;
        for (const at of authorTokens) {
            const st = stemPrefix(at);
            if (candTokens.includes(at)) {
                exactHits++;
                stemHits++;
            } else if (candTokens.some((ct) => ct.startsWith(st) || stemPrefix(ct) === st)) {
                stemHits++;
            }
        }
        if (stemHits < authorTokens.length) continue;

        const score = exactHits === authorTokens.length ? 100 - candTokens.length : 70 - candTokens.length;
        if (score > bestScore) {
            bestScore = score;
            bestSec = sec;
        }
    }
    return bestSec;
}

function pickBestSectionByTarget(sections, targets) {
    let best = null;
    let bestScore = 0;
    for (const sec of sections || []) {
        for (const t of targets) {
            if (!t) continue;
            const s = scoreTextMatch(sec.title, t);
            if (s > bestScore) {
                bestScore = s;
                best = sec;
            }
        }
    }
    return bestScore >= 60 ? best : null;
}

export async function searchFlibustaForBook(
    catalogId,
    { author = '', series = '', title = '' } = {},
    { onRenderBookcase, onRenderSidebar, showToast } = {}
) {
    const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(catalogId));
    if (!cat) return;

    const cleanAuthor = String(author || '').trim();
    const cleanSeries = String(series || '').trim();
    const cleanTitle = String(title || '').trim();
    const target = cleanSeries || cleanTitle;

    if (!cleanAuthor && !target) {
        await openOPDSCatalog(cat.id, { onRenderBookcase, onRenderSidebar });
        return;
    }

    const token = ++opdsRequestSeq;
    const isAlive = () =>
        token === opdsRequestSeq && state.activeSourceType === 'opds' && state.activeOpdsCatalogId === cat.id;

    lastOpdsRequest = { type: 'search', catalogId: cat.id, query: cleanAuthor || target };

    state.activeSourceType = 'opds';
    state.activeOpdsCatalogId = cat.id;
    state.opds.catalogId = cat.id;
    state.opds.feed = null;
    state.opds.error = '';
    state.opds.history = [];
    state.opds.searchQuery = cleanAuthor || target;
    state.opds.breadcrumbs = [
        { title: cat.name, url: '' },
        { title: `Поиск: ${[cleanAuthor, target].filter(Boolean).join(' → ')}`, url: '' },
    ];
    state.opds.loading = true;
    state.opds.loadingHint = cleanAuthor
        ? `Ищем автора «${cleanAuthor}» на Флибусте…`
        : `Ищем «${target}» на Флибусте…`;

    onRenderSidebar();
    onRenderBookcase();

    const setHint = (msg) => {
        if (!isAlive()) return;
        state.opds.loadingHint = msg;
        onRenderBookcase();
    };

    const isFlibusta = cat.builtinKey === 'flibusta' || /flibusta|флибуст/i.test(`${cat.name || ''} ${cat.url || ''}`);
    const flibustaBase = String(cat.url || '').replace(/\/+$/, '');

    const searchInMode = async (qStr, mode) => {
        if (isFlibusta && mode === 'authors' && flibustaBase) {
            const directURL = `${flibustaBase}/search?searchType=authors&searchTerm=${encodeURIComponent(qStr)}`;
            const directFeed = await api.browseOPDS(cat.id, directURL);
            if (!isAlive()) return null;
            return directFeed;
        }
        const menuFeed = await api.searchOPDS(cat.id, '', '', qStr);
        if (!isAlive()) return null;
        if ((menuFeed?.books || []).length > 0 || (menuFeed?.sections || []).length === 0) {
            return menuFeed;
        }
        const sec = matchSearchModeSection(menuFeed.sections, mode);
        if (!sec || !sec.navigateUrl) return menuFeed;
        const subFeed = await api.browseOPDS(cat.id, sec.navigateUrl);
        if (!isAlive()) return null;
        return subFeed;
    };

    try {
        let authorSec = null;
        const authorTokens = tokenizeRussian(cleanAuthor);

        if (authorTokens.length > 0) {
            const candidates = orderAuthorSearchTokens(authorTokens);
            if (authorTokens.length >= 2) candidates.push(cleanAuthor);

            for (const qTok of candidates) {
                setHint(`Ищем автора «${qTok}» на Флибусте…`);
                try {
                    const authorsFeed = await searchInMode(qTok, 'authors');
                    if (!isAlive()) return;
                    authorSec = findBestAuthorSection(authorsFeed?.sections || [], authorTokens);
                    if (authorSec) break;
                } catch (_) {
                    if (!isAlive()) return;
                    continue;
                }
            }
        }

        if (!authorSec) {
            // Fallback: author not found — search directly by series or title
            const fallbackMode = cleanSeries ? 'sequences' : 'books';
            const fallbackQuery = cleanSeries || cleanTitle || cleanAuthor;
            setHint(`Автор не найден, ищем «${fallbackQuery}»…`);
            const fbFeed = await searchInMode(fallbackQuery, fallbackMode);
            if (!isAlive()) return;

            state.opds.feed = fbFeed;
            state.opds.searchQuery = fallbackQuery;
            state.opds.breadcrumbs = [
                { title: cat.name, url: '' },
                { title: `Поиск: «${fallbackQuery}»`, url: fbFeed?.selfUrl || '' },
            ];
            state.opds.loading = false;
            state.opds.loadingHint = '';
            onRenderBookcase();
            return;
        }

        // Step 2: Determine author sub-URLs (skip slow /opds/author/{id} page on Flibusta when author ID is known)
        const authorIdMatch = isFlibusta ? String(authorSec.navigateUrl || '').match(/\/author\/(\d+)(?:\/|$)/i) : null;
        const flibustaAuthorID = authorIdMatch ? authorIdMatch[1] : '';

        let authorFeed = null;
        let authorSecs = [];
        let seriesRootURL = '';
        let allBooksURL = '';
        let allBooksTitle = 'Все книги';

        if (flibustaAuthorID && flibustaBase) {
            seriesRootURL = `${flibustaBase}/authorsequences/${flibustaAuthorID}`;
            allBooksURL = `${flibustaBase}/author/${flibustaAuthorID}/alphabet`;
        } else {
            setHint(`Открываем автора «${authorSec.title}»…`);
            authorFeed = await api.browseOPDS(cat.id, authorSec.navigateUrl);
            if (!isAlive()) return;
            authorSecs = authorFeed?.sections || [];

            const seriesRootSec = authorSecs.find((s) => {
                const nav = (s.navigateUrl || '').toLowerCase();
                const t = (s.title || '').toLowerCase();
                return (
                    nav.includes('/authorsequences') ||
                    nav.includes('/sequences') ||
                    (t.includes('сери') && !t.includes('вне сери'))
                );
            });
            if (seriesRootSec?.navigateUrl) seriesRootURL = seriesRootSec.navigateUrl;

            const allBooksSec =
                authorSecs.find((s) => /\/alphabet/i.test(s.navigateUrl || '')) ||
                authorSecs.find((s) => /все книги|по алфавиту/i.test(s.title || '')) ||
                authorSecs.find((s) => /\/time/i.test(s.navigateUrl || ''));
            if (allBooksSec?.navigateUrl) {
                allBooksURL = allBooksSec.navigateUrl;
                allBooksTitle = allBooksSec.title || allBooksTitle;
            }
        }

        let finalFeed = authorFeed;
        let finalCrumbs = [
            { title: cat.name, url: '' },
            { title: authorSec.title, url: authorFeed?.selfUrl || authorSec.navigateUrl },
        ];
        const nextHistory = [];

        // Step 3a: Try author's series if series is specified
        let matchedSeriesFeed = null;
        if (cleanSeries && seriesRootURL) {
            setHint(`Ищем серию «${cleanSeries}» у ${authorSec.title}…`);
            const seriesListFeed = await api.browseOPDS(cat.id, seriesRootURL);
            if (!isAlive()) return;

            const matchedSeriesSec = pickBestSectionByTarget(seriesListFeed?.sections || [], [
                cleanSeries,
                cleanTitle,
            ]);
            if (matchedSeriesSec && matchedSeriesSec.navigateUrl) {
                setHint(`Открываем серию «${matchedSeriesSec.title}»…`);
                matchedSeriesFeed = await api.browseOPDS(cat.id, matchedSeriesSec.navigateUrl);
                if (!isAlive()) return;

                if (authorFeed) {
                    nextHistory.push({
                        feed: authorFeed,
                        breadcrumbs: finalCrumbs.slice(),
                        searchQuery: cleanAuthor,
                    });
                }
                nextHistory.push({
                    feed: seriesListFeed,
                    breadcrumbs: [
                        ...finalCrumbs,
                        { title: 'Книги по сериям', url: seriesListFeed?.selfUrl || seriesRootURL },
                    ],
                    searchQuery: cleanAuthor,
                });
                finalFeed = matchedSeriesFeed;
                finalCrumbs = [
                    { title: cat.name, url: '' },
                    { title: authorSec.title, url: authorFeed?.selfUrl || authorSec.navigateUrl },
                    { title: matchedSeriesSec.title, url: matchedSeriesFeed?.selfUrl || matchedSeriesSec.navigateUrl },
                ];
            }
        }

        // Step 3b: If no series found/specified, check author's "All books"
        if (!matchedSeriesFeed && target && allBooksURL) {
            setHint(`Ищем «${target}» среди книг ${authorSec.title}…`);
            const allBooksFeed = await api.browseOPDS(cat.id, allBooksURL);
            if (!isAlive()) return;

            const matchingBooks = (allBooksFeed?.books || []).filter(
                (b) =>
                    scoreTextMatch(b.series || '', target) >= 60 ||
                    scoreTextMatch(b.title || '', target) >= 60 ||
                    (cleanTitle && scoreTextMatch(b.title || '', cleanTitle) >= 60)
            );

            if (authorFeed) {
                nextHistory.push({
                    feed: authorFeed,
                    breadcrumbs: finalCrumbs.slice(),
                    searchQuery: cleanAuthor,
                });
            }

            if (matchingBooks.length > 0) {
                nextHistory.push({
                    feed: allBooksFeed,
                    breadcrumbs: [
                        ...finalCrumbs,
                        { title: allBooksTitle, url: allBooksFeed?.selfUrl || allBooksURL },
                    ],
                    searchQuery: cleanAuthor,
                });
                finalFeed = {
                    ...allBooksFeed,
                    title: `${authorSec.title} — «${target}»`,
                    books: matchingBooks,
                    nextUrl: '',
                };
                finalCrumbs = [
                    ...finalCrumbs,
                    { title: `Найдено: «${target}»`, url: '' },
                ];
            } else {
                finalFeed = allBooksFeed;
                finalCrumbs = [
                    ...finalCrumbs,
                    { title: allBooksTitle, url: allBooksFeed?.selfUrl || allBooksURL },
                ];
                if (showToast) {
                    showToast(`«${target}» не найдено — показаны все книги автора ${authorSec.title}`);
                }
            }
        }

        if (!finalFeed) {
            finalFeed = await api.browseOPDS(cat.id, authorSec.navigateUrl);
            if (!isAlive()) return;
        }

        state.opds.history = nextHistory;
        state.opds.feed = finalFeed;
        state.opds.breadcrumbs = finalCrumbs;
        state.opds.searchQuery = target || cleanAuthor;
        state.opds.loading = false;
        state.opds.loadingHint = '';
        state.opds.error = '';
    } catch (err) {
        if (!isAlive()) return;
        state.opds.loading = false;
        state.opds.loadingHint = '';
        state.opds.error = String(err || 'Ошибка поиска на Флибусте');
        if (showToast) {
            showToast(state.opds.error, true);
        }
    }

    onRenderBookcase();
}

async function loadOPDSFeed(
    catalogId,
    targetURL,
    { pushHistory = true, title = '', resetBreadcrumbs = false, onRenderBookcase }
) {
    const token = ++opdsRequestSeq;
    lastOpdsRequest = { type: 'feed', catalogId, targetURL, title, pushHistory, resetBreadcrumbs };
    const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(catalogId));
    if (!cat) return;

    const prevFeed = state.opds.feed;
    const prevBreadcrumbs = state.opds.breadcrumbs.slice();
    const prevSearch = state.opds.searchQuery;

    state.opds.loading = true;
    state.opds.error = '';
    onRenderBookcase();

    try {
        const feed = await api.browseOPDS(catalogId, targetURL);
        if (token !== opdsRequestSeq || state.activeSourceType !== 'opds' || state.activeOpdsCatalogId !== catalogId) {
            return;
        }

        if (pushHistory && prevFeed) {
            state.opds.history.push({
                feed: prevFeed,
                breadcrumbs: prevBreadcrumbs,
                searchQuery: prevSearch,
            });
            if (state.opds.history.length > 30) {
                state.opds.history.shift();
            }
        }

        state.opds.feed = feed;
        state.opds.loading = false;
        state.opds.error = '';
        state.opds.searchQuery = '';

        if (resetBreadcrumbs) {
            state.opds.breadcrumbs = [{ title: cat.name, url: feed.startUrl || feed.selfUrl || '' }];
        } else {
            const label = title || feed.title || 'Раздел';
            const nextUrl = feed.selfUrl || targetURL;
            const existingIdx = state.opds.breadcrumbs.findIndex((b) => b.url && b.url === nextUrl);
            if (existingIdx >= 0) {
                state.opds.breadcrumbs = state.opds.breadcrumbs.slice(0, existingIdx + 1);
            } else {
                state.opds.breadcrumbs.push({ title: label, url: nextUrl });
            }
        }
    } catch (err) {
        if (token !== opdsRequestSeq || state.activeSourceType !== 'opds' || state.activeOpdsCatalogId !== catalogId) {
            return;
        }
        state.opds.loading = false;
        state.opds.error = String(err || 'Ошибка загрузки OPDS-каталога');
    }

    onRenderBookcase();
}

async function runOPDSSearch(catalogId, query, { onRenderBookcase, showToast }) {
    const trimmed = String(query || '').trim();
    if (!trimmed) {
        showToast('Введите запрос для поиска по каталогу', true);
        return;
    }

    const token = ++opdsRequestSeq;
    lastOpdsRequest = { type: 'search', catalogId, query: trimmed };
    const prevFeed = state.opds.feed;
    const prevBreadcrumbs = state.opds.breadcrumbs.slice();
    const prevSearch = state.opds.searchQuery;
    const searchUrl = prevFeed?.searchUrl || '';
    const osdxUrl = prevFeed?.openSearchDescUrl || '';

    state.opds.loading = true;
    state.opds.error = '';
    state.opds.searchQuery = trimmed;
    onRenderBookcase();

    try {
        const feed = await api.searchOPDS(catalogId, searchUrl, osdxUrl, trimmed);
        if (token !== opdsRequestSeq || state.activeSourceType !== 'opds' || state.activeOpdsCatalogId !== catalogId) {
            return;
        }
        if (prevFeed) {
            state.opds.history.push({
                feed: prevFeed,
                breadcrumbs: prevBreadcrumbs,
                searchQuery: prevSearch,
            });
        }
        state.opds.feed = feed;
        state.opds.loading = false;
        state.opds.error = '';
        const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(catalogId));
        state.opds.breadcrumbs = [
            { title: cat?.name || 'Каталог', url: '' },
            { title: `Поиск: «${trimmed}»`, url: feed.selfUrl || '' },
        ];
    } catch (err) {
        if (token !== opdsRequestSeq || state.activeSourceType !== 'opds' || state.activeOpdsCatalogId !== catalogId) {
            return;
        }
        state.opds.loading = false;
        state.opds.error = String(err || 'Ошибка поиска по OPDS-каталогу');
    }

    onRenderBookcase();
}

export function renderOPDSBookcase({ booksPerRow, localBooks, searchFilterQuery }) {
    const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(state.activeOpdsCatalogId));
    if (!cat) {
        return `
            <div class="opds-state-wrap">
                <div class="empty-state">
                    <p class="empty-state__title">OPDS-каталог не найден</p>
                    <button type="button" class="btn btn--primary" id="opds-back-library-btn">Вернуться в библиотеку</button>
                </div>
            </div>
        `;
    }

    const feed = state.opds.feed;
    const plaqueTitle = cat.name;
    const plaqueSub = state.opds.loading
        ? 'Загрузка каталога…'
        : state.opds.error
          ? 'Не удалось подключиться к каталогу'
          : feed?.title && feed.title !== cat.name
            ? feed.title
            : feed?.subtitle || cat.url;

    const crumbsHtml = renderBreadcrumbs(state.opds.breadcrumbs);
    const hasBack = state.opds.history.length > 0;
    const inRoot = state.opds.breadcrumbs.length <= 1 && !state.opds.searchQuery;

    const toolbarHtml = `
        <div class="opds-toolbar">
            <div class="opds-toolbar__top">
                <div class="opds-toolbar__nav">
                    <button type="button" class="opds-nav-btn" id="opds-nav-back" ${hasBack ? '' : 'disabled'} title="Назад">← Назад</button>
                    <button type="button" class="opds-nav-btn" id="opds-nav-root" ${inRoot && !state.opds.error ? 'disabled' : ''} title="Корень каталога">⌂ Корень</button>
                    <button type="button" class="opds-nav-btn opds-nav-btn--icon" id="opds-nav-refresh" title="Обновить страницу">↻</button>
                    <button type="button" class="opds-nav-btn opds-nav-btn--icon" id="opds-nav-settings" title="Настроить URL / зеркало / авторизацию">⚙</button>
                </div>
                <form class="opds-search-form" id="opds-search-form">
                    <input
                        type="search"
                        id="opds-search-input"
                        class="opds-search-input"
                        placeholder="Поиск в каталоге (книга, автор, серия)…"
                        value="${escapeAttr(state.opds.searchQuery)}"
                    />
                    <button type="submit" class="opds-search-submit" ${state.opds.loading ? 'disabled' : ''}>Найти</button>
                </form>
            </div>
            ${crumbsHtml ? `<div class="opds-breadcrumbs">${crumbsHtml}</div>` : ''}
            ${renderFacetsHtml(feed)}
        </div>
    `;

    let bodyHtml = '';
    if (state.opds.loading) {
        const loadingTitle = state.opds.loadingHint || 'Листаем каталоги архива…';
        bodyHtml = `
            <div class="opds-state-wrap">
                <div class="opds-loading-card">
                    <div class="opds-spinner" aria-hidden="true"></div>
                    <div class="opds-loading-card__title">${escapeHtml(loadingTitle)}</div>
                    <div class="opds-loading-card__sub">${escapeHtml(cat.url)} · большие разделы (100+ книг) могут загружаться до 1–2 мин</div>
                </div>
            </div>
        `;
    } else if (state.opds.error) {
        bodyHtml = `
            <div class="opds-state-wrap">
                <div class="empty-state opds-error-card">
                    <div class="empty-state__icon">📜</div>
                    <p class="empty-state__title">Каталог недоступен</p>
                    <p class="empty-state__desc">${escapeHtml(state.opds.error)}</p>
                    <p class="opds-error-card__hint">Если сайт заблокирован провайдером, укажите URL рабочего зеркала или локального OPDS-сервера (например, Calibre).</p>
                    <div class="opds-error-card__actions">
                        <button type="button" class="btn" id="opds-retry-btn">↻ Повторить</button>
                        <button type="button" class="btn btn--primary" id="opds-edit-mirror-btn">⚙ Изменить URL / зеркало</button>
                    </div>
                </div>
            </div>
        `;
    } else if (feed) {
        const filterQ = normalizeSearchText(searchFilterQuery || '');
        const sections = (feed.sections || []).filter((s) => {
            if (!filterQ) return true;
            return (
                normalizeSearchText(s.title).includes(filterQ) ||
                normalizeSearchText(s.summary).includes(filterQ)
            );
        });
        const books = (feed.books || []).filter((b) => {
            if (!filterQ) return true;
            return (
                normalizeSearchText(b.title).includes(filterQ) ||
                normalizeSearchText(b.authorText).includes(filterQ) ||
                normalizeSearchText(b.series).includes(filterQ)
            );
        });

        if (sections.length === 0 && books.length === 0) {
            bodyHtml = `
                <div class="opds-state-wrap">
                    <div class="empty-state">
                        <p class="empty-state__title">Раздел пуст</p>
                        <p class="empty-state__desc">По вашему запросу в этом разделе каталога ничего не найдено.</p>
                    </div>
                </div>
            `;
        } else {
            const sectionsHtml = sections.length > 0 ? renderOPDSSectionsGrid(sections) : '';
            const booksHtml = books.length > 0 ? renderOPDSBooksShelves(cat.id, books, booksPerRow, localBooks) : '';
            const paginationHtml = renderOPDSPagination(feed);
            bodyHtml = `${sectionsHtml}${booksHtml}${paginationHtml}`;
        }
    }

    return `
        <section class="shelf-group opds-header-group">
            <div class="shelf-plaque-wrap">
                <img class="shelf-plaque__flourish shelf-plaque__flourish--left" src="${seriesFlourishLeft}" alt="" aria-hidden="true" />
                <div class="shelf-plaque">
                    <div class="shelf-plaque__author">${escapeHtml(plaqueTitle)}</div>
                    <div class="shelf-plaque__series">${escapeHtml(plaqueSub)}</div>
                </div>
                <img class="shelf-plaque__flourish shelf-plaque__flourish--right" src="${seriesFlourishRight}" alt="" aria-hidden="true" />
            </div>
            ${toolbarHtml}
        </section>
        ${bodyHtml}
    `;
}

function renderBreadcrumbs(crumbs) {
    if (!crumbs || crumbs.length <= 1) return '';
    return crumbs
        .map((c, idx) => {
            const isLast = idx === crumbs.length - 1;
            const sep = idx > 0 ? `<span class="opds-crumb-sep">›</span>` : '';
            if (isLast || !c.url) {
                return `${sep}<span class="opds-crumb opds-crumb--current">${escapeHtml(c.title)}</span>`;
            }
            return `${sep}<button type="button" class="opds-crumb opds-crumb--btn" data-opds-crumb-idx="${idx}">${escapeHtml(c.title)}</button>`;
        })
        .join('');
}

function renderFacetsHtml(feed) {
    if (!feed || !feed.facets || feed.facets.length === 0) return '';
    return `
        <div class="opds-facets">
            ${feed.facets
                .map(
                    (grp) => `
                <div class="opds-facet-group">
                    <span class="opds-facet-group__title">${escapeHtml(grp.title)}:</span>
                    <div class="opds-facet-group__items">
                        ${(grp.items || [])
                            .map(
                                (item) => `
                            <button
                                type="button"
                                class="opds-facet-pill ${item.active ? 'opds-facet-pill--active' : ''}"
                                data-opds-nav-url="${escapeAttr(item.url)}"
                                data-opds-nav-title="${escapeAttr(item.title)}"
                                ${item.active ? 'disabled' : ''}
                            >
                                ${escapeHtml(item.title)}${item.count > 0 ? ` (${item.count})` : ''}
                            </button>
                        `
                            )
                            .join('')}
                    </div>
                </div>
            `
                )
                .join('')}
        </div>
    `;
}

function renderOPDSSectionsGrid(sections) {
    return `
        <div class="opds-sections-grid">
            ${sections
                .map((sec, idx) => {
                    const countBadge = sec.count > 0 ? `<span class="opds-section-card__count">${sec.count}</span>` : '';
                    const sub = sec.summary || sec.subtitle || '';
                    return `
                        <button
                            type="button"
                            class="opds-section-card"
                            data-opds-section-idx="${idx}"
                            data-opds-nav-url="${escapeAttr(sec.navigateUrl)}"
                            data-opds-nav-title="${escapeAttr(sec.title)}"
                            ${sec.navigateUrl ? '' : 'disabled'}
                        >
                            <span class="opds-section-card__icon" aria-hidden="true">📂</span>
                            <span class="opds-section-card__body">
                                <span class="opds-section-card__title">${escapeHtml(sec.title)} ${countBadge}</span>
                                ${sub ? `<span class="opds-section-card__sub">${escapeHtml(sub)}</span>` : ''}
                            </span>
                            <span class="opds-section-card__arrow" aria-hidden="true">›</span>
                        </button>
                    `;
                })
                .join('')}
        </div>
    `;
}

function renderOPDSBooksShelves(catalogId, books, booksPerRow, localBooks) {
    const rows = chunkArray(books, booksPerRow);
    return `
        <section class="shelf-group opds-books-group">
            ${rows
                .map(
                    (rowBooks) => `
                <div class="shelf-row">
                    <div class="shelf-row__books">
                        ${rowBooks.map((b, i) => renderOPDSBookCard(catalogId, b, i, localBooks)).join('')}
                    </div>
                    <div class="shelf-ledge" aria-hidden="true">
                        <div class="shelf-ledge__top"></div>
                        <div class="shelf-ledge__front"></div>
                    </div>
                </div>
            `
                )
                .join('')}
        </section>
    `;
}

function renderOPDSBookCard(catalogId, entry, fallbackIdx, localBooks) {
    const imgUrl = entry.thumbnailUrl || entry.coverUrl || '';
    const coverHtml = imgUrl
        ? `<img class="cozy-book-card__cover-img opds-cover-img" src="${escapeAttr(opdsCoverProxyUrl(catalogId, imgUrl))}" alt="${escapeAttr(entry.title)}" data-fallback-title="${escapeAttr(entry.title)}" data-fallback-variant="${fallbackIdx % 6}" decoding="async"/>`
        : renderPlaceholderCover(entry.title, fallbackIdx % 6);

    const localMatch = findMatchingLocalBook(entry, localBooks);
    const bestSupported = (entry.downloads || []).find((d) => d.supported);
    const formatBadges = (entry.downloads || [])
        .filter((d) => d.supported)
        .slice(0, 2)
        .map((d) => d.label)
        .join(' · ');

    const isDownloading = Boolean(bestSupported && state.opds.downloadingKeys.has(downloadKey(catalogId, bestSupported.url)));

    let quickActionHtml = '';
    if (localMatch) {
        quickActionHtml = `<button type="button" class="opds-card-action opds-card-action--owned" data-opds-open-local-id="${localMatch.id}" title="Уже в вашей библиотеке — открыть">✓</button>`;
    } else if (bestSupported) {
        quickActionHtml = `<button type="button" class="opds-card-action" data-opds-quick-dl-entry="${escapeAttr(entryKey(entry))}" title="Скачать (${escapeAttr(bestSupported.label)}) в библиотеку">${isDownloading ? '…' : '↓'}</button>`;
    }

    const badgeText = localMatch ? 'В библиотеке' : formatBadges || (entry.downloads?.[0]?.label || '');

    return `
        <article
            class="cozy-book-card cozy-book-card--opds ${isDownloading ? 'cozy-book-card--downloading' : ''}"
            data-opds-entry-key="${escapeAttr(entryKey(entry))}"
            title="${escapeAttr(entry.title)}${entry.authorText ? ' — ' + entry.authorText : ''}"
        >
            <div class="cozy-book-card__cover">
                ${coverHtml}
                ${badgeText ? `<span class="opds-format-badge ${localMatch ? 'opds-format-badge--owned' : ''}">${escapeHtml(badgeText)}</span>` : ''}
                ${quickActionHtml}
            </div>
            <div class="cozy-book-card__label">
                <span class="book-caption__title">${escapeHtml(entry.title)}</span>
                ${entry.authorText ? `<span class="opds-book__author">${escapeHtml(entry.authorText)}</span>` : ''}
            </div>
        </article>
    `;
}

function renderOPDSPagination(feed) {
    if (!feed.prevUrl && !feed.nextUrl) return '';
    return `
        <div class="opds-pagination">
            <button
                type="button"
                class="opds-page-btn"
                data-opds-nav-url="${escapeAttr(feed.prevUrl || '')}"
                data-opds-nav-title="${escapeAttr(feed.title || 'Предыдущая страница')}"
                ${feed.prevUrl ? '' : 'disabled'}
            >← Предыдущая</button>
            <button
                type="button"
                class="opds-page-btn opds-page-btn--primary"
                data-opds-nav-url="${escapeAttr(feed.nextUrl || '')}"
                data-opds-nav-title="${escapeAttr(feed.title || 'Следующая страница')}"
                ${feed.nextUrl ? '' : 'disabled'}
            >Следующая →</button>
        </div>
    `;
}

export function wireOPDSBookcaseEvents(bookcaseEl, { onOpenBook, onBooksUpdated, onRenderBookcase, onRenderSidebar, showToast }) {
    // Capture-phase listener for broken external OPDS cover images
    bookcaseEl.addEventListener(
        'error',
        (e) => {
            const img = e.target;
            if (!img || !img.classList || !img.classList.contains('opds-cover-img')) return;
            const title = img.dataset.fallbackTitle || 'Книга';
            const variant = Number(img.dataset.fallbackVariant || 0);
            const wrap = document.createElement('div');
            wrap.innerHTML = renderPlaceholderCover(title, variant);
            if (wrap.firstElementChild && img.parentNode) {
                img.parentNode.replaceChild(wrap.firstElementChild, img);
            }
        },
        true
    );

    bookcaseEl.addEventListener('submit', async (e) => {
        const form = e.target.closest('#opds-search-form');
        if (!form || state.activeSourceType !== 'opds') return;
        e.preventDefault();
        const input = form.querySelector('#opds-search-input');
        await runOPDSSearch(state.activeOpdsCatalogId, input?.value || '', { onRenderBookcase, showToast });
    });

    bookcaseEl.addEventListener('click', async (e) => {
        if (state.activeSourceType !== 'opds') return;

        const backLibBtn = e.target.closest('#opds-back-library-btn');
        if (backLibBtn) {
            state.activeSourceType = 'library';
            onRenderSidebar();
            onRenderBookcase();
            return;
        }

        const backBtn = e.target.closest('#opds-nav-back');
        if (backBtn) {
            const prev = state.opds.history.pop();
            if (prev) {
                opdsRequestSeq++;
                state.opds.loading = false;
                state.opds.error = '';
                state.opds.feed = prev.feed;
                state.opds.breadcrumbs = prev.breadcrumbs;
                state.opds.searchQuery = prev.searchQuery || '';
                onRenderBookcase();
            }
            return;
        }

        const rootBtn = e.target.closest('#opds-nav-root');
        if (rootBtn) {
            const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(state.activeOpdsCatalogId));
            if (cat) {
                await openOPDSCatalog(cat.id, { onRenderBookcase, onRenderSidebar });
            }
            return;
        }

        const retryBtn = e.target.closest('#opds-retry-btn');
        if (retryBtn) {
            if (lastOpdsRequest && Number(lastOpdsRequest.catalogId) === Number(state.activeOpdsCatalogId)) {
                if (lastOpdsRequest.type === 'search') {
                    await runOPDSSearch(state.activeOpdsCatalogId, lastOpdsRequest.query, { onRenderBookcase, showToast });
                    return;
                }
                await loadOPDSFeed(state.activeOpdsCatalogId, lastOpdsRequest.targetURL, {
                    pushHistory: lastOpdsRequest.pushHistory,
                    title: lastOpdsRequest.title,
                    resetBreadcrumbs: lastOpdsRequest.resetBreadcrumbs,
                    onRenderBookcase,
                });
                return;
            }
            const target = state.opds.feed?.selfUrl || '';
            await loadOPDSFeed(state.activeOpdsCatalogId, target, {
                pushHistory: false,
                resetBreadcrumbs: !target,
                onRenderBookcase,
            });
            return;
        }

        const refreshBtn = e.target.closest('#opds-nav-refresh');
        if (refreshBtn) {
            const target = state.opds.feed?.selfUrl || '';
            await loadOPDSFeed(state.activeOpdsCatalogId, target, {
                pushHistory: false,
                resetBreadcrumbs: !target,
                onRenderBookcase,
            });
            return;
        }

        const settingsBtn = e.target.closest('#opds-nav-settings, #opds-edit-mirror-btn');
        if (settingsBtn) {
            const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === Number(state.activeOpdsCatalogId));
            if (cat) {
                openOPDSCatalogModal(cat, {
                    showToast,
                    onCatalogsChanged: async () => {
                        onRenderSidebar();
                        if (state.activeSourceType === 'opds' && state.activeOpdsCatalogId === cat.id) {
                            await openOPDSCatalog(cat.id, { onRenderBookcase, onRenderSidebar });
                        }
                    },
                    onSelectCatalog: async (id) => {
                        await openOPDSCatalog(id, { onRenderBookcase, onRenderSidebar });
                    },
                });
            }
            return;
        }

        const crumbBtn = e.target.closest('[data-opds-crumb-idx]');
        if (crumbBtn) {
            const idx = Number(crumbBtn.dataset.opdsCrumbIdx);
            const crumb = state.opds.breadcrumbs[idx];
            if (crumb) {
                state.opds.breadcrumbs = state.opds.breadcrumbs.slice(0, idx + 1);
                await loadOPDSFeed(state.activeOpdsCatalogId, crumb.url, {
                    pushHistory: true,
                    title: crumb.title,
                    onRenderBookcase,
                });
            }
            return;
        }

        const navTarget = e.target.closest('[data-opds-nav-url]');
        if (navTarget && !navTarget.disabled) {
            const targetUrl = navTarget.dataset.opdsNavUrl;
            const targetTitle = navTarget.dataset.opdsNavTitle || '';
            if (targetUrl) {
                await loadOPDSFeed(state.activeOpdsCatalogId, targetUrl, {
                    pushHistory: true,
                    title: targetTitle,
                    onRenderBookcase,
                });
            }
            return;
        }

        const openLocalBtn = e.target.closest('[data-opds-open-local-id]');
        if (openLocalBtn) {
            e.stopPropagation();
            const bookId = Number(openLocalBtn.dataset.opdsOpenLocalId);
            if (bookId) onOpenBook(bookId);
            return;
        }

        const quickDlBtn = e.target.closest('[data-opds-quick-dl-entry]');
        if (quickDlBtn) {
            e.stopPropagation();
            const key = quickDlBtn.dataset.opdsQuickDlEntry;
            const entry = (state.opds.feed?.books || []).find((b) => entryKey(b) === key);
            const best = entry?.downloads?.find((d) => d.supported);
            if (entry && best) {
                await downloadOPDSBookAction(state.activeOpdsCatalogId, entry, best, {
                    onBooksUpdated,
                    onRenderBookcase,
                    showToast,
                });
            }
            return;
        }

        const cardEl = e.target.closest('[data-opds-entry-key]');
        if (cardEl) {
            const key = cardEl.dataset.opdsEntryKey;
            const entry = (state.opds.feed?.books || []).find((b) => entryKey(b) === key);
            if (entry) {
                openOPDSBookModal(state.activeOpdsCatalogId, entry, {
                    onOpenBook,
                    onBooksUpdated,
                    onRenderBookcase,
                    onNavigateRelated: async (relUrl, relTitle) => {
                        await loadOPDSFeed(state.activeOpdsCatalogId, relUrl, {
                            pushHistory: true,
                            title: relTitle,
                            onRenderBookcase,
                        });
                    },
                    showToast,
                });
            }
        }
    });
}

async function downloadOPDSBookAction(catalogId, entry, option, { onBooksUpdated, onRenderBookcase, showToast }) {
    const key = downloadKey(catalogId, option.url);
    if (state.opds.downloadingKeys.has(key)) return null;

    state.opds.downloadingKeys.add(key);
    onRenderBookcase();
    try {
        const book = await api.downloadOPDSBook(catalogId, option.url, entry.title || '', option.format || '');
        await onBooksUpdated();
        showToast(`Книга «${book?.title || entry.title}» добавлена в библиотеку`);
        return book;
    } catch (err) {
        showToast(`Не удалось скачать книгу: ${err}`, true);
        return null;
    } finally {
        state.opds.downloadingKeys.delete(key);
        onRenderBookcase();
    }
}

/* ==========================================================================
   OPDS Book Details & Format Download Modal
   ========================================================================== */
function openOPDSBookModal(catalogId, entry, { onOpenBook, onBooksUpdated, onRenderBookcase, onNavigateRelated, showToast }) {
    closeOPDSBookModal();

    const backdrop = document.createElement('div');
    backdrop.id = 'opds-book-modal';
    backdrop.className = 'book-modal-backdrop';

    const renderModal = (downloadedBook = null) => {
        const localMatch = downloadedBook || findMatchingLocalBook(entry, state.books);
        const imgUrl = entry.coverUrl || entry.thumbnailUrl || '';
        const coverHtml = imgUrl
            ? `<img class="opds-cover-img" src="${escapeAttr(opdsCoverProxyUrl(catalogId, imgUrl))}" alt="${escapeAttr(entry.title)}" data-fallback-title="${escapeAttr(entry.title)}" data-fallback-variant="0" />`
            : renderPlaceholderCover(entry.title, 0);

        const metaLines = [];
        if (entry.series) {
            metaLines.push(`Серия: ${entry.series}${entry.seriesIndex > 0 ? ` · #${entry.seriesIndex}` : ''}`);
        }
        if (entry.categories && entry.categories.length > 0) {
            metaLines.push(entry.categories.slice(0, 4).join(' · '));
        }
        if (entry.language || entry.published) {
            metaLines.push([entry.language?.toUpperCase(), entry.published?.slice(0, 10)].filter(Boolean).join(' · '));
        }

        const supportedDownloads = (entry.downloads || []).filter((d) => d.supported);
        const unsupportedFormats = (entry.downloads || []).filter((d) => !d.supported).map((d) => d.label);

        const downloadsHtml =
            supportedDownloads.length > 0
                ? supportedDownloads
                      .map((opt, idx) => {
                          const sizeText = opt.length > 0 ? ` · ${formatBytes(opt.length)}` : '';
                          const busy = state.opds.downloadingKeys.has(downloadKey(catalogId, opt.url));
                          return `
                              <button
                                  type="button"
                                  class="btn ${idx === 0 && !localMatch ? 'btn--primary' : ''} btn--small opds-dl-btn"
                                  data-dl-idx="${idx}"
                                  ${busy ? 'disabled' : ''}
                              >
                                  ${busy ? 'Загрузка…' : `↓ Скачать ${escapeHtml(opt.label)}${escapeHtml(sizeText)}`}
                              </button>
                          `;
                      })
                      .join('')
                : `<div class="opds-modal__no-formats">Совместимых форматов (.fb2.zip, .fb2, .epub) не найдено${unsupportedFormats.length > 0 ? ` (доступны только: ${escapeHtml(unsupportedFormats.join(', '))})` : ''}.</div>`;

        const relatedHtml =
            entry.related && entry.related.length > 0
                ? `
                    <div class="opds-modal__related">
                        ${entry.related
                            .slice(0, 4)
                            .map(
                                (r) => `<button type="button" class="opds-related-chip" data-related-url="${escapeAttr(r.url)}" data-related-title="${escapeAttr(r.title)}">${escapeHtml(r.title)}</button>`
                            )
                            .join('')}
                    </div>
                `
                : '';

        backdrop.innerHTML = `
            <div class="book-modal opds-book-modal" role="dialog" aria-modal="true" aria-labelledby="opds-book-modal-title">
                <div class="book-modal__header">
                    <h3 id="opds-book-modal-title">Книга в каталоге OPDS</h3>
                    <button type="button" id="opds-book-modal-close" class="icon-btn" title="Закрыть">✕</button>
                </div>
                <div class="book-modal__body">
                    <div class="book-modal__cover">${coverHtml}</div>
                    <div class="book-modal__meta">
                        <h4 class="book-modal__title">${escapeHtml(entry.title)}</h4>
                        <div class="book-modal__author">${escapeHtml(entry.authorText || 'Автор не указан')}</div>
                        ${metaLines.map((line) => `<div class="book-modal__series">${escapeHtml(line)}</div>`).join('')}
                        ${localMatch ? `<div class="opds-modal__owned-badge">✓ Уже есть в вашей библиотеке</div>` : ''}
                    </div>
                </div>
                ${
                    entry.summary
                        ? `<div class="opds-modal__summary">${escapeHtml(entry.summary)}</div>`
                        : ''
                }
                ${relatedHtml}
                <div class="book-modal__footer opds-modal__footer">
                    <div class="opds-modal__downloads">${downloadsHtml}</div>
                    ${
                        localMatch
                            ? `<button type="button" id="opds-modal-open-local" class="btn btn--primary">Открыть в читалке</button>`
                            : ''
                    }
                </div>
            </div>
        `;

        const brokenImg = backdrop.querySelector('.opds-cover-img');
        if (brokenImg) {
            brokenImg.addEventListener('error', () => {
                const wrap = document.createElement('div');
                wrap.innerHTML = renderPlaceholderCover(entry.title, 0);
                if (wrap.firstElementChild && brokenImg.parentNode) {
                    brokenImg.parentNode.replaceChild(wrap.firstElementChild, brokenImg);
                }
            });
        }

        backdrop.querySelector('#opds-book-modal-close')?.addEventListener('click', closeOPDSBookModal);
        backdrop.querySelector('#opds-modal-open-local')?.addEventListener('click', () => {
            closeOPDSBookModal();
            onOpenBook(localMatch.id);
        });

        backdrop.querySelectorAll('.opds-related-chip').forEach((btn) => {
            btn.addEventListener('click', async () => {
                const relUrl = btn.dataset.relatedUrl;
                const relTitle = btn.dataset.relatedTitle;
                closeOPDSBookModal();
                if (relUrl) {
                    await onNavigateRelated(relUrl, relTitle);
                }
            });
        });

        backdrop.querySelectorAll('.opds-dl-btn').forEach((btn) => {
            btn.addEventListener('click', async () => {
                const opt = supportedDownloads[Number(btn.dataset.dlIdx)];
                if (!opt) return;
                btn.disabled = true;
                btn.textContent = 'Загрузка…';
                const imported = await downloadOPDSBookAction(catalogId, entry, opt, {
                    onBooksUpdated,
                    onRenderBookcase,
                    showToast,
                });
                if (document.body.contains(backdrop)) {
                    renderModal(imported);
                }
            });
        });
    };

    document.body.appendChild(backdrop);
    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) closeOPDSBookModal();
    });
    renderModal(null);
}

/* ==========================================================================
   OPDS Catalog Add / Edit Modal
   ========================================================================== */
export function openOPDSCatalogModal(catalog, { onCatalogsChanged, onSelectCatalog, showToast }) {
    closeOPDSCatalogModal();

    const isEdit = Boolean(catalog && catalog.id);
    const backdrop = document.createElement('div');
    backdrop.id = 'opds-catalog-modal';
    backdrop.className = 'book-modal-backdrop';

    const defaultByKey = {
        flibusta: 'https://flibusta.is/opds',
        librusec: 'http://lib.rus.ec/opds',
    };
    const defaultUrl = catalog?.builtinKey ? defaultByKey[catalog.builtinKey] || '' : '';

    backdrop.innerHTML = `
        <div class="book-modal opds-catalog-modal" role="dialog" aria-modal="true" aria-labelledby="opds-cat-modal-title">
            <div class="book-modal__header">
                <h3 id="opds-cat-modal-title">${isEdit ? 'Настройка OPDS-каталога' : 'Добавить OPDS-каталог'}</h3>
                <button type="button" id="opds-cat-close" class="icon-btn" title="Закрыть">✕</button>
            </div>
            <form id="opds-cat-form" class="book-modal__form">
                ${
                    !isEdit
                        ? `
                    <div class="opds-presets">
                        <span class="opds-presets__label">Быстрое заполнение:</span>
                        <div class="opds-presets__list">
                            ${OPDS_PRESETS.map(
                                (p, i) => `<button type="button" class="opds-preset-chip" data-preset-idx="${i}">${escapeHtml(p.name)}</button>`
                            ).join('')}
                        </div>
                    </div>
                `
                        : ''
                }
                <label class="book-modal__field">
                    <span>Название</span>
                    <input id="opds-cat-name" class="book-modal__input" type="text" required value="${escapeAttr(catalog?.name || '')}" placeholder="Например: Моя библиотека Calibre" />
                </label>
                <label class="book-modal__field">
                    <span>URL OPDS-каталога (Atom 1.0 / OPDS 1.2)</span>
                    <input id="opds-cat-url" class="book-modal__input" type="text" required value="${escapeAttr(catalog?.url || '')}" placeholder="https://example.org/opds" />
                </label>
                <div class="book-modal__row">
                    <label class="book-modal__field book-modal__field--grow">
                        <span>Логин (если требуется)</span>
                        <input id="opds-cat-user" class="book-modal__input" type="text" autocomplete="off" value="${escapeAttr(catalog?.username || '')}" placeholder="Опционально" />
                    </label>
                    <label class="book-modal__field book-modal__field--grow">
                        <span>Пароль</span>
                        <input id="opds-cat-pass" class="book-modal__input" type="password" autocomplete="off" value="${escapeAttr(catalog?.password || '')}" placeholder="Опционально" />
                    </label>
                </div>
                <div class="book-modal__hint">
                    Для Флибусты / Либрусека можно указать URL рабочего зеркала или адрес локального OPDS-сервера (Calibre, COPS и др.).
                </div>
                <div class="book-modal__footer book-modal__footer--form opds-cat-modal__footer">
                    <div class="opds-cat-modal__left-actions">
                        ${isEdit ? `<button type="button" id="opds-cat-delete" class="btn btn--small btn--danger-outline">Удалить</button>` : ''}
                        ${isEdit && defaultUrl && catalog.url !== defaultUrl ? `<button type="button" id="opds-cat-reset-url" class="btn btn--small">Сбросить URL</button>` : ''}
                        ${!isEdit ? `<button type="button" id="opds-cat-restore" class="btn btn--small" title="Восстановить Флибусту и Либрусек">Восстановить стандартные</button>` : ''}
                    </div>
                    <div class="book-modal__footer-right">
                        <button type="button" id="opds-cat-cancel" class="btn btn--small">Отмена</button>
                        <button type="submit" id="opds-cat-save" class="btn btn--primary btn--small">${isEdit ? 'Сохранить' : 'Добавить и открыть'}</button>
                    </div>
                </div>
            </form>
        </div>
    `;

    document.body.appendChild(backdrop);

    const nameInput = backdrop.querySelector('#opds-cat-name');
    const urlInput = backdrop.querySelector('#opds-cat-url');
    const userInput = backdrop.querySelector('#opds-cat-user');
    const passInput = backdrop.querySelector('#opds-cat-pass');

    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) closeOPDSCatalogModal();
    });
    backdrop.querySelector('#opds-cat-close')?.addEventListener('click', closeOPDSCatalogModal);
    backdrop.querySelector('#opds-cat-cancel')?.addEventListener('click', closeOPDSCatalogModal);

    backdrop.querySelectorAll('.opds-preset-chip').forEach((chip) => {
        chip.addEventListener('click', () => {
            const p = OPDS_PRESETS[Number(chip.dataset.presetIdx)];
            if (!p) return;
            nameInput.value = p.name;
            urlInput.value = p.url;
            urlInput.focus();
        });
    });

    backdrop.querySelector('#opds-cat-reset-url')?.addEventListener('click', () => {
        if (defaultUrl) {
            urlInput.value = defaultUrl;
        }
    });

    backdrop.querySelector('#opds-cat-restore')?.addEventListener('click', async () => {
        try {
            const list = await api.restoreDefaultOPDSCatalogs();
            state.opdsCatalogs = list || [];
            closeOPDSCatalogModal();
            await onCatalogsChanged();
            showToast('Стандартные источники восстановлены');
        } catch (err) {
            showToast(`Ошибка: ${err}`, true);
        }
    });

    backdrop.querySelector('#opds-cat-delete')?.addEventListener('click', async () => {
        if (!confirm(`Удалить источник «${catalog.name}»?`)) return;
        try {
            await api.deleteOPDSCatalog(catalog.id);
            state.opdsCatalogs = await api.getOPDSCatalogs();
            if (state.activeSourceType === 'opds' && Number(state.activeOpdsCatalogId) === Number(catalog.id)) {
                state.activeSourceType = 'library';
                state.activeOpdsCatalogId = 0;
            }
            closeOPDSCatalogModal();
            await onCatalogsChanged();
            showToast('Источник удалён');
        } catch (err) {
            showToast(`Ошибка удаления: ${err}`, true);
        }
    });

    backdrop.querySelector('#opds-cat-form')?.addEventListener('submit', async (e) => {
        e.preventDefault();
        const saveBtn = backdrop.querySelector('#opds-cat-save');
        saveBtn.disabled = true;
        saveBtn.textContent = 'Сохранение…';
        try {
            const saved = await api.saveOPDSCatalog({
                id: catalog?.id || 0,
                name: nameInput.value.trim(),
                url: urlInput.value.trim(),
                username: userInput.value.trim(),
                password: passInput.value,
                isBuiltin: Boolean(catalog?.isBuiltin),
                builtinKey: catalog?.builtinKey || '',
                sortOrder: catalog?.sortOrder || 0,
            });
            state.opdsCatalogs = await api.getOPDSCatalogs();
            closeOPDSCatalogModal();
            await onCatalogsChanged();
            if (!isEdit && saved?.id && onSelectCatalog) {
                await onSelectCatalog(saved.id);
            }
            showToast(isEdit ? 'Настройки каталога сохранены' : `Добавлен каталог «${saved.name}»`);
        } catch (err) {
            saveBtn.disabled = false;
            saveBtn.textContent = isEdit ? 'Сохранить' : 'Добавить и открыть';
            showToast(`Ошибка сохранения: ${err}`, true);
        }
    });

    nameInput?.focus();
}

/* ==========================================================================
   Helpers
   ========================================================================== */
function opdsCoverProxyUrl(catalogId, rawUrl) {
    return `/opds-cover?catalogId=${encodeURIComponent(catalogId)}&url=${encodeURIComponent(rawUrl)}`;
}

function renderPlaceholderCover(title, variant) {
    return `
        <div class="book-cover-placeholder book-cover-placeholder--v${Math.abs(variant) % 6}">
            <span class="book-cover-placeholder__title">${escapeHtml(title)}</span>
        </div>
    `;
}

function findMatchingLocalBook(entry, localBooks) {
    const normTitle = normalizeSearchText(entry?.title || '');
    if (!normTitle || !localBooks || localBooks.length === 0) return null;
    const normAuthor = normalizeSearchText(entry?.authorText || '');
    const authorLastWord = normAuthor ? normAuthor.split(/\s+/).filter(Boolean).pop() || '' : '';

    for (const b of localBooks) {
        if (normalizeSearchText(b.title) !== normTitle) continue;
        if (!normAuthor || !b.author) return b;
        const localAuthor = normalizeSearchText(b.author);
        if (localAuthor.includes(normAuthor) || normAuthor.includes(localAuthor) || (authorLastWord && localAuthor.includes(authorLastWord))) {
            return b;
        }
    }
    return null;
}

function entryKey(entry) {
    return entry?.id || `${entry?.title || ''}::${entry?.authorText || ''}`;
}

function downloadKey(catalogId, url) {
    return `${catalogId}::${url}`;
}

function formatBytes(bytes) {
    const num = Number(bytes || 0);
    if (num <= 0) return '';
    if (num < 1024 * 1024) return `${Math.max(1, Math.round(num / 1024))} КБ`;
    return `${(num / (1024 * 1024)).toFixed(1)} МБ`;
}

function chunkArray(arr, size) {
    const step = Math.max(1, size);
    const res = [];
    for (let i = 0; i < arr.length; i += step) {
        res.push(arr.slice(i, i + step));
    }
    return res;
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
