import { api } from '../api.js';
import { state } from '../state.js';
import { cleanTagDisplay, normalizeTagName } from '../textAnchor.js';
import seriesFlourishLeft from '../assets/images/series-flourish-left.png';
import seriesFlourishRight from '../assets/images/series-flourish-right.png';
import {
    ROLE_INFO,
    STATUS_INFO,
    parseNoteTags,
    getCardfileSummaryCounts as computeCardfileCounts,
    resolveBookForEntry,
    getEntryBookMeta,
    buildBookFilterOptions,
    getTagsIndex,
    filterQuoteList,
    filterBookmarksList,
    filterTagAnchorsList,
    filterNotesList,
} from './cardfileLogic.js';
import { loadCardfileData } from './cardfileData.js';
import {
    renderReflectionToolbarButton,
    renderReflectionTabBadge,
} from './reflectionBadge.js';

export { loadCardfileData };

let reflectionMod = null;
let reflectionModPromise = null;
const wiredReflectionBookcases = new WeakSet();
let activeReflectionHost = null;

async function ensureReflectionModule(bookcaseEl = activeReflectionHost?.bookcaseEl, ctx = activeReflectionHost?.ctx) {
    if (!reflectionMod) {
        reflectionModPromise =
            reflectionModPromise ||
            import('./reflectionView.js').catch((err) => {
                reflectionModPromise = null;
                throw err;
            });
        reflectionMod = await reflectionModPromise;
    }
    if (bookcaseEl && ctx && bookcaseEl.isConnected && !wiredReflectionBookcases.has(bookcaseEl)) {
        wiredReflectionBookcases.add(bookcaseEl);
        reflectionMod.wireReflectionEvents(bookcaseEl, ctx);
    }
    return reflectionMod;
}

let pendingDeleteKey = '';
let pendingDeleteTimer = null;

function setPendingDelete(key, onRender) {
    clearTimeout(pendingDeleteTimer);
    pendingDeleteKey = key;
    if (key) {
        pendingDeleteTimer = setTimeout(() => {
            if (pendingDeleteKey === key) {
                pendingDeleteKey = '';
                onRender?.();
            }
        }, 3800);
    }
}

export function closeCardfileModals() {
    clearTimeout(pendingDeleteTimer);
    pendingDeleteKey = '';
    const existing = document.getElementById('cf-modal-backdrop');
    if (existing) existing.remove();
}

export async function openCardfileWorkspace(tab = '', { onRenderBookcase, onRenderSidebar, showToast } = {}) {
    state.activeSourceType = 'cardfile';
    if (tab && ['inbox', 'tags', 'anchors', 'archive', 'reflection'].includes(tab)) {
        state.cardfile.tab = tab;
    }
    if (state.cardfile.tab === 'reflection' && !reflectionMod) {
        ensureReflectionModule()
            .then(() => {
                if (state.view === 'library' && state.activeSourceType === 'cardfile' && state.cardfile.tab === 'reflection') {
                    onRenderBookcase?.();
                }
            })
            .catch((err) => showToast?.(`Ошибка загрузки модуля осмысления: ${err}`, true));
    }
    onRenderSidebar?.();
    onRenderBookcase?.();
    try {
        await loadCardfileData({
            silent: state.cardfile.loaded,
            onUpdated: () => {
                onRenderSidebar?.();
                if (state.activeSourceType === 'cardfile') {
                    onRenderBookcase?.();
                }
            },
        });
    } catch (err) {
        showToast?.(`Не удалось загрузить картотеку: ${err}`, true);
    }
}

export function getCardfileSummaryCounts() {
    return computeCardfileCounts(state.cardfile);
}

export function renderCardfileBookcase({ searchFilterQuery }) {
    const cf = state.cardfile;
    const books = state.books || [];
    const counts = getCardfileSummaryCounts();
    const tab = cf.tab || 'inbox';
    const tagsIndex = getTagsIndex(cf);
    const bookOptions = buildBookFilterOptions(cf, books);
    const selectedBookFilter = String(cf.bookFilter || '0');
    const hasActiveFilters =
        Boolean(searchFilterQuery && searchFilterQuery.trim()) ||
        (selectedBookFilter && selectedBookFilter !== '0') ||
        Boolean(cf.roleFilter) ||
        (tab === 'inbox' && Boolean(cf.inboxTag)) ||
        (tab === 'tags' && Boolean(cf.tagsStatusFilter));

    const toolbarHtml = `
        <div class="opds-toolbar cf-toolbar">
            <div class="opds-toolbar__top">
                <div class="cf-tabs" role="tablist" aria-label="Разделы картотеки">
                    <button type="button" class="opds-nav-btn" id="cf-back-library-btn" title="Вернуться на книжные полки">← К полкам</button>
                    <button type="button" class="cf-tab-btn ${tab === 'inbox' ? 'cf-tab-btn--active' : ''}" data-cf-tab="inbox">
                        <span>📥 Входящие</span>
                        <span class="cf-tab-badge">${counts.inboxCount}</span>
                    </button>
                    <button type="button" class="cf-tab-btn ${tab === 'tags' ? 'cf-tab-btn--active' : ''}" data-cf-tab="tags">
                        <span>🃏 По тегам</span>
                        <span class="cf-tab-badge">${tagsIndex.length}</span>
                    </button>
                    <button type="button" class="cf-tab-btn ${tab === 'anchors' ? 'cf-tab-btn--active' : ''}" data-cf-tab="anchors">
                        <span>🔖 Закладки и якоря</span>
                        <span class="cf-tab-badge">${counts.anchorsTotalCount}</span>
                    </button>
                    <button type="button" class="cf-tab-btn ${tab === 'archive' ? 'cf-tab-btn--active' : ''}" data-cf-tab="archive">
                        <span>📜 Выводы и архив</span>
                        <span class="cf-tab-badge">${counts.archiveCount}</span>
                    </button>
                    <button type="button" class="cf-tab-btn ${tab === 'reflection' ? 'cf-tab-btn--active' : ''}" data-cf-tab="reflection">
                        <span>🧠 Осмысление</span>
                        ${renderReflectionTabBadge()}
                    </button>
                </div>
                <div class="cf-toolbar__actions">
                    ${renderReflectionToolbarButton()}
                    <button type="button" class="cf-export-btn" id="cf-open-export-btn" title="Экспортировать подборку по тегу или метатегу в Markdown">
                        ⬇ Экспорт в Markdown
                    </button>
                    <button type="button" class="opds-nav-btn opds-nav-btn--icon" id="cf-refresh-btn" title="Обновить картотеку">↻</button>
                </div>
            </div>
            ${
                tab !== 'reflection'
                    ? `
            <div class="cf-filters-row">
                <label class="cf-filter-select-wrap">
                    <span class="cf-filter-label">Книга:</span>
                    <select id="cf-book-filter" class="cf-select">
                        <option value="0" ${selectedBookFilter === '0' ? 'selected' : ''}>Все книги</option>
                        ${bookOptions
                            .map(
                                (o) => `<option value="${escapeAttr(o.key)}" ${selectedBookFilter === o.key ? 'selected' : ''}>${escapeHtml(o.label)}</option>`
                            )
                            .join('')}
                    </select>
                </label>
                ${
                    tab === 'inbox' || tab === 'archive'
                        ? `
                    <div class="cf-role-pills" role="group" aria-label="Фильтр по роли">
                        <button type="button" class="opds-facet-pill ${cf.roleFilter === '' ? 'opds-facet-pill--active' : ''}" data-cf-role="">Все цвета</button>
                        <button type="button" class="opds-facet-pill ${cf.roleFilter === 'yellow' ? 'opds-facet-pill--active' : ''}" data-cf-role="yellow">🟡 Цитата</button>
                        <button type="button" class="opds-facet-pill ${cf.roleFilter === 'green' ? 'opds-facet-pill--active' : ''}" data-cf-role="green">🟢 Факт/За</button>
                        <button type="button" class="opds-facet-pill ${cf.roleFilter === 'red' ? 'opds-facet-pill--active' : ''}" data-cf-role="red">🔴 Спорно</button>
                    </div>
                `
                        : ''
                }
                ${
                    tab === 'tags'
                        ? `
                    <div class="cf-role-pills" role="group" aria-label="Фильтр по статусу">
                        <button type="button" class="opds-facet-pill ${cf.tagsStatusFilter === '' ? 'opds-facet-pill--active' : ''}" data-cf-tags-status="">Все статусы</button>
                        <button type="button" class="opds-facet-pill ${cf.tagsStatusFilter === 'inbox' ? 'opds-facet-pill--active' : ''}" data-cf-tags-status="inbox">Входящие</button>
                        <button type="button" class="opds-facet-pill ${cf.tagsStatusFilter === 'processed' ? 'opds-facet-pill--active' : ''}" data-cf-tags-status="processed">Обработанные</button>
                        <button type="button" class="opds-facet-pill ${cf.tagsStatusFilter === 'repository' ? 'opds-facet-pill--active' : ''}" data-cf-tags-status="repository">Выводы</button>
                        <button type="button" class="opds-facet-pill ${cf.tagsStatusFilter === 'archive' ? 'opds-facet-pill--active' : ''}" data-cf-tags-status="archive">Архив</button>
                    </div>
                `
                        : ''
                }
                ${
                    hasActiveFilters
                        ? `<button type="button" class="opds-nav-btn cf-reset-filters-btn" id="cf-reset-filters-btn">✕ Сбросить фильтры</button>`
                        : ''
                }
            </div>`
                    : ''
            }
        </div>
    `;

    let bodyHtml = '';
    if (cf.loading && !cf.loaded) {
        bodyHtml = `
            <div class="opds-state-wrap">
                <div class="opds-loading-card">
                    <div class="opds-spinner" aria-hidden="true"></div>
                    <div class="opds-loading-card__title">Открываем картотеку…</div>
                    <div class="opds-loading-card__sub">Собираем цитаты, теги, закладки и выводы</div>
                </div>
            </div>
        `;
    } else if (tab === 'inbox') {
        bodyHtml = renderInboxTab(searchFilterQuery, tagsIndex);
    } else if (tab === 'tags') {
        bodyHtml = renderTagsSolitaireTab(searchFilterQuery, tagsIndex);
    } else if (tab === 'anchors') {
        bodyHtml = renderAnchorsTab(searchFilterQuery, tagsIndex);
    } else if (tab === 'reflection') {
        bodyHtml = reflectionMod
            ? reflectionMod.renderReflectionWorkspace()
            : `
            <div class="opds-state-wrap">
                <div class="opds-loading-card">
                    <div class="opds-spinner" aria-hidden="true"></div>
                    <div class="opds-loading-card__title">Открываем «Осмысление»…</div>
                    <div class="opds-loading-card__sub">Подгружаем аналитический модуль картотеки</div>
                </div>
            </div>
        `;
    } else {
        bodyHtml = renderArchiveTab(searchFilterQuery);
    }

    return `
        <section class="shelf-group opds-header-group cardfile-header-group">
            <div class="shelf-plaque-wrap">
                <img class="shelf-plaque__flourish shelf-plaque__flourish--left" src="${seriesFlourishLeft}" alt="" aria-hidden="true" />
                <div class="shelf-plaque">
                    <div class="shelf-plaque__author">Картотека архивариуса</div>
                    <div class="shelf-plaque__series">Закладки, цитаты, теги-якоря и архив выводов</div>
                </div>
                <img class="shelf-plaque__flourish shelf-plaque__flourish--right" src="${seriesFlourishRight}" alt="" aria-hidden="true" />
            </div>
            ${toolbarHtml}
        </section>
        <div class="cf-workspace">
            ${bodyHtml}
        </div>
    `;
}

