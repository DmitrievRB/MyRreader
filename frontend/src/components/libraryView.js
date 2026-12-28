import { api } from '../api.js';
import { state } from '../state.js';
import {
    buildLibraryHierarchy,
    buildSeriesStats,
    buildCanonicalBookIndex,
    normalizeSearchText,
    getBookDisplayTitle,
    getBookSeriesName,
} from '../libraryCatalog.js';
import { closeOPDSModals } from './opdsSourceList.js';
import {
    renderAuthorTodayPanel,
    wireAuthorTodayPanel,
    ensureAuthorTodayLoaded,
    closeAuthorTodayModal,
    closeAuthorTodayContextMenu,
} from './authorTodayPanel.js';
import { loadCardfileData } from './cardfileData.js';
import { computeShelfCols, renderEmptyState } from './libraryUtils.js';
import { updateArchivistBannerInPlace, updateSyncBtnIndicator } from './librarySyncBanner.js';
import {
    computeLibraryLists,
    buildRussianTagGroups,
    setupHeaderFilterCombos,
} from './libraryFilters.js';
import {
    renderReadingCornerContent,
    renderLeatherTagsContent,
    wireSidebarEvents,
} from './librarySidebar.js';
import {
    renderCozyShelfGroup,
    renderCozyRemoteGroup,
    wireBookcaseEvents,
} from './libraryShelf.js';
import { openBookModal, closeBookModal } from './libraryBookModal.js';
import { renderLibraryLayoutHtml, wireHeaderControls, updateProfileBadgeInPlace } from './libraryHeader.js';

export { updateArchivistBannerInPlace, updateSyncBtnIndicator, updateProfileBadgeInPlace };

let activeResizeObserver = null;
let activeIntersectionObserver = null;
let activeDocumentClick = null;
let activeKeydown = null;
let activeQuotesUpdatedHandler = null;
let highlightTimer = null;
let resizeRaf = 0;
let currentBooksPerRow = 5;
let lastObservedMainWidth = 0;
let loadedOpdsMod = null;
let loadedCardfileMod = null;

function closeCardfileModalsSafe() {
    if (loadedCardfileMod) {
        loadedCardfileMod.closeCardfileModals();
    } else {
        document.getElementById('cf-modal-backdrop')?.remove();
    }
}

export function cleanupLibrary() {
    if (activeResizeObserver) {
        activeResizeObserver.disconnect();
        activeResizeObserver = null;
    }
    if (activeIntersectionObserver) {
        activeIntersectionObserver.disconnect();
        activeIntersectionObserver = null;
    }
    if (activeDocumentClick) {
        document.removeEventListener('click', activeDocumentClick);
        activeDocumentClick = null;
    }
    if (activeKeydown) {
        document.removeEventListener('keydown', activeKeydown);
        activeKeydown = null;
    }
    if (activeQuotesUpdatedHandler) {
        window.removeEventListener('myrreader:quotes-updated', activeQuotesUpdatedHandler);
        activeQuotesUpdatedHandler = null;
    }
    if (resizeRaf) {
        cancelAnimationFrame(resizeRaf);
        resizeRaf = 0;
    }
    clearTimeout(highlightTimer);
    closeBookModal();
    closeOPDSModals();
    closeAuthorTodayModal();
    closeAuthorTodayContextMenu();
    closeCardfileModalsSafe();
    document.getElementById('profiles-modal-backdrop')?.remove();
}

