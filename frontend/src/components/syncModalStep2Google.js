import { api } from '../api.js';
import { state } from '../state.js';
import {
    TRANSPORTS,
    GDRIVE_FILE_SCOPE_NOTE,
    selectTransportInWizard,
    mapSyncError,
} from './syncWizardState.js';
import {
    modalState,
    applyStatusUpdate,
    applyProfileUpdate,
    toast,
} from './syncModalState.js';
import {
    truncateMiddle,
    escapeHtml,
    escapeAttr,
    tryAutoPopulateFromJSON,
} from './syncModalFormat.js';
import { renderFoldersSection } from './syncModalDriveBrowser.js';

export function renderStep2GooglePublic(w, backBtn) {
    const pst = modalState.gdrivePublicStatus || {};
    const hasClient = Boolean(pst.hasCredentials);
    return `
            ${backBtn}
            <section class="sync-card sync-card--surface">
                <div class="sync-card__top">
                    <div>
                        <div class="sync-account">Подключение Google Drive</div>
                        <div class="sync-meta" style="margin-top: 4px;">
                            ${escapeHtml(GDRIVE_FILE_SCOPE_NOTE)}
                        </div>
                    </div>
                    ${
                        pst.connected
                            ? `<span class="sync-badge sync-badge--ok"><span class="sync-dot sync-dot--ok"></span>${escapeHtml(pst.accountEmail || pst.accountName || 'Вход выполнен')}</span>`
                            : ''
                    }
                </div>

                ${
                    !hasClient
                        ? `<div class="sync-alert sync-alert--info">
                               Публичный вход Google в этой сборке не настроен. Войдите через расширенный режим (со своим файлом ключа и выбором папки) или выберите другой способ.
                           </div>
                           <div class="sync-actions">
                               <button type="button" class="btn btn--primary" id="gdrive-switch-legacy-btn">
                                   Открыть расширенный режим (свой ключ и выбор папки)
                               </button>
                           </div>`
                        : `<div class="sync-actions">
                               <button type="button" class="btn btn--primary" id="gdrive-public-connect-btn" ${w.authBusy ? 'disabled' : ''}>
                                   ${w.authBusy ? 'Ожидаем подтверждение…' : pst.connected ? 'Войти в другой аккаунт' : 'Войти через Google'}
                               </button>
                               ${
                                   w.authBusy
                                       ? `<button type="button" class="btn btn--small" id="gdrive-public-cancel-btn">Отменить</button>`
                                       : ''
                               }
                               ${
                                   pst.connected
                                       ? `<button type="button" class="btn btn--small" id="gdrive-public-probe-btn">Перейти к проверке →</button>`
                                       : ''
                               }
                           </div>
                           <div class="sync-actions" style="margin-top: 6px;">
                               <button type="button" class="btn btn--small" id="gdrive-switch-legacy-btn">
                                   Расширенный режим (свой ключ и выбор папки)
                               </button>
                           </div>`
                }
            </section>
        `;
}

export function renderStep2GoogleLegacy(w, gst, backBtn) {
    const canConnectDirectly = Boolean(gst.hasCredentials);
    return `
        ${backBtn}
        <section class="sync-card sync-card--surface">
            <div class="sync-card__top">
                <div>
                    <div class="sync-account">Подключение Google Drive</div>
                    <div class="sync-meta" style="margin-top: 4px;">
                        Удобно, если вы уже используете Google-аккаунт на компьютере и телефоне.
                    </div>
                </div>
                ${
                    gst.connected
                        ? `<span class="sync-badge sync-badge--ok"><span class="sync-dot sync-dot--ok"></span>${escapeHtml(gst.accountEmail || gst.accountName || 'Вход выполнен')}</span>`
                        : ''
                }
            </div>

            <div class="sync-actions">
                <button type="button" class="btn btn--primary sync-connect-trigger" ${w.authBusy ? 'disabled' : ''}>
                    ${w.authBusy ? 'Ожидаем подтверждение…' : gst.connected ? 'Войти в другой аккаунт' : 'Войти через Google'}
                </button>
                ${
                    w.authBusy
                        ? `<button type="button" class="btn btn--small" id="sync-cancel-auth-btn">Отменить</button>`
                        : ''
                }
                ${
                    gst.connected
                        ? `<button type="button" class="btn btn--small" id="gdrive-proceed-probe-btn">Перейти к проверке →</button>`
                        : ''
                }
            </div>

            ${
                !canConnectDirectly || w.advancedGDriveMode
                    ? renderGDriveSetupAndKeys(gst, w.advancedGDriveMode)
                    : `<details class="sync-details" ${modalState.credsOpen ? 'open' : ''}>
                           <summary>
                               <span>Ключи доступа и выбор папки</span>
                               <span class="sync-details__hint">${gst.hasCredentials ? 'Настроено' : 'Требуется файл ключа'}</span>
                           </summary>
                           <div class="sync-details__body">
                               ${renderGDriveSetupAndKeys(gst, true)}
                           </div>
                       </details>`
            }
            ${gst.connected && w.advancedGDriveMode ? renderFoldersSection(gst) : ''}
        </section>
    `;
}