function renderQuoteCard(q, { compact = false } = {}) {
    const cf = state.cardfile;
    const role = ROLE_INFO[q.role] || ROLE_INFO.yellow;
    const statusMeta = STATUS_INFO[q.status] || STATUS_INFO.inbox;
    const bookMeta = getEntryBookMeta(q, state.books || []);
    const hasContext = Boolean((q.contextBefore || '').trim() || (q.contextAfter || '').trim());
    const ctxExpanded = cf.expandedContexts?.has(q.id);
    const delKey = `quote:${q.id}`;
    const confirmingDel = pendingDeleteKey === delKey;
    const pctText = Number(q.progressPercent || 0).toFixed(1);
    const canResolveLocal = Boolean(bookMeta.book);

    const statusBtns = [];
    if (q.status === 'inbox') {
        statusBtns.push(
            `<button type="button" class="cf-card-btn cf-card-btn--ok" data-cf-set-status="processed" data-cf-quote-id="${q.id}" title="Отметить как разобранную (inbox → processed)">✓ Обработана</button>`
        );
        statusBtns.push(
            `<button type="button" class="cf-card-btn" data-cf-set-status="repository" data-cf-quote-id="${q.id}" title="Отправить в копилку выводов">📌</button>`
        );
    } else if (q.status === 'processed') {
        statusBtns.push(
            `<button type="button" class="cf-card-btn" data-cf-set-status="repository" data-cf-quote-id="${q.id}" title="Перенести в выводы">📌 В выводы</button>`
        );
        statusBtns.push(
            `<button type="button" class="cf-card-btn" data-cf-set-status="archive" data-cf-quote-id="${q.id}" title="Отправить в архив">📦</button>`
        );
    } else if (q.status === 'repository') {
        statusBtns.push(
            `<button type="button" class="cf-card-btn" data-cf-set-status="archive" data-cf-quote-id="${q.id}" title="Отправить в архив">📦 В архив</button>`
        );
    } else if (q.status === 'archive') {
        statusBtns.push(
            `<button type="button" class="cf-card-btn" data-cf-set-status="repository" data-cf-quote-id="${q.id}" title="Вернуть в выводы">↩ В выводы</button>`
        );
    }

    return `
        <article class="cf-quote-card cf-quote-card--${escapeAttr(q.role || 'yellow')} ${compact ? 'cf-quote-card--compact' : ''}">
            <div class="cf-quote-card__head">
                <span class="cf-role-badge cf-role-badge--${escapeAttr(q.role || 'yellow')}">${role.icon} ${escapeHtml(compact ? role.short : role.label)}</span>
                <span class="cf-status-pill cf-status-pill--${escapeAttr(statusMeta.cls)}">${escapeHtml(statusMeta.label)}</span>
            </div>
            <div class="cf-quote-card__book" title="${escapeAttr(bookMeta.author ? `${bookMeta.title} — ${bookMeta.author}` : bookMeta.title)}">
                📖 <span class="cf-quote-card__book-title">${escapeHtml(bookMeta.title)}</span>
                ${bookMeta.author ? `<span class="cf-quote-card__book-author">· ${escapeHtml(bookMeta.author)}</span>` : ''}
                <span class="cf-quote-card__loc">· Гл. ${Number(q.chapterIdx || 0) + 1} · ${pctText}%</span>
            </div>
            <blockquote class="cf-quote-card__text">«${escapeHtml(q.text || '')}»</blockquote>
            ${
                hasContext
                    ? `
                <div class="cf-context-wrap">
                    <button type="button" class="cf-context-toggle" data-cf-toggle-ctx="${q.id}">
                        ${ctxExpanded ? '▾ Скрыть контекст' : '▸ Показать контекст (до / после)'}
                    </button>
                    ${
                        ctxExpanded
                            ? `<div class="cf-context-box">
                                ${q.contextBefore ? `<div class="cf-context-line"><span class="cf-context-lbl">До:</span> ${escapeHtml(q.contextBefore)}</div>` : ''}
                                ${q.contextAfter ? `<div class="cf-context-line"><span class="cf-context-lbl">После:</span> ${escapeHtml(q.contextAfter)}</div>` : ''}
                               </div>`
                            : ''
                    }
                </div>
            `
                    : ''
            }
            ${
                q.tags && q.tags.length > 0
                    ? `<div class="cf-tags-row">
                        ${q.tags
                            .map(
                                (t) => `<button type="button" class="cf-tag-chip" data-cf-jump-tag="${escapeAttr(t.normalizedName || normalizeTagName(t.name))}" title="Открыть пасьянс по тегу #${escapeAttr(t.name)}">#${escapeHtml(t.name)}</button>`
                            )
                            .join('')}
                       </div>`
                    : ''
            }
            ${q.comment ? `<div class="cf-quote-card__comment">💬 ${escapeHtml(q.comment)}</div>` : ''}
            <div class="cf-quote-card__actions">
                <button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-jump-quote="${q.id}" title="${canResolveLocal ? 'Открыть книгу точно на этой цитате' : 'Книга пока не скачана локально'}">
                    ↗ В книгу
                </button>
                ${statusBtns.join('')}
                <button type="button" class="cf-card-btn" data-cf-edit-quote="${q.id}" title="Редактировать цвет, теги, комментарий и статус">✎</button>
                ${
                    confirmingDel
                        ? `<button type="button" class="cf-card-btn cf-card-btn--danger" data-cf-confirm-del-quote="${q.id}">Точно удалить?</button>
                           <button type="button" class="cf-card-btn" data-cf-cancel-del="1">Нет</button>`
                        : `<button type="button" class="cf-card-btn cf-card-btn--danger-ghost" data-cf-ask-del-quote="${q.id}" title="Удалить цитату">🗑</button>`
                }
            </div>
        </article>
    `;
}

