import { api } from '../api.js';
import {
    TRANSPORTS,
    YANDEX_APP_PASSWORD_NOTE,
    mapSyncError,
} from './syncWizardState.js';
import { modalState, applyProfileUpdate, toast } from './syncModalState.js';
import { escapeHtml, escapeAttr } from './syncModalFormat.js';

export function renderStep2Yandex(w, profile, backBtn) {
    const tid = w.selectedTransport;
    const yConnected =
        (profile.activeTransport === TRANSPORTS.YANDEX || profile.activeTransport === TRANSPORTS.YANDEX_WEBDAV) &&
        profile.connected;
    const appPassOpen = modalState.yandexAuthMode === 'app_password' || tid === TRANSPORTS.YANDEX_WEBDAV;
    const appPassFormHtml = `
            <div class="sync-meta">
                ${escapeHtml(YANDEX_APP_PASSWORD_NOTE)}
            </div>
            <div class="sync-actions">
                <button type="button" class="btn btn--small" id="yandex-open-app-passwords-btn">
                    Открыть страницу паролей Яндекса ↗
                </button>
            </div>
            <div class="sync-inline-row">
                <input
                    type="text"
                    id="yandex-app-login-input"
                    class="sync-input"
                    placeholder="Логин Яндекса (например, name@yandex.ru)..."
                    value="${escapeAttr(modalState.yandexAppLogin)}"
                />
            </div>
            <div class="sync-inline-row">
                <input
                    type="password"
                    id="yandex-app-password-input"
                    class="sync-input"
                    placeholder="Пароль приложения..."
                    value="${escapeAttr(modalState.yandexAppPassword)}"
                />
                <button type="button" class="btn btn--primary btn--small" id="yandex-submit-app-password-btn" ${w.authBusy ? 'disabled' : ''}>
                    ${w.authBusy ? 'Подключение…' : 'Подключить'}
                </button>
            </div>
        `;

    if (!profile.hasYandexClientId) {
        return `
                ${backBtn}
                <section class="sync-card sync-card--surface">
                    <div class="sync-card__top">
                        <div>
                            <div class="sync-account">Подключение Яндекс Диска</div>
                            <div class="sync-meta" style="margin-top: 4px;">
                                Вход по паролю приложения — данные сохраняются в папке MyReader на вашем Яндекс Диске.
                            </div>
                        </div>
                        ${
                            yConnected
                                ? `<div style="display:flex; gap:8px; align-items:center;">
                                       <span class="sync-badge sync-badge--ok"><span class="sync-dot sync-dot--ok"></span>Подключено</span>
                                       <button type="button" class="btn btn--small" id="yandex-proceed-probe-btn">Перейти к проверке →</button>
                                   </div>`
                                : ''
                        }
                    </div>
                    <div class="sync-step-subblock">
                        ${appPassFormHtml}
                    </div>
                </section>
            `;
    }

    return `
            ${backBtn}
            <section class="sync-card sync-card--surface">
                <div class="sync-card__top">
                    <div>
                        <div class="sync-account">Подключение Яндекс Диска</div>
                        <div class="sync-meta" style="margin-top: 4px;">
                            Приложение получит доступ только к своей папке на вашем Яндекс Диске и не увидит остальные файлы.
                        </div>
                    </div>
                    ${yConnected ? `<span class="sync-badge sync-badge--ok"><span class="sync-dot sync-dot--ok"></span>Подключено</span>` : ''}
                </div>

                <div class="sync-actions">
                    <button
                        type="button"
                        class="btn btn--primary"
                        id="yandex-start-auth-btn"
                        ${w.authBusy ? 'disabled' : ''}
                    >
                        ${w.authBusy ? 'Ожидаем подтверждение…' : yConnected ? 'Войти заново' : 'Войти через Яндекс'}
                    </button>
                    ${
                        w.authBusy
                            ? `<button type="button" class="btn btn--small" id="yandex-cancel-auth-btn">Отменить</button>`
                            : ''
                    }
                    ${
                        yConnected
                            ? `<button type="button" class="btn btn--small" id="yandex-proceed-probe-btn">Перейти к проверке →</button>`
                            : ''
                    }
                </div>

                ${
                    modalState.yandexDevice?.user_code
                        ? `<div class="sync-alert sync-alert--info">
                               Откройте страницу Яндекса и введите код: <strong class="sync-user-code">${escapeHtml(modalState.yandexDevice.user_code)}</strong>
                           </div>`
                        : ''
                }

                <details class="sync-details" ${modalState.yandexAuthMode === 'code' ? 'open' : ''}>
                    <summary>
                        <span>Войти с помощью кода подтверждения</span>
                        <span class="sync-details__hint">Запасной способ через страницу Яндекса</span>
                    </summary>
                    <div class="sync-details__body">
                        <div class="sync-meta">
                            Нажмите «Открыть страницу входа», подтвердите доступ и скопируйте код со страницы сюда.
                        </div>
                        <div class="sync-actions">
                            <button type="button" class="btn btn--small" id="yandex-open-code-url-btn">
                                Открыть страницу входа ↗
                            </button>
                        </div>
                        <div class="sync-inline-row">
                            <input
                                type="text"
                                id="yandex-code-input"
                                class="sync-input"
                                placeholder="Введите код подтверждения..."
                                value="${escapeAttr(modalState.yandexCodeInput)}"
                            />
                            <button type="button" class="btn btn--primary btn--small" id="yandex-submit-code-btn">
                                Подтвердить
                            </button>
                        </div>
                    </div>
                </details>

                <details class="sync-details" id="yandex-app-password-details" ${appPassOpen ? 'open' : ''}>
                    <summary>
                        <span>Войти по паролю приложения</span>
                        <span class="sync-details__hint">Запасной способ без окна браузера</span>
                    </summary>
                    <div class="sync-details__body">
                        ${appPassFormHtml}
                    </div>
                </details>
            </section>
        `;
}

