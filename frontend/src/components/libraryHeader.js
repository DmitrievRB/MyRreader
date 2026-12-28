import { api } from '../api.js';
import { state } from '../state.js';
import { renderArchivistMiniIcon } from './archivistSync.js';
import appEmblemUrl from '../assets/images/app-emblem.png';
import { escapeHtml, escapeAttr } from './libraryUtils.js';
import {
    updateArchivistBannerInPlace,
    updateSyncBtnIndicator,
    describeSyncStatus,
    renderGoogleDriveLogoSVG,
} from './librarySyncBanner.js';
import {
    getActiveProfileDisplay,
    getProfileDisplayColor,
    mapProfileError,
} from './profileLogic.js';

export function renderProfilePopoverHtml(profiles = state.profiles, activeProfile = state.activeProfile) {
    const active = getActiveProfileDisplay(profiles, activeProfile);
    const list = Array.isArray(profiles) && profiles.length > 0 ? profiles : [active];
    const itemsHtml = list
        .map((prof) => {
            const isActive = prof.id === active.id;
            const color = getProfileDisplayColor(prof);
            return `
                <button
                    type="button"
                    class="profile-popover__item ${isActive ? 'profile-popover__item--active' : ''}"
                    data-switch-profile-id="${escapeAttr(prof.id)}"
                    role="menuitemradio"
                    aria-checked="${isActive ? 'true' : 'false'}"
                >
                    <span class="profile-dot" style="background: ${escapeAttr(color)};"></span>
                    <span class="profile-popover__item-name">${escapeHtml(prof.name)}</span>
                    ${isActive ? '<span class="profile-popover__item-tag">Активен</span>' : ''}
                </button>
            `;
        })
        .join('');

    return `
        <div class="profile-popover__title">Профиль библиотеки</div>
        <div class="profile-popover__list">
            ${itemsHtml}
        </div>
        <div class="profile-popover__sep"></div>
        <button type="button" id="open-profiles-modal-btn" class="profile-popover__manage-btn">
            Управление профилями…
        </button>
    `;
}

export function updateProfileBadgeInPlace() {
    const btn = document.getElementById('profile-switcher-btn');
    const active = getActiveProfileDisplay(state.profiles, state.activeProfile);
    if (btn) {
        btn.title = `Профиль: ${active.name}`;
        const dot = btn.querySelector('.profile-dot');
        if (dot) dot.style.background = active.color;
        const nameEl = btn.querySelector('.profile-switcher__name');
        if (nameEl) nameEl.textContent = active.name;
    }
    const popover = document.getElementById('profile-popover');
    if (popover) {
        popover.innerHTML = renderProfilePopoverHtml(state.profiles, active);
    }
}