function renderInboxTab(searchQuery, tagsIndex) {
    const cf = state.cardfile;
    const books = state.books || [];
    const inboxAll = (cf.quotes || []).filter((q) => q.kind === 'quote' && q.status === 'inbox');
    const inboxTagCounts = new Map();
    for (const q of inboxAll) {
        for (const t of q.tags || []) {
            const norm = t.normalizedName || normalizeTagName(t.name);
            if (!norm) continue;
            const prev = inboxTagCounts.get(norm) || { name: t.name, norm, count: 0 };
            prev.count += 1;
            inboxTagCounts.set(norm, prev);
        }
    }
    const inboxTags = Array.from(inboxTagCounts.values()).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name, 'ru'));
    const activeInboxTag = cf.inboxTag || '';

    const items = filterQuoteList(
        inboxAll,
        {
            tagNorm: activeInboxTag,
            role: cf.roleFilter,
            bookFilter: cf.bookFilter,
            searchQuery,
        },
        books
    );

    const yellowCnt = items.filter((q) => q.role === 'yellow').length;
    const greenCnt = items.filter((q) => q.role === 'green').length;
    const redCnt = items.filter((q) => q.role === 'red').length;

    const tagStripHtml =
        inboxTags.length > 0
            ? `
        <div class="cf-substrip">
            <button type="button" class="opds-facet-pill ${!activeInboxTag ? 'opds-facet-pill--active' : ''}" data-cf-inbox-tag="">
                Все входящие (${inboxAll.length})
            </button>
            ${inboxTags
                .map(
                    (t) => `<button type="button" class="opds-facet-pill ${activeInboxTag === t.norm ? 'opds-facet-pill--active' : ''}" data-cf-inbox-tag="${escapeAttr(t.norm)}">#${escapeHtml(t.name)} (${t.count})</button>`
                )
                .join('')}
        </div>
    `
            : '';

    const summaryBar = `
        <div class="cf-summary-bar">
            <span>На разборе: <strong>${items.length}</strong> · 🟡 ${yellowCnt} · 🟢 ${greenCnt} · 🔴 ${redCnt}</span>
            ${
                activeInboxTag
                    ? `<button type="button" class="cf-inline-link" data-cf-jump-tag="${escapeAttr(activeInboxTag)}">Открыть пасьянс #${escapeHtml(tagsIndex.find((x) => x.normalizedName === activeInboxTag)?.name || activeInboxTag)} →</button>`
                    : ''
            }
        </div>
    `;

    if (items.length === 0) {
        return `
            ${tagStripHtml}
            ${summaryBar}
            <div class="opds-state-wrap">
                <div class="empty-state">
                    <div class="empty-state__icon">📥</div>
                    <p class="empty-state__title">${inboxAll.length === 0 ? 'Входящие разобраны' : 'Нет цитат по фильтру'}</p>
                    <p class="empty-state__desc">
                        ${
                            inboxAll.length === 0
                                ? 'Все новые цитаты обработаны. Выделяйте фрагменты в читалке, чтобы пополнить картотеку.'
                                : 'Попробуйте изменить поисковый запрос, тег, цвет или выбранную книгу.'
                        }
                    </p>
                </div>
            </div>
        `;
    }

    return `
        ${tagStripHtml}
        ${summaryBar}
        <div class="cf-cards-grid">
            ${items.map((q) => renderQuoteCard(q)).join('')}
        </div>
    `;
}

function renderTagsSolitaireTab(searchQuery, tagsIndex) {
    const cf = state.cardfile;
    const metaTags = cf.metaTags || [];

    // Resolve active tag or meta-tag selection
    let activeMeta = null;
    if (cf.selectedMetaTagId > 0) {
        activeMeta = metaTags.find((m) => Number(m.id) === Number(cf.selectedMetaTagId)) || null;
        if (!activeMeta) cf.selectedMetaTagId = 0;
    }

    let activeTag = cf.selectedTag;
    if (!activeMeta) {
        if (activeTag === '') {
            const firstWithQuotes = tagsIndex.find((t) => t.total > 0) || tagsIndex[0];
            activeTag = firstWithQuotes ? firstWithQuotes.normalizedName : '__all__';
            cf.selectedTag = activeTag;
        } else if (activeTag !== '__all__' && !tagsIndex.some((t) => t.normalizedName === activeTag)) {
            const firstWithQuotes = tagsIndex.find((t) => t.total > 0) || tagsIndex[0];
            activeTag = firstWithQuotes ? firstWithQuotes.normalizedName : '__all__';
            cf.selectedTag = activeTag;
        }
    }

    const memberNormSet = new Set();
    if (activeMeta) {
        for (const tid of activeMeta.memberTagIds || []) {
            const t = (cf.tags || []).find((x) => Number(x.id) === Number(tid));
            if (t) memberNormSet.add(t.normalizedName);
        }
    }

    const solitaireQuotes = filterQuoteList(
        cf.quotes,
        {
            status: cf.tagsStatusFilter,
            tagNorm: activeMeta ? '__all__' : activeTag,
            memberNormSet: activeMeta ? memberNormSet : null,
            bookFilter: cf.bookFilter,
            searchQuery,
        },
        state.books || []
    );

    const yellowCol = solitaireQuotes.filter((q) => q.role === 'yellow');
    const greenCol = solitaireQuotes.filter((q) => q.role === 'green');
    const redCol = solitaireQuotes.filter((q) => q.role === 'red');

    const activeTagObj = !activeMeta && activeTag !== '__all__' ? tagsIndex.find((t) => t.normalizedName === activeTag) : null;
    const totalActiveQuotes = (cf.quotes || []).filter((q) => q.kind === 'quote').length;

    const metaRowHtml = `
        <div class="cf-metatags-bar">
            <span class="cf-filter-label">Метатеги (зонтики):</span>
            <div class="cf-substrip cf-substrip--inline">
                ${
                    metaTags.length > 0
                        ? metaTags
                              .map((m) => {
                                  const isSel = activeMeta && Number(activeMeta.id) === Number(m.id);
                                  return `
                                  <span class="cf-metatag-pill-wrap">
                                      <button type="button" class="opds-facet-pill cf-metatag-pill ${isSel ? 'opds-facet-pill--active' : ''}" data-cf-select-metatag="${m.id}">
                                          🌐 ${escapeHtml(m.name)} (${(m.memberTagIds || []).length})
                                      </button>
                                      <button type="button" class="cf-metatag-edit-btn" data-cf-edit-metatag="${m.id}" title="Настроить метатег">✎</button>
                                  </span>`;
                              })
                              .join('')
                        : `<span class="cf-muted-hint">Пока не созданы</span>`
                }
                <button type="button" class="cf-card-btn cf-card-btn--small" id="cf-new-metatag-btn">+ Метатег</button>
            </div>
        </div>
    `;

    const tagsPickerHtml = `
        <div class="cf-substrip">
            <button type="button" class="opds-facet-pill ${!activeMeta && activeTag === '__all__' ? 'opds-facet-pill--active' : ''}" data-cf-select-tag="__all__">
                Все теги (${totalActiveQuotes})
            </button>
            ${tagsIndex
                .map((t) => {
                    const isSel = !activeMeta && activeTag === t.normalizedName;
                    return `
                    <button type="button" class="opds-facet-pill cf-tag-solitaire-pill ${isSel ? 'opds-facet-pill--active' : ''}" data-cf-select-tag="${escapeAttr(t.normalizedName)}">
                        <span>${t.isAnchor ? '🏷️ ' : ''}#${escapeHtml(t.name)}</span>
                        <span class="cf-pill-counts">(${t.total}) · 🟡${t.yellow} 🟢${t.green} 🔴${t.red}</span>
                    </button>`;
                })
                .join('')}
        </div>
    `;

    const selectedTitle = activeMeta
        ? `🌐 Метатег «${activeMeta.name}»`
        : activeTagObj
          ? `#${activeTagObj.name}`
          : 'Все теги';

    const selectedBarHtml = `
        <div class="cf-solitaire-header">
            <div class="cf-solitaire-header__info">
                <h3 class="cf-solitaire-header__title">${escapeHtml(selectedTitle)}</h3>
                <span class="cf-solitaire-header__stats">
                    Всего: <strong>${solitaireQuotes.length}</strong> · 🟡 ${yellowCol.length} · 🟢 ${greenCol.length} · 🔴 ${redCol.length}
                    ${
                        activeTagObj && solitaireQuotes.length <= 1
                            ? `<span class="cf-low-data-badge" title="Для устойчивых выводов мало записей">· мало записей</span>`
                            : ''
                    }
                </span>
            </div>
            <div class="cf-solitaire-header__actions">
                ${
                    activeTagObj?.isAnchor
                        ? `<button type="button" class="cf-card-btn" data-cf-jump-anchor="${activeTagObj.id}" title="Перейти к тегу-якорю в книге">🏷️ К якорю в книге</button>`
                        : ''
                }
                <button
                    type="button"
                    class="cf-card-btn cf-card-btn--primary"
                    id="cf-export-current-tag-btn"
                    data-export-scope="${activeMeta ? 'metatag' : activeTagObj ? 'tag' : 'all'}"
                    data-export-tag="${escapeAttr(activeTagObj?.normalizedName || '')}"
                    data-export-metatag-id="${activeMeta ? activeMeta.id : 0}"
                >
                    ⬇ Экспорт подборки в Markdown
                </button>
            </div>
        </div>
    `;

    const renderColumn = (roleKey, items, emptyHint) => {
        const info = ROLE_INFO[roleKey];
        return `
            <section class="cf-solitaire-col cf-solitaire-col--${roleKey}">
                <header class="cf-solitaire-col__head">
                    <span class="cf-solitaire-col__title">${info.icon} ${escapeHtml(info.label)}</span>
                    <span class="cf-solitaire-col__count">${items.length}</span>
                </header>
                <div class="cf-solitaire-col__body">
                    ${
                        items.length > 0
                            ? items.map((q) => renderQuoteCard(q, { compact: true })).join('')
                            : `<div class="cf-solitaire-empty">${escapeHtml(emptyHint)}</div>`
                    }
                </div>
            </section>
        `;
    };

    return `
        ${metaRowHtml}
        ${tagsPickerHtml}
        ${selectedBarHtml}
        <div class="cf-solitaire-grid">
            ${renderColumn('yellow', yellowCol, 'Нет цитат и контекста (🟡)')}
            ${renderColumn('green', greenCol, 'Нет фактов и аргументов «За» (🟢)')}
            ${renderColumn('red', redCol, '0 спорных / «Против» (🔴) — заметен возможный перекос аргументации')}
        </div>
    `;
}

