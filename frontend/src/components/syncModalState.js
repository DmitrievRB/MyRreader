import { state } from '../state.js';
import { createWizardState } from './syncWizardState.js';

export const modalState = {
    open: false,
    wizard: createWizardState({ platform: 'pc' }),
    yandexDevice: null, // { device_code, user_code, verification_url, interval, expires_in }
    yandexAuthMode: 'auto', // 'auto' | 'code' | 'app_password'
    yandexCodeInput: '',
    yandexPkceVerifier: '',
    yandexAppLogin: '',
    yandexAppPassword: '',
    folderInput: '',
    directStatus: null,
    directLoading: false,
    verifying: false,
    syncBusy: false,
    browseTarget: '',
    browseLoading: false,
    listing: null,
    creatingFolder: false,
    newFolderName: '',
    discoverLoading: false,
    discovery: null,
    matchesLoading: false,
    matches: null,
    credsOpen: false,
    autoScanBusy: false,
    gdrivePublicStatus: null,
    migrateConfirmOpen: false,
    migrateBusy: false,
    showToast: null,
    onStatusChange: null,
};

export function applyStatusUpdate(st) {
    state.gdriveStatus = st;
    if (modalState.onStatusChange) {
        modalState.onStatusChange(state.syncProfile || st);
    }
}

export function applyProfileUpdate(profile) {
    state.syncProfile = profile;
    if (modalState.onStatusChange) {
        modalState.onStatusChange(profile);
    }
}

export function toast(msg, isError = false) {
    if (modalState.showToast) {
        modalState.showToast(msg, isError);
    }
}
