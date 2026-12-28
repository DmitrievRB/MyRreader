// Pure state machine and error mapping for the 4-step "Центральное хранилище" wizard (Stage S4).
// Kept free of DOM/Wails imports so it can be unit-tested directly under `node --test`.

export const WIZARD_STEPS = Object.freeze({
    CHOOSE_TRANSPORT: 1,
    CONNECT: 2,
    PROBE_AND_OPTIONS: 3,
    MANAGE: 4,
});

export const TRANSPORTS = Object.freeze({
    YANDEX: 'yandex',
    YANDEX_WEBDAV: 'yandex_webdav',
    GDRIVE: 'gdrive',
    GDRIVE_LEGACY: 'gdrive_legacy',
    FOLDER: 'folder',
    DIRECT: 'direct',
});

export const TECHNICAL_JARGON_TERMS = Object.freeze([
    'oauth',
    'pkce',
    'webdav',
    'sha-256',
    'sha256',
    'tls',
    'mdns',
]);

export const CHANGE_TRANSPORT_WARNING =
    'Ваша библиотека на этом устройстве и файлы в прежнем хранилище не удаляются. Новое хранилище будет заполнено из этой библиотеки.';

export const STORAGE_PRIVACY_NOTE =
    'У приложения нет своего сервера. Книги и заметки хранятся только на ваших устройствах и в выбранном вами хранилище.';

export const GDRIVE_FILE_SCOPE_NOTE =
    'Приложение увидит только свою папку MyReader. Книги, загруженные на Google Диск вручную через браузер, не видны.';

export const GDRIVE_LEGACY_MIGRATION_NOTE =
    'Приложение создаст новую папку MyReader/Books и переключит синхронизацию на неё. Старая папка на Google Диске останется нетронутой.';

export const YANDEX_APP_PASSWORD_NOTE =
    'Откройте Яндекс ID → Безопасность → Пароли приложений → нажмите «+» напротив пункта «Файлы», задайте название (например, «Источник») и скопируйте пароль. Введите логин и этот пароль ниже — данные сохранятся в папке MyReader на Яндекс Диске.';

/**
 * Returns transport cards for Step 1 without technical jargon.
 * @param {{ platform?: 'pc'|'android' }} opts
 */
export function getStep1TransportOptions(opts = {}) {
    const platform = opts.platform === 'android' ? 'android' : 'pc';
    const primary = [
        {
            id: TRANSPORTS.YANDEX,
            title: 'Яндекс Диск',
            subtitle: 'Рекомендуется в России: работает без VPN, 5 ГБ бесплатно',
            badge: 'Рекомендуем',
            enabled: true,
            advancedOnly: false,
        },
        {
            id: TRANSPORTS.GDRIVE,
            title: 'Google Drive',
            subtitle: 'Приложение увидит только свою папку MyReader',
            badge: '',
            enabled: true,
            advancedOnly: false,
        },
        {
            id: TRANSPORTS.DIRECT,
            title: 'Прямая связь по Wi-Fi',
            subtitle: 'Без облака и аккаунтов: компьютер и телефон в одной домашней сети',
            badge: '',
            enabled: true,
            advancedOnly: false,
        },
        ...(platform === 'pc'
            ? [
                  {
                      id: TRANSPORTS.FOLDER,
                      title: 'Своя папка',
                      subtitle: 'Syncthing, сетевой диск, внешний носитель или любая папка на компьютере',
                      badge: '',
                      enabled: true,
                      advancedOnly: false,
                  },
              ]
            : []),
    ];

    const advanced = [];

    return { primary, advanced };
}

/**
 * Resolves the initial wizard step from the saved sync profile.
 * @param {object|null|undefined} profile
 */
export function resolveInitialWizardStep(profile) {
    if (!profile || !profile.activeTransport) {
        return WIZARD_STEPS.CHOOSE_TRANSPORT;
    }
    if (profile.connected) {
        return WIZARD_STEPS.MANAGE;
    }
    return WIZARD_STEPS.CONNECT;
}

/**
 * Creates an initial wizard state object.
 * @param {{ profile?: object|null, platform?: 'pc'|'android' }} opts
 */
export function createWizardState(opts = {}) {
    const profile = opts.profile || {};
    const platform = opts.platform === 'android' ? 'android' : 'pc';
    const activeTransport = profile.activeTransport || '';
    const initialStep = resolveInitialWizardStep(profile);

    return {
        platform,
        step: initialStep,
        selectedTransport: activeTransport || TRANSPORTS.YANDEX,
        advancedOpen: false,
        advancedGDriveMode: false,
        changeConfirmOpen: false,
        probeResult: null,
        probeBusy: false,
        authBusy: false,
        syncBusy: false,
        error: null, // { code, message, actionLabel, actionId } | null
        notice: null, // { type: 'ok'|'info'|'warn', text: string } | null
        syncMetadata: profile.syncMetadata !== false,
        syncBookFiles: profile.syncBookFiles !== false,
        wifiOnlyForBooks: profile.wifiOnlyForBooks !== false,
    };
}

export function selectTransportInWizard(state, transportId, opts = {}) {
    if (!transportId) {
        return state;
    }
    return {
        ...state,
        selectedTransport: transportId,
        advancedGDriveMode: Boolean(opts.advancedMode),
        step: WIZARD_STEPS.CONNECT,
        changeConfirmOpen: false,
        probeResult: null,
        error: null,
        notice: null,
    };
}

export function setWizardStep(state, step) {
    const clamped = Math.max(WIZARD_STEPS.CHOOSE_TRANSPORT, Math.min(WIZARD_STEPS.MANAGE, Number(step) || 1));
    return {
        ...state,
        step: clamped,
        changeConfirmOpen: false,
        error: null,
    };
}