function renderAnchorsTab(searchQuery, tagsIndex) {
    const cf = state.cardfile;
    const books = state.books || [];
    const sub = cf.anchorsSubFilter || 'all';
    const bookFilter = cf.bookFilter;

    const filteredAnchors = filterTagAnchorsList(cf.tags, { bookFilter, searchQuery }, books);
    const filteredBookmarks = filterBookmarksList(cf.bookmarks, { bookFilter, searchQuery }, books);

    const subBar = `
        <div class="cf-substrip">
            <button type="button" class="opds-facet-pill ${sub === 'all' ? 'opds-facet-pill--active' : ''}" data-cf-anchors-sub="all">
                Все (${filteredAnchors.length + filteredBookmarks.length})
            </button>
            <button type="button" class="opds-facet-pill ${sub === 'bookmarks' ? 'opds-facet-pill--active' : ''}" data-cf-anchors-sub="bookmarks">
                🔖 Закладки (${filteredBookmarks.length})
            </button>
            <button type="button" class="opds-facet-pill ${sub === 'tag_anchors' ? 'opds-facet-pill--active' : ''}" data-cf-anchors-sub="tag_anchors">
                🏷️ Теги-якоря (${filteredAnchors.length})
            </button>
        </div>
    `;

    const showAnchors = sub === 'all' || sub === 'tag_anchors';
    const showBookmarks = sub === 'all' || sub === 'bookmarks';

    if ((!showAnchors || filteredAnchors.length === 0) && (!showBookmarks || filteredBookmarks.length === 0)) {
        return `
            ${subBar}
            <div class="opds-state-wrap">
                <div class="empty-state">
                    <div class="empty-state__icon">🔖</div>
                    <p class="empty-state__title">Закладок и тегов-якорей не найдено</p>
                    <p class="empty-state__desc">Ставьте закладки в читалке (Ctrl+D) или превращайте выделенное слово в тег-якорь (🏷️ В тег).</p>
                </div>
            </div>
        `;
    }

    const anchorsHtml =
        showAnchors && filteredAnchors.length > 0
            ? `
        <section class="cf-section-block">
            <h3 class="cf-section-title">🏷️ Теги-якоря (${filteredAnchors.length})</h3>
            <div class="cf-cards-grid">
                ${filteredAnchors
                    .map((t) => {
                        const bMeta = getEntryBookMeta(t, books);
                        const stat = tagsIndex.find((x) => x.normalizedName === t.normalizedName);
                        const qCount = stat ? stat.total : Number(t.quoteCount || 0);
                        const clearKey = `clear-anchor:${t.id}`;
                        const confirmingClear = pendingDeleteKey === clearKey;
                        return `
                        <article class="cf-quote-card cf-quote-card--anchor">
                            <div class="cf-quote-card__head">
                                <span class="cf-role-badge cf-role-badge--anchor">🏷️ #${escapeHtml(t.name)}</span>
                                <span class="cf-status-pill cf-status-pill--processed">Цитат: ${qCount}</span>
                            </div>
                            <div class="cf-quote-card__book">
                                📖 <span class="cf-quote-card__book-title">${escapeHtml(bMeta.title)}</span>
                                ${bMeta.author ? `<span class="cf-quote-card__book-author">· ${escapeHtml(bMeta.author)}</span>` : ''}
                                <span class="cf-quote-card__loc">· Гл. ${Number(t.anchorChapterIdx || 0) + 1} · смещ. ${Number(t.anchorCharOffset || 0)}</span>
                            </div>
                            ${t.anchorExcerpt ? `<blockquote class="cf-quote-card__text">«${escapeHtml(t.anchorExcerpt)}»</blockquote>` : ''}
                            <div class="cf-quote-card__actions">
                                <button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-jump-anchor="${t.id}">↗ В книгу к якорю</button>
                                <button type="button" class="cf-card-btn" data-cf-jump-tag="${escapeAttr(t.normalizedName)}">🃏 Пасьянс тега</button>
                                ${
                                    confirmingClear
                                        ? `<button type="button" class="cf-card-btn cf-card-btn--danger" data-cf-confirm-clear-anchor="${t.id}">Снять якорь?</button>
                                           <button type="button" class="cf-card-btn" data-cf-cancel-del="1">Нет</button>`
                                        : `<button type="button" class="cf-card-btn cf-card-btn--danger-ghost" data-cf-ask-clear-anchor="${t.id}" title="Снять якорь с тега (цитаты сохранятся)">Снять якорь</button>`
                                }
                            </div>
                        </article>`;
                    })
                    .join('')}
            </div>
        </section>
    `
            : '';

    const bookmarksHtml =
        showBookmarks && filteredBookmarks.length > 0
            ? `
        <section class="cf-section-block">
            <h3 class="cf-section-title">🔖 Закладки (${filteredBookmarks.length})</h3>
            <div class="cf-cards-grid">
                ${filteredBookmarks
                    .map((bm) => {
                        const bMeta = getEntryBookMeta(bm, books);
                        const bmKey = bm.isOrphan ? `orphan:${bm.orphanQuoteId}` : `bm:${bm.id}`;
                        const confirmingDel = pendingDeleteKey === bmKey;
                        const pctText = Number(bm.progressPercent || 0).toFixed(1);
                        return `
                        <article class="cf-quote-card cf-quote-card--bookmark">
                            <div class="cf-quote-card__head">
                                <span class="cf-role-badge cf-role-badge--bookmark">🔖 Закладка</span>
                                ${bm.isOrphan ? `<span class="cf-status-pill cf-status-pill--inbox" title="Книга пока отсутствует локально">☁️ Из облака</span>` : `<span class="cf-status-pill cf-status-pill--processed">${pctText}%</span>`}
                            </div>
                            <div class="cf-quote-card__book">
                                📖 <span class="cf-quote-card__book-title">${escapeHtml(bMeta.title)}</span>
                                ${bMeta.author ? `<span class="cf-quote-card__book-author">· ${escapeHtml(bMeta.author)}</span>` : ''}
                                <span class="cf-quote-card__loc">· Гл. ${Number(bm.chapterIdx || 0) + 1} · ${pctText}%</span>
                            </div>
                            <blockquote class="cf-quote-card__text">«${escapeHtml(bm.excerpt || 'Позиция в тексте')}»</blockquote>
                            ${bm.note ? `<div class="cf-quote-card__comment">💬 ${escapeHtml(bm.note)}</div>` : ''}
                            <div class="cf-quote-card__actions">
                                <button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-jump-bookmark-key="${escapeAttr(bmKey)}">↗ В книгу</button>
                                ${!bm.isOrphan ? `<button type="button" class="cf-card-btn" data-cf-edit-bm="${bm.id}" title="Изменить заметку к закладке">✎ Заметка</button>` : ''}
                                ${
                                    confirmingDel
                                        ? `<button type="button" class="cf-card-btn cf-card-btn--danger" data-cf-confirm-del-bm="${escapeAttr(bmKey)}">Удалить?</button>
                                           <button type="button" class="cf-card-btn" data-cf-cancel-del="1">Нет</button>`
                                        : `<button type="button" class="cf-card-btn cf-card-btn--danger-ghost" data-cf-ask-del-bm="${escapeAttr(bmKey)}" title="Удалить закладку">🗑</button>`
                                }
                            </div>
                        </article>`;
                    })
                    .join('')}
            </div>
        </section>
    `
            : '';

    return `${subBar}${anchorsHtml}${bookmarksHtml}`;
}