export function renderLibraryLayoutHtml({ canonicalIndex, seriesStats }) {
    const isSyncing = Boolean(
        state.syncBanner && state.syncBanner.visible && state.syncBanner.phase !== 'done' && state.syncBanner.phase !== 'error'
    );
    const driveInfo = describeSyncStatus(state.gdriveStatus);
    const activeProf = getActiveProfileDisplay(state.profiles, state.activeProfile);

    return `
        <div class="library-page" id="library-drop-zone">
            <header class="library-header">
                <div class="library-header__left">
                    <img class="library-logo" src="${appEmblemUrl}" alt="" aria-hidden="true" />
                    <h1 class="library-title">Источник</h1>
                </div>
                <div class="library-header__actions">
                    <div class="search-box">
                        <svg class="search-box__icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
                            <circle cx="7" cy="7" r="4.8"></circle>
                            <path d="M10.8 10.8 L14 14" stroke-linecap="round"></path>
                        </svg>
                        <input
                            type="search"
                            id="library-search"
                            class="search-input"
                            placeholder="Поиск по названию, автору, серии..."
                            value="${escapeAttr(state.searchQuery)}"
                        />
                    </div>
                    <div class="select-frame filter-combo" id="library-author-combo">
                        <button
                            type="button"
                            id="library-author-trigger"
                            class="library-select filter-combo__trigger"
                            title="Фильтр по автору"
                            aria-haspopup="listbox"
                            aria-expanded="false"
                        >
                            <span class="filter-combo__label">${escapeHtml(
                                state.libraryAuthorFilter
                                    ? canonicalIndex.authorStats.find((a) => a.key === state.libraryAuthorFilter)?.label || 'Все авторы'
                                    : 'Все авторы'
                            )}</span>
                        </button>
                        <div class="filter-combo__menu" id="library-author-menu" hidden>
                            <div class="filter-combo__search-wrap">
                                <input
                                    type="search"
                                    id="library-author-search"
                                    class="filter-combo__search"
                                    placeholder="Поиск автора..."
                                    autocomplete="off"
                                />
                            </div>
                            <div class="filter-combo__list" id="library-author-list" role="listbox"></div>
                        </div>
                    </div>
                    <div class="select-frame filter-combo" id="library-series-combo">
                        <button
                            type="button"
                            id="library-series-trigger"
                            class="library-select filter-combo__trigger"
                            title="Фильтр по серии"
                            aria-haspopup="listbox"
                            aria-expanded="false"
                        >
                            <span class="filter-combo__label">${escapeHtml(
                                state.librarySeriesFilter === '__none__'
                                    ? 'Вне серии'
                                    : state.librarySeriesFilter
                                      ? seriesStats.items.find((item) => item.key === state.librarySeriesFilter)?.label || 'Все серии'
                                      : 'Все серии'
                            )}</span>
                        </button>
                        <div class="filter-combo__menu" id="library-series-menu" hidden>
                            <div class="filter-combo__search-wrap">
                                <input
                                    type="search"
                                    id="library-series-search"
                                    class="filter-combo__search"
                                    placeholder="Поиск серии..."
                                    autocomplete="off"
                                />
                            </div>
                            <div class="filter-combo__list" id="library-series-list" role="listbox"></div>
                        </div>
                    </div>
                    <div class="select-frame select-frame--compact">
                        <select id="library-sort" class="library-select library-select--compact" title="Группировка и сортировка">
                            <option value="author" ${state.librarySort === 'author' ? 'selected' : ''}>По автору</option>
                            <option value="series" ${state.librarySort === 'series' ? 'selected' : ''}>По сериям</option>
                        </select>
                    </div>
                    <button
                        type="button"
                        id="sync-bg-pill"
                        class="header-btn header-btn--syncing"
                        title="Показать окно синхронизации"
                        ${isSyncing && state.syncOverlayMinimized ? '' : 'hidden'}
                    >
                        ${renderArchivistMiniIcon(true)}
                        <span class="sync-bg-pill__pct">…</span>
                    </button>
                    <div class="view-settings-wrap">
                        <button
                            type="button"
                            id="view-settings-btn"
                            class="header-btn header-btn--icon"
                            title="Настройки подписей карточек"
                            aria-expanded="false"
                        >⚙</button>
                        <div class="view-popover" id="view-popover" hidden>
                            <div class="view-popover__title">Подпись под обложкой</div>
                            <div class="view-popover__options">
                                <button
                                    type="button"
                                    class="view-popover__option ${state.libraryCaptionFormat === 'prefix' ? 'view-popover__option--active' : ''}"
                                    data-caption-format="prefix"
                                >
                                    <span class="view-popover__opt-label">Вариант А (по умолчанию)</span>
                                    <span class="view-popover__opt-example">#1 Архитектор Душ I</span>
                                </button>
                                <button
                                    type="button"
                                    class="view-popover__option ${state.libraryCaptionFormat === 'suffix' ? 'view-popover__option--active' : ''}"
                                    data-caption-format="suffix"
                                >
                                    <span class="view-popover__opt-label">Вариант Б (инверсия)</span>
                                    <span class="view-popover__opt-example">Архитектор Душ I (#1)</span>
                                </button>
                            </div>
                        </div>
                    </div>
                    ${
                        state.syncProfile?.connected || state.gdriveStatus?.connected
                            ? `<button id="quick-sync-btn" class="header-btn header-btn--icon" title="Синхронизировать сейчас" ${isSyncing ? 'disabled' : ''}>↻</button>`
                            : ''
                    }
                    <button id="sync-settings-btn" class="header-btn header-btn--gdrive" title="${escapeAttr(driveInfo.title)}">
                        ${renderGoogleDriveLogoSVG()}
                        <span class="gdrive-icon-dot ${driveInfo.dotClass}"></span>
                    </button>
                    <button id="add-books-btn" class="header-btn header-btn--add">
                        + Добавить книгу
                    </button>
                </div>
                <div class="library-header__right">
                    <div class="profile-switcher-wrap">
                        <button
                            type="button"
                            id="profile-switcher-btn"
                            class="header-btn header-btn--profile"
                            title="Профиль: ${escapeAttr(activeProf.name)}"
                            aria-haspopup="menu"
                            aria-expanded="false"
                        >
                            <span class="profile-dot" style="background: ${escapeAttr(activeProf.color)};"></span>
                            <span class="profile-switcher__name">${escapeHtml(activeProf.name)}</span>
                            <span class="profile-switcher__caret" aria-hidden="true">▾</span>
                        </button>
                        <div class="profile-popover" id="profile-popover" role="menu" hidden>
                            ${renderProfilePopoverHtml(state.profiles, activeProf)}
                        </div>
                    </div>
                </div>
            </header>

            <main class="library-body" id="library-body">
                <div class="study-layout">
                    <aside class="leather-sidebar" id="leather-sidebar" aria-label="Читательский уголок"></aside>
                    <div class="study-stage-wrap">
                        <div class="study-main" id="study-main">
                            <div class="cozy-bookcase" id="cozy-bookcase"></div>
                        </div>
                    </div>
                    <aside
                        class="leather-sidebar leather-sidebar--right ${state.authorToday.open ? '' : 'leather-sidebar--collapsed'}"
                        id="author-today-sidebar"
                        aria-label="Author.Today"
                    ></aside>
                </div>
            </main>

            <div class="drop-overlay" id="drop-overlay">
                <div class="drop-overlay__box">
                    <div class="drop-overlay__icon">📚</div>
                    <div class="drop-overlay__text">Отпустите файлы (.fb2.zip, .fb2, .epub), чтобы добавить в библиотеку</div>
                </div>
            </div>
        </div>
    `;
}

