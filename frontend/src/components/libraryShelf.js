import { api } from '../api.js';
import { state } from '../state.js';
import { getBookDisplayTitle } from '../libraryCatalog.js';
import {
    renderPlaqueVignetteSVG,
    getBookLayerFor,
    describeBookLayerStatus,
    renderBookCoverHtml,
    formatBookCaption,
    chunkArray,
    stripBookExt,
    escapeHtml,
    escapeAttr,
} from './libraryUtils.js';

/* ==========================================================================
   Right Area: Walnut Bookshelf & Scrolled Parchment Plaques
   ========================================================================== */
export function renderCozyShelfGroup(sec, booksPerRow) {
    const rows = chunkArray(sec.books, booksPerRow);
    const subLabel = sec.isStandalone ? 'Вне серии' : `Серия: ${sec.series}`;

    return `
        <section class="shelf-group" id="${escapeAttr(sec.sectionId)}" data-tree-key="${escapeAttr(sec.treeKey)}">
            <div class="shelf-plaque-wrap">
                ${renderPlaqueVignetteSVG('left')}
                <div class="shelf-plaque">
                    <div class="shelf-plaque__author">${escapeHtml(sec.author)}</div>
                    <div class="shelf-plaque__series">${escapeHtml(subLabel)}</div>
                </div>
                ${renderPlaqueVignetteSVG('right')}
            </div>
            ${rows
                .map(
                    (rowBooks) => `
                <div class="shelf-row">
                    <div class="shelf-row__books">
                        ${rowBooks.map((b) => renderCozyBookCard(b)).join('')}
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

function renderCozyBookCard(b) {
    const coverHtml = renderBookCoverHtml(b, 'cozy-book-card__cover-img');
    const captionHtml = formatBookCaption(b, state.libraryCaptionFormat);
    const pct = Math.max(0, Math.min(100, Number(b.progressPercent || 0)));
    const isFinished = pct >= 98;
    const isInProgress = !isFinished && pct >= 0.5;
    const layer = getBookLayerFor(b);
    const layerInfo = layer ? describeBookLayerStatus(layer) : null;
    const langBadgeHtml = layerInfo && layerInfo.cls
        ? `<div class="cozy-book-card__lang-badge cozy-book-card__lang-badge--${layerInfo.cls}" title="${escapeAttr(layerInfo.cardTitle)}">EN</div>`
        : '';

    let progressOverlayHtml = '';
    if (isFinished) {
        progressOverlayHtml = `
            <div class="cozy-book-card__badge cozy-book-card__badge--done" title="Книга прочитана">✓ Прочитано</div>
            <div class="cozy-book-card__progress cozy-book-card__progress--done" aria-hidden="true">
                <div class="cozy-book-card__progress-fill" style="width: 100%"></div>
            </div>
        `;
    } else if (isInProgress) {
        progressOverlayHtml = `
            <div class="cozy-book-card__badge" title="Прочитано ${Math.round(pct)}%">${Math.round(pct)}%</div>
            <div class="cozy-book-card__progress" aria-hidden="true">
                <div class="cozy-book-card__progress-fill" style="width: ${pct.toFixed(1)}%"></div>
            </div>
        `;
    }

    return `
        <article class="cozy-book-card" data-book-id="${b.id}" title="${escapeAttr(getBookDisplayTitle(b))}">
            <div class="cozy-book-card__cover">
                ${coverHtml}
                ${langBadgeHtml}
                ${progressOverlayHtml}
                <button type="button" class="book-card__more" data-book-id="${b.id}" title="О книге и действия">⋯</button>
            </div>
            <div class="cozy-book-card__label">
                ${captionHtml}
            </div>
        </article>
    `;
}

export function renderCozyRemoteGroup(remoteBooks, booksPerRow) {
    const rows = chunkArray(remoteBooks, booksPerRow);
    return `
        <section class="shelf-group" id="catalog-sec-remote" data-tree-key="remote-cloud">
            <div class="shelf-plaque-wrap">
                ${renderPlaqueVignetteSVG('left')}
                <div class="shelf-plaque">
                    <div class="shelf-plaque__author">Google Drive</div>
                    <div class="shelf-plaque__series">В облаке (нажмите для загрузки)</div>
                </div>
                ${renderPlaqueVignetteSVG('right')}
            </div>
            ${rows
                .map(
                    (rowBooks) => `
                <div class="shelf-row">
                    <div class="shelf-row__books">
                        ${rowBooks.map((rb) => renderCozyRemoteCard(rb)).join('')}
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

function renderCozyRemoteCard(rb) {
    const cleanTitle = stripBookExt(rb.name);
    return `
        <article class="cozy-book-card cozy-book-card--remote" data-drive-id="${escapeAttr(rb.driveFileId)}" title="Нажмите, чтобы скачать и открыть «${escapeAttr(cleanTitle)}»">
            <div class="cozy-book-card__cover">
                <div class="book-cover-placeholder book-cover-placeholder--remote">
                    <span class="book-cover-placeholder__title">${escapeHtml(cleanTitle)}</span>
                </div>
            </div>
            <div class="cozy-book-card__label">
                <span class="book-caption__title">${escapeHtml(cleanTitle)}</span>
            </div>
        </article>
    `;
}

export function wireBookcaseEvents(
    bookcaseEl,
    { getBookById, onOpenBook, onOpenBookModal, onRefresh, onResetToLibrary, onResetTags, showToast }
) {
    // Delegated clicks & contextmenu inside bookcase (wired ONCE, never duplicated)
    bookcaseEl.addEventListener('click', async (e) => {
        if (state.activeSourceType === 'opds' || state.activeSourceType === 'cardfile') return;
        const backLibBtn = e.target.closest('#empty-back-library-btn');
        if (backLibBtn) {
            onResetToLibrary();
            return;
        }
        const resetEmptyTagsBtn = e.target.closest('#empty-reset-tags-btn');
        if (resetEmptyTagsBtn) {
            onResetTags();
            return;
        }
        const moreBtn = e.target.closest('.book-card__more');
        if (moreBtn) {
            e.stopPropagation();
            const book = getBookById(Number(moreBtn.dataset.bookId));
            if (book) {
                onOpenBookModal(book);
            }
            return;
        }

        const remoteCard = e.target.closest('[data-drive-id]');
        if (remoteCard) {
            if (remoteCard.dataset.loading === '1') return;
            const driveId = remoteCard.dataset.driveId;
            remoteCard.dataset.loading = '1';
            remoteCard.classList.add('cozy-book-card--downloading');
            try {
                const imported = await api.downloadCloudBook(driveId);
                await onRefresh();
                if (imported?.id) {
                    onOpenBook(imported.id);
                }
            } catch (err) {
                remoteCard.dataset.loading = '0';
                remoteCard.classList.remove('cozy-book-card--downloading');
                showToast(`Ошибка скачивания: ${err}`, true);
            }
            return;
        }

        const localCard = e.target.closest('[data-book-id]');
        if (localCard) {
            const id = Number(localCard.dataset.bookId);
            if (id) {
                onOpenBook(id);
            }
        }
    });

    bookcaseEl.addEventListener('contextmenu', (e) => {
        if (state.activeSourceType === 'opds' || state.activeSourceType === 'cardfile') return;
        const localCard = e.target.closest('[data-book-id]');
        if (!localCard || localCard.dataset.driveId) return;
        const book = getBookById(Number(localCard.dataset.bookId));
        if (!book) return;
        e.preventDefault();
        onOpenBookModal(book);
    });
}
