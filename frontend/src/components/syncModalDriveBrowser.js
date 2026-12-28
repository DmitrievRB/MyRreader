import { api } from '../api.js';
import {
    modalState,
    applyStatusUpdate,
    applyProfileUpdate,
    toast,
} from './syncModalState.js';
import {
    matchLabel,
    formatBytes,
    escapeHtml,
    escapeAttr,
} from './syncModalFormat.js';

export function renderFoldersSection(st) {
    return `
        <div class="sync-card__top">
            <div class="sync-meta">Укажите папку с книгами на Google Диске.</div>
            <div class="sync-actions">
                <button type="button" id="sync-discover-btn" class="btn btn--small" ${!st.connected || modalState.discoverLoading ? 'disabled' : ''}>
                    ${modalState.discoverLoading ? 'Поиск...' : 'Автопоиск папок'}
                </button>
            </div>
        </div>
        <div class="sync-folder-grid">
            <div class="sync-folder-box">
                <div class="sync-folder-box__label">Папка с книгами</div>
                <div class="sync-folder-box__path ${st.booksFolderId ? '' : 'sync-folder-box__path--empty'}">
                    ${escapeHtml(st.booksFolderPath || st.booksFolderName || 'Не выбрана')}
                </div>
                <div class="sync-actions">
                    <button type="button" class="btn btn--small sync-browse-trigger" data-target="books" ${!st.connected ? 'disabled' : ''}>
                        Выбрать папку...
                    </button>
                    ${
                        st.booksFolderId
                            ? `<button type="button" class="btn btn--small sync-clear-folder" data-target="books">Сбросить</button>`
                            : ''
                    }
                </div>
            </div>
        </div>
        ${renderDiscoveryResults(st)}
        ${renderDriveBrowser()}
        ${renderBookMatchingBlock(st)}
    `;
}

function renderDiscoveryResults(st) {
    if (!st.connected || !modalState.discovery) return '';
    const books = modalState.discovery.booksCandidates || [];
    if (books.length === 0) {
        return `<div class="sync-meta">Автопоиск не нашёл готовых папок <code>Books</code> — выберите папку вручную.</div>`;
    }
    return `
        <div class="sync-candidates">
            ${books
                .slice(0, 4)
                .map(
                    (c) => `
                <div class="sync-candidate-item">
                    <div class="sync-candidate-item__info">
                        <span class="sync-candidate-item__path">📚 ${escapeHtml(c.path || c.name)}</span>
                        <span class="sync-candidate-item__reason">${escapeHtml(c.reason)}</span>
                    </div>
                    <button type="button" class="btn btn--small sync-pick-candidate"
                        data-role="books" data-id="${escapeAttr(c.id)}" data-name="${escapeAttr(c.name)}" data-path="${escapeAttr(c.path || c.name)}">
                        Назначить Книги
                    </button>
                </div>`
                )
                .join('')}
        </div>
    `;
}

function renderDriveBrowser() {
    if (!modalState.browseTarget) return '';
    const listing = modalState.listing;
    const crumbs = listing?.breadcrumbs || [{ id: 'root', name: 'Мой Диск' }];
    const currentPath = crumbs.map((c) => c.name).join(' / ');
    const currentId = listing?.current?.id || 'root';
    const currentName = listing?.current?.name === 'My Drive' ? 'Мой Диск' : listing?.current?.name || 'Мой Диск';
    const parentId = crumbs.length > 1 ? crumbs[crumbs.length - 2].id : '';

    return `
        <div class="drive-browser">
            <div class="drive-browser__head">
                <span class="drive-browser__title">Выбор папки с книгами</span>
                <div class="sync-actions">
                    ${
                        parentId
                            ? `<button type="button" class="btn btn--small" id="drive-up-btn" data-id="${escapeAttr(parentId)}">↑ Вверх</button>`
                            : ''
                    }
                    <button type="button" class="btn btn--small" id="drive-new-folder-toggle">+ Папка</button>
                    <button type="button" class="btn btn--primary btn--small" id="drive-select-current-btn"
                        data-id="${escapeAttr(currentId)}" data-name="${escapeAttr(currentName)}" data-path="${escapeAttr(currentPath)}"
                        ${modalState.browseLoading ? 'disabled' : ''}>
                        ✓ Выбрать эту папку
                    </button>
                    <button type="button" class="btn btn--small" id="drive-browser-close">Закрыть</button>
                </div>
            </div>
            ${
                modalState.creatingFolder
                    ? `<div class="drive-browser__crumbs" style="gap: 8px;">
                           <input id="drive-new-folder-input" class="sync-input" style="max-width: 260px; padding: 5px 8px;"
                               placeholder="Имя новой папки..." value="${escapeAttr(modalState.newFolderName)}" />
                           <button type="button" class="btn btn--primary btn--small" id="drive-new-folder-create">Создать</button>
                           <button type="button" class="btn btn--small" id="drive-new-folder-cancel">Отмена</button>
                       </div>`
                    : ''
            }
            <div class="drive-browser__crumbs">
                ${crumbs
                    .map((c, idx) => {
                        const isLast = idx === crumbs.length - 1;
                        return `${idx > 0 ? '<span>/</span>' : ''}<button type="button" class="drive-crumb ${isLast ? 'drive-crumb--current' : ''}" data-id="${escapeAttr(c.id)}" ${isLast ? 'disabled' : ''}>${escapeHtml(c.name)}</button>`;
                    })
                    .join('')}
            </div>
            <div class="drive-browser__list">
                ${renderBrowserRows(listing, currentPath)}
            </div>
        </div>
    `;
}