function renderArchiveTab(searchQuery) {
    const cf = state.cardfile;
    const sub = cf.archiveSubFilter || 'all';
    const statusSet = sub === 'all' ? new Set(['repository', 'archive']) : new Set([sub]);

    const archiveQuotes = filterQuoteList(
        cf.quotes,
        {
            statusSet,
            role: cf.roleFilter,
            bookFilter: cf.bookFilter,
            searchQuery,
        },
        state.books || []
    );

    const notes = filterNotesList(cf.notes, { statusSet, searchQuery });

    const subBar = `
        <div class="cf-archive-bar">
            <div class="cf-substrip">
                <button type="button" class="opds-facet-pill ${sub === 'all' ? 'opds-facet-pill--active' : ''}" data-cf-archive-sub="all">
                    Все выводы и архив (${archiveQuotes.length + notes.length})
                </button>
                <button type="button" class="opds-facet-pill ${sub === 'repository' ? 'opds-facet-pill--active' : ''}" data-cf-archive-sub="repository">
                    📌 Копилка выводов
                </button>
                <button type="button" class="opds-facet-pill ${sub === 'archive' ? 'opds-facet-pill--active' : ''}" data-cf-archive-sub="archive">
                    📦 Архив
                </button>
            </div>
            <button type="button" class="cf-card-btn cf-card-btn--primary" id="cf-new-note-btn">+ Новый вывод</button>
        </div>
    `;

    const notesHtml =
        notes.length > 0
            ? `
        <section class="cf-section-block">
            <h3 class="cf-section-title">📜 Заметки-выводы (${notes.length})</h3>
            <div class="cf-cards-grid">
                ${notes
                    .map((n) => {
                        const nTags = parseNoteTags(n.tagsJson);
                        const isArch = n.status === 'archive';
                        const delKey = `note:${n.id}`;
                        const confirmingDel = pendingDeleteKey === delKey;
                        const updatedStr = n.updatedAt ? new Date(n.updatedAt).toLocaleDateString('ru-RU') : '';
                        return `
                        <article class="cf-quote-card cf-quote-card--note">
                            <div class="cf-quote-card__head">
                                <span class="cf-role-badge cf-role-badge--note">${isArch ? '📦 Архивный вывод' : '📌 Вывод'}</span>
                                <span class="cf-quote-card__loc">${escapeHtml(updatedStr)}</span>
                            </div>
                            <h4 class="cf-note-title">${escapeHtml(n.title)}</h4>
                            ${n.body ? `<div class="cf-note-body">${escapeHtml(n.body)}</div>` : ''}
                            ${
                                nTags.length > 0
                                    ? `<div class="cf-tags-row">
                                        ${nTags.map((t) => `<button type="button" class="cf-tag-chip" data-cf-jump-tag="${escapeAttr(normalizeTagName(t))}">#${escapeHtml(cleanTagDisplay(t))}</button>`).join('')}
                                       </div>`
                                    : ''
                            }
                            <div class="cf-quote-card__actions">
                                <button type="button" class="cf-card-btn" data-cf-edit-note="${n.id}">✎ Править</button>
                                <button type="button" class="cf-card-btn" data-cf-toggle-note-status="${n.id}" data-next-status="${isArch ? 'repository' : 'archive'}">
                                    ${isArch ? '↩ В выводы' : '📦 В архив'}
                                </button>
                                ${
                                    confirmingDel
                                        ? `<button type="button" class="cf-card-btn cf-card-btn--danger" data-cf-confirm-del-note="${n.id}">Удалить?</button>
                                           <button type="button" class="cf-card-btn" data-cf-cancel-del="1">Нет</button>`
                                        : `<button type="button" class="cf-card-btn cf-card-btn--danger-ghost" data-cf-ask-del-note="${n.id}" title="Удалить вывод">🗑</button>`
                                }
                            </div>
                        </article>`;
                    })
                    .join('')}
            </div>
        </section>
    `
            : '';

    const quotesHtml =
        archiveQuotes.length > 0
            ? `
        <section class="cf-section-block">
            <h3 class="cf-section-title">📚 Цитаты в выводах и архиве (${archiveQuotes.length})</h3>
            <div class="cf-cards-grid">
                ${archiveQuotes.map((q) => renderQuoteCard(q)).join('')}
            </div>
        </section>
    `
            : '';

    if (notes.length === 0 && archiveQuotes.length === 0) {
        return `
            ${subBar}
            <div class="opds-state-wrap">
                <div class="empty-state">
                    <div class="empty-state__icon">📜</div>
                    <p class="empty-state__title">В выводах и архиве пока пусто</p>
                    <p class="empty-state__desc">Переносите ключевые цитаты в копилку выводов или создайте свой первый вывод кнопкой выше.</p>
                </div>
            </div>
        `;
    }

    return `${subBar}${notesHtml}${quotesHtml}`;
}

export function wireCardfileEvents(bookcaseEl, { onOpenBook, onRenderBookcase, onRenderSidebar, showToast }) {
    const refreshAll = async (toastMsg = '') => {
        await loadCardfileData({
            silent: true,
            onUpdated: () => {
                onRenderSidebar?.();
                if (state.activeSourceType === 'cardfile') {
                    onRenderBookcase?.();
                }
            },
        });
        if (toastMsg) showToast?.(toastMsg);
    };

    const jumpToEntry = (entry) => {
        const resolved = resolveBookForEntry(entry, state.books || []);
        if (!resolved) {
            showToast?.('Эта книга ещё не загружена в локальную библиотеку. Скачайте её из Google Drive на полке.', true);
            return;
        }
        onOpenBook(resolved.id, entry);
    };

    const reflCtx = {
        openNoteModal: openReflectionNoteModal,
        jumpToEntry,
        refreshAll,
        onRenderBookcase,
        onRenderSidebar,
        showToast,
    };
    activeReflectionHost = { bookcaseEl, ctx: reflCtx };
    if (reflectionMod || (state.activeSourceType === 'cardfile' && state.cardfile.tab === 'reflection')) {
        ensureReflectionModule(bookcaseEl, reflCtx)
            .then(() => {
                if (state.view === 'library' && state.activeSourceType === 'cardfile' && state.cardfile.tab === 'reflection' && bookcaseEl.isConnected) {
                    onRenderBookcase?.();
                }
            })
            .catch((err) => showToast?.(`Ошибка загрузки модуля осмысления: ${err}`, true));
    }

    bookcaseEl.addEventListener('change', (e) => {
        if (state.activeSourceType !== 'cardfile') return;
        const bookSel = e.target.closest('#cf-book-filter');
        if (bookSel) {
            state.cardfile.bookFilter = bookSel.value || '0';
            onRenderBookcase?.();
        }
    });

    bookcaseEl.addEventListener('click', async (e) => {
        if (state.activeSourceType !== 'cardfile') return;

        if ((e.target.closest('#cf-reflect-btn') || e.target.closest('#cf-refl-run-now-btn')) && !wiredReflectionBookcases.has(bookcaseEl)) {
            try {
                const mod = await ensureReflectionModule(bookcaseEl, reflCtx);
                await mod.triggerReflectionRun({ onRenderBookcase, onRenderSidebar, showToast });
            } catch (err) {
                showToast?.(`Ошибка загрузки модуля осмысления: ${err}`, true);
            }
            return;
        }

        if (e.target.closest('#cf-back-library-btn')) {
            state.activeSourceType = 'library';
            onRenderSidebar?.();
            onRenderBookcase?.();
            return;
        }

        if (e.target.closest('#cf-refresh-btn')) {
            await refreshAll('Картотека обновлена');
            return;
        }

        if (e.target.closest('#cf-reset-filters-btn')) {
            state.searchQuery = '';
            const searchEl = document.getElementById('library-search');
            if (searchEl) searchEl.value = '';
            state.cardfile.bookFilter = 0;
            state.cardfile.roleFilter = '';
            state.cardfile.tagsStatusFilter = '';
            state.cardfile.inboxTag = '';
            onRenderBookcase?.();
            return;
        }

        const tabBtn = e.target.closest('[data-cf-tab]');
        if (tabBtn) {
            state.cardfile.tab = tabBtn.dataset.cfTab;
            pendingDeleteKey = '';
            if (state.cardfile.tab === 'reflection' && !reflectionMod) {
                onRenderBookcase?.();
                ensureReflectionModule(bookcaseEl, reflCtx)
                    .then(() => {
                        if (state.view === 'library' && state.activeSourceType === 'cardfile' && state.cardfile.tab === 'reflection' && bookcaseEl.isConnected) {
                            onRenderBookcase?.();
                        }
                    })
                    .catch((err) => showToast?.(`Ошибка загрузки модуля осмысления: ${err}`, true));
                return;
            }
            if (state.cardfile.tab === 'reflection' && !wiredReflectionBookcases.has(bookcaseEl)) {
                ensureReflectionModule(bookcaseEl, reflCtx).catch(() => {});
            }
            onRenderBookcase?.();
            return;
        }

        const roleBtn = e.target.closest('[data-cf-role]');
        if (roleBtn) {
            state.cardfile.roleFilter = roleBtn.dataset.cfRole || '';
            onRenderBookcase?.();
            return;
        }

        const tagsStatusBtn = e.target.closest('[data-cf-tags-status]');
        if (tagsStatusBtn) {
            state.cardfile.tagsStatusFilter = tagsStatusBtn.dataset.cfTagsStatus || '';
            onRenderBookcase?.();
            return;
        }

        const inboxTagBtn = e.target.closest('[data-cf-inbox-tag]');
        if (inboxTagBtn) {
            state.cardfile.inboxTag = inboxTagBtn.dataset.cfInboxTag || '';
            onRenderBookcase?.();
            return;
        }

        const selectTagBtn = e.target.closest('[data-cf-select-tag]');
        if (selectTagBtn) {
            state.cardfile.selectedMetaTagId = 0;
            state.cardfile.selectedTag = selectTagBtn.dataset.cfSelectTag || '__all__';
            onRenderBookcase?.();
            return;
        }

        const selectMetaBtn = e.target.closest('[data-cf-select-metatag]');
        if (selectMetaBtn) {
            state.cardfile.selectedMetaTagId = Number(selectMetaBtn.dataset.cfSelectMetatag || 0);
            onRenderBookcase?.();
            return;
        }

        const editMetaBtn = e.target.closest('[data-cf-edit-metatag]');
        if (editMetaBtn) {
            const mtId = Number(editMetaBtn.dataset.cfEditMetatag || 0);
            const mt = (state.cardfile.metaTags || []).find((m) => Number(m.id) === mtId) || null;
            openMetaTagModal(mt, { onSaved: refreshAll, showToast });
            return;
        }

        if (e.target.closest('#cf-new-metatag-btn')) {
            openMetaTagModal(null, { onSaved: refreshAll, showToast });
            return;
        }

        const jumpTagBtn = e.target.closest('[data-cf-jump-tag]');
        if (jumpTagBtn) {
            state.cardfile.selectedMetaTagId = 0;
            state.cardfile.selectedTag = jumpTagBtn.dataset.cfJumpTag || '__all__';
            state.cardfile.tab = 'tags';
            onRenderBookcase?.();
            return;
        }

        const anchorsSubBtn = e.target.closest('[data-cf-anchors-sub]');
        if (anchorsSubBtn) {
            state.cardfile.anchorsSubFilter = anchorsSubBtn.dataset.cfAnchorsSub || 'all';
            onRenderBookcase?.();
            return;
        }

        const archiveSubBtn = e.target.closest('[data-cf-archive-sub]');
        if (archiveSubBtn) {
            state.cardfile.archiveSubFilter = archiveSubBtn.dataset.cfArchiveSub || 'all';
            onRenderBookcase?.();
            return;
        }

        const ctxToggleBtn = e.target.closest('[data-cf-toggle-ctx]');
        if (ctxToggleBtn) {
            const qid = Number(ctxToggleBtn.dataset.cfToggleCtx);
            const set = state.cardfile.expandedContexts || new Set();
            if (set.has(qid)) set.delete(qid);
            else set.add(qid);
            state.cardfile.expandedContexts = set;
            onRenderBookcase?.();
            return;
        }

        const jumpQuoteBtn = e.target.closest('[data-cf-jump-quote]');
        if (jumpQuoteBtn) {
            const qid = Number(jumpQuoteBtn.dataset.cfJumpQuote);
            const q = (state.cardfile.quotes || []).find((x) => Number(x.id) === qid);
            if (q) jumpToEntry(q);
            return;
        }

        const jumpAnchorBtn = e.target.closest('[data-cf-jump-anchor]');
        if (jumpAnchorBtn) {
            const tid = Number(jumpAnchorBtn.dataset.cfJumpAnchor);
            const t = (state.cardfile.tags || []).find((x) => Number(x.id) === tid);
            if (t) jumpToEntry(t);
            return;
        }

        const jumpBmBtn = e.target.closest('[data-cf-jump-bookmark-key]');
        if (jumpBmBtn) {
            const bmKey = jumpBmBtn.dataset.cfJumpBookmarkKey || '';
            const bm = (state.cardfile.bookmarks || []).find((x) => {
                const k = x.isOrphan ? `orphan:${x.orphanQuoteId}` : `bm:${x.id}`;
                return k === bmKey;
            });
            if (bm) jumpToEntry(bm);
            return;
        }

        const setStatusBtn = e.target.closest('[data-cf-set-status]');
        if (setStatusBtn) {
            const qid = Number(setStatusBtn.dataset.cfQuoteId);
            const nextStatus = setStatusBtn.dataset.cfSetStatus;
            try {
                await api.updateQuoteStatus(qid, nextStatus);
                const msg =
                    nextStatus === 'processed'
                        ? 'Перенесено в обработанные (доступно во вкладке «По тегам»)'
                        : nextStatus === 'repository'
                          ? 'Цитата добавлена в «Выводы и архив»'
                          : nextStatus === 'archive'
                            ? 'Цитата перемещена в архив'
                            : 'Статус цитаты обновлён';
                await refreshAll(msg);
            } catch (err) {
                showToast?.(`Ошибка обновления статуса: ${err}`, true);
            }
            return;
        }

        const editQuoteBtn = e.target.closest('[data-cf-edit-quote]');
        if (editQuoteBtn) {
            const qid = Number(editQuoteBtn.dataset.cfEditQuote);
            const q = (state.cardfile.quotes || []).find((x) => Number(x.id) === qid);
            if (q) openEditQuoteModal(q, { onSaved: refreshAll, showToast });
            return;
        }

        const cancelDel = e.target.closest('[data-cf-cancel-del]');
        if (cancelDel) {
            setPendingDelete('', onRenderBookcase);
            onRenderBookcase?.();
            return;
        }

        const askDelQuote = e.target.closest('[data-cf-ask-del-quote]');
        if (askDelQuote) {
            setPendingDelete(`quote:${askDelQuote.dataset.cfAskDelQuote}`, onRenderBookcase);
            onRenderBookcase?.();
            return;
        }

        const confirmDelQuote = e.target.closest('[data-cf-confirm-del-quote]');
        if (confirmDelQuote) {
            const qid = Number(confirmDelQuote.dataset.cfConfirmDelQuote);
            setPendingDelete('', onRenderBookcase);
            try {
                await api.deleteQuote(qid);
                await refreshAll('Цитата удалена');
            } catch (err) {
                showToast?.(`Ошибка удаления цитаты: ${err}`, true);
            }
            return;
        }

        const askClearAnchor = e.target.closest('[data-cf-ask-clear-anchor]');
        if (askClearAnchor) {
            setPendingDelete(`clear-anchor:${askClearAnchor.dataset.cfAskClearAnchor}`, onRenderBookcase);
            onRenderBookcase?.();
            return;
        }

        const confirmClearAnchor = e.target.closest('[data-cf-confirm-clear-anchor]');
        if (confirmClearAnchor) {
            const tid = Number(confirmClearAnchor.dataset.cfConfirmClearAnchor);
            setPendingDelete('', onRenderBookcase);
            try {
                await api.clearTagAnchor(tid);
                await refreshAll('Якорь снят с тега (связанные цитаты сохранены)');
            } catch (err) {
                showToast?.(`Ошибка снятия якоря: ${err}`, true);
            }
            return;
        }

        const editBmBtn = e.target.closest('[data-cf-edit-bm]');
        if (editBmBtn) {
            const bid = Number(editBmBtn.dataset.cfEditBm);
            const bm = (state.cardfile.bookmarks || []).find((x) => !x.isOrphan && Number(x.id) === bid);
            if (bm) openEditBookmarkModal(bm, { onSaved: refreshAll, showToast });
            return;
        }

        const askDelBm = e.target.closest('[data-cf-ask-del-bm]');
        if (askDelBm) {
            setPendingDelete(askDelBm.dataset.cfAskDelBm, onRenderBookcase);
            onRenderBookcase?.();
            return;
        }

        const confirmDelBm = e.target.closest('[data-cf-confirm-del-bm]');
        if (confirmDelBm) {
            const key = confirmDelBm.dataset.cfConfirmDelBm || '';
            setPendingDelete('', onRenderBookcase);
            try {
                if (key.startsWith('orphan:')) {
                    await api.deleteQuote(Number(key.slice(7)));
                } else if (key.startsWith('bm:')) {
                    await api.deleteBookmark(Number(key.slice(3)));
                }
                await refreshAll('Закладка удалена');
            } catch (err) {
                showToast?.(`Ошибка удаления закладки: ${err}`, true);
            }
            return;
        }

        if (e.target.closest('#cf-new-note-btn')) {
            openReflectionNoteModal(null, { onSaved: refreshAll, showToast });
            return;
        }

        const editNoteBtn = e.target.closest('[data-cf-edit-note]');
        if (editNoteBtn) {
            const nid = Number(editNoteBtn.dataset.cfEditNote);
            const note = (state.cardfile.notes || []).find((x) => Number(x.id) === nid);
            if (note) openReflectionNoteModal(note, { onSaved: refreshAll, showToast });
            return;
        }

        const toggleNoteStatusBtn = e.target.closest('[data-cf-toggle-note-status]');
        if (toggleNoteStatusBtn) {
            const nid = Number(toggleNoteStatusBtn.dataset.cfToggleNoteStatus);
            const nextStatus = toggleNoteStatusBtn.dataset.nextStatus || 'archive';
            try {
                await api.updateReflectionNoteStatus(nid, nextStatus);
                await refreshAll(nextStatus === 'archive' ? 'Вывод перенесён в архив' : 'Вывод возвращён из архива');
            } catch (err) {
                showToast?.(`Ошибка обновления вывода: ${err}`, true);
            }
            return;
        }

        const askDelNote = e.target.closest('[data-cf-ask-del-note]');
        if (askDelNote) {
            setPendingDelete(`note:${askDelNote.dataset.cfAskDelNote}`, onRenderBookcase);
            onRenderBookcase?.();
            return;
        }

        const confirmDelNote = e.target.closest('[data-cf-confirm-del-note]');
        if (confirmDelNote) {
            const nid = Number(confirmDelNote.dataset.cfConfirmDelNote);
            setPendingDelete('', onRenderBookcase);
            try {
                await api.deleteReflectionNote(nid);
                await refreshAll('Вывод удалён');
            } catch (err) {
                showToast?.(`Ошибка удаления вывода: ${err}`, true);
            }
            return;
        }

        const exportTagBtn = e.target.closest('#cf-export-current-tag-btn');
        if (exportTagBtn) {
            openMarkdownExportModal(
                {
                    scope: exportTagBtn.dataset.exportScope || 'tag',
                    tag: exportTagBtn.dataset.exportTag || '',
                    metaTagId: Number(exportTagBtn.dataset.exportMetatagId || 0),
                },
                { showToast }
            );
            return;
        }

        if (e.target.closest('#cf-open-export-btn')) {
            const cf = state.cardfile;
            const activeTagForExport =
                cf.tab === 'inbox' ? cf.inboxTag : cf.selectedTag && cf.selectedTag !== '__all__' ? cf.selectedTag : '';
            const defaultScope = cf.selectedMetaTagId > 0 ? 'metatag' : 'tag';
            openMarkdownExportModal(
                {
                    scope: defaultScope,
                    tag: activeTagForExport,
                    metaTagId: cf.selectedMetaTagId || 0,
                },
                { showToast }
            );
        }
    });
}

/* ==========================================================================
   Modals (Edit Quote, Bookmark Note, Reflection Note, MetaTag, Markdown Export)
   ========================================================================== */
function createBackdrop() {
    closeCardfileModals();
    const backdrop = document.createElement('div');
    backdrop.id = 'cf-modal-backdrop';
    backdrop.className = 'book-modal-backdrop';
    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) closeCardfileModals();
    });
    document.body.appendChild(backdrop);
    return backdrop;
}

function openEditQuoteModal(quote, { onSaved, showToast }) {
    const backdrop = createBackdrop();
    const allTags = state.cardfile.tags || [];
    let role = quote.role || 'yellow';
    let status = quote.status || 'inbox';
    let selectedTags = (quote.tags || []).map((t) => t.name).filter(Boolean);
    let comment = quote.comment || '';
    let tagInputVal = '';

    const addTag = (raw) => {
        const display = cleanTagDisplay(raw);
        const norm = normalizeTagName(display);
        if (!norm) return false;
        if (!selectedTags.some((t) => normalizeTagName(t) === norm)) {
            const existing = allTags.find((t) => t.normalizedName === norm);
            selectedTags.push(existing ? existing.name : display);
        }
        tagInputVal = '';
        return true;
    };

    const render = () => {
        const selectedNorms = new Set(selectedTags.map((t) => normalizeTagName(t)));
        const qNorm = normalizeTagName(tagInputVal);
        const suggestions = allTags
            .filter((t) => !selectedNorms.has(t.normalizedName))
            .filter((t) => !qNorm || t.normalizedName.includes(qNorm))
            .slice(0, 10);
        const canCreate = Boolean(qNorm && !selectedNorms.has(qNorm) && !allTags.some((t) => t.normalizedName === qNorm));

        backdrop.innerHTML = `
            <div class="book-modal cf-modal" role="dialog" aria-modal="true" aria-labelledby="cf-edit-quote-title">
                <div class="book-modal__header">
                    <h3 id="cf-edit-quote-title">Редактирование цитаты</h3>
                    <button type="button" id="cf-modal-close" class="icon-btn" title="Закрыть">✕</button>
                </div>
                <form id="cf-edit-quote-form" class="book-modal__form">
                    <div class="cf-modal-excerpt">«${escapeHtml(quote.text || '')}»</div>

                    <div class="book-modal__field">
                        <span>Смысловая роль</span>
                        <div class="cf-modal-pills">
                            ${Object.entries(ROLE_INFO)
                                .map(
                                    ([key, info]) => `
                                <button type="button" class="opds-facet-pill ${role === key ? 'opds-facet-pill--active' : ''}" data-modal-role="${key}">
                                    ${info.icon} ${escapeHtml(info.label)}
                                </button>`
                                )
                                .join('')}
                        </div>
                    </div>

                    <div class="book-modal__field">
                        <span>Статус в картотеке</span>
                        <div class="cf-modal-pills">
                            ${Object.entries(STATUS_INFO)
                                .map(
                                    ([key, info]) => `
                                <button type="button" class="opds-facet-pill ${status === key ? 'opds-facet-pill--active' : ''}" data-modal-status="${key}">
                                    ${escapeHtml(info.label)}
                                </button>`
                                )
                                .join('')}
                        </div>
                    </div>

                    <div class="book-modal__field">
                        <span>Теги (обязательно минимум 1)</span>
                        ${
                            selectedTags.length > 0
                                ? `<div class="cf-modal-chips">
                                    ${selectedTags
                                        .map(
                                            (t, idx) => `
                                        <span class="cf-modal-chip">
                                            #${escapeHtml(t)}
                                            <button type="button" class="cf-modal-chip__rm" data-modal-rm-tag="${idx}" title="Убрать тег">×</button>
                                        </span>`
                                        )
                                        .join('')}
                                   </div>`
                                : `<div class="cf-modal-warn">Добавьте хотя бы 1 тег перед сохранением</div>`
                        }
                        <div class="cf-tag-input-row">
                            <input type="text" id="cf-modal-tag-input" class="book-modal__input" value="${escapeAttr(tagInputVal)}" placeholder="Новый тег или поиск…" autocomplete="off" />
                            <button type="button" class="btn btn--small" id="cf-modal-add-tag-btn">+</button>
                        </div>
                        <div class="cf-modal-suggestions" id="cf-modal-suggestions">
                            ${
                                canCreate
                                    ? `<button type="button" class="opds-preset-chip" data-modal-pick-tag="${escapeAttr(cleanTagDisplay(tagInputVal))}">+ Создать #${escapeHtml(cleanTagDisplay(tagInputVal))}</button>`
                                    : ''
                            }
                            ${suggestions
                                .map(
                                    (t) => `<button type="button" class="opds-preset-chip" data-modal-pick-tag="${escapeAttr(t.name)}">#${escapeHtml(t.name)}</button>`
                                )
                                .join('')}
                        </div>
                    </div>

                    <label class="book-modal__field">
                        <span>Комментарий</span>
                        <textarea id="cf-modal-comment" class="book-modal__input cf-textarea" rows="3" placeholder="Ваш комментарий или вывод (поддерживается Win+H)…">${escapeHtml(comment)}</textarea>
                    </label>

                    <div class="book-modal__footer book-modal__footer--form">
                        <button type="button" id="cf-modal-cancel" class="btn btn--small">Отмена</button>
                        <button type="submit" id="cf-modal-save" class="btn btn--primary btn--small" ${selectedTags.length === 0 ? 'disabled' : ''}>Сохранить</button>
                    </div>
                </form>
            </div>
        `;

        backdrop.querySelector('#cf-modal-close')?.addEventListener('click', closeCardfileModals);
        backdrop.querySelector('#cf-modal-cancel')?.addEventListener('click', closeCardfileModals);

        backdrop.querySelectorAll('[data-modal-role]').forEach((btn) => {
            btn.addEventListener('click', () => {
                role = btn.dataset.modalRole;
                comment = backdrop.querySelector('#cf-modal-comment')?.value ?? comment;
                render();
            });
        });

        backdrop.querySelectorAll('[data-modal-status]').forEach((btn) => {
            btn.addEventListener('click', () => {
                status = btn.dataset.modalStatus;
                comment = backdrop.querySelector('#cf-modal-comment')?.value ?? comment;
                render();
            });
        });

        backdrop.querySelectorAll('[data-modal-rm-tag]').forEach((btn) => {
            btn.addEventListener('click', () => {
                selectedTags.splice(Number(btn.dataset.modalRmTag), 1);
                comment = backdrop.querySelector('#cf-modal-comment')?.value ?? comment;
                render();
            });
        });

        const wirePickers = (scopeEl) => {
            scopeEl.querySelectorAll('[data-modal-pick-tag]').forEach((btn) => {
                btn.addEventListener('click', () => {
                    comment = backdrop.querySelector('#cf-modal-comment')?.value ?? comment;
                    addTag(btn.dataset.modalPickTag);
                    render();
                    backdrop.querySelector('#cf-modal-tag-input')?.focus();
                });
            });
        };
        wirePickers(backdrop);

        const tagInp = backdrop.querySelector('#cf-modal-tag-input');
        tagInp?.addEventListener('input', () => {
            tagInputVal = tagInp.value;
            const qn = normalizeTagName(tagInputVal);
            const suggEl = backdrop.querySelector('#cf-modal-suggestions');
            if (!suggEl) return;
            const flt = allTags
                .filter((t) => !selectedNorms.has(t.normalizedName))
                .filter((t) => !qn || t.normalizedName.includes(qn))
                .slice(0, 10);
            const createChip =
                qn && !selectedNorms.has(qn) && !allTags.some((t) => t.normalizedName === qn)
                    ? `<button type="button" class="opds-preset-chip" data-modal-pick-tag="${escapeAttr(cleanTagDisplay(tagInputVal))}">+ Создать #${escapeHtml(cleanTagDisplay(tagInputVal))}</button>`
                    : '';
            suggEl.innerHTML = `${createChip}${flt.map((t) => `<button type="button" class="opds-preset-chip" data-modal-pick-tag="${escapeAttr(t.name)}">#${escapeHtml(t.name)}</button>`).join('')}`;
            wirePickers(suggEl);
        });

        tagInp?.addEventListener('keydown', (e) => {
            if (e.key === 'Enter' || e.key === ',') {
                e.preventDefault();
                comment = backdrop.querySelector('#cf-modal-comment')?.value ?? comment;
                if (addTag(tagInp.value)) {
                    render();
                    backdrop.querySelector('#cf-modal-tag-input')?.focus();
                }
            }
        });

        backdrop.querySelector('#cf-modal-add-tag-btn')?.addEventListener('click', () => {
            comment = backdrop.querySelector('#cf-modal-comment')?.value ?? comment;
            if (addTag(tagInp?.value || '')) {
                render();
                backdrop.querySelector('#cf-modal-tag-input')?.focus();
            }
        });

        backdrop.querySelector('#cf-modal-comment')?.addEventListener('input', (e) => {
            comment = e.target.value;
        });

        backdrop.querySelector('#cf-edit-quote-form')?.addEventListener('submit', async (e) => {
            e.preventDefault();
            if (selectedTags.length === 0) return;
            const saveBtn = backdrop.querySelector('#cf-modal-save');
            saveBtn.disabled = true;
            saveBtn.textContent = 'Сохранение…';
            try {
                await api.updateQuote({
                    id: quote.id,
                    role,
                    comment: comment.trim(),
                    status,
                    tags: selectedTags.slice(),
                });
                closeCardfileModals();
                await onSaved?.('Цитата обновлена');
            } catch (err) {
                saveBtn.disabled = false;
                saveBtn.textContent = 'Сохранить';
                showToast?.(`Ошибка сохранения: ${err}`, true);
            }
        });
    };

    render();
}

