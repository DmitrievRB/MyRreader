import { api } from '../api.js';
import { state } from '../state.js';
import {
    WIZARD_STEPS,
    TRANSPORTS,
    createWizardState,
    setWizardStep,
    applyProbeOutcome,
    mapSyncError,
} from './syncWizardState.js';
import {
    modalState,
    applyStatusUpdate,
    applyProfileUpdate,
    toast,
} from './syncModalState.js';
import {
    renderStepper,
    renderWizardErrorBanner,
    renderNoticeBanner,
    renderStep1Choose,
    bindStep1Events,
} from './syncModalStep1Choose.js';
import { renderStep2Connect, bindStep2Events } from './syncModalStep2Connect.js';
import { renderStep3Probe, bindStep3Events } from './syncModalStep3Probe.js';
import { renderStep4Manage, bindStep4Events } from './syncModalStep4Manage.js';
import { bindDriveBrowserEvents } from './syncModalDriveBrowser.js';

let escHandler = null;
let directPairedUnsub = null;

export async function openSyncModal({ showToast, onStatusChange }) {
    modalState.open = true;
    modalState.showToast = showToast;
    modalState.onStatusChange = onStatusChange;
    modalState.browseTarget = '';
    modalState.listing = null;
    modalState.creatingFolder = false;
    modalState.newFolderName = '';
    modalState.matches = null;
    modalState.yandexDevice = null;
    modalState.yandexCodeInput = '';
    modalState.yandexPkceVerifier = '';
    modalState.yandexAppLogin = '';
    modalState.yandexAppPassword = '';
    modalState.yandexAuthMode = 'auto';
    modalState.credsOpen = false;
    modalState.autoScanBusy = false;

    if (!directPairedUnsub && typeof api.onEvent === 'function') {
        directPairedUnsub = api.onEvent('direct:paired', async () => {
            if (!modalState.open) return;
            try {
                const [prof, dst] = await Promise.all([
                    api.getSyncProfile().catch(() => null),
                    api.getDirectSyncStatus().catch(() => null),
                ]);
                if (prof) applyProfileUpdate(prof);
                if (dst) modalState.directStatus = dst;
                if (modalState.wizard.selectedTransport === TRANSPORTS.DIRECT && modalState.wizard.step === WIZARD_STEPS.CONNECT) {
                    toast('Телефон успешно подключён');
                    await runProbeStep();
                    return;
                }
                renderSyncModal();
            } catch (_) {
                // ignore
            }
        });
    }

    try {
        const [profile, st, pubSt, prefs, events, queue] = await Promise.all([
            api.getSyncProfile().catch(() => null),
            api.getGDriveStatus().catch(() => null),
            api.getGDrivePublicStatus().catch(() => null),
            api.getSyncPreferences().catch(() => null),
            api.getSyncEvents(20).catch(() => []),
            api.getSyncQueue().catch(() => []),
        ]);
        if (st) applyStatusUpdate(st);
        if (pubSt) modalState.gdrivePublicStatus = pubSt;
        if (profile) state.syncProfile = profile;
        if (prefs) state.syncPrefs = prefs;
        state.syncEvents = events || [];
        state.syncQueue = queue || [];

        modalState.wizard = createWizardState({
            platform: 'pc',
            profile: profile || {},
        });
        if (profile?.activeTransport === TRANSPORTS.YANDEX_WEBDAV) {
            modalState.yandexAuthMode = 'app_password';
        }
        if (profile?.activeTransport === TRANSPORTS.FOLDER) {
            modalState.folderInput = profile.rootPath || '';
        }
        if (profile?.activeTransport === TRANSPORTS.DIRECT) {
            modalState.directStatus = await api.getDirectSyncStatus().catch(() => null);
        } else {
            modalState.directStatus = null;
        }
        if (
            profile?.needsReconnect &&
            (profile?.activeTransport === TRANSPORTS.GDRIVE || profile?.activeTransport === TRANSPORTS.GDRIVE_LEGACY)
        ) {
            modalState.wizard.error = mapSyncError('unauthorized', profile.activeTransport);
        }
    } catch (err) {
        toast(`Ошибка загрузки настроек хранилища: ${err}`, true);
    }

    renderSyncModal();
}

