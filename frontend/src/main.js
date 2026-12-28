import './styles/base.css';
import './styles/library.css';
import './styles/cardfile.css';
import './styles/reader.css';
import './styles/settings.css';
import './styles/sync.css';
import './styles/archivist.css';

import { api } from './api.js';
import { state, DEFAULT_SETTINGS } from './state.js';
import { renderLibraryView, cleanupLibrary, updateSyncBtnIndicator, updateArchivistBannerInPlace, updateProfileBadgeInPlace } from './components/libraryView.js';
import { renderReaderView, cleanupReader } from './components/readerView.js';

function refreshSyncModalIfOpen(newStatus) {
    if (!state.syncModalOpen) return;
    import('./components/syncModal.js')
        .then((m) => m.refreshSyncModalIfOpen(newStatus))
        .catch(() => {});
}

let appRoot = null;
let toastTimer = null;
let bannerHideTimer = null;
let windowBoundsTimer = null;

function scheduleRecordWindowBounds() {
    clearTimeout(windowBoundsTimer);
    windowBoundsTimer = setTimeout(() => {
        api.recordWindowBounds().catch(() => {});
    }, 350);
}

export function showToast(message, isErrorOrOptions = false) {
    let toast = document.getElementById('app-toast');
    if (!toast) {
        toast = document.createElement('div');
        toast.id = 'app-toast';
        toast.className = 'toast';
        document.body.appendChild(toast);
    }
    const opts =
        typeof isErrorOrOptions === 'object' && isErrorOrOptions !== null
            ? isErrorOrOptions
            : { isError: Boolean(isErrorOrOptions) };
    const isError = Boolean(opts.isError);
    const hasAction = typeof opts.onAction === 'function' && Boolean(opts.actionLabel);

    toast.replaceChildren();
    toast.classList.toggle('toast--error', isError);
    toast.classList.toggle('toast--action', hasAction);

    if (hasAction) {
        const textSpan = document.createElement('span');
        textSpan.className = 'toast__text';
        textSpan.textContent = message;

        const actionBtn = document.createElement('button');
        actionBtn.type = 'button';
        actionBtn.className = 'toast__action-btn';
        actionBtn.textContent = opts.actionLabel;
        actionBtn.addEventListener('click', () => {
            clearTimeout(toastTimer);
            toast.classList.remove('toast--visible', 'toast--action');
            opts.onAction();
        });

        const closeBtn = document.createElement('button');
        closeBtn.type = 'button';
        closeBtn.className = 'toast__close-btn';
        closeBtn.title = 'Закрыть';
        closeBtn.textContent = '✕';
        closeBtn.addEventListener('click', () => {
            clearTimeout(toastTimer);
            toast.classList.remove('toast--visible', 'toast--action');
        });

        toast.append(textSpan, actionBtn, closeBtn);
    } else {
        toast.textContent = message;
    }

    toast.classList.add('toast--visible');
    clearTimeout(toastTimer);
    const durationMs = Number(opts.durationMs) > 0 ? Number(opts.durationMs) : hasAction ? 9000 : 3200;
    toastTimer = setTimeout(() => {
        toast.classList.remove('toast--visible', 'toast--action');
    }, durationMs);
}

function dismissActionToast() {
    const toast = document.getElementById('app-toast');
    if (toast && toast.classList.contains('toast--action')) {
        clearTimeout(toastTimer);
        toast.classList.remove('toast--visible', 'toast--action');
    }
}

function argbHexToCssColor(hex, fallback) {
    const clean = String(hex || '').trim().replace('#', '');
    if (clean.length === 8) {
        const a = parseInt(clean.slice(0, 2), 16);
        const r = parseInt(clean.slice(2, 4), 16);
        const g = parseInt(clean.slice(4, 6), 16);
        const b = parseInt(clean.slice(6, 8), 16);
        if (![a, r, g, b].some(Number.isNaN)) {
            return `rgba(${r}, ${g}, ${b}, ${(a / 255).toFixed(3)})`;
        }
    }
    if (/^[0-9a-fA-F]{6}$/.test(clean) || /^[0-9a-fA-F]{3}$/.test(clean)) {
        return `#${clean}`;
    }
    return fallback;
}

export function applyAppearanceToDOM(settings = state.settings) {
    const root = document.documentElement;
    root.style.setProperty('--reader-bg', argbHexToCssColor(settings.backgroundColor, DEFAULT_SETTINGS.backgroundColor));
    root.style.setProperty('--reader-fg', argbHexToCssColor(settings.textColor, DEFAULT_SETTINGS.textColor));
    root.style.setProperty('--reader-font', settings.fontFamily || DEFAULT_SETTINGS.fontFamily);
    root.style.setProperty('--reader-size', `${settings.fontSize || DEFAULT_SETTINGS.fontSize}px`);
    root.style.setProperty('--reader-line-height', String(settings.lineHeight || DEFAULT_SETTINGS.lineHeight));
    root.style.setProperty('--reader-width', `${settings.columnWidth || DEFAULT_SETTINGS.columnWidth}px`);
}