function renderGDriveSetupAndKeys(gst, showManualFields) {
    const clientSummary = gst.hasCredentials
        ? `${escapeHtml(truncateMiddle(gst.clientId, 34))}${gst.hasClientSecret ? ' · ключ сохранён' : ''}`
        : 'Не настроен';
    return `
        <div class="sync-step-subblock">
            <div class="sync-meta">
                ${
                    gst.hasCredentials
                        ? `Ключ подключения загружен (<code>${clientSummary}</code>). Нажмите «Войти через Google».`
                        : 'Для Google Drive выберите скачанный файл ключа или выполните поиск в папке «Загрузки».'
                }
            </div>
            <div class="sync-actions">
                <button type="button" id="sync-auto-import-btn" class="btn btn--small" ${modalState.autoScanBusy ? 'disabled' : ''}>
                    ${modalState.autoScanBusy ? 'Поиск…' : 'Найти файл ключа в Загрузках'}
                </button>
                <button type="button" class="btn btn--small sync-import-json-trigger">
                    Выбрать файл ключа…
                </button>
            </div>
            ${
                showManualFields
                    ? `<div class="sync-field">
                           <label for="sync-client-id">Идентификатор приложения</label>
                           <input id="sync-client-id" class="sync-input" type="text"
                               placeholder="1234567890-xxxx.apps.googleusercontent.com (или вставьте весь JSON)"
                               value="${escapeAttr(gst.clientId || '')}" />
                       </div>
                       <div class="sync-field">
                           <label for="sync-client-secret">Секрет приложения</label>
                           <input id="sync-client-secret" class="sync-input" type="password"
                               placeholder="${gst.hasClientSecret ? '•••••••• (сохранён)' : 'GOCSPX-...'}"
                               value="" />
                       </div>
                       <div class="sync-actions">
                           <button type="button" id="sync-save-creds-btn" class="btn btn--small">Сохранить ключи</button>
                       </div>`
                    : ''
            }
        </div>
    `;
}

