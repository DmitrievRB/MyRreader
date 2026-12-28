import { escapeHtml, escapeAttr } from './libraryUtils.js';

export function renderOPDSSourceList(catalogs, activeSourceType, activeCatalogId) {
    return (catalogs || [])
        .map((cat) => {
            const isActive = activeSourceType === 'opds' && Number(activeCatalogId) === Number(cat.id);
            const sub = cat.username ? 'с авторизацией' : '';
            return `
                <div class="source-item-row ${isActive ? 'source-item-row--active' : ''}">
                    <button
                        type="button"
                        class="source-item ${isActive ? 'source-item--active' : ''}"
                        data-opds-catalog-id="${cat.id}"
                        title="${escapeAttr(cat.url)}"
                    >
                        ${renderSourceIcon(cat)}
                        <span class="source-item__text">
                            <span class="source-item__title">${escapeHtml(cat.name)}</span>
                            ${sub ? `<span class="source-item__sub">${escapeHtml(sub)}</span>` : ''}
                        </span>
                    </button>
                    <button
                        type="button"
                        class="source-item__edit-btn"
                        data-opds-edit-id="${cat.id}"
                        title="Настроить URL / зеркало / доступ"
                        aria-label="Настроить ${escapeAttr(cat.name)}"
                    >⚙</button>
                </div>
            `;
        })
        .join('');
}

function renderSourceIcon(cat) {
    if (cat.builtinKey === 'librusec') {
        return `
            <svg class="source-item__icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true">
                <circle cx="8" cy="3.5" r="1.7"/><circle cx="3.8" cy="12" r="1.7"/><circle cx="12.2" cy="12" r="1.7"/>
                <path d="M8 5.2v2.6M8 7.8 3.8 10.3M8 7.8l4.2 2.5"/>
            </svg>
        `;
    }
    if (cat.builtinKey === 'flibusta') {
        return `
            <svg class="source-item__icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true">
                <rect x="2.5" y="2.5" width="11" height="11" rx="1.5"/>
                <path d="M5.2 5.8h5.6M5.2 8.4h5.6M5.2 11h3.5" stroke-linecap="round"/>
            </svg>
        `;
    }
    return `
        <svg class="source-item__icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true">
            <circle cx="8" cy="8" r="5.6"/>
            <path d="M2.6 8h10.8M8 2.4c1.6 1.5 2.4 3.4 2.4 5.6s-.8 4.1-2.4 5.6M8 2.4C6.4 3.9 5.6 5.8 5.6 8s.8 4.1 2.4 5.6" stroke-linecap="round"/>
        </svg>
    `;
}

export function closeOPDSModals() {
    document.getElementById('opds-book-modal')?.remove();
    document.getElementById('opds-catalog-modal')?.remove();
}