export function injectCustomFonts(fonts) {
    let styleEl = document.getElementById('custom-fonts-style');
    if (!styleEl) {
        styleEl = document.createElement('style');
        styleEl.id = 'custom-fonts-style';
        document.head.appendChild(styleEl);
    }
    const rules = (fonts || []).map(
        (f) => `@font-face {
  font-family: "${f.family}";
  src: url("${f.url}") format("${f.format}");
  font-display: swap;
}`
    );
    styleEl.textContent = rules.join('\n');
}

export async function refreshBooks() {
    try {
        const [books, remoteBooks] = await Promise.all([
            api.getBooks(),
            api.getRemoteBooks().catch(() => []),
        ]);
        state.books = books || [];
        state.remoteBooks = remoteBooks || [];
        if (state.view === 'library') {
            render();
        }
    } catch (err) {
        showToast(`Ошибка загрузки библиотеки: ${err}`, true);
    }
}

export async function refreshSyncDiagnostics() {
    try {
        const [events, queue] = await Promise.all([
            api.getSyncEvents(20).catch(() => []),
            api.getSyncQueue().catch(() => []),
        ]);
        state.syncEvents = events || [];
        state.syncQueue = queue || [];
        refreshSyncModalIfOpen(null);
    } catch (_) {
        // ignore
    }
}

export async function openBookInReader(bookId, jumpTarget = null) {
    try {
        const manifest = await api.openBook(bookId);
        cleanupLibrary();
        state.currentBook = manifest;
        state.pendingReaderTarget = jumpTarget || null;
        state.view = 'reader';
        updateArchivistBannerInPlace(null);
        state.tocOpen = false;
        state.settingsOpen = false;
        state.searchOpen = false;
        state.bookmarksOpen = false;
        state.zenMode = false;
        render();
    } catch (err) {
        state.pendingReaderTarget = null;
        showToast(`Не удалось открыть книгу: ${err}`, true);
    }
}

export async function exitReaderToLibrary() {
    const closedBookId = state.currentBook?.book?.id || 0;
    dismissActionToast();
    await cleanupReader();
    if (state.isFullscreen) {
        try {
            state.isFullscreen = await api.toggleFullscreen();
        } catch (_) {
            state.isFullscreen = false;
        }
    }
    state.currentBook = null;
    state.view = 'library';
    state.tocOpen = false;
    state.settingsOpen = false;
    state.searchOpen = false;
    state.bookmarksOpen = false;
    state.zenMode = false;
    await refreshBooks();
    render();

    if (closedBookId && isSyncConnected()) {
        if (state.syncPrefs?.autoSyncOnBookClose) {
            api.notifyBookClosed(closedBookId).catch(() => {});
        } else {
            api.syncQuotesNow().catch(() => {});
        }
    }
}

function isSyncConnected() {
    if (state.syncProfile?.activeTransport) {
        return Boolean(state.syncProfile.connected);
    }
    return Boolean(state.gdriveStatus?.connected && state.gdriveStatus?.booksFolderId);
}

export function render() {
    if (!appRoot) return;
    if (state.view === 'reader' && state.currentBook) {
        renderReaderView(appRoot, {
            onExit: exitReaderToLibrary,
            showToast,
            applyAppearanceToDOM,
            injectCustomFonts,
        });
    } else {
        renderLibraryView(appRoot, {
            onOpenBook: openBookInReader,
            onRefresh: refreshBooks,
            showToast,
        });
    }
}