export function bindStep2GoogleEvents(root, { renderSyncModal, runProbeStep }) {
    root.querySelector('#gdrive-switch-legacy-btn')?.addEventListener('click', () => {
        modalState.wizard = selectTransportInWizard(modalState.wizard, TRANSPORTS.GDRIVE_LEGACY, {
            advancedMode: true,
        });
        renderSyncModal();
    });

    // Google Drive public (drive.file)
    root.querySelector('#gdrive-public-connect-btn')?.addEventListener('click', async () => {
        modalState.wizard = { ...modalState.wizard, authBusy: true, error: null, notice: null };
        renderSyncModal();
        try {
            await api.selectSyncTransport(TRANSPORTS.GDRIVE, '');
            const st = modalState.gdrivePublicStatus?.needsReconnect
                ? await api.reconnectGoogleDrivePublic()
                : await api.connectGoogleDrivePublic();
            modalState.gdrivePublicStatus = st;
            const prof = await api.getSyncProfile().catch(() => null);
            if (prof) applyProfileUpdate(prof);
            modalState.wizard = { ...modalState.wizard, authBusy: false };
            await runProbeStep();
        } catch (err) {
            modalState.wizard = {
                ...modalState.wizard,
                authBusy: false,
                error: mapSyncError(String(err), TRANSPORTS.GDRIVE),
            };
            if (modalState.open) renderSyncModal();
        }
    });
    root.querySelector('#gdrive-public-cancel-btn')?.addEventListener('click', async () => {
        await api.cancelGoogleDrivePublicAuth().catch(() => {});
        modalState.wizard = { ...modalState.wizard, authBusy: false };
        renderSyncModal();
    });
    root.querySelector('#gdrive-public-probe-btn')?.addEventListener('click', () => runProbeStep());

    // Google Drive legacy credentials & auth
    const clientIdInput = root.querySelector('#sync-client-id');
    const clientSecretInput = root.querySelector('#sync-client-secret');
    clientIdInput?.addEventListener('input', () => {
        const extracted = tryAutoPopulateFromJSON(clientIdInput.value);
        if (extracted) {
            clientIdInput.value = extracted.clientId;
            if (clientSecretInput && extracted.clientSecret) {
                clientSecretInput.value = extracted.clientSecret;
            }
            toast('Поля ключа заполнены из файла');
        }
    });

    root.querySelector('#sync-auto-import-btn')?.addEventListener('click', async () => {
        modalState.autoScanBusy = true;
        renderSyncModal();
        try {
            const res = await api.autoImportGDriveCredentials();
            if (res?.found && res.status) {
                applyStatusUpdate(res.status);
                modalState.wizard = {
                    ...modalState.wizard,
                    notice: { type: 'ok', text: `Файл ${res.fileName} найден и загружен. Нажмите «Войти через Google».` },
                };
            } else {
                modalState.wizard = {
                    ...modalState.wizard,
                    notice: { type: 'warn', text: 'Файл ключа не найден в «Загрузках» и на «Рабочем столе».' },
                };
            }
        } catch (err) {
            toast(`Ошибка поиска файла: ${err}`, true);
        } finally {
            modalState.autoScanBusy = false;
            if (modalState.open) renderSyncModal();
        }
    });

    root.querySelectorAll('.sync-import-json-trigger').forEach((btn) => {
        btn.addEventListener('click', async () => {
            try {
                const st = await api.importGDriveCredentialsDialog();
                applyStatusUpdate(st);
                if (st?.hasCredentials) {
                    modalState.wizard = {
                        ...modalState.wizard,
                        notice: { type: 'ok', text: 'Ключи подключения загружены. Нажмите «Войти через Google».' },
                    };
                    renderSyncModal();
                }
            } catch (err) {
                toast(`Ошибка импорта файла: ${err}`, true);
            }
        });
    });

    root.querySelector('#sync-save-creds-btn')?.addEventListener('click', async () => {
        let clientId = root.querySelector('#sync-client-id')?.value || '';
        let clientSecret = root.querySelector('#sync-client-secret')?.value || '';
        const extracted = tryAutoPopulateFromJSON(clientId);
        if (extracted) {
            clientId = extracted.clientId;
            if (!clientSecret && extracted.clientSecret) clientSecret = extracted.clientSecret;
        }
        try {
            const st = await api.saveGDriveCredentials(clientId, clientSecret);
            applyStatusUpdate(st);
            modalState.wizard = {
                ...modalState.wizard,
                notice: { type: 'ok', text: 'Ключи сохранены. Теперь нажмите «Войти через Google».' },
            };
            renderSyncModal();
        } catch (err) {
            toast(`Ошибка сохранения ключей: ${err}`, true);
        }
    });

    root.querySelectorAll('.sync-connect-trigger').forEach((btn) => {
        btn.addEventListener('click', async () => {
            if (!state.gdriveStatus?.hasCredentials) {
                try {
                    const autoRes = await api.autoImportGDriveCredentials();
                    if (autoRes?.found && autoRes.status) {
                        applyStatusUpdate(autoRes.status);
                    }
                } catch (_) {
                    // ignore
                }
            }
            if (!state.gdriveStatus?.hasCredentials) {
                modalState.wizard = {
                    ...modalState.wizard,
                    notice: { type: 'warn', text: 'Сначала выберите или найдите файл ключа Google Drive.' },
                };
                renderSyncModal();
                return;
            }
            modalState.wizard = { ...modalState.wizard, authBusy: true, error: null, notice: null };
            renderSyncModal();
            try {
                await api.selectSyncTransport(TRANSPORTS.GDRIVE_LEGACY, '');
                const st = state.gdriveStatus?.needsReconnect
                    ? await api.reconnectGoogleDrive()
                    : await api.connectGoogleDrive();
                applyStatusUpdate(st);
                const prof = await api.getSyncProfile().catch(() => null);
                if (prof) applyProfileUpdate(prof);
                modalState.wizard = { ...modalState.wizard, authBusy: false };
                await runProbeStep();
            } catch (err) {
                modalState.wizard = {
                    ...modalState.wizard,
                    authBusy: false,
                    error: mapSyncError(String(err), TRANSPORTS.GDRIVE_LEGACY),
                };
                if (modalState.open) renderSyncModal();
            }
        });
    });

    root.querySelector('#sync-cancel-auth-btn')?.addEventListener('click', async () => {
        await api.cancelGoogleDriveAuth().catch(() => {});
        modalState.wizard = { ...modalState.wizard, authBusy: false };
        renderSyncModal();
    });

    root.querySelector('#gdrive-proceed-probe-btn')?.addEventListener('click', () => runProbeStep());
}
