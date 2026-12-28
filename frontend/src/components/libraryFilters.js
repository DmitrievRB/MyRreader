import { state } from '../state.js';
import {
    normalizeSeriesKey,
    normalizeSearchText,
    getBookDisplayTitle,
    getBookSeriesName,
} from '../libraryCatalog.js';
import { escapeHtml, escapeAttr, translateGenreRu } from './libraryUtils.js';

/* ==========================================================================
   Filtering
   ========================================================================== */
export function collectBookRussianTagKeys(book) {
    const keys = new Set();
    if (!book) return keys;
    const addLabel = (raw, isGenre = false) => {
        const translated = isGenre ? translateGenreRu(raw) : raw;
        const label = normalizeRussianTagLabel(translated);
        if (!label) return;
        keys.add(normalizeSearchText(label));
    };
    if (Array.isArray(book.catalogGenres)) {
        for (const g of book.catalogGenres) addLabel(g, true);
    }
    if (Array.isArray(book.tagsRu)) {
        for (const t of book.tagsRu) addLabel(t, false);
    }
    if (Array.isArray(book.settingToneRu)) {
        for (const st of book.settingToneRu) addLabel(st, false);
    }
    return keys;
}

export function computeLibraryLists(canonicalIndex) {
    const query = normalizeSearchText(state.searchQuery);
    const hasIncludedTags = state.selectedTagKeys && state.selectedTagKeys.size > 0;
    const hasExcludedTags = state.excludedTagKeys && state.excludedTagKeys.size > 0;
    const hasTagFilters = hasIncludedTags || hasExcludedTags;

    const filtered = state.books.filter((b) => {
        const bSeriesKey = normalizeSeriesKey(getBookSeriesName(b));
        if (state.librarySeriesFilter === '__none__') {
            if (bSeriesKey !== '') return false;
        } else if (state.librarySeriesFilter) {
            if (bSeriesKey !== state.librarySeriesFilter) return false;
        }

        if (state.libraryAuthorFilter) {
            const cAuthorKey = canonicalIndex.bookToAuthorKey.get(b.id);
            if (cAuthorKey !== state.libraryAuthorFilter) return false;
        }

        if (hasTagFilters) {
            const bookTags = collectBookRussianTagKeys(b);
            if (hasExcludedTags) {
                for (const exKey of state.excludedTagKeys) {
                    if (bookTags.has(exKey)) return false;
                }
            }
            if (hasIncludedTags) {
                if (state.tagNavMatchMode === 'any') {
                    let matchedAny = false;
                    for (const incKey of state.selectedTagKeys) {
                        if (bookTags.has(incKey)) {
                            matchedAny = true;
                            break;
                        }
                    }
                    if (!matchedAny) return false;
                } else {
                    for (const incKey of state.selectedTagKeys) {
                        if (!bookTags.has(incKey)) return false;
                    }
                }
            }
        }

        if (!query) return true;
        const extraHaystack = [
            getBookDisplayTitle(b),
            b.title,
            b.author,
            getBookSeriesName(b),
            b.catalogSequence,
            b.descriptionRu,
            ...(Array.isArray(b.catalogGenres) ? b.catalogGenres.map(translateGenreRu) : []),
            ...(Array.isArray(b.tagsRu) ? b.tagsRu : []),
            ...(Array.isArray(b.settingToneRu) ? b.settingToneRu : []),
        ]
            .filter(Boolean)
            .join(' ');
        return normalizeSearchText(extraHaystack).includes(query);
    });

    const filteredRemote =
        !state.librarySeriesFilter && !state.libraryAuthorFilter && !hasTagFilters
            ? (state.remoteBooks || []).filter((rb) => {
                  if (!query) return true;
                  return normalizeSearchText(rb.name).includes(query);
              })
            : [];

    const hasRemote = (state.remoteBooks || []).length > 0;
    return { filtered, filteredRemote, hasRemote };
}

export function pickContinueBook(books) {
    if (!books || books.length === 0) return null;
    const withProgress = books.filter((b) =>
        (Number(b.progressPercent) || 0) > 0 ||
        (Number(b.chapterIdx) || 0) > 0 ||
        (Number(b.charOffset) || 0) > 0
    );
    if (withProgress.length === 0) return null;

    let bestSynced = null;
    let bestSyncTs = 0;
    for (const b of withProgress) {
        const syncTs = Number(b.syncTimestampMs) || 0;
        if (syncTs > 0 && (!bestSynced || syncTs > bestSyncTs || (syncTs === bestSyncTs && (Number(b.lastOpenedAt) || 0) > (Number(bestSynced.lastOpenedAt) || 0)))) {
            bestSynced = b;
            bestSyncTs = syncTs;
        }
    }
    if (bestSynced) return bestSynced;

    let best = null;
    let bestTs = -1;
    for (const b of withProgress) {
        const ts = Number(b.lastOpenedAt) || 0;
        if (!best || ts > bestTs) {
            best = b;
            bestTs = ts;
        }
    }
    return best;
}