function openEditBookmarkModal(bm, { onSaved, showToast }) {
    const backdrop = createBackdrop();
    backdrop.innerHTML = `
        <div class="book-modal cf-modal" role="dialog" aria-modal="true" aria-labelledby="cf-bm-title">
            <div class="book-modal__header">
                <h3 id="cf-bm-title">Заметка к закладке</h3>
                <button type="button" id="cf-modal-close" class="icon-btn" title="Закрыть">✕</button>
            </div>
            <form id="cf-bm-form" class="book-modal__form">
                <div class="cf-modal-excerpt">«${escapeHtml(bm.excerpt || 'Позиция в тексте')}»</div>
                <label class="book-modal__field">
                    <span>Заметка</span>
                    <textarea id="cf-bm-note-input" class="book-modal__input cf-textarea" rows="3" placeholder="Почему важна эта точка возврата?">${escapeHtml(bm.note || '')}</textarea>
                </label>
                <div class="book-modal__footer book-modal__footer--form">
                    <button type="button" id="cf-modal-cancel" class="btn btn--small">Отмена</button>
                    <button type="submit" id="cf-modal-save" class="btn btn--primary btn--small">Сохранить</button>
                </div>
            </form>
        </div>
    `;
    backdrop.querySelector('#cf-modal-close')?.addEventListener('click', closeCardfileModals);
    backdrop.querySelector('#cf-modal-cancel')?.addEventListener('click', closeCardfileModals);
    const inp = backdrop.querySelector('#cf-bm-note-input');
    inp?.focus();

    backdrop.querySelector('#cf-bm-form')?.addEventListener('submit', async (e) => {
        e.preventDefault();
        const saveBtn = backdrop.querySelector('#cf-modal-save');
        saveBtn.disabled = true;
        try {
            await api.updateBookmarkNote(bm.id, inp.value.trim());
            closeCardfileModals();
            await onSaved?.('Заметка к закладке сохранена');
        } catch (err) {
            saveBtn.disabled = false;
            showToast?.(`Ошибка сохранения заметки: ${err}`, true);
        }
    });
}