async function init() {
    appRoot = document.getElementById('app');

    // Load cached settings immediately for instant paint
    try {
        const cached = localStorage.getItem('myrreader_appearance');
        if (cached) {
            state.settings = { ...DEFAULT_SETTINGS, ...JSON.parse(cached) };
            applyAppearanceToDOM(state.settings);
        }
    } catch (_) {
        // ignore invalid localStorage
    }

    try {
        const [settings, fonts, books, presets, gdriveStatus, syncProfile, remoteBooks, syncPrefs, syncEvents, syncQueue, opdsCatalogs, profilesList, activeProfile] = await Promise.all([
            api.getSettings(),
            api.listFonts(),
            api.getBooks(),
            api.getPresets(),
            api.getGDriveStatus().catch(() => null),
            api.getSyncProfile().catch(() => null),
            api.getRemoteBooks().catch(() => []),
            api.getSyncPreferences().catch(() => null),
            api.getSyncEvents(20).catch(() => []),
            api.getSyncQueue().catch(() => []),
            api.getOPDSCatalogs().catch(() => []),
            api.getProfiles().catch(() => []),
            api.getActiveProfile().catch(() => null),
        ]);
        if (settings) {
            state.settings = { ...DEFAULT_SETTINGS, ...settings };
            localStorage.setItem('myrreader_appearance', JSON.stringify(state.settings));
            applyAppearanceToDOM(state.settings);
        }
        state.customFonts = fonts || [];
        injectCustomFonts(state.customFonts);
        state.books = books || [];
        state.presets = presets || [];
        state.gdriveStatus = gdriveStatus;
        state.syncProfile = syncProfile;
        state.remoteBooks = remoteBooks || [];
        if (syncPrefs) {
            state.syncPrefs = syncPrefs;
        }
        state.syncEvents = syncEvents || [];
        state.syncQueue = syncQueue || [];
        state.opdsCatalogs = opdsCatalogs || [];
        state.profiles = profilesList || [];
        state.activeProfile = activeProfile || state.profiles[0] || null;
    } catch (err) {
        showToast(`Ошибка инициализации: ${err}`, true);
    }

    api.onEvent('library:updated', async (count) => {
        await refreshBooks();
        showToast(`Добавлено книг: ${count}`);
    });

    api.onEvent('library:import-error', (msg) => {
        showToast(`Ошибка импорта: ${msg}`, true);
    });

    api.onEvent('gdrive:status-changed', (status) => {
        state.gdriveStatus = status;
        updateSyncBtnIndicator(state.syncProfile || status);
        refreshSyncModalIfOpen(status);
    });

    api.onEvent('sync:profile-changed', (profile) => {
        state.syncProfile = profile;
        updateSyncBtnIndicator(profile);
        refreshSyncModalIfOpen(null);
    });

    api.onEvent('sync:progress', (ev) => {
        clearTimeout(bannerHideTimer);
        const wasIdle = !state.syncBanner || !state.syncBanner.visible || state.syncBanner.phase === 'done' || state.syncBanner.phase === 'error';
        if (ev && ev.visible && wasIdle && ev.phase !== 'done' && ev.phase !== 'error') {
            state.syncOverlayMinimized = false;
        }
        state.syncBanner = ev && ev.visible ? ev : null;
        updateArchivistBannerInPlace(state.syncBanner);
        updateSyncBtnIndicator(state.gdriveStatus);
        refreshSyncModalIfOpen(null);

        if (ev && (ev.phase === 'done' || ev.phase === 'error')) {
            bannerHideTimer = setTimeout(() => {
                state.syncBanner = null;
                state.syncOverlayMinimized = false;
                updateArchivistBannerInPlace(null);
                updateSyncBtnIndicator(state.gdriveStatus);
                refreshSyncModalIfOpen(null);
            }, 2600);
        }
    });

    api.onEvent('sync:updated', async () => {
        await refreshBooks();
        await refreshSyncDiagnostics();
    });

    api.onEvent('quotes:updated', () => {
        window.dispatchEvent(new CustomEvent('myrreader:quotes-updated'));
    });

    api.onEvent('book:position-updated', (ev) => {
        window.dispatchEvent(new CustomEvent('myrreader:book-position-updated', { detail: ev || null }));
    });

    api.onEvent('reflection:progress', (ev) => {
        window.dispatchEvent(new CustomEvent('myrreader:reflection-progress', { detail: ev || null }));
    });

    api.onEvent('profiles:updated', async () => {
        try {
            const [list, active] = await Promise.all([
                api.getProfiles().catch(() => null),
                api.getActiveProfile().catch(() => null),
            ]);
            if (Array.isArray(list)) {
                state.profiles = list;
            }
            if (active) {
                state.activeProfile = active;
            } else if (state.profiles.length > 0 && !state.activeProfile) {
                state.activeProfile = state.profiles[0];
            }
            updateProfileBadgeInPlace();
            window.dispatchEvent(new CustomEvent('myrreader:profiles-updated'));
        } catch (_) {
            // ignore
        }
    });

    render();

    window.addEventListener('online', () => {
        if (isSyncConnected()) {
            api.syncQuotesNow().catch(() => {});
        }
    });

    window.addEventListener('resize', scheduleRecordWindowBounds);
    window.addEventListener('blur', () => {
        api.recordWindowBounds().catch(() => {});
    });

    if (isSyncConnected() && state.syncPrefs?.autoSyncOnStartup) {
        api.syncNow().catch(() => {});
    }
}

document.addEventListener('DOMContentLoaded', init);