export function closeSyncModal() {
    if (modalState.wizard.authBusy) {
        api.cancelGoogleDriveAuth().catch(() => {});
        api.cancelGoogleDrivePublicAuth().catch(() => {});
        api.cancelYandexAuth().catch(() => {});
        modalState.wizard = { ...modalState.wizard, authBusy: false };
    }
    modalState.open = false;
    state.syncModalOpen = false;
    if (escHandler) {
        document.removeEventListener('keydown', escHandler);
        escHandler = null;
    }
    if (typeof directPairedUnsub === 'function') {
        directPairedUnsub();
        directPairedUnsub = null;
    }
    const root = document.getElementById('sync-modal-root');
    if (root) {
        root.remove();
    }
}

export function refreshSyncModalIfOpen(newStatus) {
    if (newStatus) {
        applyStatusUpdate(newStatus);
    }
    if (modalState.open) {
        renderSyncModal();
    }
}

function ensureModalRoot() {
    let root = document.getElementById('sync-modal-root');
    if (!root) {
        root = document.createElement('div');
        root.id = 'sync-modal-root';
        document.body.appendChild(root);
    }
    return root;
}

function renderSyncModal() {
    if (!modalState.open) return;
    state.syncModalOpen = true;
    const root = ensureModalRoot();
    const w = modalState.wizard;
    const profile = state.syncProfile || {};
    const gst = state.gdriveStatus || {};

    root.innerHTML = `
        <div class="sync-modal-backdrop" id="sync-modal-backdrop">
            <div class="sync-modal" role="dialog" aria-modal="true" aria-label="Центральное хранилище">
                <header class="sync-modal__header">
                    <div>
                        <h2>Центральное хранилище</h2>
                        ${renderStepper(w.step)}
                    </div>
                    <button id="sync-modal-close" class="icon-btn" title="Закрыть (Esc)">✕</button>
                </header>

                <div class="sync-modal__body">
                    ${renderWizardErrorBanner(w.error)}
                    ${renderNoticeBanner(w.notice)}
                    ${renderWizardBody(w, profile, gst)}
                </div>
            </div>
        </div>
    `;

    bindModalEvents(root);
}

function renderWizardBody(w, profile, gst) {
    switch (w.step) {
        case WIZARD_STEPS.CHOOSE_TRANSPORT:
            return renderStep1Choose(w, profile);
        case WIZARD_STEPS.CONNECT:
            return renderStep2Connect(w, profile, gst);
        case WIZARD_STEPS.PROBE_AND_OPTIONS:
            return renderStep3Probe(w);
        case WIZARD_STEPS.MANAGE:
        default:
            return renderStep4Manage(w, profile, gst);
    }
}

async function startDirectPairingSession() {
    modalState.directLoading = true;
    renderSyncModal();
    try {
        const dst = await api.startDirectPairing();
        modalState.directStatus = dst;
        const prof = await api.getSyncProfile().catch(() => null);
        if (prof) applyProfileUpdate(prof);
    } catch (err) {
        modalState.directStatus = {
            ...(modalState.directStatus || {}),
            error: `Не удалось запустить приём подключений: ${err}`,
        };
    } finally {
        modalState.directLoading = false;
        if (modalState.open) renderSyncModal();
    }
}