export function wireHeaderControls({ renderBookcaseOnly, renderContent, onBooksAdded, onRefresh, showToast }) {
    // Header filters
    let searchTimer = null;
    document.getElementById('library-search').addEventListener('input', (e) => {
        state.searchQuery = e.target.value;
        clearTimeout(searchTimer);
        if (state.activeSourceType === 'opds' || state.activeSourceType === 'cardfile' || state.activeSourceType === 'recent') {
            searchTimer = setTimeout(renderBookcaseOnly, 80);
            return;
        }
        const delay = state.books.length + (state.remoteBooks || []).length > 80 ? 85 : 0;
        searchTimer = setTimeout(renderContent, delay);
    });

    document.getElementById('library-sort').addEventListener('change', (e) => {
        state.librarySort = e.target.value === 'series' ? 'series' : 'author';
        try {
            localStorage.setItem('myrreader_library_sort', state.librarySort);
        } catch (_) {
            // ignore
        }
        if (state.activeSourceType !== 'library') state.activeSourceType = 'library';
        renderContent();
    });

    // Restore sync overlay pill
    document.getElementById('sync-bg-pill').addEventListener('click', () => {
        state.syncOverlayMinimized = false;
        updateArchivistBannerInPlace(state.syncBanner);
    });

    // Profile Switcher Popover & Lazy Management Modal
    const profileBtn = document.getElementById('profile-switcher-btn');
    const profilePopover = document.getElementById('profile-popover');
    let profileSwitchBusy = false;

    profileBtn?.addEventListener('click', (e) => {
        e.stopPropagation();
        if (!profilePopover) return;
        const willOpen = profilePopover.hidden;
        if (willOpen && !viewPopover.hidden) {
            viewPopover.hidden = true;
            viewBtn.setAttribute('aria-expanded', 'false');
        }
        profilePopover.hidden = !willOpen;
        profileBtn.setAttribute('aria-expanded', String(willOpen));
    });

    profilePopover?.addEventListener('click', async (e) => {
        const manageBtn = e.target.closest('#open-profiles-modal-btn');
        if (manageBtn) {
            profilePopover.hidden = true;
            profileBtn?.setAttribute('aria-expanded', 'false');
            try {
                const { openProfilesModal } = await import('./profilesModal.js');
                await openProfilesModal({ showToast });
            } catch (err) {
                showToast(`Ошибка открытия профилей: ${err}`, true);
            }
            return;
        }

        const itemBtn = e.target.closest('[data-switch-profile-id]');
        if (!itemBtn || profileSwitchBusy) return;
        const targetId = itemBtn.dataset.switchProfileId;
        const current = getActiveProfileDisplay(state.profiles, state.activeProfile);
        if (!targetId || targetId === current.id) {
            profilePopover.hidden = true;
            profileBtn?.setAttribute('aria-expanded', 'false');
            return;
        }
        profileSwitchBusy = true;
        profilePopover.hidden = true;
        profileBtn?.setAttribute('aria-expanded', 'false');
        showToast('Переключение профиля…');
        try {
            await api.switchProfile(targetId);
        } catch (err) {
            profileSwitchBusy = false;
            showToast(`Не удалось переключить профиль: ${mapProfileError(err)}`, true);
        }
    });

    // View Settings Popover (Caption Format A / B)
    const viewBtn = document.getElementById('view-settings-btn');
    const viewPopover = document.getElementById('view-popover');
    viewBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        const willOpen = viewPopover.hidden;
        if (willOpen && profilePopover && !profilePopover.hidden) {
            profilePopover.hidden = true;
            profileBtn?.setAttribute('aria-expanded', 'false');
        }
        viewPopover.hidden = !willOpen;
        viewBtn.setAttribute('aria-expanded', String(willOpen));
    });
    viewPopover.addEventListener('click', (e) => {
        const opt = e.target.closest('[data-caption-format]');
        if (!opt) return;
        const nextFmt = opt.dataset.captionFormat === 'suffix' ? 'suffix' : 'prefix';
        state.libraryCaptionFormat = nextFmt;
        try {
            localStorage.setItem('myrreader_library_caption_format', nextFmt);
        } catch (_) {
            // ignore
        }
        viewPopover.querySelectorAll('[data-caption-format]').forEach((btn) => {
            btn.classList.toggle('view-popover__option--active', btn.dataset.captionFormat === nextFmt);
        });
        viewPopover.hidden = true;
        viewBtn.setAttribute('aria-expanded', 'false');
        renderBookcaseOnly();
    });

    // Sync & Add Books
    document.getElementById('quick-sync-btn')?.addEventListener('click', async () => {
        try {
            state.syncOverlayMinimized = false;
            const sum = await api.syncNow();
            await onRefresh();
            showToast(`Синхронизация завершена: ↓${sum.downloaded} ↑${sum.uploaded} · ↙${sum.positionsPulled} ↗${sum.positionsPushed}`);
        } catch (err) {
            showToast(`Ошибка синхронизации: ${err}`, true);
        }
    });

    document.getElementById('sync-settings-btn').addEventListener('click', async () => {
        try {
            const { openSyncModal } = await import('./syncModal.js');
            await openSyncModal({
                showToast,
                onStatusChange: (st) => updateSyncBtnIndicator(st),
            });
        } catch (err) {
            showToast(`Ошибка открытия настроек синхронизации: ${err}`, true);
        }
    });

    document.getElementById('add-books-btn').addEventListener('click', async () => {
        try {
            const books = await api.addBooksDialog();
            state.books = books || [];
            onBooksAdded();
        } catch (err) {
            showToast(`Ошибка добавления книги: ${err}`, true);
        }
    });

    // Visual feedback for Wails drag-and-drop
    const dropZone = document.getElementById('library-drop-zone');
    const dropOverlay = document.getElementById('drop-overlay');
    let dragCounter = 0;
    dropZone.addEventListener('dragenter', (e) => {
        e.preventDefault();
        dragCounter++;
        dropOverlay.classList.add('drop-overlay--active');
    });
    dropZone.addEventListener('dragleave', () => {
        dragCounter = Math.max(0, dragCounter - 1);
        if (dragCounter === 0) {
            dropOverlay.classList.remove('drop-overlay--active');
        }
    });
    dropZone.addEventListener('drop', () => {
        dragCounter = 0;
        dropOverlay.classList.remove('drop-overlay--active');
    });

    return { viewBtn, viewPopover, profileBtn, profilePopover };
}