export function bindStep2YandexEvents(root, { renderSyncModal, runProbeStep }) {
    root.querySelector('#yandex-start-auth-btn')?.addEventListener('click', async () => {
        modalState.wizard = { ...modalState.wizard, authBusy: true, error: null, notice: null };
        modalState.yandexDevice = null;
        renderSyncModal();
        try {
            const prof = await api.selectSyncTransport(TRANSPORTS.YANDEX, '');
            applyProfileUpdate(prof);
            const dev = await api.startYandexDeviceAuth();
            modalState.yandexDevice = dev;
            renderSyncModal();
            await api.pollYandexDeviceAuth(dev.device_code, dev.interval || 5);
            const updated = await api.getSyncProfile();
            applyProfileUpdate(updated);
            modalState.yandexDevice = null;
            modalState.wizard = { ...modalState.wizard, authBusy: false };
            await runProbeStep();
        } catch (err) {
            const msg = String(err || '');
            modalState.wizard = {
                ...modalState.wizard,
                authBusy: false,
                error: msg.toLowerCase().includes('context canceled')
                    ? null
                    : mapSyncError(msg, TRANSPORTS.YANDEX),
            };
            if (modalState.open) renderSyncModal();
        }
    });

    root.querySelector('#yandex-cancel-auth-btn')?.addEventListener('click', async () => {
        await api.cancelYandexAuth().catch(() => {});
        modalState.yandexDevice = null;
        modalState.wizard = { ...modalState.wizard, authBusy: false };
        renderSyncModal();
    });

    root.querySelector('#yandex-proceed-probe-btn')?.addEventListener('click', () => runProbeStep());

    root.querySelector('#yandex-open-code-url-btn')?.addEventListener('click', async () => {
        modalState.yandexAuthMode = 'code';
        try {
            const info = await api.getYandexAuthorizeURL();
            modalState.yandexPkceVerifier = info?.verifier || '';
            modalState.wizard = {
                ...modalState.wizard,
                notice: { type: 'info', text: 'Страница входа открыта в браузере. Введите полученный код ниже.' },
            };
            renderSyncModal();
        } catch (err) {
            modalState.wizard = { ...modalState.wizard, error: mapSyncError(String(err), TRANSPORTS.YANDEX) };
            renderSyncModal();
        }
    });

    root.querySelector('#yandex-code-input')?.addEventListener('input', (e) => {
        modalState.yandexCodeInput = e.target.value;
    });

    root.querySelector('#yandex-submit-code-btn')?.addEventListener('click', async () => {
        const code = (modalState.yandexCodeInput || '').trim();
        if (!code) {
            toast('Введите код подтверждения', true);
            return;
        }
        modalState.wizard = { ...modalState.wizard, authBusy: true, error: null };
        renderSyncModal();
        try {
            await api.selectSyncTransport(TRANSPORTS.YANDEX, '');
            await api.completeYandexCodeAuth(code, modalState.yandexPkceVerifier || '');
            const updated = await api.getSyncProfile();
            applyProfileUpdate(updated);
            modalState.yandexCodeInput = '';
            modalState.yandexPkceVerifier = '';
            modalState.wizard = { ...modalState.wizard, authBusy: false };
            await runProbeStep();
        } catch (err) {
            modalState.wizard = {
                ...modalState.wizard,
                authBusy: false,
                error: mapSyncError(String(err), TRANSPORTS.YANDEX),
            };
            if (modalState.open) renderSyncModal();
        }
    });

    root.querySelector('#yandex-app-password-details')?.addEventListener('toggle', (e) => {
        if (e.currentTarget.open) {
            modalState.yandexAuthMode = 'app_password';
        } else if (modalState.yandexAuthMode === 'app_password') {
            modalState.yandexAuthMode = 'auto';
        }
    });

    root.querySelector('#yandex-open-app-passwords-btn')?.addEventListener('click', () => {
        api.openExternalURL('https://id.yandex.ru/security/app-passwords');
    });

    root.querySelector('#yandex-app-login-input')?.addEventListener('input', (e) => {
        modalState.yandexAppLogin = e.target.value;
    });

    root.querySelector('#yandex-app-password-input')?.addEventListener('input', (e) => {
        modalState.yandexAppPassword = e.target.value;
    });

    root.querySelector('#yandex-submit-app-password-btn')?.addEventListener('click', async () => {
        const login = (modalState.yandexAppLogin || '').trim();
        const appPassword = (modalState.yandexAppPassword || '').trim();
        if (!login || !appPassword) {
            toast('Введите логин и пароль приложения Яндекс Диска', true);
            return;
        }
        modalState.wizard = { ...modalState.wizard, authBusy: true, error: null };
        renderSyncModal();
        try {
            const updated = await api.connectYandexWebDAV(login, appPassword);
            applyProfileUpdate(updated);
            modalState.yandexAppPassword = '';
            modalState.wizard = {
                ...modalState.wizard,
                selectedTransport: TRANSPORTS.YANDEX_WEBDAV,
                authBusy: false,
            };
            await runProbeStep();
        } catch (err) {
            modalState.wizard = {
                ...modalState.wizard,
                authBusy: false,
                error: mapSyncError(String(err), TRANSPORTS.YANDEX_WEBDAV),
            };
            if (modalState.open) renderSyncModal();
        }
    });
}