function openReflectionNoteModal(note, { onSaved, showToast }) {
    const backdrop = createBackdrop();
    const isEdit = Boolean(note && note.id);
    const initialTags = isEdit
        ? parseNoteTags(note.tagsJson).join(', ')
        : Array.isArray(note?.tags)
          ? note.tags.join(', ')
          : '';
    let status = note?.status || 'repository';

    backdrop.innerHTML = `
        <div class="book-modal cf-modal" role="dialog" aria-modal="true" aria-labelledby="cf-note-modal-title">
            <div class="book-modal__header">
                <h3 id="cf-note-modal-title">${isEdit ? 'Редактирование вывода' : 'Новый вывод в копилку'}</h3>
                <button type="button" id="cf-modal-close" class="icon-btn" title="Закрыть">✕</button>
            </div>
            <form id="cf-note-form" class="book-modal__form">
                <label class="book-modal__field">
                    <span>Заголовок вывода</span>
                    <input type="text" id="cf-note-title" class="book-modal__input" required value="${escapeAttr(note?.title || '')}" placeholder="Например: Сила проверки временем" />
                </label>
                <label class="book-modal__field">
                    <span>Теги (через запятую)</span>
                    <input type="text" id="cf-note-tags" class="book-modal__input" value="${escapeAttr(initialTags)}" placeholder="уважение, авторитет, успех" />
                </label>
                <label class="book-modal__field">
                    <span>Текст вывода</span>
                    <textarea id="cf-note-body" class="book-modal__input cf-textarea" rows="5" placeholder="Сформулируйте итоговую мысль или тезис по подборке…">${escapeHtml(note?.body || '')}</textarea>
                </label>
                <div class="book-modal__field">
                    <span>Раздел</span>
                    <div class="cf-modal-pills">
                        <button type="button" class="opds-facet-pill ${status === 'repository' ? 'opds-facet-pill--active' : ''}" data-note-status="repository">📌 Копилка выводов</button>
                        <button type="button" class="opds-facet-pill ${status === 'archive' ? 'opds-facet-pill--active' : ''}" data-note-status="archive">📦 Архив</button>
                    </div>
                </div>
                <div class="book-modal__footer book-modal__footer--form">
                    <button type="button" id="cf-modal-cancel" class="btn btn--small">Отмена</button>
                    <button type="submit" id="cf-modal-save" class="btn btn--primary btn--small">Сохранить</button>
                </div>
            </form>
        </div>
    `;

    backdrop.querySelector('#cf-modal-close')?.addEventListener('click', closeCardfileModals);
    backdrop.querySelector('#cf-modal-cancel')?.addEventListener('click', closeCardfileModals);
    backdrop.querySelectorAll('[data-note-status]').forEach((btn) => {
        btn.addEventListener('click', () => {
            status = btn.dataset.noteStatus;
            backdrop.querySelectorAll('[data-note-status]').forEach((b) => b.classList.toggle('opds-facet-pill--active', b === btn));
        });
    });

    backdrop.querySelector('#cf-note-title')?.focus();
    backdrop.querySelector('#cf-note-form')?.addEventListener('submit', async (e) => {
        e.preventDefault();
        const title = backdrop.querySelector('#cf-note-title').value.trim();
        const rawTags = backdrop.querySelector('#cf-note-tags').value;
        const body = backdrop.querySelector('#cf-note-body').value.trim();
        if (!title) return;
        const tags = rawTags
            .split(',')
            .map((t) => cleanTagDisplay(t))
            .filter(Boolean);

        const saveBtn = backdrop.querySelector('#cf-modal-save');
        saveBtn.disabled = true;
        try {
            await api.saveReflectionNote({
                id: isEdit ? note.id : 0,
                title,
                body,
                status,
                tags,
            });
            closeCardfileModals();
            await onSaved?.(isEdit ? 'Вывод обновлён' : 'Вывод сохранён');
        } catch (err) {
            saveBtn.disabled = false;
            showToast?.(`Ошибка сохранения вывода: ${err}`, true);
        }
    });
}

