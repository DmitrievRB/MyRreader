import { state } from '../state.js';
import { renderSyncShowcaseOverlay, patchSyncShowcaseOverlay } from './archivistSync.js';

function getArchivistOverlaySlot() {
    let slot = document.getElementById('archivist-banner-slot');
    if (!slot) {
        slot = document.createElement('div');
        slot.className = 'sync-overlay-slot';
        slot.id = 'archivist-banner-slot';
        document.body.appendChild(slot);
    }
    return slot;
}

export function updateArchivistBannerInPlace(banner = state.syncBanner) {
    const slot = state.view === 'library' ? getArchivistOverlaySlot() : document.getElementById('archivist-banner-slot');
    if (!slot) return;

    if (state.view !== 'library' || !banner || !banner.visible || state.syncOverlayMinimized) {
        slot.innerHTML = '';
        updateSyncRestorePill();
        return;
    }

    if (slot.querySelector('.sync-showcase-backdrop') && patchSyncShowcaseOverlay(slot, banner)) {
        updateSyncRestorePill();
        return;
    }

    slot.innerHTML = renderSyncShowcaseOverlay(banner);
    const bgBtn = slot.querySelector('#sync-overlay-bg-btn');
    if (bgBtn) {
        bgBtn.addEventListener('click', () => {
            const cur = state.syncBanner || banner;
            const isActive = cur && cur.phase !== 'done' && cur.phase !== 'error';
            if (isActive) {
                state.syncOverlayMinimized = true;
            } else {
                state.syncBanner = null;
                state.syncOverlayMinimized = false;
            }
            slot.innerHTML = '';
            updateSyncRestorePill();
            updateSyncBtnIndicator(state.gdriveStatus);
        });
    }
    updateSyncRestorePill();
}

function updateSyncRestorePill() {
    const pill = document.getElementById('sync-bg-pill');
    if (!pill) return;
    const isSyncing = Boolean(
        state.syncBanner &&
            state.syncBanner.visible &&
            state.syncBanner.phase !== 'done' &&
            state.syncBanner.phase !== 'error'
    );
    const show = isSyncing && state.syncOverlayMinimized;
    pill.hidden = !show;
    if (show) {
        const pct = Math.round(Number(state.syncBanner.progress || 0));
        const pctSpan = pill.querySelector('.sync-bg-pill__pct');
        if (pctSpan) pctSpan.textContent = pct > 0 ? `${pct}%` : '…';
    }
}

export function updateSyncBtnIndicator(st = state.syncProfile || state.gdriveStatus) {
    const btn = document.getElementById('sync-settings-btn');
    if (btn) {
        const info = describeSyncStatus(st);
        btn.title = info.title;
        const dot = btn.querySelector('.gdrive-icon-dot');
        if (dot) {
            dot.className = `gdrive-icon-dot ${info.dotClass}`;
        }
    }
    const quickBtn = document.getElementById('quick-sync-btn');
    const isSyncing = Boolean(
        state.syncBanner && state.syncBanner.visible && state.syncBanner.phase !== 'done' && state.syncBanner.phase !== 'error'
    );
    if (quickBtn) {
        quickBtn.disabled = isSyncing;
    }
    updateSyncRestorePill();
}

export function describeSyncStatus(st) {
    const profile = state.syncProfile;
    if (profile && profile.activeTransport) {
        const label = profile.displayName || 'Синхронизация';
        if (profile.connected) {
            const who = profile.accountLabel || 'подключено';
            return { dotClass: 'sync-dot--ok', title: `${label}: ${who}` };
        }
        if (profile.needsReconnect) {
            return { dotClass: 'sync-dot--warn', title: `${label}: требуется переподключение` };
        }
        return { dotClass: 'sync-dot--warn', title: `${label}: не подключено` };
    }
    if (st && st.connected) {
        const who = st.accountEmail || st.accountName || 'подключено';
        return { dotClass: 'sync-dot--ok', title: `Google Drive: ${who}` };
    }
    if (st && st.needsReconnect) {
        return { dotClass: 'sync-dot--warn', title: 'Google Drive: требуется переподключение' };
    }
    return { dotClass: '', title: 'Настройки синхронизации («Центральное хранилище»)' };
}

export function renderGoogleDriveLogoSVG() {
    return `
        <svg viewBox="0 0 24 24" class="gdrive-logo-svg" aria-hidden="true">
            <defs>
                <linearGradient id="gd-gold-top" x1="0" y1="0" x2="1" y2="1">
                    <stop offset="0%" stop-color="#F2D294" />
                    <stop offset="100%" stop-color="#C28C40" />
                </linearGradient>
                <linearGradient id="gd-gold-left" x1="0" y1="0" x2="1" y2="1">
                    <stop offset="0%" stop-color="#DCA95A" />
                    <stop offset="100%" stop-color="#A4702B" />
                </linearGradient>
                <linearGradient id="gd-gold-bottom" x1="0" y1="0" x2="1" y2="0">
                    <stop offset="0%" stop-color="#BA843B" />
                    <stop offset="100%" stop-color="#7E511B" />
                </linearGradient>
            </defs>
            <path d="M8.1 3.5h7.8l6.1 10.6h-7.8L8.1 3.5Z" fill="url(#gd-gold-top)" stroke="#261409" stroke-width="0.65" stroke-linejoin="round" />
            <path d="M2 14.1 8.1 3.5l3.9 6.8-6.1 10.6L2 14.1Z" fill="url(#gd-gold-left)" stroke="#261409" stroke-width="0.65" stroke-linejoin="round" />
            <path d="M5.9 20.9 9.8 14.1H22l-3.9 6.8H5.9Z" fill="url(#gd-gold-bottom)" stroke="#261409" stroke-width="0.65" stroke-linejoin="round" />
        </svg>
    `;
}