function renderBrowserRows(listing, currentPath) {
    if (modalState.browseLoading) {
        return `<div class="drive-empty">Загрузка каталога Google Диска...</div>`;
    }
    if (!listing) {
        return `<div class="drive-empty">Не удалось загрузить содержимое папки.</div>`;
    }
    const folders = listing.folders || [];
    const files = listing.files || [];
    if (folders.length === 0 && files.length === 0) {
        return `<div class="drive-empty">Папка пуста.</div>`;
    }
    const folderRows = folders
        .map((f) => {
            const fullPath = currentPath ? `${currentPath} / ${f.name}` : f.name;
            return `
                <div class="drive-row drive-row--folder" data-folder-id="${escapeAttr(f.id)}">
                    <div class="drive-row__main">
                        <span>📁</span>
                        <span class="drive-row__name">${escapeHtml(f.name)}</span>
                    </div>
                    <button type="button" class="btn btn--small drive-pick-subfolder"
                        data-id="${escapeAttr(f.id)}" data-name="${escapeAttr(f.name)}" data-path="${escapeAttr(fullPath)}">
                        Выбрать
                    </button>
                </div>
            `;
        })
        .join('');
    const fileRows = files
        .slice(0, 40)
        .map(
            (f) => `
            <div class="drive-row">
                <div class="drive-row__main">
                    <span>${f.name.toLowerCase().endsWith('.po') ? '📍' : '📄'}</span>
                    <span class="drive-row__name">${escapeHtml(f.name)}</span>
                </div>
                <span class="drive-row__meta">${formatBytes(f.size)}</span>
            </div>
        `
        )
        .join('');
    return folderRows + fileRows;
}

function renderBookMatchingBlock(st) {
    if (!st.connected || !st.booksFolderId) return '';
    const matches = modalState.matches;
    const needsLinkCount = (matches || []).filter(
        (m) => m.needsLink && (m.matchedBy === 'md5' || m.matchedBy === 'filename')
    ).length;

    return `
        <div style="border-top: 1px solid var(--ui-border); padding-top: 10px; display: flex; flex-direction: column; gap: 10px;">
            <div class="sync-card__top">
                <div class="sync-meta">Сопоставление книг в папке <strong>${escapeHtml(st.booksFolderName || 'Книги')}</strong>:</div>
                <div class="sync-actions">
                    <button type="button" id="sync-preview-matches-btn" class="btn btn--small" ${modalState.matchesLoading ? 'disabled' : ''}>
                        ${modalState.matchesLoading ? 'Проверка...' : 'Сопоставить с библиотекой'}
                    </button>
                    ${
                        needsLinkCount > 0
                            ? `<button type="button" id="sync-link-matches-btn" class="btn btn--primary btn--small">
                                   Связать совпадения (${needsLinkCount})
                               </button>`
                            : ''
                    }
                </div>
            </div>
            ${matches ? renderMatchRows(matches) : ''}
        </div>
    `;
}

function renderMatchRows(matches) {
    if (!matches || matches.length === 0) {
        return `<div class="sync-meta">В библиотеке и выбранной папке пока нет книг для сопоставления.</div>`;
    }
    return `
        <div class="match-list">
            ${matches
                .map((m) => {
                    const title = m.localTitle || m.remoteFile?.name || 'Книга';
                    const sub = m.remoteFile
                        ? `${m.localFilename ? `${m.localFilename} ↔ ` : ''}${m.remoteFile.name}`
                        : m.localFilename || '';
                    return `
                        <div class="match-row">
                            <div class="match-row__names">
                                <span class="match-row__title">${escapeHtml(title)}</span>
                                <span class="match-row__sub">${escapeHtml(sub)}</span>
                            </div>
                            <span class="match-tag match-tag--${escapeAttr(m.matchedBy)}">${escapeHtml(matchLabel(m.matchedBy))}</span>
                        </div>
                    `;
                })
                .join('')}
        </div>
    `;
}

async function loadDriveFolder(folderId, renderSyncModal) {
    modalState.browseLoading = true;
    renderSyncModal();
    try {
        modalState.listing = await api.browseGDriveFolder(folderId);
    } catch (err) {
        toast(`Ошибка загрузки папки: ${err}`, true);
    } finally {
        modalState.browseLoading = false;
        if (modalState.open) renderSyncModal();
    }
}

async function savePickedFolder(role, id, name, path, renderSyncModal) {
    try {
        const updated = await api.setGDriveFolders(id || '', name || '', path || '');
        applyStatusUpdate(updated);
        const prof = await api.getSyncProfile().catch(() => null);
        if (prof) applyProfileUpdate(prof);
        if (role === 'books') modalState.matches = null;
        toast(id ? `Выбрана папка: ${path || name}` : 'Выбор папки сброшен');
        renderSyncModal();
    } catch (err) {
        toast(`Ошибка сохранения папки: ${err}`, true);
    }
}