export function requestChangeTransport(state) {
    return {
        ...state,
        changeConfirmOpen: true,
        error: null,
    };
}

export function cancelChangeTransport(state) {
    return {
        ...state,
        changeConfirmOpen: false,
    };
}

export function confirmChangeTransport(state) {
    return {
        ...state,
        step: WIZARD_STEPS.CHOOSE_TRANSPORT,
        changeConfirmOpen: false,
        probeResult: null,
        error: null,
        notice: null,
    };
}

export function applyProbeOutcome(state, probeResult) {
    if (probeResult && probeResult.ok) {
        return {
            ...state,
            step: WIZARD_STEPS.PROBE_AND_OPTIONS,
            probeResult,
            probeBusy: false,
            error: null,
        };
    }
    const mapped = mapSyncError(
        probeResult?.errorCode || probeResult?.errorMessage || 'unknown',
        probeResult?.transportId || state.selectedTransport
    );
    return {
        ...state,
        probeResult: probeResult || null,
        probeBusy: false,
        error: mapped,
    };
}

/**
 * Formats free storage bytes in Russian without noisy decimals.
 * @param {number} bytes
 */
export function formatFreeSpace(bytes) {
    const n = Number(bytes);
    if (!Number.isFinite(n) || n < 0) return '';
    const gb = n / (1024 * 1024 * 1024);
    if (gb >= 10) return `${Math.round(gb)} ГБ`;
    if (gb >= 1) return `${gb.toFixed(1).replace('.', ',')} ГБ`;
    const mb = n / (1024 * 1024);
    if (mb >= 1) return `${Math.round(mb)} МБ`;
    const kb = n / 1024;
    if (kb >= 1) return `${Math.round(kb)} КБ`;
    return `${Math.round(n)} Б`;
}

/**
 * Unified human-readable error mapping table (Section 7 of TZ).
 * @param {string|Error|object} errOrCode
 * @param {string} transportId
 */
export function mapSyncError(errOrCode, transportId = '') {
    const raw =
        typeof errOrCode === 'string'
            ? errOrCode
            : errOrCode?.errorCode || errOrCode?.code || errOrCode?.message || String(errOrCode || '');
    const lower = String(raw || '').toLowerCase().trim();
    const isDirect = transportId === TRANSPORTS.DIRECT;

    const code = classifyRawError(lower);

    switch (code) {
        case 'unauthorized':
            return {
                code,
                message: 'Вход устарел, нужно авторизоваться заново',
                actionLabel: 'Войти снова',
                actionId: 'reauth',
            };
        case 'forbidden':
            return {
                code,
                message: 'Нет доступа к папке хранилища',
                actionLabel: 'Войти снова',
                actionId: 'reauth',
            };
        case 'rate_limited':
            return {
                code,
                message: 'Сервис просит немного подождать, повторим автоматически',
                actionLabel: 'Повторить',
                actionId: 'retry',
            };
        case 'quota_exceeded':
            return {
                code,
                message: 'В хранилище закончилось свободное место',
                actionLabel: 'Открыть диск',
                actionId: 'open_disk',
            };
        case 'offline':
            if (isDirect) {
                return {
                    code,
                    message: 'Компьютер не найден в домашней сети',
                    actionLabel: 'Проверить Wi-Fi',
                    actionId: 'check_wifi',
                };
            }
            return {
                code,
                message: 'Нет подключения к интернету',
                actionLabel: 'Повторить',
                actionId: 'retry',
            };
        default:
            return {
                code: 'unknown',
                message: 'Не удалось связаться с хранилищем. Попробуйте ещё раз.',
                actionLabel: 'Повторить',
                actionId: 'retry',
            };
    }
}

function classifyRawError(lower) {
    if (!lower) return 'unknown';
    if (
        lower === 'unauthorized' ||
        lower.includes('transport: unauthorized') ||
        lower.includes('401') ||
        lower.includes('expired_token') ||
        lower.includes('invalid_grant') ||
        lower.includes('не авториз') ||
        lower.includes('требуется вход') ||
        lower.includes('переподключ')
    ) {
        return 'unauthorized';
    }
    if (
        lower === 'forbidden' ||
        lower.includes('transport: forbidden') ||
        lower.includes('403') ||
        lower.includes('access_denied') ||
        lower.includes('нет доступа')
    ) {
        return 'forbidden';
    }
    if (
        lower === 'rate_limited' ||
        lower.includes('transport: rate limited') ||
        lower.includes('429') ||
        lower.includes('too many requests')
    ) {
        return 'rate_limited';
    }
    if (
        lower === 'quota_exceeded' ||
        lower.includes('transport: quota exceeded') ||
        lower.includes('507') ||
        lower.includes('insufficient storage') ||
        lower.includes('недостаточно места') ||
        lower.includes('закончилось')
    ) {
        return 'quota_exceeded';
    }
    if (
        lower === 'offline' ||
        lower.includes('transport: offline') ||
        lower.includes('no such host') ||
        lower.includes('connection refused') ||
        lower.includes('timed out') ||
        lower.includes('timeout') ||
        lower.includes('network') ||
        lower.includes('интернет')
    ) {
        return 'offline';
    }
    return 'unknown';
}

/**
 * Helper for tests to ensure no forbidden technical jargon leaks into user-facing strings.
 * @param {string} text
 */
export function containsTechnicalJargon(text) {
    const lower = String(text || '').toLowerCase();
    return TECHNICAL_JARGON_TERMS.some((term) => lower.includes(term));
}
