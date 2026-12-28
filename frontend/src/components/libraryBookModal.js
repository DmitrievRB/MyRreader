import { api } from '../api.js';
import { state } from '../state.js';
import { getBookDisplayTitle } from '../libraryCatalog.js';
import { closeOPDSModals } from './opdsSourceList.js';
import { closeAuthorTodayModal } from './authorTodayPanel.js';
import {
    getBookLayerFor,
    isEpubBook,
    describeBookLayerStatus,
    renderBookCoverHtml,
    renderBookEnrichmentHtml,
    escapeHtml,
    escapeAttr,
} from './libraryUtils.js';
import {
    getShareTargetProfiles,
    getProfileDisplayColor,
    formatShareBookOutcome,
    mapProfileError,
} from './profileLogic.js';

let activeBookModalUnsub = null;

export function openBookModal(book, { onOpenBook, onRefresh, showToast }) {
    closeBookModal();

    const backdrop = document.createElement('div');
    backdrop.id = 'book-details-modal';
    backdrop.className = 'book-modal-backdrop';

    const author = (book.author || '').trim() || 'Неизвестный автор';
    const series = (book.series || '').trim();
    const seriesText = series
        ? `Серия: ${series}${Number(book.seriesIndex) > 0 ? ` · #${book.seriesIndex}` : ''}`
        : 'Вне серии';
    const canUpload = Boolean((state.syncProfile?.connected || state.gdriveStatus?.connected) && !book.driveFileId);

    const uniqueAuthors = Array.from(
        new Set(state.books.map((b) => (b.author || '').trim()).filter(Boolean))
    ).sort((a, b) => a.localeCompare(b, 'ru'));
    const uniqueSeries = Array.from(
        new Set(state.books.map((b) => (b.series || '').trim()).filter(Boolean))
    ).sort((a, b) => a.localeCompare(b, 'ru'));

    let currentLayer = getBookLayerFor(book);
    let langGenerating = currentLayer?.status === 'generating';
    let langProgressText = '';
    let modalMode = 'view';
    let sharePickerOpen = false;
    let shareBusy = false;

    const updateLangProgressUI = () => {
        if (!backdrop.isConnected || modalMode !== 'view' || !langGenerating) return;
        const label = langProgressText || 'Генерация…';
        const statusEl = backdrop.querySelector('.book-modal__lang-status');
        if (statusEl) statusEl.textContent = `◌ ${label}`;
        const btnEl = backdrop.querySelector('#book-modal-lang-btn');
        if (btnEl) btnEl.textContent = label;
    };

    if (typeof api.onEvent === 'function') {
        activeBookModalUnsub = api.onEvent('langlayer:progress', (payload) => {
            if (!payload || Number(payload.bookId) !== Number(book.id)) return;
            const done = Number(payload.doneBatches || 0);
            const total = Number(payload.totalBatches || 0);
            const pct = Number(payload.percent || 0);
            if (total > 0) {
                langProgressText = `Генерация… ${done}/${total} (${pct}%)`;
                updateLangProgressUI();
            }
        });
    }

    const renderViewMode = () => {
        modalMode = 'view';
        const hasProgress =
            (Number(book.progressPercent) || 0) > 0 ||
            (Number(book.chapterIdx) || 0) > 0 ||
            (Number(book.charOffset) || 0) > 0;
        const layerMeta = describeBookLayerStatus(
            langGenerating ? { ...(currentLayer || {}), status: 'generating' } : currentLayer
        );
        const epubNote = isEpubBook(book)
            ? `<div class="book-modal__lang-note">Для .epub слой работает только на ПК (на Android формат EPUB пока не поддерживается).</div>`
            : '';
        const errNote =
            !langGenerating && (currentLayer?.status === 'queued' || currentLayer?.status === 'error') && currentLayer?.errorMessage
                ? `<div class="book-modal__lang-note">${escapeHtml(currentLayer.errorMessage)}</div>`
                : '';
        const langActionLabel = langGenerating
            ? langProgressText || 'Генерация…'
            : currentLayer?.status === 'ready'
              ? 'Пересобрать слой'
              : currentLayer?.status === 'queued' || currentLayer?.status === 'error'
                ? 'Повторить генерацию'
                : 'Подключить Английский в контексте';
        const activeProfileId = state.activeProfile?.id || 'default';
        const shareTargets = getShareTargetProfiles(state.profiles, activeProfileId);
        const shareBoxHtml =
            shareTargets.length > 0 && sharePickerOpen
                ? `
                    <div class="book-modal__share-box" id="book-modal-share-box">
                        <div class="book-modal__lang-row">
                            <span class="book-modal__lang-title">Поделиться в профиль</span>
                            <button type="button" id="book-modal-share-cancel" class="icon-btn book-modal__share-close" title="Скрыть" ${shareBusy ? 'disabled' : ''}>✕</button>
                        </div>
                        <div class="book-modal__share-targets">
                            ${shareTargets
                                .map(
                                    (prof) => `
                                        <button
                                            type="button"
                                            class="btn btn--small book-modal__share-target"
                                            data-share-target-id="${escapeAttr(prof.id)}"
                                            ${shareBusy ? 'disabled' : ''}
                                        >
                                            <span class="profile-dot" style="background: ${escapeAttr(getProfileDisplayColor(prof))};"></span>
                                            <span>${escapeHtml(prof.name)}</span>
                                        </button>
                                    `
                                )
                                .join('')}
                        </div>
                    </div>
                `
                : '';
        backdrop.innerHTML = `
            <div class="book-modal" role="dialog" aria-modal="true" aria-labelledby="book-modal-title">
                <div class="book-modal__header">
                    <h3 id="book-modal-title">О книге</h3>
                    <button type="button" id="book-modal-close" class="icon-btn" title="Закрыть">✕</button>
                </div>
                <div class="book-modal__body">
                    <div class="book-modal__cover">
                        ${renderBookCoverHtml(book, '')}
                    </div>
                    <div class="book-modal__meta">
                        <h4 class="book-modal__title">${escapeHtml(getBookDisplayTitle(book))}</h4>
                        <div class="book-modal__author">${escapeHtml(author)}</div>
                        <div class="book-modal__series">${escapeHtml(book.catalogSequence ? `Серия: ${book.catalogSequence}` : seriesText)}</div>
                        ${renderBookEnrichmentHtml(book)}
                        <div class="book-modal__lang-box">
                            <div class="book-modal__lang-row">
                                <span class="book-modal__lang-title">Английский в контексте</span>
                                <span class="book-modal__lang-status ${layerMeta.cls ? `book-modal__lang-status--${layerMeta.cls}` : ''}">${escapeHtml(layerMeta.text)}</span>
                            </div>
                            ${epubNote}
                            ${errNote}
                            <div class="book-modal__lang-actions">
                                <button type="button" id="book-modal-lang-btn" class="btn btn--small" ${langGenerating ? 'disabled' : ''}>${escapeHtml(langActionLabel)}</button>
                            </div>
                        </div>
                        ${shareBoxHtml}
                    </div>
                </div>
                <div class="book-modal__footer">
                    <button type="button" id="book-modal-delete" class="btn btn--small btn--danger-outline">Удалить</button>
                    <div class="book-modal__footer-right">
                        ${hasProgress ? `<button type="button" id="book-modal-reset-progress" class="btn btn--small">↺ Сбросить прогресс</button>` : ''}
                        <button type="button" id="book-modal-edit-btn" class="btn btn--small">✎ Редактировать</button>
                        ${shareTargets.length > 0 ? `<button type="button" id="book-modal-share-btn" class="btn btn--small" ${shareBusy ? 'disabled' : ''}>↗ В профиль</button>` : ''}
                        ${canUpload ? `<button type="button" id="book-modal-upload" class="btn btn--small">↑ В Google Drive</button>` : ''}
                        <button type="button" id="book-modal-read" class="btn btn--primary">Читать</button>
                    </div>
                </div>
            </div>
        `;

        backdrop.querySelector('#book-modal-close').addEventListener('click', closeBookModal);
        backdrop.querySelectorAll('[data-catalog-filter]').forEach((chip) => {
            chip.addEventListener('click', () => {
                const val = chip.dataset.catalogFilter || '';
                if (!val) return;
                state.searchQuery = val;
                const searchEl = document.getElementById('library-search');
                if (searchEl) {
                    searchEl.value = val;
                    searchEl.dispatchEvent(new Event('input', { bubbles: true }));
                }
                closeBookModal();
            });
        });
        backdrop.querySelector('#book-modal-read').addEventListener('click', () => {
            closeBookModal();
            onOpenBook(book.id);
        });
        backdrop.querySelector('#book-modal-edit-btn').addEventListener('click', () => {
            modalMode = 'edit';
            renderEditMode();
        });
        backdrop.querySelector('#book-modal-share-btn')?.addEventListener('click', () => {
            if (shareBusy) return;
            sharePickerOpen = !sharePickerOpen;
            renderViewMode();
        });
        backdrop.querySelector('#book-modal-share-cancel')?.addEventListener('click', () => {
            if (shareBusy) return;
            sharePickerOpen = false;
            renderViewMode();
        });
        backdrop.querySelectorAll('[data-share-target-id]').forEach((btn) => {
            btn.addEventListener('click', async () => {
                const targetId = btn.dataset.shareTargetId;
                if (!targetId || shareBusy) return;
                const targetProf = shareTargets.find((p) => p.id === targetId);
                shareBusy = true;
                renderViewMode();
                try {
                    const res = await api.shareBookToProfile(book.id, targetId);
                    const outcome = formatShareBookOutcome(res, targetProf?.name || targetId);
                    showToast(outcome.text, false);
                    sharePickerOpen = false;
                } catch (err) {
                    showToast(`Не удалось передать книгу: ${mapProfileError(err)}`, true);
                } finally {
                    shareBusy = false;
                    if (backdrop.isConnected && modalMode === 'view') {
                        renderViewMode();
                    }
                }
            });
        });
        backdrop.querySelector('#book-modal-lang-btn')?.addEventListener('click', async () => {
            if (langGenerating) return;
            langGenerating = true;
            langProgressText = 'Генерация…';
            state.bookLayers = {
                ...(state.bookLayers || {}),
                [book.id]: { ...(currentLayer || {}), bookId: book.id, status: 'generating' },
            };
            renderViewMode();
            try {
                const res = await api.generateBookLayer(book.id);
                langGenerating = false;
                langProgressText = '';
                if (res?.layer) {
                    currentLayer = res.layer;
                    state.bookLayers = {
                        ...(state.bookLayers || {}),
                        [book.id]: res.layer,
                        ...(res.layer.fileHash ? { [`hash:${String(res.layer.fileHash).toLowerCase()}`]: res.layer } : {}),
                    };
                }
                const msg = res?.message || (res?.status === 'queued'
                    ? 'LM Studio недоступен — задача поставлена в очередь'
                    : res?.status === 'ready'
                      ? `Слой готов (${res.entriesCount || 0} вкраплений)`
                      : 'Статус слоя обновлён');
                showToast(msg, res?.status === 'error');
                if (backdrop.isConnected && modalMode === 'view') renderViewMode();
                await onRefresh();
            } catch (err) {
                langGenerating = false;
                langProgressText = '';
                if (currentLayer) {
                    state.bookLayers = { ...(state.bookLayers || {}), [book.id]: currentLayer };
                } else {
                    const nextMap = { ...(state.bookLayers || {}) };
                    delete nextMap[book.id];
                    state.bookLayers = nextMap;
                }
                showToast(`Ошибка генерации слоя: ${err}`, true);
                if (backdrop.isConnected && modalMode === 'view') renderViewMode();
            }
        });
        backdrop.querySelector('#book-modal-reset-progress')?.addEventListener('click', async () => {
            try {
                await api.resetBookProgress(book.id);
                closeBookModal();
                await onRefresh();
                showToast('Прогресс чтения сброшен');
            } catch (err) {
                showToast(`Ошибка сброса: ${err}`, true);
            }
        });

        backdrop.querySelector('#book-modal-upload')?.addEventListener('click', async (e) => {
            const btn = e.currentTarget;
            btn.disabled = true;
            btn.textContent = 'Выгрузка…';
            try {
                await api.uploadBookToCloud(book.id);
                closeBookModal();
                await onRefresh();
                showToast('Книга выгружена в Google Drive');
            } catch (err) {
                btn.disabled = false;
                btn.textContent = '↑ В Google Drive';
                showToast(`Ошибка выгрузки: ${err}`, true);
            }
        });

        backdrop.querySelector('#book-modal-delete').addEventListener('click', async () => {
            if (!confirm(`Удалить «${book.title}» из библиотеки?`)) return;
            try {
                await api.deleteBook(book.id);
                closeBookModal();
                await onRefresh();
                showToast('Книга удалена');
            } catch (err) {
                showToast(`Ошибка удаления: ${err}`, true);
            }
        });
    };

    const renderEditMode = () => {
        backdrop.innerHTML = `
            <div class="book-modal" role="dialog" aria-modal="true" aria-labelledby="book-modal-title">
                <div class="book-modal__header">
                    <h3 id="book-modal-title">Редактирование метаданных</h3>
                    <button type="button" id="book-modal-close" class="icon-btn" title="Закрыть">✕</button>
                </div>
                <form id="book-edit-form" class="book-modal__form">
                    <label class="book-modal__field">
                        <span>Название</span>
                        <input id="edit-book-title" class="book-modal__input" type="text" required value="${escapeAttr(book.title)}" />
                    </label>
                    <label class="book-modal__field">
                        <span>Автор (через запятую для соавторов)</span>
                        <input id="edit-book-author" class="book-modal__input" type="text" list="book-authors-datalist" value="${escapeAttr(book.author || '')}" placeholder="Например: Александр Вольт, Сергей Карелин" />
                        <datalist id="book-authors-datalist">
                            ${uniqueAuthors.map((a) => `<option value="${escapeAttr(a)}"></option>`).join('')}
                        </datalist>
                    </label>
                    <div class="book-modal__row">
                        <label class="book-modal__field book-modal__field--grow">
                            <span>Серия</span>
                            <input id="edit-book-series" class="book-modal__input" type="text" list="book-series-datalist" value="${escapeAttr(book.series || '')}" placeholder="Оставьте пустым, если вне серии" />
                            <datalist id="book-series-datalist">
                                ${uniqueSeries.map((s) => `<option value="${escapeAttr(s)}"></option>`).join('')}
                            </datalist>
                        </label>
                        <label class="book-modal__field book-modal__field--num">
                            <span>Номер</span>
                            <input id="edit-book-series-index" class="book-modal__input" type="number" min="0" step="1" value="${Number(book.seriesIndex || 0)}" />
                        </label>
                    </div>
                    <div class="book-modal__hint">Правки сохраняются в каталоге; файл книги и синхронизация не меняются.</div>
                    <div class="book-modal__footer book-modal__footer--form">
                        <button type="button" id="book-edit-cancel" class="btn btn--small">Назад</button>
                        <button type="submit" id="book-edit-save" class="btn btn--primary btn--small">Сохранить</button>
                    </div>
                </form>
            </div>
        `;

        backdrop.querySelector('#book-modal-close').addEventListener('click', closeBookModal);
        backdrop.querySelector('#book-edit-cancel').addEventListener('click', renderViewMode);
        backdrop.querySelector('#edit-book-title')?.focus();

        backdrop.querySelector('#book-edit-form').addEventListener('submit', async (e) => {
            e.preventDefault();
            const titleVal = backdrop.querySelector('#edit-book-title').value.trim();
            const authorVal = backdrop.querySelector('#edit-book-author').value.trim();
            const seriesVal = backdrop.querySelector('#edit-book-series').value.trim();
            const rawIdx = parseInt(backdrop.querySelector('#edit-book-series-index').value, 10);
            const idxVal = seriesVal && Number.isFinite(rawIdx) && rawIdx > 0 ? rawIdx : 0;

            if (!titleVal) {
                showToast('Название книги не может быть пустым', true);
                return;
            }

            const saveBtn = backdrop.querySelector('#book-edit-save');
            saveBtn.disabled = true;
            saveBtn.textContent = 'Сохранение…';

            try {
                await api.updateBookMetadata(book.id, titleVal, authorVal, seriesVal, idxVal);
                closeBookModal();
                await onRefresh();
                showToast('Данные книги обновлены');
            } catch (err) {
                saveBtn.disabled = false;
                saveBtn.textContent = 'Сохранить';
                showToast(`Ошибка сохранения: ${err}`, true);
            }
        });
    };

    document.body.appendChild(backdrop);

    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) {
            closeBookModal();
            closeOPDSModals();
            closeAuthorTodayModal();
        }
    });

    renderViewMode();

    api.getBookLayerStatus(book.id)
        .then((layer) => {
            if (!backdrop.isConnected || langGenerating) return;
            if (layer) {
                currentLayer = layer;
                state.bookLayers = {
                    ...(state.bookLayers || {}),
                    [book.id]: layer,
                    ...(layer.fileHash ? { [`hash:${String(layer.fileHash).toLowerCase()}`]: layer } : {}),
                };
                if (modalMode === 'view') renderViewMode();
            }
        })
        .catch(() => {});

    if (!Array.isArray(state.profiles) || state.profiles.length === 0) {
        Promise.all([
            api.getProfiles().catch(() => null),
            api.getActiveProfile().catch(() => null),
        ]).then(([list, active]) => {
            if (Array.isArray(list)) state.profiles = list;
            if (active) state.activeProfile = active;
            if (backdrop.isConnected && modalMode === 'view') renderViewMode();
        });
    }
}

export function closeBookModal() {
    if (typeof activeBookModalUnsub === 'function') {
        activeBookModalUnsub();
        activeBookModalUnsub = null;
    }
    const existing = document.getElementById('book-details-modal');
    if (existing) {
        existing.remove();
    }
}
