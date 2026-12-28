import { state } from '../state.js';
import {
    getBookDisplayTitle,
    getBookSeriesName,
    getBookSeriesNum,
} from '../libraryCatalog.js';
import { renderOPDSSourceList } from './opdsSourceList.js';
import { getCardfileSummaryCounts } from './cardfileLogic.js';
import {
    renderBookCoverHtml,
    pluralizeBooks,
    escapeHtml,
    escapeAttr,
} from './libraryUtils.js';
import { pickContinueBook } from './libraryFilters.js';

function renderLeatherRivets(includeTop = true) {
    const topRivets = includeTop
        ? `
        <span class="leather-rivet leather-rivet--tl" aria-hidden="true"></span>
        <span class="leather-rivet leather-rivet--tr" aria-hidden="true"></span>`
        : '';
    return `${topRivets}
        <span class="leather-rivet leather-rivet--bl" aria-hidden="true"></span>
        <span class="leather-rivet leather-rivet--br" aria-hidden="true"></span>
    `;
}

/* ==========================================================================
   Left Panel Mode A: "Читательский уголок" (Screenshot 1)
   ========================================================================== */
export function renderReadingCornerContent(books) {
    const continueBook = pickContinueBook(books);
    const totalCount = (books || []).length;

    const continueSectionHtml = continueBook
        ? (() => {
              const author = (continueBook.author || '').trim() || 'Неизвестный автор';
              const ser = getBookSeriesName(continueBook);
              const serIdx = getBookSeriesNum(continueBook);
              const dispTitle = getBookDisplayTitle(continueBook);
              const pct = Math.max(0, Math.min(100, Math.round(Number(continueBook.progressPercent) || 0)));
              const serLine = ser
                  ? `${serIdx > 0 ? `#${serIdx} из серии ` : 'Серия '}«${ser}» · ${pct}%`
                  : `Вне серии · ${pct}%`;
              return `
                  <div class="continue-card">
                      <div class="continue-card__cover" data-continue-book-id="${continueBook.id}" title="${escapeAttr(continueBook.title)}">
                          ${renderBookCoverHtml(continueBook, 'continue-card__img')}
                      </div>
                      <div class="continue-card__meta">
                          <div class="continue-card__title" title="${escapeAttr(dispTitle)}">${escapeHtml(dispTitle)}</div>
                          <div class="continue-card__author">${escapeHtml(author)}</div>
                          <div class="continue-card__series">${escapeHtml(serLine)}</div>
                          <button type="button" class="corner-gold-btn" data-continue-book-id="${continueBook.id}">Продолжить</button>
                      </div>
                  </div>
              `;
          })()
        : `<div class="corner-empty">Откройте любую книгу на полке, чтобы продолжить чтение отсюда.</div>`;

    return `
        ${renderLeatherRivets(false)}
        <div class="leather-sidebar__head leather-sidebar__head--corner">
            <span class="corner-head-rivet corner-head-rivet--tl" aria-hidden="true"></span>
            <span class="corner-head-rivet corner-head-rivet--tr" aria-hidden="true"></span>
            <span class="corner-head-rivet corner-head-rivet--bl" aria-hidden="true"></span>
            <span class="corner-head-rivet corner-head-rivet--br" aria-hidden="true"></span>
            <span class="corner-head__quill-wrap" aria-hidden="true">
                <svg class="corner-head__quill" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M20.2 3.8C14.8 4.1 10.1 7.6 7.8 13.4L5.5 18.8L10.9 16.5C16.7 14.2 20.1 9.3 20.2 3.8Z" fill="currentColor" fill-opacity="0.2"/>
                    <path d="M4 20L15.4 8.6"/>
                    <path d="M10.2 10.6L13.5 11.1M12.8 8.0L15.8 8.4" opacity="0.8"/>
                </svg>
            </span>
            <span class="corner-head__center">
                <span class="corner-head__title">Читательский уголок</span>
                <span class="corner-head__flourish" aria-hidden="true">
                    <svg viewBox="0 0 38 14" fill="none">
                        <path d="M1 7H23C27.5 7 30 3.2 33.5 4.2C36 4.9 36.2 9.1 33.2 10C30.8 10.7 28.8 8.7 29.8 6.9" stroke="currentColor" stroke-width="1.15" stroke-linecap="round"/>
                    </svg>
                </span>
            </span>
            <button type="button" id="sidebar-mode-toggle-btn" class="leather-sidebar__menu-btn" title="Переключить на навигацию по тегам" aria-label="Переключить режим панели">
                <svg viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true">
                    <line x1="3" y1="5" x2="17" y2="5"/>
                    <line x1="3" y1="10" x2="17" y2="10"/>
                    <line x1="3" y1="15" x2="17" y2="15"/>
                </svg>
            </button>
        </div>

        <div class="corner-scroll">
            <section class="corner-card">
                <div class="corner-card__head">
                    <svg class="corner-card__icon" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                        <path d="M1.5 3.2A1.2 1.2 0 0 1 2.7 2H6c1 0 1.6.4 2 1 .4-.6 1-1 2-1h3.3a1.2 1.2 0 0 1 1.2 1.2v9.4a.8.8 0 0 1-.8.8H10c-.9 0-1.5.3-2 .9-.5-.6-1.1-.9-2-.9H2.3a.8.8 0 0 1-.8-.8V3.2Z"/>
                    </svg>
                    <span>Продолжить чтение</span>
                </div>
                ${continueSectionHtml}
            </section>

            <section class="corner-card">
                <div class="corner-card__head">
                    <svg class="corner-card__icon" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                        <rect x="2" y="2" width="3" height="3" rx="0.6"/><rect x="6.5" y="2" width="3" height="3" rx="0.6"/><rect x="11" y="2" width="3" height="3" rx="0.6"/>
                        <rect x="2" y="6.5" width="3" height="3" rx="0.6"/><rect x="6.5" y="6.5" width="3" height="3" rx="0.6"/><rect x="11" y="6.5" width="3" height="3" rx="0.6"/>
                        <rect x="2" y="11" width="3" height="3" rx="0.6"/><rect x="6.5" y="11" width="3" height="3" rx="0.6"/><rect x="11" y="11" width="3" height="3" rx="0.6"/>
                    </svg>
                    <span>Источники и OPDS</span>
                </div>
                <div class="corner-list">
                    <button type="button" id="source-my-library-btn" class="source-item ${state.activeSourceType === 'library' ? 'source-item--active' : ''}">
                        <svg class="source-item__icon" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                            <path d="M8 1.6 1.8 6.8v7.4h4.4v-4h3.6v4h4.4V6.8L8 1.6Z"/>
                        </svg>
                        <span class="source-item__text">
                            <span class="source-item__title">Моя библиотека</span>
                            <span class="source-item__sub">(${totalCount} ${pluralizeBooks(totalCount)})</span>
                        </span>
                    </button>
                    ${renderOPDSSourceList(state.opdsCatalogs, state.activeSourceType, state.activeOpdsCatalogId)}
                </div>
                <button type="button" id="add-opds-catalog-btn" class="corner-gold-btn corner-gold-btn--full">
                    + Добавить OPDS-каталог
                </button>
            </section>

            <section class="corner-card">
                <div class="corner-card__head">
                    <svg class="corner-card__icon" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                        <path d="M4 1.8h8a1 1 0 0 1 1 1v11.6l-5-3.2-5 3.2V2.8a1 1 0 0 1 1-1Z"/>
                    </svg>
                    <span>Закладки и коллекции</span>
                </div>
                <div class="collection-list">
                    <button type="button" class="collection-item ${state.activeSourceType === 'recent' ? 'collection-item--active' : ''}" data-collection-view="recent">
                        <span class="collection-item__icon">◷</span>
                        <span>Недавно открытые</span>
                    </button>
                    ${(() => {
                        const cfCounts = getCardfileSummaryCounts(state.cardfile);
                        const badgeHtml =
                            cfCounts.totalBadgeCount > 0
                                ? `<span class="collection-item__badge" title="Входящих: ${cfCounts.inboxCount} · Всего записей: ${cfCounts.totalBadgeCount}">${cfCounts.totalBadgeCount}</span>`
                                : '';
                        return `
                        <button type="button" class="collection-item ${state.activeSourceType === 'cardfile' ? 'collection-item--active' : ''}" data-collection-view="cardfile">
                            <span class="collection-item__icon">⚑</span>
                            <span class="collection-item__label">Мои закладки и цитаты</span>
                            ${badgeHtml}
                        </button>`;
                    })()}
                </div>
            </section>
        </div>
    `;
}