export function normalizeRussianTagLabel(raw) {
    const s = String(raw || '').trim().replace(/^#+/, '').replace(/\s+/g, ' ');
    if (!s || !/[а-яё]/i.test(s)) return '';
    return s.charAt(0).toUpperCase() + s.slice(1);
}

export function buildRussianTagGroups(allBooks, filteredBooks) {
    const groupDefs = [
        { id: 'genres', title: 'Основные жанры', map: new Map() },
        { id: 'tone', title: 'Сеттинг и атмосфера', map: new Map() },
        { id: 'tags', title: 'Тематика и теги', map: new Map() },
    ];
    const assignedKeyToGroup = new Map();

    const activeCounts = new Map();
    for (const fb of filteredBooks || []) {
        for (const k of collectBookRussianTagKeys(fb)) {
            activeCounts.set(k, (activeCounts.get(k) || 0) + 1);
        }
    }

    const hasIncluded = Boolean(state.selectedTagKeys && state.selectedTagKeys.size > 0);
    const hasExcluded = Boolean(state.excludedTagKeys && state.excludedTagKeys.size > 0);
    const hasAnyFilter = hasIncluded || hasExcluded;
    const isAndMode = state.tagNavMatchMode !== 'any';

    const registerItem = (groupIndex, rawLabel) => {
        const translated = groupIndex === 0 ? translateGenreRu(rawLabel) : rawLabel;
        const label = normalizeRussianTagLabel(translated);
        if (!label) return;
        const key = normalizeSearchText(label);
        if (!key) return;

        const targetIdx = assignedKeyToGroup.has(key) ? assignedKeyToGroup.get(key) : groupIndex;
        assignedKeyToGroup.set(key, targetIdx);

        const targetMap = groupDefs[targetIdx].map;
        const existing = targetMap.get(key);
        if (existing) {
            existing.totalCount += 1;
        } else {
            const matchedCount = activeCounts.get(key) || 0;
            const isInc = Boolean(state.selectedTagKeys?.has(key));
            const isExc = Boolean(state.excludedTagKeys?.has(key));
            // In AND mode, an unselected tag with 0 books in filteredBooks is mutually exclusive (unavailable)
            const isAvailable = !hasAnyFilter || isInc || isExc || !isAndMode || matchedCount > 0;
            targetMap.set(key, {
                key,
                label,
                totalCount: 1,
                matchedCount,
                isAvailable,
            });
        }
    };

    for (const b of allBooks || []) {
        const seenInBook = new Set();
        const addOncePerBook = (groupIdx, rawVal) => {
            const label = normalizeRussianTagLabel(groupIdx === 0 ? translateGenreRu(rawVal) : rawVal);
            if (!label) return;
            const key = normalizeSearchText(label);
            if (!key || seenInBook.has(key)) return;
            seenInBook.add(key);
            registerItem(groupIdx, label);
        };

        if (Array.isArray(b.catalogGenres)) {
            for (const g of b.catalogGenres) addOncePerBook(0, g);
        }
        if (Array.isArray(b.settingToneRu)) {
            for (const st of b.settingToneRu) addOncePerBook(1, st);
        }
        if (Array.isArray(b.tagsRu)) {
            for (const t of b.tagsRu) addOncePerBook(2, t);
        }
    }

    return groupDefs
        .map((g) => ({
            id: g.id,
            title: g.title,
            items: Array.from(g.map.values()).sort((a, b) => {
                const aActive = state.selectedTagKeys?.has(a.key) || state.excludedTagKeys?.has(a.key) ? 1 : 0;
                const bActive = state.selectedTagKeys?.has(b.key) || state.excludedTagKeys?.has(b.key) ? 1 : 0;
                if (aActive !== bActive) return bActive - aActive;
                if (a.isAvailable !== b.isAvailable) return a.isAvailable ? -1 : 1;
                const aCnt = hasAnyFilter && isAndMode ? a.matchedCount : a.totalCount;
                const bCnt = hasAnyFilter && isAndMode ? b.matchedCount : b.totalCount;
                return bCnt - aCnt || b.totalCount - a.totalCount || a.label.localeCompare(b.label, 'ru');
            }),
        }))
        .filter((g) => g.items.length > 0);
}

export function setupHeaderFilterCombos({ canonicalIndex, seriesStats, onFilterChange }) {
    const authorOptions = [
        { value: '', label: 'Все авторы', count: null },
        ...canonicalIndex.authorStats.map((a) => ({ value: a.key, label: a.label, count: a.count })),
    ];
    const seriesOptions = [
        { value: '', label: 'Все серии', count: null },
        ...(seriesStats.hasNoSeries
            ? [{ value: '__none__', label: 'Вне серии', count: seriesStats.noSeriesCount }]
            : []),
        ...seriesStats.items.map((item) => ({ value: item.key, label: item.label, count: item.count })),
    ];

    const comboConfigs = [
        {
            comboEl: document.getElementById('library-author-combo'),
            triggerEl: document.getElementById('library-author-trigger'),
            menuEl: document.getElementById('library-author-menu'),
            searchEl: document.getElementById('library-author-search'),
            listEl: document.getElementById('library-author-list'),
            options: authorOptions,
            emptyText: 'Авторы не найдены',
            allLabel: 'Все авторы',
            getValue: () => state.libraryAuthorFilter,
            setValue: (val) => {
                state.libraryAuthorFilter = val;
            },
        },
        {
            comboEl: document.getElementById('library-series-combo'),
            triggerEl: document.getElementById('library-series-trigger'),
            menuEl: document.getElementById('library-series-menu'),
            searchEl: document.getElementById('library-series-search'),
            listEl: document.getElementById('library-series-list'),
            options: seriesOptions,
            emptyText: 'Серии не найдены',
            allLabel: 'Все серии',
            getValue: () => state.librarySeriesFilter,
            setValue: (val) => {
                state.librarySeriesFilter = val;
            },
        },
    ];

    const closeAllFilterCombos = () => {
        for (const cfg of comboConfigs) {
            if (!cfg.menuEl || !cfg.triggerEl) continue;
            cfg.menuEl.hidden = true;
            cfg.triggerEl.setAttribute('aria-expanded', 'false');
        }
    };

    const renderComboList = (cfg) => {
        if (!cfg.listEl) return;
        const needle = normalizeSearchText(cfg.searchEl ? cfg.searchEl.value : '');
        const currentVal = cfg.getValue();
        const visible = needle
            ? cfg.options.filter((opt) => opt.value !== '' && normalizeSearchText(opt.label).includes(needle))
            : cfg.options;

        if (visible.length === 0) {
            cfg.listEl.innerHTML = `<div class="filter-combo__empty">${escapeHtml(cfg.emptyText)}</div>`;
            return;
        }
        cfg.listEl.innerHTML = visible
            .map((opt) => {
                const selected = currentVal === opt.value;
                const countHtml = opt.count !== null ? `<span class="filter-combo__count">${opt.count}</span>` : '';
                return `<button type="button" class="filter-combo__option ${selected ? 'filter-combo__option--selected' : ''}" role="option" aria-selected="${selected}" data-combo-value="${escapeAttr(opt.value)}"><span class="filter-combo__option-label">${escapeHtml(opt.label)}</span>${countHtml}</button>`;
            })
            .join('');
    };

    const syncFilterCombos = () => {
        for (const cfg of comboConfigs) {
            if (!cfg.triggerEl) continue;
            const currentVal = cfg.getValue();
            const match = cfg.options.find((opt) => opt.value === currentVal);
            const labelEl = cfg.triggerEl.querySelector('.filter-combo__label');
            if (labelEl) {
                labelEl.textContent = match ? match.label : cfg.allLabel;
            }
        }
    };

    for (const cfg of comboConfigs) {
        if (!cfg.comboEl || !cfg.triggerEl || !cfg.menuEl || !cfg.searchEl || !cfg.listEl) continue;
        cfg.triggerEl.addEventListener('click', (e) => {
            e.stopPropagation();
            const willOpen = cfg.menuEl.hidden;
            closeAllFilterCombos();
            if (willOpen) {
                cfg.searchEl.value = '';
                renderComboList(cfg);
                cfg.menuEl.hidden = false;
                cfg.triggerEl.setAttribute('aria-expanded', 'true');
                cfg.searchEl.focus();
            }
        });
        cfg.searchEl.addEventListener('input', () => {
            renderComboList(cfg);
        });
        cfg.searchEl.addEventListener('keydown', (e) => {
            if (e.key === 'Escape') {
                e.stopPropagation();
                closeAllFilterCombos();
                cfg.triggerEl.focus();
            } else if (e.key === 'Enter') {
                const firstBtn = cfg.listEl.querySelector('[data-combo-value]');
                if (firstBtn) {
                    e.preventDefault();
                    firstBtn.click();
                }
            }
        });
        cfg.listEl.addEventListener('click', (e) => {
            const btn = e.target.closest('[data-combo-value]');
            if (!btn) return;
            cfg.setValue(btn.dataset.comboValue || '');
            syncFilterCombos();
            closeAllFilterCombos();
            if (state.activeSourceType !== 'library') state.activeSourceType = 'library';
            onFilterChange();
        });
    }

    return { closeAllFilterCombos, syncFilterCombos };
}