async function runProbeStep() {
    modalState.wizard = {
        ...modalState.wizard,
        step: WIZARD_STEPS.PROBE_AND_OPTIONS,
        probeBusy: true,
        error: null,
        notice: null,
    };
    renderSyncModal();
    try {
        const probe = await api.runSyncProbe();
        const profile = await api.getSyncProfile().catch(() => null);
        if (profile) applyProfileUpdate(profile);
        modalState.wizard = applyProbeOutcome(modalState.wizard, probe);
    } catch (err) {
        modalState.wizard = applyProbeOutcome(modalState.wizard, {
            ok: false,
            transportId: modalState.wizard.selectedTransport,
            errorMessage: String(err),
        });
    } finally {
        if (modalState.open) renderSyncModal();
    }
}

function bindModalEvents(root) {
    const ctx = { renderSyncModal, runProbeStep, startDirectPairingSession };

    root.querySelector('#sync-modal-close')?.addEventListener('click', closeSyncModal);
    root.querySelector('#sync-modal-backdrop')?.addEventListener('click', (e) => {
        if (e.target.id === 'sync-modal-backdrop') {
            closeSyncModal();
        }
    });

    // Unified error action button
    root.querySelector('#sync-error-action-btn')?.addEventListener('click', async (e) => {
        const action = e.currentTarget.dataset.action;
        if (action === 'reauth') {
            modalState.wizard = setWizardStep(modalState.wizard, WIZARD_STEPS.CONNECT);
            renderSyncModal();
        } else if (action === 'open_disk') {
            await api.openDiskInBrowser(modalState.wizard.selectedTransport).catch((err) => toast(String(err), true));
        } else if (action === 'retry') {
            if (modalState.wizard.step === WIZARD_STEPS.PROBE_AND_OPTIONS) {
                await runProbeStep();
            } else {
                root.querySelector('#sync-run-now-btn')?.click();
            }
        }
    });

    // Back navigation
    root.querySelector('#sync-back-step1-btn')?.addEventListener('click', () => {
        if (modalState.wizard.authBusy) {
            api.cancelGoogleDriveAuth().catch(() => {});
            api.cancelGoogleDrivePublicAuth().catch(() => {});
            api.cancelYandexAuth().catch(() => {});
        }
        modalState.wizard = { ...setWizardStep(modalState.wizard, WIZARD_STEPS.CHOOSE_TRANSPORT), authBusy: false };
        renderSyncModal();
    });
    root.querySelector('#sync-back-step2-btn')?.addEventListener('click', () => {
        modalState.wizard = setWizardStep(modalState.wizard, WIZARD_STEPS.CONNECT);
        renderSyncModal();
    });

    // Shared contour settings (Step 3 & Step 4)
    const saveContourFromUI = async () => {
        const syncMetadata = Boolean(root.querySelector('#contour-sync-metadata')?.checked);
        const syncBookFiles = Boolean(root.querySelector('#contour-sync-books')?.checked);
        modalState.wizard = { ...modalState.wizard, syncMetadata, syncBookFiles };
        try {
            const prof = await api.saveSyncContourSettings(syncMetadata, syncBookFiles);
            applyProfileUpdate(prof);
            toast('Параметры синхронизации сохранены');
        } catch (err) {
            toast(`Ошибка сохранения: ${err}`, true);
        }
    };
    root.querySelector('#contour-sync-metadata')?.addEventListener('change', saveContourFromUI);
    root.querySelector('#contour-sync-books')?.addEventListener('change', saveContourFromUI);

    // Shared cache cleanup (Step 1 & Step 4)
    root.querySelector('#direct-clear-hub-btn')?.addEventListener('click', async () => {
        try {
            const dst = await api.clearDirectHubCache();
            modalState.directStatus = dst;
            const prof = await api.getSyncProfile().catch(() => null);
            if (prof) applyProfileUpdate(prof);
            toast('Локальный кэш прямой связи очищен');
            renderSyncModal();
        } catch (err) {
            toast(`Ошибка очистки кэша: ${err}`, true);
        }
    });

    bindStep1Events(root, ctx);
    bindStep2Events(root, ctx);
    bindStep3Events(root, ctx);
    bindStep4Events(root, ctx);
    bindDriveBrowserEvents(root, ctx);
}