/* ==========================================================================
   Left Panel Mode B: Faceted Russian Tags & Genres Navigation
   ========================================================================== */
export function renderLeatherTagsContent(tagGroups) {
    const selectedCount = state.selectedTagKeys?.size || 0;
    const excludedCount = state.excludedTagKeys?.size || 0;
    const activeTotal = selectedCount + excludedCount;
    const hasAnyFilter = activeTotal > 0;
    const scope = state.tagNavScope === 'selected' ? 'selected' : 'all';
    const matchMode = state.tagNavMatchMode === 'any' ? 'any' : 'all';
    const COMPACT_LIMIT = 10;

    const visibleGroups = tagGroups
        .map((grp) => {
            const items =
                scope === 'selected'
                    ? grp.items.filter((it) => state.selectedTagKeys.has(it.key) || state.excludedTagKeys.has(it.key))
                    : grp.items;
            return { ...grp, items };
        })
        .filter((grp) => grp.items.length > 0);

    const bodyHtml =
        tagGroups.length === 0
            ? `<div class="tag-nav-empty">В библиотеке пока нет заполненных русскоязычных тегов или жанров.</div>`
            : visibleGroups.length === 0
              ? `<div class="tag-nav-empty">Нет выбранных тегов. Нажмите «Все» или отметьте нужные теги в списке.</div>`
              : visibleGroups
                    .map((grp) => {
                        const isExpanded = scope === 'selected' || state.expandedTagGroups?.has(grp.id);
                        const activeItems = grp.items.filter(
                            (it) => state.selectedTagKeys.has(it.key) || state.excludedTagKeys.has(it.key)
                        );
                        const restItems = grp.items.filter(
                            (it) => !state.selectedTagKeys.has(it.key) && !state.excludedTagKeys.has(it.key)
                        );
                        const limitForRest = Math.max(0, COMPACT_LIMIT - activeItems.length);
                        const shownItems = isExpanded
                            ? grp.items
                            : [...activeItems, ...restItems.slice(0, limitForRest)];
                        const hiddenCount = grp.items.length - shownItems.length;

                        return `
                        <section class="tag-nav-group" data-tag-group="${escapeAttr(grp.id)}">
                            <div class="tag-nav-group__head">
                                <span class="tag-nav-group__title">${escapeHtml(grp.title)}</span>
                                <span class="tag-nav-group__count">${grp.items.length}</span>
                            </div>
                            <div class="tag-nav-group__cloud">
                                ${shownItems
                                    .map((it) => {
                                        const isInc = state.selectedTagKeys.has(it.key);
                                        const isExc = state.excludedTagKeys.has(it.key);
                                        const isUnavail = !isInc && !isExc && !it.isAvailable;
                                        const cls = isInc
                                            ? 'tag-chip tag-chip--included'
                                            : isExc
                                              ? 'tag-chip tag-chip--excluded'
                                              : isUnavail
                                                ? 'tag-chip tag-chip--unavailable'
                                                : 'tag-chip';
                                        const prefix = isExc ? '− ' : '';
                                        const shownNum =
                                            hasAnyFilter && matchMode === 'all' && !isExc
                                                ? it.matchedCount
                                                : it.totalCount;
                                        const hint = isInc
                                            ? 'Выбран (2-й клик — исключить)'
                                            : isExc
                                              ? 'Исключён (клик — снять)'
                                              : isUnavail
                                                ? 'Не сочетается с выбранными тегами'
                                                : 'Клик — выбрать · ПКМ — исключить';
                                        return `
                                            <button
                                                type="button"
                                                class="${cls}"
                                                data-tag-key="${escapeAttr(it.key)}"
                                                title="${escapeAttr(hint)}"
                                                ${isUnavail ? 'disabled' : ''}
                                            >
                                                <span class="tag-chip__label">${escapeHtml(prefix + it.label)}</span>
                                                <span class="tag-chip__count">${shownNum}</span>
                                            </button>
                                        `;
                                    })
                                    .join('')}
                            </div>
                            ${
                                hiddenCount > 0 || (isExpanded && grp.items.length > COMPACT_LIMIT && scope !== 'selected')
                                    ? `<button type="button" class="tag-nav-more-btn" data-tag-group-expand="${escapeAttr(grp.id)}">${
                                          isExpanded ? 'Свернуть' : `Показать ещё (${hiddenCount})`
                                      }</button>`
                                    : ''
                            }
                        </section>
                    `;
                    })
                    .join('');

    return `
        ${renderLeatherRivets()}
        <div class="leather-sidebar__head">
            <span class="leather-sidebar__title">
                <svg class="leather-sidebar__title-icon" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                    <path d="M2 2.8A1.3 1.3 0 0 1 3.3 1.5h4.4c.35 0 .68.14.92.38l5.5 5.5a1.3 1.3 0 0 1 0 1.84l-4.9 4.9a1.3 1.3 0 0 1-1.84 0l-5.5-5.5A1.3 1.3 0 0 1 1.5 7.7V3.3c0-.18.04-.35.1-.5Zm3.1 1.3a1 1 0 1 0 0 2 1 1 0 0 0 0-2Z"/>
                </svg>
                Теги и жанры
            </span>
            <div class="leather-sidebar__head-actions">
                ${
                    activeTotal > 0
                        ? `<button type="button" id="tag-nav-reset-btn" class="leather-sidebar__toggle-all" title="Сбросить выбранные и исключённые теги">Сбросить (${activeTotal})</button>`
                        : ''
                }
                <button type="button" id="sidebar-mode-toggle-btn" class="leather-sidebar__menu-btn" title="Вернуться в «Читательский уголок»">≡</button>
            </div>
        </div>

        <div class="tag-nav-toolbar">
            <div class="tag-nav-segmented" role="group" aria-label="Показ тегов">
                <button
                    type="button"
                    class="tag-nav-seg-btn ${scope === 'all' ? 'tag-nav-seg-btn--active' : ''}"
                    data-tag-scope="all"
                >Все</button>
                <button
                    type="button"
                    class="tag-nav-seg-btn ${scope === 'selected' ? 'tag-nav-seg-btn--active' : ''}"
                    data-tag-scope="selected"
                >Выбраны${activeTotal > 0 ? ` (${activeTotal})` : ''}</button>
            </div>
            <div class="tag-nav-segmented tag-nav-segmented--logic" role="group" aria-label="Условие совпадения">
                <button
                    type="button"
                    class="tag-nav-seg-btn ${matchMode === 'all' ? 'tag-nav-seg-btn--active' : ''}"
                    data-tag-match-mode="all"
                    title="Сужать выборку: книга должна иметь ВСЕ выбранные теги (И)"
                >Все (И)</button>
                <button
                    type="button"
                    class="tag-nav-seg-btn ${matchMode === 'any' ? 'tag-nav-seg-btn--active' : ''}"
                    data-tag-match-mode="any"
                    title="Расширять выборку: достаточно ЛЮБОГО выбранного тега (ИЛИ)"
                >Любой</button>
            </div>
        </div>

        <div class="tag-nav-hint">1-й клик — выбрать · 2-й клик (или ПКМ) — исключить</div>
        <div class="tag-nav-scroll">${bodyHtml}</div>
    `;
}