export function bindDriveBrowserEvents(root, { renderSyncModal }) {
    root.querySelector('#sync-discover-btn')?.addEventListener('click', async () => {
        modalState.discoverLoading = true;
        renderSyncModal();
        try {
            modalState.discovery = await api.discoverGDriveFolders();
            const st = await api.getGDriveStatus();
            applyStatusUpdate(st);
        } catch (err) {
            toast(`Ошибка поиска папок: ${err}`, true);
        } finally {
            modalState.discoverLoading = false;
            if (modalState.open) renderSyncModal();
        }
    });
    root.querySelectorAll('.sync-pick-candidate').forEach((btn) => {
        btn.addEventListener('click', () =>
            savePickedFolder(btn.dataset.role, btn.dataset.id, btn.dataset.name, btn.dataset.path, renderSyncModal)
        );
    });
    root.querySelectorAll('.sync-browse-trigger').forEach((btn) => {
        btn.addEventListener('click', async () => {
            modalState.browseTarget = btn.dataset.target;
            modalState.creatingFolder = false;
            await loadDriveFolder('root', renderSyncModal);
        });
    });
    root.querySelectorAll('.sync-clear-folder').forEach((btn) => {
        btn.addEventListener('click', () => savePickedFolder(btn.dataset.target, '', '', '', renderSyncModal));
    });
    root.querySelector('#drive-browser-close')?.addEventListener('click', () => {
        modalState.browseTarget = '';
        modalState.listing = null;
        renderSyncModal();
    });
    root.querySelector('#drive-up-btn')?.addEventListener('click', (e) =>
        loadDriveFolder(e.currentTarget.dataset.id, renderSyncModal)
    );
    root.querySelectorAll('.drive-crumb').forEach((btn) => {
        if (!btn.disabled) btn.addEventListener('click', () => loadDriveFolder(btn.dataset.id, renderSyncModal));
    });
    root.querySelector('#drive-select-current-btn')?.addEventListener('click', (e) => {
        const el = e.currentTarget;
        savePickedFolder(modalState.browseTarget, el.dataset.id, el.dataset.name, el.dataset.path, renderSyncModal);
        modalState.browseTarget = '';
        modalState.listing = null;
        renderSyncModal();
    });
    root.querySelectorAll('.drive-row--folder').forEach((row) => {
        row.addEventListener('click', (e) => {
            if (e.target.closest('.drive-pick-subfolder')) return;
            loadDriveFolder(row.dataset.folderId, renderSyncModal);
        });
    });
    root.querySelectorAll('.drive-pick-subfolder').forEach((btn) => {
        btn.addEventListener('click', (e) => {
            e.stopPropagation();
            savePickedFolder(modalState.browseTarget, btn.dataset.id, btn.dataset.name, btn.dataset.path, renderSyncModal);
            modalState.browseTarget = '';
            modalState.listing = null;
            renderSyncModal();
        });
    });
    root.querySelector('#drive-new-folder-toggle')?.addEventListener('click', () => {
        modalState.creatingFolder = !modalState.creatingFolder;
        modalState.newFolderName = '';
        renderSyncModal();
        root.querySelector('#drive-new-folder-input')?.focus();
    });
    root.querySelector('#drive-new-folder-cancel')?.addEventListener('click', () => {
        modalState.creatingFolder = false;
        renderSyncModal();
    });
    root.querySelector('#drive-new-folder-input')?.addEventListener('input', (e) => {
        modalState.newFolderName = e.target.value;
    });
    root.querySelector('#drive-new-folder-create')?.addEventListener('click', async () => {
        const name = (modalState.newFolderName || '').trim();
        if (!name) return;
        const parentId = modalState.listing?.current?.id || 'root';
        try {
            await api.createGDriveFolder(parentId, name);
            modalState.creatingFolder = false;
            modalState.newFolderName = '';
            await loadDriveFolder(parentId, renderSyncModal);
            toast(`Папка «${name}» создана`);
        } catch (err) {
            toast(`Не удалось создать папку: ${err}`, true);
        }
    });
    root.querySelector('#sync-preview-matches-btn')?.addEventListener('click', async () => {
        modalState.matchesLoading = true;
        renderSyncModal();
        try {
            modalState.matches = await api.previewGDriveFolderMatches('');
        } catch (err) {
            toast(`Ошибка сопоставления: ${err}`, true);
        } finally {
            modalState.matchesLoading = false;
            if (modalState.open) renderSyncModal();
        }
    });
    root.querySelector('#sync-link-matches-btn')?.addEventListener('click', async () => {
        modalState.matchesLoading = true;
        renderSyncModal();
        try {
            modalState.matches = await api.linkGDriveFolderMatches('');
            toast('Совпавшие книги привязаны');
        } catch (err) {
            toast(`Ошибка привязки книг: ${err}`, true);
        } finally {
            modalState.matchesLoading = false;
            if (modalState.open) renderSyncModal();
        }
    });
}