export function renderLibraryView(root, { onOpenBook, onRefresh, showToast }) {
    cleanupLibrary();

    const canonicalIndex = buildCanonicalBookIndex(state.books);
    const seriesStats = buildSeriesStats(state.books);

    if (
        state.librarySeriesFilter &&
        state.librarySeriesFilter !== '__none__' &&
        !seriesStats.items.some((item) => item.key === state.librarySeriesFilter)
    ) {
        state.librarySeriesFilter = '';
    }
    if (
        state.libraryAuthorFilter &&
        !canonicalIndex.authorStats.some((a) => a.key === state.libraryAuthorFilter)
    ) {
        state.libraryAuthorFilter = '';
    }

    root.innerHTML = renderLibraryLayoutHtml({ canonicalIndex, seriesStats });

    const sidebarEl = document.getElementById('leather-sidebar');
    const rightSidebarEl = document.getElementById('author-today-sidebar');
    const studyMainEl = document.getElementById('study-main');
    const bookcaseEl = document.getElementById('cozy-bookcase');
    let bookMap = new Map(state.books.map((b) => [b.id, b]));

    // Measure stable container width ONCE before rendering shelves
    lastObservedMainWidth = Math.floor(studyMainEl.clientWidth);
    if (lastObservedMainWidth > 0) {
        currentBooksPerRow = computeShelfCols(lastObservedMainWidth, currentBooksPerRow);
    }

    let currentHierarchy = null;
    let currentFilteredBooks = [];
    let currentFilteredRemote = [];
    let currentHasRemote = false;
    let opdsModPromise = null;
    let cardfileModPromise = null;
    let opdsWired = false;
    let cardfileWired = false;

    const ensureOpdsModule = async () => {
        if (!loadedOpdsMod) {
            opdsModPromise =
                opdsModPromise ||
                import('./opdsView.js').catch((err) => {
                    opdsModPromise = null;
                    throw err;
                });
            loadedOpdsMod = await opdsModPromise;
        }
        if (!opdsWired && bookcaseEl.isConnected) {
            opdsWired = true;
            loadedOpdsMod.wireOPDSBookcaseEvents(bookcaseEl, {
                onOpenBook,
                onBooksUpdated: refreshBooksInPlace,
                onRenderBookcase: renderBookcaseOnly,
                onRenderSidebar: renderSidebarOnly,
                showToast,
            });
        }
        return loadedOpdsMod;
    };

    const ensureCardfileModule = async () => {
        if (!loadedCardfileMod) {
            cardfileModPromise =
                cardfileModPromise ||
                import('./cardfileView.js').catch((err) => {
                    cardfileModPromise = null;
                    throw err;
                });
            loadedCardfileMod = await cardfileModPromise;
        }
        if (!cardfileWired && bookcaseEl.isConnected) {
            cardfileWired = true;
            loadedCardfileMod.wireCardfileEvents(bookcaseEl, {
                onOpenBook,
                onRenderBookcase: renderBookcaseOnly,
                onRenderSidebar: renderSidebarOnly,
                showToast,
            });
        }
        return loadedCardfileMod;
    };

    const renderBookcaseOnly = () => {
        if (state.activeSourceType === 'opds') {
            if (activeIntersectionObserver) {
                activeIntersectionObserver.disconnect();
                activeIntersectionObserver = null;
            }
            bookcaseEl.classList.remove('cozy-bookcase--empty');
            if (!loadedOpdsMod) {
                bookcaseEl.innerHTML = '';
                ensureOpdsModule()
                    .then(() => {
                        if (state.view === 'library' && state.activeSourceType === 'opds' && bookcaseEl.isConnected) {
                            renderBookcaseOnly();
                        }
                    })
                    .catch((err) => showToast(`Ошибка загрузки OPDS: ${err}`, true));
                return;
            }
            bookcaseEl.innerHTML = loadedOpdsMod.renderOPDSBookcase({
                booksPerRow: currentBooksPerRow,
                localBooks: state.books,
                searchFilterQuery: state.searchQuery,
            });
            return;
        }
        if (state.activeSourceType === 'cardfile') {
            if (activeIntersectionObserver) {
                activeIntersectionObserver.disconnect();
                activeIntersectionObserver = null;
            }
            bookcaseEl.classList.remove('cozy-bookcase--empty');
            if (!loadedCardfileMod) {
                bookcaseEl.innerHTML = '';
                ensureCardfileModule()
                    .then(() => {
                        if (state.view === 'library' && state.activeSourceType === 'cardfile' && bookcaseEl.isConnected) {
                            renderBookcaseOnly();
                        }
                    })
                    .catch((err) => showToast(`Ошибка загрузки картотеки: ${err}`, true));
                return;
            }
            bookcaseEl.innerHTML = loadedCardfileMod.renderCardfileBookcase({
                searchFilterQuery: state.searchQuery,
            });
            return;
        }
        if (state.activeSourceType === 'recent') {
            if (activeIntersectionObserver) {
                activeIntersectionObserver.disconnect();
                activeIntersectionObserver = null;
            }
            const q = normalizeSearchText(state.searchQuery);
            const recentBooks = (state.books || [])
                .filter((b) => Number(b.lastOpenedAt || 0) > 0)
                .filter((b) => {
                    if (!q) return true;
                    return normalizeSearchText(`${getBookDisplayTitle(b)} ${b.author || ''} ${getBookSeriesName(b)}`).includes(q);
                })
                .sort((a, b) => Number(b.lastOpenedAt || 0) - Number(a.lastOpenedAt || 0));
            if (recentBooks.length === 0) {
                bookcaseEl.classList.add('cozy-bookcase--empty');
                bookcaseEl.innerHTML = `
                    <div class="empty-state">
                        <div class="empty-state__icon">◷</div>
                        <p class="empty-state__title">Недавно открытых книг пока нет</p>
                        <p class="empty-state__desc">Откройте любую книгу на полке, и она появится в этом разделе.</p>
                        <button type="button" id="empty-back-library-btn" class="btn btn--primary">Вернуться на полки</button>
                    </div>
                `;
                return;
            }
            bookcaseEl.classList.remove('cozy-bookcase--empty');
            bookcaseEl.innerHTML = renderCozyShelfGroup(
                {
                    sectionId: 'recent-books-section',
                    treeKey: 'recent-books',
                    author: 'Недавно открытые',
                    series: 'Хронология чтения',
                    isStandalone: false,
                    books: recentBooks,
                },
                currentBooksPerRow
            );
            return;
        }
        if (!currentHierarchy) return;
        const { filteredEmpty, isLibEmpty } = currentHierarchy;
        if (filteredEmpty) {
            bookcaseEl.classList.add('cozy-bookcase--empty');
            bookcaseEl.innerHTML = renderEmptyState(isLibEmpty);
            bookcaseEl.querySelector('#empty-add-btn')?.addEventListener('click', () => {
                document.getElementById('add-books-btn')?.click();
            });
            return;
        }
        bookcaseEl.classList.remove('cozy-bookcase--empty');
        const groupsHtml = currentHierarchy.sections.map((sec) => renderCozyShelfGroup(sec, currentBooksPerRow)).join('');
        const remoteHtml = currentFilteredRemote.length > 0 ? renderCozyRemoteGroup(currentFilteredRemote, currentBooksPerRow) : '';
        bookcaseEl.innerHTML = `${groupsHtml}${remoteHtml}`;
    };

    const renderSidebarOnly = () => {
        if (activeIntersectionObserver) {
            activeIntersectionObserver.disconnect();
            activeIntersectionObserver = null;
        }
        if (state.sidebarMode === 'tree') {
            const tagGroups = buildRussianTagGroups(state.books, currentFilteredBooks);
            sidebarEl.innerHTML = renderLeatherTagsContent(tagGroups);
        } else {
            sidebarEl.innerHTML = renderReadingCornerContent(state.books, currentHasRemote);
        }
    };

    const renderContent = () => {
        const { filtered, filteredRemote, hasRemote } = computeLibraryLists(canonicalIndex);
        currentFilteredBooks = filtered;
        currentFilteredRemote = filteredRemote;
        currentHasRemote = hasRemote;

        if (filtered.length === 0 && filteredRemote.length === 0) {
            currentHierarchy = {
                mode: state.librarySort,
                authors: [],
                sections: [],
                filteredEmpty: true,
                isLibEmpty: state.books.length === 0 && !hasRemote,
            };
        } else {
            const h = buildLibraryHierarchy(filtered, state.librarySort);
            currentHierarchy = { ...h, filteredEmpty: false, isLibEmpty: false };
        }

        renderSidebarOnly();
        renderBookcaseOnly();
    };

    const searchBookOnFlibusta = async ({ author = '', series = '', title = '' } = {}) => {
        const catalogs = state.opdsCatalogs || [];
        const flibusta =
            catalogs.find((c) => c.builtinKey === 'flibusta') ||
            catalogs.find((c) => /flibusta|флибуст/i.test(`${c.name || ''} ${c.url || ''}`));
        if (!flibusta) {
            showToast('OPDS-каталог Флибусты не найден. Добавьте его в «Источники и OPDS».', true);
            return;
        }
        studyMainEl.scrollTo({ top: 0, behavior: 'smooth' });
        try {
            const opds = await ensureOpdsModule();
            await opds.searchFlibustaForBook(
                flibusta.id,
                { author, series, title },
                {
                    onRenderBookcase: renderBookcaseOnly,
                    onRenderSidebar: renderSidebarOnly,
                    showToast,
                }
            );
        } catch (err) {
            showToast(`Ошибка загрузки OPDS: ${err}`, true);
        }
    };

    renderContent();
    renderAuthorTodayPanel(rightSidebarEl);
    wireAuthorTodayPanel(rightSidebarEl, { showToast, onSearchFlibusta: searchBookOnFlibusta });
    ensureAuthorTodayLoaded(rightSidebarEl, { showToast });
    updateArchivistBannerInPlace(state.syncBanner);

    loadCardfileData({
        silent: true,
        onUpdated: () => {
            if (state.view !== 'library') return;
            renderSidebarOnly();
            if (state.activeSourceType === 'cardfile') {
                renderBookcaseOnly();
            }
        },
    });
    activeQuotesUpdatedHandler = () => {
        if (state.view !== 'library') return;
        loadCardfileData({
            silent: true,
            onUpdated: () => {
                if (state.view !== 'library') return;
                renderSidebarOnly();
                if (state.activeSourceType === 'cardfile') {
                    renderBookcaseOnly();
                }
            },
        });
    };
    window.addEventListener('myrreader:quotes-updated', activeQuotesUpdatedHandler);

    // Safe, non-oscillating ResizeObserver on #study-main ONLY (reads clientWidth consistently)
    if (typeof ResizeObserver !== 'undefined') {
        activeResizeObserver = new ResizeObserver(() => {
            const w = Math.floor(studyMainEl.clientWidth);
            if (w <= 0 || Math.abs(w - lastObservedMainWidth) < 8) return;
            lastObservedMainWidth = w;
            const nextCols = computeShelfCols(w, currentBooksPerRow);
            if (nextCols !== currentBooksPerRow) {
                currentBooksPerRow = nextCols;
                if (resizeRaf) cancelAnimationFrame(resizeRaf);
                resizeRaf = requestAnimationFrame(() => {
                    resizeRaf = 0;
                    renderBookcaseOnly();
                });
            }
        });
        activeResizeObserver.observe(studyMainEl);
    }

    const renderBookcaseAndTrack = () => {
        if (state.view === 'library' && bookcaseEl?.isConnected) {
            renderBookcaseOnly();
        }
    };

    const loadBookLayersSnapshot = async () => {
        try {
            const layers = await api.listBookLayers();
            const map = {};
            for (const l of layers || []) {
                if (l && l.bookId > 0) {
                    map[l.bookId] = l;
                }
                if (l && l.fileHash) {
                    map[`hash:${String(l.fileHash).toLowerCase()}`] = l;
                }
            }
            const prevKeys = Object.keys(state.bookLayers || {}).join(',');
            const nextKeys = Object.keys(map).join(',');
            state.bookLayers = map;
            if (prevKeys !== nextKeys || (layers && layers.length > 0)) {
                renderBookcaseAndTrack();
            }
        } catch (_) {
            // ignore layer status fetch failure
        }
    };

    const refreshBooksInPlace = async () => {
        try {
            const freshBooks = await api.getBooks();
            state.books = freshBooks || [];
            bookMap = new Map(state.books.map((b) => [b.id, b]));
            const h = buildLibraryHierarchy(computeLibraryLists(buildCanonicalBookIndex(state.books)).filtered, state.librarySort);
            currentHierarchy = {
                ...h,
                filteredEmpty: state.books.length === 0 && !currentHasRemote,
                isLibEmpty: state.books.length === 0 && !currentHasRemote,
            };
            renderSidebarOnly();
            renderBookcaseOnly();
        } catch (_) {
            await onRefresh();
        }
    };

    if (loadedOpdsMod) {
        ensureOpdsModule().catch(() => {});
    }
    if (loadedCardfileMod) {
        ensureCardfileModule().catch(() => {});
    }

    loadBookLayersSnapshot();

    wireBookcaseEvents(bookcaseEl, {
        getBookById: (id) => bookMap.get(id),
        onOpenBook,
        onOpenBookModal: (book) => openBookModal(book, { onOpenBook, onRefresh, showToast }),
        onRefresh,
        onResetToLibrary: () => {
            state.activeSourceType = 'library';
            renderContent();
        },
        onResetTags: () => {
            state.selectedTagKeys = new Set();
            state.excludedTagKeys = new Set();
            state.tagNavScope = 'all';
            renderContent();
        },
        showToast,
    });

    const { closeAllFilterCombos, syncFilterCombos } = setupHeaderFilterCombos({
        canonicalIndex,
        seriesStats,
        onFilterChange: renderContent,
    });

    wireSidebarEvents(sidebarEl, {
        studyMainEl,
        syncFilterCombos,
        renderSidebarOnly,
        renderBookcaseOnly,
        renderContent,
        onOpenBook,
        ensureOpdsModule,
        ensureCardfileModule,
        showToast,
    });

    const { viewBtn, viewPopover, profileBtn, profilePopover } = wireHeaderControls({
        renderBookcaseOnly,
        renderContent,
        onBooksAdded: () => renderLibraryView(root, { onOpenBook, onRefresh, showToast }),
        onRefresh,
        showToast,
    });

    activeDocumentClick = (e) => {
        if (!e.target.closest('.filter-combo')) {
            closeAllFilterCombos();
        }
        if (!viewPopover.hidden && !viewPopover.contains(e.target) && e.target !== viewBtn) {
            viewPopover.hidden = true;
            viewBtn.setAttribute('aria-expanded', 'false');
        }
        if (profilePopover && !profilePopover.hidden && !profilePopover.contains(e.target) && profileBtn && !profileBtn.contains(e.target)) {
            profilePopover.hidden = true;
            profileBtn.setAttribute('aria-expanded', 'false');
        }
        const ctxMenu = document.getElementById('at-context-menu');
        if (ctxMenu && !ctxMenu.contains(e.target)) {
            closeAuthorTodayContextMenu();
        }
    };
    document.addEventListener('click', activeDocumentClick);

    activeKeydown = (e) => {
        if (e.key === 'Escape') {
            closeAllFilterCombos();
            if (!viewPopover.hidden) {
                viewPopover.hidden = true;
                viewBtn.setAttribute('aria-expanded', 'false');
            }
            if (profilePopover && !profilePopover.hidden) {
                profilePopover.hidden = true;
                profileBtn?.setAttribute('aria-expanded', 'false');
            }
            closeBookModal();
            closeOPDSModals();
            closeAuthorTodayModal();
            closeAuthorTodayContextMenu();
            closeCardfileModalsSafe();
            const profilesCloseBtn = document.getElementById('profiles-modal-close');
            if (profilesCloseBtn && !profilesCloseBtn.disabled) {
                profilesCloseBtn.click();
            }
        }
    };
    document.addEventListener('keydown', activeKeydown);
}
