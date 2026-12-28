import { api } from '../api.js';
import { state } from '../state.js';

let requestSeq = 0;
let activeContextCleanup = null;
let activeModalCleanup = null;

export function extractFlibustaFields(book) {
    if (!book) return { author: '', series: '', title: '' };
    const rawAuthor = String(book.author || '').split(',')[0].trim();
    const author = rawAuthor && rawAuthor !== 'Неизвестный автор' ? rawAuthor : '';
    const series = String(book.seriesTitle || '').trim();
    const title = String(book.title || '').trim();
    return { author, series, title };
}

export function closeAuthorTodayContextMenu() {
    if (activeContextCleanup) {
        activeContextCleanup();
        activeContextCleanup = null;
    }
    const existing = document.getElementById('at-context-menu');
    if (existing) existing.remove();
}

function renderRivets() {
    return `
        <span class="leather-rivet leather-rivet--tl" aria-hidden="true"></span>
        <span class="leather-rivet leather-rivet--tr" aria-hidden="true"></span>
        <span class="leather-rivet leather-rivet--bl" aria-hidden="true"></span>
        <span class="leather-rivet leather-rivet--br" aria-hidden="true"></span>
    `;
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

function formatCompactCount(val) {
    const n = Number(val) || 0;
    if (n >= 1000000) return `${(n / 1000000).toFixed(1).replace(/\.0$/, '')}M`;
    if (n >= 1000) return `${(n / 1000).toFixed(1).replace(/\.0$/, '')}K`;
    return String(n);
}

function formatPriceBadge(book) {
    if (book.price !== null && book.price !== undefined && Number(book.price) > 0) {
        const price = Math.round(Number(book.price));
        if (book.discount && Number(book.discount) > 0) {
            return `<span class="at-badge at-badge--paid">${price} ₽ · -${Math.round(Number(book.discount))}%</span>`;
        }
        return `<span class="at-badge at-badge--paid">${price} ₽</span>`;
    }
    return `<span class="at-badge at-badge--free">Бесплатно</span>`;
}

function renderCoverThumb(book, extraClass = '') {
    if (book.coverUrl) {
        return `
            <img
                class="at-book-card__img ${extraClass}"
                src="${escapeAttr(book.coverUrl)}"
                alt="${escapeAttr(book.title)}"
                onerror="this.style.display='none';this.nextElementSibling.style.display='flex';"
            />
            <div class="at-cover-fallback ${extraClass}" style="display:none;">AT</div>
        `;
    }
    return `<div class="at-cover-fallback ${extraClass}">AT</div>`;
}

export function renderAuthorTodayPanel(panelEl) {
    if (!panelEl) return;

    const at = state.authorToday;
    panelEl.classList.toggle('leather-sidebar--collapsed', !at.open);

    if (!at.open) {
        panelEl.innerHTML = `
            ${renderRivets()}
            <button
                type="button"
                id="at-expand-btn"
                class="at-collapsed-trigger"
                title="Развернуть панель Author.Today"
                aria-label="Развернуть панель Author.Today"
            >
                <span class="at-collapsed-trigger__arrow">«</span>
                <span class="at-collapsed-trigger__label">Author.Today</span>
            </button>
        `;
        return;
    }

    const activeCat = at.category === 'bestsellers' ? 'bestsellers' : 'popular';
    const pageOffset = (Math.max(1, at.page) - 1) * (at.items.length || 25);

    let bodyHtml = '';
    if (at.loading && at.items.length === 0) {
        bodyHtml = `
            <div class="at-state">
                <div class="at-spinner" aria-hidden="true"></div>
                <div class="at-state__text">Загружаем подборку Author.Today…</div>
            </div>
        `;
    } else if (at.error && at.items.length === 0) {
        bodyHtml = `
            <div class="at-state at-state--error">
                <div class="at-state__text">${escapeHtml(at.error)}</div>
                <button type="button" id="at-retry-btn" class="corner-gold-btn">Повторить</button>
            </div>
        `;
    } else if (at.items.length === 0) {
        bodyHtml = `
            <div class="at-state">
                <div class="at-state__text">Список произведений пуст.</div>
                <button type="button" id="at-retry-btn" class="corner-gold-btn">Обновить</button>
            </div>
        `;
    } else {
        bodyHtml = `
            <div class="at-list ${at.loading ? 'at-list--loading' : ''}">
                ${at.items
                    .map((book, idx) => {
                        const rank = pageOffset + idx + 1;
                        const subLine = book.seriesTitle
                            ? `${book.author} · ${book.seriesTitle}`
                            : book.author;
                        return `
                            <button type="button" class="at-book-card" data-at-book-id="${book.id}" title="${escapeAttr(book.title)}">
                                <span class="at-book-card__rank">#${rank}</span>
                                <div class="at-book-card__cover">
                                    ${renderCoverThumb(book)}
                                </div>
                                <div class="at-book-card__info">
                                    <div class="at-book-card__title">${escapeHtml(book.title)}</div>
                                    <div class="at-book-card__author">${escapeHtml(subLine)}</div>
                                    <div class="at-book-card__meta">
                                        <span class="at-stat" title="Лайки">♥ ${formatCompactCount(book.likeCount)}</span>
                                        <span class="at-stat" title="Просмотры">👁 ${formatCompactCount(book.viewCount)}</span>
                                        ${formatPriceBadge(book)}
                                    </div>
                                </div>
                            </button>
                        `;
                    })
                    .join('')}
            </div>
        `;
    }

    const disablePrev = at.loading || at.page <= 1;
    const disableNext = at.loading || at.isLastPage || at.items.length === 0;

    panelEl.innerHTML = `
        ${renderRivets()}
        <div class="leather-sidebar__head">
            <span class="leather-sidebar__title">
                <svg class="leather-sidebar__title-icon" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                    <path d="M8 1.4 9.9 5.3l4.3.6-3.1 3 .7 4.3L8 11.2l-3.8 2 .7-4.3-3.1-3 4.3-.6L8 1.4Z"/>
                </svg>
                Author.Today
            </span>
            <div class="leather-sidebar__head-actions">
                <button type="button" id="at-refresh-btn" class="leather-sidebar__menu-btn at-head-btn" title="Обновить список" ${at.loading ? 'disabled' : ''}>↻</button>
                <button type="button" id="at-collapse-btn" class="leather-sidebar__menu-btn at-head-btn" title="Свернуть панель">»</button>
            </div>
        </div>

        <div class="at-tabs" role="tablist" aria-label="Подборки Author.Today">
            <button
                type="button"
                role="tab"
                class="at-tab ${activeCat === 'popular' ? 'at-tab--active' : ''}"
                data-at-category="popular"
                aria-selected="${activeCat === 'popular'}"
            >Популярное</button>
            <button
                type="button"
                role="tab"
                class="at-tab ${activeCat === 'bestsellers' ? 'at-tab--active' : ''}"
                data-at-category="bestsellers"
                aria-selected="${activeCat === 'bestsellers'}"
            >Бестселлеры</button>
        </div>

        <div class="at-scroll">${bodyHtml}</div>

        <div class="at-pager">
            <button type="button" id="at-prev-btn" class="at-pager__btn" ${disablePrev ? 'disabled' : ''}>‹ Назад</button>
            <span class="at-pager__page">Стр. ${at.page}</span>
            <button type="button" id="at-next-btn" class="at-pager__btn" ${disableNext ? 'disabled' : ''}>Далее ›</button>
        </div>
    `;
}

export async function loadAuthorTodayCatalog(panelEl, { category, page, forceRefresh = false, showToast } = {}) {
    const at = state.authorToday;
    const nextCat = category ? (category === 'bestsellers' ? 'bestsellers' : 'popular') : at.category;
    const nextPage = page ? Math.max(1, Number(page)) : Math.max(1, at.page);

    at.category = nextCat;
    at.page = nextPage;
    at.loading = true;
    at.error = '';

    try {
        localStorage.setItem('myrreader_at_category', nextCat);
    } catch (_) {
        // ignore
    }

    renderAuthorTodayPanel(panelEl);

    const seq = ++requestSeq;
    try {
        const res = await api.getAuthorTodayCatalog(nextCat, nextPage, forceRefresh);
        if (seq !== requestSeq) return;

        at.items = Array.isArray(res?.items) ? res.items : [];
        at.isLastPage = Boolean(res?.isLastPage);
        at.totalCount = Number(res?.totalCount) || 0;
        at.loadedKey = `${nextCat}:${nextPage}`;
        at.error = '';
    } catch (err) {
        if (seq !== requestSeq) return;
        const msg = err?.message || String(err || 'Не удалось загрузить каталог');
        at.error = msg;
        if (at.items.length > 0 && showToast) {
            showToast(`Author.Today: ${msg}`, true);
        }
    } finally {
        if (seq === requestSeq) {
            at.loading = false;
            renderAuthorTodayPanel(panelEl);
        }
    }
}

export function ensureAuthorTodayLoaded(panelEl, { showToast } = {}) {
    const at = state.authorToday;
    if (!at.open) return;
    const desiredKey = `${at.category}:${at.page}`;
    if (!at.loading && at.loadedKey !== desiredKey) {
        loadAuthorTodayCatalog(panelEl, { category: at.category, page: at.page, showToast });
    }
}

export function wireAuthorTodayPanel(panelEl, { showToast, onSearchFlibusta } = {}) {
    if (!panelEl) return;

    panelEl.addEventListener('contextmenu', (e) => {
        const card = e.target.closest('[data-at-book-id]');
        if (!card) return;
        const id = Number(card.dataset.atBookId);
        const book = state.authorToday.items.find((b) => Number(b.id) === id);
        if (!book) return;
        e.preventDefault();
        openAuthorTodayContextMenu(e.clientX, e.clientY, book, { onSearchFlibusta });
    });

    const scrollEl = panelEl.querySelector('.at-scroll');
    panelEl.addEventListener(
        'scroll',
        () => {
            closeAuthorTodayContextMenu();
        },
        true
    );
    if (scrollEl) {
        scrollEl.addEventListener('scroll', closeAuthorTodayContextMenu);
    }

    panelEl.addEventListener('click', (e) => {
        const expandBtn = e.target.closest('#at-expand-btn');
        if (expandBtn) {
            state.authorToday.open = true;
            try {
                localStorage.setItem('myrreader_at_sidebar_open', 'true');
            } catch (_) {
                // ignore
            }
            renderAuthorTodayPanel(panelEl);
            ensureAuthorTodayLoaded(panelEl, { showToast });
            return;
        }

        const collapseBtn = e.target.closest('#at-collapse-btn');
        if (collapseBtn) {
            state.authorToday.open = false;
            try {
                localStorage.setItem('myrreader_at_sidebar_open', 'false');
            } catch (_) {
                // ignore
            }
            renderAuthorTodayPanel(panelEl);
            return;
        }

        const refreshBtn = e.target.closest('#at-refresh-btn');
        if (refreshBtn) {
            loadAuthorTodayCatalog(panelEl, {
                category: state.authorToday.category,
                page: state.authorToday.page,
                forceRefresh: true,
                showToast,
            });
            return;
        }

        const retryBtn = e.target.closest('#at-retry-btn');
        if (retryBtn) {
            loadAuthorTodayCatalog(panelEl, {
                category: state.authorToday.category,
                page: state.authorToday.page,
                forceRefresh: true,
                showToast,
            });
            return;
        }

        const tabBtn = e.target.closest('[data-at-category]');
        if (tabBtn) {
            const cat = tabBtn.dataset.atCategory === 'bestsellers' ? 'bestsellers' : 'popular';
            if (cat === state.authorToday.category && state.authorToday.items.length > 0) return;
            loadAuthorTodayCatalog(panelEl, { category: cat, page: 1, showToast });
            return;
        }

        const prevBtn = e.target.closest('#at-prev-btn');
        if (prevBtn && state.authorToday.page > 1) {
            loadAuthorTodayCatalog(panelEl, {
                category: state.authorToday.category,
                page: state.authorToday.page - 1,
                showToast,
            });
            return;
        }

        const nextBtn = e.target.closest('#at-next-btn');
        if (nextBtn && !state.authorToday.isLastPage) {
            loadAuthorTodayCatalog(panelEl, {
                category: state.authorToday.category,
                page: state.authorToday.page + 1,
                showToast,
            });
            return;
        }

        const card = e.target.closest('[data-at-book-id]');
        if (card) {
            closeAuthorTodayContextMenu();
            const id = Number(card.dataset.atBookId);
            const book = state.authorToday.items.find((b) => Number(b.id) === id);
            if (book) {
                openAuthorTodayModal(book, { onSearchFlibusta });
            }
        }
    });
}

function openAuthorTodayContextMenu(clientX, clientY, book, { onSearchFlibusta } = {}) {
    closeAuthorTodayContextMenu();

    const { author, series, title } = extractFlibustaFields(book);
    const routeHint = [author, series || title].filter(Boolean).join(' → ');

    const menu = document.createElement('div');
    menu.id = 'at-context-menu';
    menu.className = 'at-context-menu';
    menu.setAttribute('role', 'menu');

    menu.innerHTML = `
        <button
            type="button"
            class="at-context-menu__item at-context-menu__item--primary"
            data-at-ctx="flibusta"
            role="menuitem"
        >
            <span class="at-context-menu__title">🔎 Найти на Флибусте</span>
            ${routeHint ? `<span class="at-context-menu__query">${escapeHtml(routeHint)}</span>` : ''}
        </button>
        <div class="at-context-menu__sep" role="separator"></div>
        <button type="button" class="at-context-menu__item" data-at-ctx="details" role="menuitem">
            <span class="at-context-menu__title">📜 Подробнее о книге</span>
        </button>
        <button type="button" class="at-context-menu__item" data-at-ctx="web" role="menuitem">
            <span class="at-context-menu__title">🌐 Открыть на Author.Today ↗</span>
        </button>
    `;

    menu.style.left = `${clientX}px`;
    menu.style.top = `${clientY}px`;
    document.body.appendChild(menu);

    const rect = menu.getBoundingClientRect();
    const maxX = Math.max(8, window.innerWidth - rect.width - 8);
    const maxY = Math.max(8, window.innerHeight - rect.height - 8);
    menu.style.left = `${Math.min(Math.max(8, clientX), maxX)}px`;
    menu.style.top = `${Math.min(Math.max(8, clientY), maxY)}px`;

    const onDocDown = (ev) => {
        if (!menu.contains(ev.target)) {
            closeAuthorTodayContextMenu();
        }
    };
    const onResize = () => closeAuthorTodayContextMenu();
    document.addEventListener('mousedown', onDocDown, true);
    window.addEventListener('resize', onResize);
    activeContextCleanup = () => {
        document.removeEventListener('mousedown', onDocDown, true);
        window.removeEventListener('resize', onResize);
    };

    menu.addEventListener('click', (ev) => {
        const btn = ev.target.closest('[data-at-ctx]');
        if (!btn) return;
        const action = btn.dataset.atCtx;
        closeAuthorTodayContextMenu();
        if (action === 'flibusta') {
            if (onSearchFlibusta) {
                onSearchFlibusta({ book, author, series, title });
            }
        } else if (action === 'details') {
            openAuthorTodayModal(book, { onSearchFlibusta });
        } else if (action === 'web' && book.workUrl) {
            api.openExternalURL(book.workUrl);
        }
    });
}

export function openAuthorTodayModal(book, { onSearchFlibusta } = {}) {
    closeAuthorTodayModal();

    const backdrop = document.createElement('div');
    backdrop.className = 'book-modal-backdrop';
    backdrop.id = 'at-book-modal';

    const sizeK = book.textLength > 0 ? `${Math.round(book.textLength / 1000)} тыс. зн.` : '—';
    const tagsHtml =
        Array.isArray(book.tags) && book.tags.length > 0
            ? `<div class="at-modal__tags">${book.tags
                  .slice(0, 8)
                  .map((t) => `<span class="at-modal__tag">${escapeHtml(t)}</span>`)
                  .join('')}</div>`
            : '';

    backdrop.innerHTML = `
        <div class="book-modal at-modal" role="dialog" aria-modal="true" aria-label="${escapeAttr(book.title)}">
            <div class="book-modal__header">
                <h3>${escapeHtml(book.title)}</h3>
                <button type="button" class="reader-btn reader-btn--icon" id="at-modal-close" aria-label="Закрыть">✕</button>
            </div>
            <div class="at-modal__scroll">
                <div class="book-modal__body at-modal__hero">
                    <div class="book-modal__cover">
                        ${
                            book.coverUrl
                                ? `<img src="${escapeAttr(book.coverUrl)}" alt="${escapeAttr(book.title)}" />`
                                : `<div class="at-cover-fallback at-cover-fallback--lg">AT</div>`
                        }
                    </div>
                    <div class="book-modal__meta at-modal__info">
                        <div class="at-modal__row"><span>Автор:</span><strong>${escapeHtml(book.author)}</strong></div>
                        ${
                            book.seriesTitle
                                ? `<div class="at-modal__row"><span>Серия:</span><strong>${escapeHtml(book.seriesTitle)}</strong></div>`
                                : ''
                        }
                        <div class="at-modal__row"><span>Рейтинг:</span><strong>♥ ${formatCompactCount(book.likeCount)} · 👁 ${formatCompactCount(book.viewCount)} · 💬 ${formatCompactCount(book.commentCount)}</strong></div>
                        <div class="at-modal__row"><span>Объём:</span><strong>${sizeK}</strong></div>
                        <div class="at-modal__row"><span>Доступ:</span>${formatPriceBadge(book)}</div>
                    </div>
                </div>
                <div class="at-modal__details">
                    ${tagsHtml}
                    ${
                        book.annotation
                            ? `<div class="at-modal__annotation">${escapeHtml(book.annotation).replace(/\n/g, '<br/>')}</div>`
                            : '<div class="at-modal__annotation at-modal__annotation--empty">Аннотация отсутствует.</div>'
                    }
                </div>
            </div>
            <div class="book-modal__footer at-modal__footer">
                <button type="button" class="reader-btn" id="at-modal-dismiss">Закрыть</button>
                <div class="at-modal__footer-actions">
                    ${
                        onSearchFlibusta
                            ? `<button type="button" class="reader-btn" id="at-modal-flibusta">Найти на Флибусте</button>`
                            : ''
                    }
                    <button type="button" class="reader-btn reader-btn--primary" id="at-modal-open-web">Открыть на Author.Today ↗</button>
                </div>
            </div>
        </div>
    `;

    document.body.appendChild(backdrop);

    const onKeyDown = (e) => {
        if (e.key === 'Escape') {
            closeAuthorTodayModal();
        }
    };
    document.addEventListener('keydown', onKeyDown);
    activeModalCleanup = () => {
        document.removeEventListener('keydown', onKeyDown);
    };

    backdrop.querySelector('#at-modal-close')?.addEventListener('click', closeAuthorTodayModal);
    backdrop.querySelector('#at-modal-dismiss')?.addEventListener('click', closeAuthorTodayModal);
    backdrop.querySelector('#at-modal-flibusta')?.addEventListener('click', () => {
        const { author, series, title } = extractFlibustaFields(book);
        closeAuthorTodayModal();
        if (onSearchFlibusta) {
            onSearchFlibusta({ book, author, series, title });
        }
    });
    backdrop.querySelector('#at-modal-open-web')?.addEventListener('click', () => {
        if (book.workUrl) {
            api.openExternalURL(book.workUrl);
        }
    });
    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) closeAuthorTodayModal();
    });
}

export function closeAuthorTodayModal() {
    if (activeModalCleanup) {
        activeModalCleanup();
        activeModalCleanup = null;
    }
    const existing = document.getElementById('at-book-modal');
    if (existing) existing.remove();
}