export function wireSidebarEvents(
    sidebarEl,
    {
        studyMainEl,
        syncFilterCombos,
        renderSidebarOnly,
        renderBookcaseOnly,
        renderContent,
        onOpenBook,
        ensureOpdsModule,
        ensureCardfileModule,
        showToast,
    }
) {
    // Delegated clicks inside left leather sidebar (Reading Corner + Authors/Series Tree)
    sidebarEl.addEventListener('click', async (e) => {
        const modeBtn = e.target.closest('#sidebar-mode-toggle-btn');
        if (modeBtn) {
            state.sidebarMode = state.sidebarMode === 'tree' ? 'corner' : 'tree';
            try {
                localStorage.setItem('myrreader_sidebar_mode', state.sidebarMode);
            } catch (_) {
                // ignore
            }
            renderSidebarOnly();
            return;
        }

        // Reading Corner actions
        const continueBtn = e.target.closest('[data-continue-book-id]');
        if (continueBtn) {
            const id = Number(continueBtn.dataset.continueBookId);
            if (id) onOpenBook(id);
            return;
        }

        const myLibBtn = e.target.closest('#source-my-library-btn');
        if (myLibBtn) {
            state.activeSourceType = 'library';
            state.searchQuery = '';
            state.libraryAuthorFilter = '';
            state.librarySeriesFilter = '';
            const searchEl = document.getElementById('library-search');
            if (searchEl) searchEl.value = '';
            syncFilterCombos();
            renderContent();
            studyMainEl.scrollTo({ top: 0, behavior: 'smooth' });
            return;
        }

        const opdsEditBtn = e.target.closest('[data-opds-edit-id]');
        if (opdsEditBtn) {
            e.stopPropagation();
            const catId = Number(opdsEditBtn.dataset.opdsEditId);
            const cat = (state.opdsCatalogs || []).find((c) => Number(c.id) === catId);
            if (cat) {
                try {
                    const opds = await ensureOpdsModule();
                    opds.openOPDSCatalogModal(cat, {
                        showToast,
                        onCatalogsChanged: async () => {
                            renderSidebarOnly();
                            if (state.activeSourceType === 'opds' && Number(state.activeOpdsCatalogId) === catId) {
                                await opds.openOPDSCatalog(catId, {
                                    onRenderBookcase: renderBookcaseOnly,
                                    onRenderSidebar: renderSidebarOnly,
                                });
                            } else if (state.activeSourceType === 'library') {
                                renderBookcaseOnly();
                            }
                        },
                        onSelectCatalog: async (id) => {
                            await opds.openOPDSCatalog(id, {
                                onRenderBookcase: renderBookcaseOnly,
                                onRenderSidebar: renderSidebarOnly,
                            });
                        },
                    });
                } catch (err) {
                    showToast(`Ошибка загрузки OPDS: ${err}`, true);
                }
            }
            return;
        }

        const opdsItemBtn = e.target.closest('[data-opds-catalog-id]');
        if (opdsItemBtn) {
            const catId = Number(opdsItemBtn.dataset.opdsCatalogId);
            if (catId) {
                try {
                    const opds = await ensureOpdsModule();
                    await opds.openOPDSCatalog(catId, {
                        onRenderBookcase: renderBookcaseOnly,
                        onRenderSidebar: renderSidebarOnly,
                    });
                    studyMainEl.scrollTo({ top: 0, behavior: 'smooth' });
                } catch (err) {
                    showToast(`Ошибка загрузки OPDS: ${err}`, true);
                }
            }
            return;
        }

        const addOpdsBtn = e.target.closest('#add-opds-catalog-btn');
        if (addOpdsBtn) {
            try {
                const opds = await ensureOpdsModule();
                opds.openOPDSCatalogModal(null, {
                    showToast,
                    onCatalogsChanged: async () => {
                        renderSidebarOnly();
                        renderBookcaseOnly();
                    },
                    onSelectCatalog: async (id) => {
                        await opds.openOPDSCatalog(id, {
                            onRenderBookcase: renderBookcaseOnly,
                            onRenderSidebar: renderSidebarOnly,
                        });
                        studyMainEl.scrollTo({ top: 0, behavior: 'smooth' });
                    },
                });
            } catch (err) {
                showToast(`Ошибка загрузки OPDS: ${err}`, true);
            }
            return;
        }

        const collectionViewBtn = e.target.closest('[data-collection-view]');
        if (collectionViewBtn) {
            const viewKey = collectionViewBtn.dataset.collectionView;
            if (viewKey === 'cardfile') {
                try {
                    const cf = await ensureCardfileModule();
                    await cf.openCardfileWorkspace('', {
                        onRenderBookcase: renderBookcaseOnly,
                        onRenderSidebar: renderSidebarOnly,
                        showToast,
                    });
                    studyMainEl.scrollTo({ top: 0, behavior: 'smooth' });
                } catch (err) {
                    showToast(`Ошибка загрузки картотеки: ${err}`, true);
                }
            } else if (viewKey === 'recent') {
                state.activeSourceType = 'recent';
                renderContent();
                studyMainEl.scrollTo({ top: 0, behavior: 'smooth' });
            }
            return;
        }

        // Faceted Russian Tag Navigation actions
        const scopeBtn = e.target.closest('[data-tag-scope]');
        if (scopeBtn) {
            state.tagNavScope = scopeBtn.dataset.tagScope === 'selected' ? 'selected' : 'all';
            renderSidebarOnly();
            return;
        }

        const matchModeBtn = e.target.closest('[data-tag-match-mode]');
        if (matchModeBtn) {
            state.tagNavMatchMode = matchModeBtn.dataset.tagMatchMode === 'any' ? 'any' : 'all';
            if (state.activeSourceType !== 'library') state.activeSourceType = 'library';
            renderContent();
            return;
        }

        const resetTagsBtn = e.target.closest('#tag-nav-reset-btn');
        if (resetTagsBtn) {
            state.selectedTagKeys = new Set();
            state.excludedTagKeys = new Set();
            state.tagNavScope = 'all';
            if (state.activeSourceType !== 'library') state.activeSourceType = 'library';
            renderContent();
            studyMainEl.scrollTop = 0;
            return;
        }

        const expandGroupBtn = e.target.closest('[data-tag-group-expand]');
        if (expandGroupBtn) {
            const gid = expandGroupBtn.dataset.tagGroupExpand;
            if (gid) {
                const nextExp = new Set(state.expandedTagGroups || []);
                if (nextExp.has(gid)) nextExp.delete(gid);
                else nextExp.add(gid);
                state.expandedTagGroups = nextExp;
                renderSidebarOnly();
            }
            return;
        }

        const tagPill = e.target.closest('[data-tag-key]');
        if (tagPill) {
            e.preventDefault();
            if (tagPill.disabled) return;
            const key = String(tagPill.dataset.tagKey || '');
            if (!key) return;

            const nextSelected = new Set(state.selectedTagKeys || []);
            const nextExcluded = new Set(state.excludedTagKeys || []);

            if (e.shiftKey || e.altKey) {
                nextSelected.delete(key);
                if (nextExcluded.has(key)) nextExcluded.delete(key);
                else nextExcluded.add(key);
            } else if (nextSelected.has(key)) {
                nextSelected.delete(key);
                nextExcluded.add(key);
            } else if (nextExcluded.has(key)) {
                nextExcluded.delete(key);
            } else {
                nextSelected.add(key);
            }

            state.selectedTagKeys = nextSelected;
            state.excludedTagKeys = nextExcluded;

            if (state.selectedTagKeys.size === 0 && state.excludedTagKeys.size === 0 && state.tagNavScope === 'selected') {
                state.tagNavScope = 'all';
            }
            if (state.activeSourceType !== 'library') state.activeSourceType = 'library';
            renderContent();
            studyMainEl.scrollTop = 0;
        }
    });

    sidebarEl.addEventListener('contextmenu', (e) => {
        const tagPill = e.target.closest('[data-tag-key]');
        if (!tagPill) return;
        e.preventDefault();
        const key = String(tagPill.dataset.tagKey || '');
        if (!key) return;
        const nextSelected = new Set(state.selectedTagKeys || []);
        const nextExcluded = new Set(state.excludedTagKeys || []);
        nextSelected.delete(key);
        if (nextExcluded.has(key)) nextExcluded.delete(key);
        else nextExcluded.add(key);
        state.selectedTagKeys = nextSelected;
        state.excludedTagKeys = nextExcluded;
        if (state.selectedTagKeys.size === 0 && state.excludedTagKeys.size === 0 && state.tagNavScope === 'selected') {
            state.tagNavScope = 'all';
        }
        if (state.activeSourceType !== 'library') state.activeSourceType = 'library';
        renderContent();
        studyMainEl.scrollTop = 0;
    });
}