function openMetaTagModal(metaTag, { onSaved, showToast }) {
    const backdrop = createBackdrop();
    const isEdit = Boolean(metaTag && metaTag.id);
    const allTags = state.cardfile.tags || [];
    const selectedIds = new Set(metaTag?.memberTagIds || []);

    backdrop.innerHTML = `
        <div class="book-modal cf-modal" role="dialog" aria-modal="true" aria-labelledby="cf-mt-title">
            <div class="book-modal__header">
                <h3 id="cf-mt-title">${isEdit ? 'Настройка метатега-зонтика' : 'Новый метатег-зонтик'}</h3>
                <button type="button" id="cf-modal-close" class="icon-btn" title="Закрыть">✕</button>
            </div>
            <form id="cf-mt-form" class="book-modal__form">
                <label class="book-modal__field">
                    <span>Название метатега</span>
                    <input type="text" id="cf-mt-name" class="book-modal__input" required value="${escapeAttr(metaTag?.name || '')}" placeholder="Например: Доверие и авторитет" />
                </label>
                <div class="book-modal__field">
                    <span>Включённые частные теги (исходные теги на цитатах сохраняются)</span>
                    <div class="cf-mt-members-list">
                        ${
                            allTags.length > 0
                                ? allTags
                                      .map(
                                          (t) => `
                                <label class="cf-mt-member-check">
                                    <input type="checkbox" value="${t.id}" ${selectedIds.has(t.id) ? 'checked' : ''} />
                                    <span>#${escapeHtml(t.name)} <small>(${t.quoteCount || 0})</small></span>
                                </label>`
                                      )
                                      .join('')
                                : `<span class="cf-muted-hint">В библиотеке пока нет тегов</span>`
                        }
                    </div>
                </div>
                <div class="book-modal__footer book-modal__footer--form">
                    <div>
                        ${isEdit ? `<button type="button" id="cf-mt-delete" class="btn btn--small btn--danger-outline">Удалить метатег</button>` : ''}
                    </div>
                    <div class="book-modal__footer-right">
                        <button type="button" id="cf-modal-cancel" class="btn btn--small">Отмена</button>
                        <button type="submit" id="cf-modal-save" class="btn btn--primary btn--small">Сохранить</button>
                    </div>
                </div>
            </form>
        </div>
    `;

    backdrop.querySelector('#cf-modal-close')?.addEventListener('click', closeCardfileModals);
    backdrop.querySelector('#cf-modal-cancel')?.addEventListener('click', closeCardfileModals);
    backdrop.querySelector('#cf-mt-name')?.focus();

    backdrop.querySelector('#cf-mt-delete')?.addEventListener('click', async () => {
        try {
            await api.deleteMetaTag(metaTag.id);
            if (Number(state.cardfile.selectedMetaTagId) === Number(metaTag.id)) {
                state.cardfile.selectedMetaTagId = 0;
            }
            closeCardfileModals();
            await onSaved?.('Метатег удалён');
        } catch (err) {
            showToast?.(`Ошибка удаления метатега: ${err}`, true);
        }
    });

    backdrop.querySelector('#cf-mt-form')?.addEventListener('submit', async (e) => {
        e.preventDefault();
        const name = backdrop.querySelector('#cf-mt-name').value.trim();
        if (!name) return;
        const memberTagIds = Array.from(backdrop.querySelectorAll('.cf-mt-member-check input:checked')).map((cb) => Number(cb.value));
        const saveBtn = backdrop.querySelector('#cf-modal-save');
        saveBtn.disabled = true;
        try {
            const saved = await api.saveMetaTag({
                id: isEdit ? metaTag.id : 0,
                name,
                source: 'manual',
                memberTagIds,
            });
            if (saved?.id) {
                state.cardfile.selectedMetaTagId = saved.id;
                state.cardfile.tab = 'tags';
            }
            closeCardfileModals();
            await onSaved?.('Метатег сохранён');
        } catch (err) {
            saveBtn.disabled = false;
            showToast?.(`Ошибка сохранения метатега: ${err}`, true);
        }
    });
}

function openMarkdownExportModal(initialOpts = {}, { showToast }) {
    const backdrop = createBackdrop();
    const tags = getTagsIndex(state.cardfile);
    const metaTags = state.cardfile.metaTags || [];

    let scope = initialOpts.scope || (metaTags.length > 0 && initialOpts.metaTagId > 0 ? 'metatag' : tags.length > 0 ? 'tag' : 'all');
    if (scope === 'tag' && tags.length === 0) scope = 'all';
    if (scope === 'metatag' && metaTags.length === 0) scope = tags.length > 0 ? 'tag' : 'all';

    let selectedTag = initialOpts.tag || (tags[0]?.normalizedName || '');
    let selectedMetaTagId = initialOpts.metaTagId || (metaTags[0]?.id || 0);
    let includeContext = true;
    let previewResult = null;
    let previewReqSeq = 0;

    const currentReq = () => ({
        scope,
        tag: scope === 'tag' ? selectedTag : '',
        metaTagId: scope === 'metatag' ? Number(selectedMetaTagId) : 0,
        status: '',
        role: '',
        bookId: 0,
        includeContext,
    });

    const refreshPreview = async () => {
        const seq = ++previewReqSeq;
        const preEl = backdrop.querySelector('#cf-export-preview');
        const infoEl = backdrop.querySelector('#cf-export-info');
        if (preEl) preEl.value = 'Формируем Markdown…';
        try {
            const res = await api.previewQuotesMarkdown(currentReq());
            if (seq !== previewReqSeq || !document.body.contains(backdrop)) return;
            previewResult = res;
            if (preEl) preEl.value = res?.markdown || '';
            if (infoEl) infoEl.textContent = `${res?.filename || 'export.md'} · цитат: ${res?.quoteCount || 0}`;
        } catch (err) {
            if (seq !== previewReqSeq) return;
            if (preEl) preEl.value = `Ошибка формирования предпросмотра: ${err}`;
        }
    };

    const render = () => {
        backdrop.innerHTML = `
            <div class="book-modal cf-modal cf-modal--wide" role="dialog" aria-modal="true" aria-labelledby="cf-export-title">
                <div class="book-modal__header">
                    <h3 id="cf-export-title">Экспорт подборки в Markdown</h3>
                    <button type="button" id="cf-modal-close" class="icon-btn" title="Закрыть">✕</button>
                </div>
                <div class="book-modal__form">
                    <div class="cf-export-controls">
                        <div class="cf-modal-pills">
                            <button type="button" class="opds-facet-pill ${scope === 'tag' ? 'opds-facet-pill--active' : ''}" data-exp-scope="tag" ${tags.length === 0 ? 'disabled' : ''}>По тегу</button>
                            <button type="button" class="opds-facet-pill ${scope === 'metatag' ? 'opds-facet-pill--active' : ''}" data-exp-scope="metatag" ${metaTags.length === 0 ? 'disabled' : ''}>По метатегу</button>
                            <button type="button" class="opds-facet-pill ${scope === 'all' ? 'opds-facet-pill--active' : ''}" data-exp-scope="all">Вся картотека</button>
                        </div>
                        ${
                            scope === 'tag' && tags.length > 0
                                ? `
                            <label class="book-modal__field">
                                <span>Выберите тег</span>
                                <select id="cf-export-tag-sel" class="book-modal__input">
                                    ${tags.map((t) => `<option value="${escapeAttr(t.normalizedName)}" ${selectedTag === t.normalizedName ? 'selected' : ''}>#${escapeHtml(t.name)} (${t.total})</option>`).join('')}
                                </select>
                            </label>`
                                : ''
                        }
                        ${
                            scope === 'metatag' && metaTags.length > 0
                                ? `
                            <label class="book-modal__field">
                                <span>Выберите метатег</span>
                                <select id="cf-export-metatag-sel" class="book-modal__input">
                                    ${metaTags.map((m) => `<option value="${m.id}" ${Number(selectedMetaTagId) === Number(m.id) ? 'selected' : ''}>🌐 ${escapeHtml(m.name)}</option>`).join('')}
                                </select>
                            </label>`
                                : ''
                        }
                        <label class="cf-mt-member-check">
                            <input type="checkbox" id="cf-export-ctx-cb" ${includeContext ? 'checked' : ''} />
                            <span>Включать скрытый контекст (предложение до / после)</span>
                        </label>
                    </div>
                    <div class="cf-export-meta" id="cf-export-info">Подготовка предпросмотра…</div>
                    <textarea id="cf-export-preview" class="book-modal__input cf-export-textarea" readonly rows="12"></textarea>
                    <div class="book-modal__footer book-modal__footer--form">
                        <button type="button" id="cf-export-copy" class="btn btn--small">📋 Копировать</button>
                        <div class="book-modal__footer-right">
                            <button type="button" id="cf-modal-cancel" class="btn btn--small">Закрыть</button>
                            <button type="button" id="cf-export-save" class="btn btn--primary btn--small">💾 Сохранить в .md</button>
                        </div>
                    </div>
                </div>
            </div>
        `;

        backdrop.querySelector('#cf-modal-close')?.addEventListener('click', closeCardfileModals);
        backdrop.querySelector('#cf-modal-cancel')?.addEventListener('click', closeCardfileModals);

        backdrop.querySelectorAll('[data-exp-scope]').forEach((btn) => {
            btn.addEventListener('click', () => {
                scope = btn.dataset.expScope;
                if (scope === 'tag' && !selectedTag && tags[0]) selectedTag = tags[0].normalizedName;
                if (scope === 'metatag' && !selectedMetaTagId && metaTags[0]) selectedMetaTagId = metaTags[0].id;
                render();
            });
        });

        backdrop.querySelector('#cf-export-tag-sel')?.addEventListener('change', (e) => {
            selectedTag = e.target.value;
            refreshPreview();
        });

        backdrop.querySelector('#cf-export-metatag-sel')?.addEventListener('change', (e) => {
            selectedMetaTagId = Number(e.target.value);
            refreshPreview();
        });

        backdrop.querySelector('#cf-export-ctx-cb')?.addEventListener('change', (e) => {
            includeContext = e.target.checked;
            refreshPreview();
        });

        backdrop.querySelector('#cf-export-copy')?.addEventListener('click', async () => {
            const txt = previewResult?.markdown || backdrop.querySelector('#cf-export-preview')?.value || '';
            if (!txt) return;
            try {
                await navigator.clipboard.writeText(txt);
                showToast?.('Markdown скопирован в буфер обмена');
            } catch (err) {
                showToast?.(`Не удалось скопировать: ${err}`, true);
            }
        });

        backdrop.querySelector('#cf-export-save')?.addEventListener('click', async () => {
            const btn = backdrop.querySelector('#cf-export-save');
            btn.disabled = true;
            try {
                const savedPath = await api.exportQuotesMarkdownDialog(currentReq());
                if (savedPath) {
                    showToast?.(`Подборка сохранена: ${savedPath}`);
                    closeCardfileModals();
                } else {
                    btn.disabled = false;
                }
            } catch (err) {
                btn.disabled = false;
                showToast?.(`Ошибка экспорта: ${err}`, true);
            }
        });

        refreshPreview();
    };

    render();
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
