import { api } from '../api.js';
import { state } from '../state.js';
import { renderArchivistBanner } from './archivistSync.js';
import {
    WIZARD_STEPS,
    TRANSPORTS,
    CHANGE_TRANSPORT_WARNING,
    GDRIVE_FILE_SCOPE_NOTE,
    GDRIVE_LEGACY_MIGRATION_NOTE,
    createWizardState,
    setWizardStep,
    requestChangeTransport,
    cancelChangeTransport,
    confirmChangeTransport,
    mapSyncError,
} from './syncWizardState.js';
import { modalState, applyProfileUpdate, toast } from './syncModalState.js';
import {
    formatTime,
    formatDateTime,
    escapeHtml,
    escapeAttr,
} from './syncModalFormat.js';
import { renderFoldersSection } from './syncModalDriveBrowser.js';

export function renderStep4Manage(w, profile, gst) {
    const isBusy =
        modalState.syncBusy ||
        Boolean(state.syncBanner?.visible && state.syncBanner.phase !== 'done' && state.syncBanner.phase !== 'error');
    const qLen = (state.syncQueue || []).length;
    const lastSyncText = profile.lastSyncAt > 0 ? `Последняя синхронизация: ${formatDateTime(profile.lastSyncAt)}` : 'Синхронизация ещё не запускалась';

    return `
        <section class="sync-card">
            <div class="sync-card__top">
                <div>
                    <div class="sync-status-row">
                        <span class="sync-badge ${profile.connected ? 'sync-badge--ok' : 'sync-badge--warn'}">
                            <span class="sync-dot ${profile.connected ? 'sync-dot--ok' : 'sync-dot--warn'}"></span>
                            ${profile.connected ? 'Подключено' : 'Требуется вход'}
                        </span>
                        <span class="sync-account">${escapeHtml(profile.displayName || 'Хранилище')}</span>
                    </div>
                    <div class="sync-meta" style="margin-top: 6px;">
                        ${profile.accountLabel ? `${escapeHtml(profile.accountLabel)} · ` : ''}${escapeHtml(lastSyncText)}
                        ${qLen > 0 ? `<span class="sync-queue-pill">Ожидает сети: ${qLen}</span>` : ''}
                    </div>
                </div>
                <div class="sync-actions">
                    ${
                        isBusy
                            ? `<button type="button" id="sync-cancel-now-btn" class="btn btn--small">Остановить</button>`
                            : ''
                    }
                    <button type="button" id="sync-run-now-btn" class="btn btn--primary btn--small" ${isBusy || !profile.connected ? 'disabled' : ''}>
                        ${isBusy ? 'Синхронизация…' : '↻ Синхронизировать сейчас'}
                    </button>
                </div>
            </div>

            ${state.syncBanner?.visible ? renderArchivistBanner(state.syncBanner) : ''}

            <div class="sync-actions">
                <button type="button" id="sync-verify-probe-btn" class="btn btn--small" ${w.probeBusy ? 'disabled' : ''}>
                    ${w.probeBusy ? 'Проверка…' : 'Проверить хранилище'}
                </button>
                <button type="button" id="sync-change-method-btn" class="btn btn--small">
                    Сменить способ
                </button>
                <button type="button" id="sync-disconnect-active-btn" class="btn btn--small btn--danger-outline">
                    Отключить
                </button>
            </div>

            ${
                w.changeConfirmOpen
                    ? `<div class="sync-alert sync-alert--warn" style="display:flex; flex-direction:column; gap:8px;">
                           <span>${escapeHtml(CHANGE_TRANSPORT_WARNING)}</span>
                           <div class="sync-actions">
                               <button type="button" class="btn btn--primary btn--small" id="sync-confirm-change-btn">Выбрать другой способ</button>
                               <button type="button" class="btn btn--small" id="sync-cancel-change-btn">Отмена</button>
                           </div>
                       </div>`
                    : ''
            }
        </section>

        <section class="sync-card sync-card--surface">
            <div class="sync-account">Параметры синхронизации</div>
            <label class="sync-check">
                <input type="checkbox" id="contour-sync-metadata" ${w.syncMetadata ? 'checked' : ''} />
                <span>Синхронизировать прогресс, цитаты и словарь</span>
            </label>
            <label class="sync-check">
                <input type="checkbox" id="contour-sync-books" ${w.syncBookFiles ? 'checked' : ''} />
                <span>Синхронизировать файлы книг</span>
            </label>
            ${
                profile.activeTransport === TRANSPORTS.DIRECT
                    ? `<label class="sync-check">
                           <input type="checkbox" id="direct-lan-enabled-toggle" ${profile.directLanEnabled ? 'checked' : ''} />
                           <span>Принимать подключения в локальной сети (пока открыт «Источник»)</span>
                       </label>`
                    : ''
            }
        </section>

        ${profile.activeTransport === TRANSPORTS.DIRECT ? renderDirectManageCard(profile) : ''}
        ${
            profile.activeTransport !== TRANSPORTS.DIRECT && profile.directHubHasData
                ? `<section class="sync-card sync-card--surface">
                       <div class="sync-card__top">
                           <div>
                               <div class="sync-account">Кэш прямой связи</div>
                               <div class="sync-meta">Остался локальный кэш прямой связи (<code>data/sync_hub/</code>). Основная библиотека не затрагивается.</div>
                           </div>
                           <button type="button" class="btn btn--small" id="direct-clear-hub-btn">Очистить локальный кэш</button>
                       </div>
                   </section>`
                : ''
        }
        ${renderSyncPreferencesCard()}
        ${profile.activeTransport === TRANSPORTS.GDRIVE_LEGACY ? renderGDriveMigrationCard() : ''}
        ${profile.activeTransport === TRANSPORTS.GDRIVE_LEGACY ? renderGDriveAdvancedDetails(gst) : ''}
        ${renderSyncEventsCard()}
    `;
}

function renderGDriveMigrationCard() {
    const pst = modalState.gdrivePublicStatus || {};
    const hasPublic = Boolean(pst.hasCredentials);
    return `
        <section class="sync-card sync-card--surface">
            <div class="sync-card__top">
                <div>
                    <div class="sync-account">Перейти на упрощённый Google Drive</div>
                    <div class="sync-meta" style="margin-top: 4px;">
                        ${escapeHtml(GDRIVE_FILE_SCOPE_NOTE)}
                    </div>
                </div>
            </div>
            ${
                modalState.migrateConfirmOpen
                    ? `<div class="sync-alert sync-alert--warn">
                           ${escapeHtml(GDRIVE_LEGACY_MIGRATION_NOTE)}
                       </div>
                       <div class="sync-actions">
                           <button type="button" class="btn btn--primary btn--small" id="gdrive-confirm-migrate-btn" ${modalState.migrateBusy || !hasPublic ? 'disabled' : ''}>
                               ${modalState.migrateBusy ? 'Переключение…' : pst.connected ? 'Создать MyReader/Books и перейти' : 'Войти через Google и перейти'}
                           </button>
                           <button type="button" class="btn btn--small" id="gdrive-cancel-migrate-btn">Отмена</button>
                       </div>`
                    : `<div class="sync-actions">
                           <button type="button" class="btn btn--small" id="gdrive-start-migrate-btn" ${!hasPublic ? 'disabled' : ''}>
                               Перейти на упрощённый режим
                           </button>
                           ${
                               !hasPublic
                                   ? `<span class="sync-meta">Недоступно в сборке без встроенного ключа Google.</span>`
                                   : ''
                           }
                       </div>`
            }
        </section>
    `;
}

function renderDirectManageCard(profile) {
    const devices = modalState.directStatus?.pairedDevices || profile.pairedDevices || [];
    const hubHasData = Boolean(modalState.directStatus?.hubHasData || profile.directHubHasData);
    return `
        <section class="sync-card sync-card--surface">
            <div class="sync-card__top">
                <div>
                    <div class="sync-account">Сопряжённые телефоны</div>
                    <div class="sync-meta">Синхронизация работает, когда компьютер включён, «Источник» запущен и оба устройства в одной домашней сети Wi-Fi.</div>
                </div>
                <div class="sync-actions">
                    <button type="button" class="btn btn--small" id="direct-add-device-btn">+ Добавить телефон</button>
                    ${
                        hubHasData
                            ? `<button type="button" class="btn btn--small" id="direct-clear-hub-btn">Очистить локальный кэш</button>`
                            : ''
                    }
                </div>
            </div>
            ${
                devices.length === 0
                    ? `<div class="sync-meta">Нет сопряжённых устройств. Нажмите «+ Добавить телефон», чтобы показать QR-код.</div>`
                    : `<div class="sync-device-list">
                           ${devices
                               .map(
                                   (d) => `
                               <div class="sync-device-row">
                                   <div class="sync-device-row__meta">
                                       <span class="sync-device-row__name">${escapeHtml(d.name || 'Телефон')}</span>
                                       <span class="sync-device-row__sub">${d.pairedAtMs ? `Подключён ${escapeHtml(formatDateTime(d.pairedAtMs))}` : ''}</span>
                                   </div>
                                   <button type="button" class="btn btn--small btn--danger-outline direct-revoke-btn" data-device-id="${escapeAttr(d.deviceId)}">
                                       Отозвать
                                   </button>
                               </div>`
                               )
                               .join('')}
                       </div>`
            }
        </section>
    `;
}

function renderGDriveAdvancedDetails(gst) {
    return `
        <details class="sync-details">
            <summary>
                <span>Папка и сопоставление книг на Google Диске</span>
                <span class="sync-details__hint">${escapeHtml(gst.booksFolderPath || gst.booksFolderName || 'Автоматически')}</span>
            </summary>
            <div class="sync-details__body">
                ${renderFoldersSection(gst)}
            </div>
        </details>
    `;
}

function renderSyncPreferencesCard() {
    const p = state.syncPrefs || {};
    return `
        <details class="sync-details" id="sync-prefs-details">
            <summary>
                <span>Настройки автосинхронизации</span>
                <span class="sync-details__hint">${p.autoDownloadMode === 'all' ? 'Скачивать все' : p.autoDownloadMode === 'manual' ? 'Вручную' : 'Только с закладкой'}</span>
            </summary>
            <div class="sync-details__body">
                <label class="sync-check">
                    <input type="checkbox" id="pref-auto-startup" ${p.autoSyncOnStartup ? 'checked' : ''} />
                    <span>Синхронизировать библиотеку и закладки при запуске</span>
                </label>
                <label class="sync-check">
                    <input type="checkbox" id="pref-auto-open" ${p.autoSyncOnBookOpen ? 'checked' : ''} />
                    <span>Проверять свежую позицию при открытии книги</span>
                </label>
                <label class="sync-check">
                    <input type="checkbox" id="pref-auto-close" ${p.autoSyncOnBookClose ? 'checked' : ''} />
                    <span>Отправлять позицию при закрытии книги</span>
                </label>
                <label class="sync-check">
                    <input type="checkbox" id="pref-auto-upload" ${p.autoUploadLocalBooks ? 'checked' : ''} />
                    <span>Автоматически выгружать новые книги с компьютера</span>
                </label>
                <div class="sync-field">
                    <label for="pref-download-mode">Скачивание новых книг из хранилища</label>
                    <select id="pref-download-mode" class="sync-input">
                        <option value="po_only" ${p.autoDownloadMode === 'po_only' ? 'selected' : ''}>Только книги, которые уже читаются на телефоне</option>
                        <option value="all" ${p.autoDownloadMode === 'all' ? 'selected' : ''}>Скачивать все новые книги автоматически</option>
                        <option value="manual" ${p.autoDownloadMode === 'manual' ? 'selected' : ''}>Только вручную по клику на карточку</option>
                    </select>
                </div>
            </div>
        </details>
    `;
}

function renderSyncEventsCard() {
    const events = (state.syncEvents || []).slice(0, 20);
    return `
        <section class="sync-card sync-card--surface">
            <div class="sync-card__top">
                <div>
                    <div class="sync-account">Журнал синхронизации</div>
                    <div class="sync-meta">Последние ${events.length} событий.</div>
                </div>
                <div class="sync-actions">
                    <button type="button" id="sync-refresh-log-btn" class="btn btn--small">Обновить</button>
                </div>
            </div>
            ${
                events.length === 0
                    ? `<div class="sync-meta">Событий синхронизации пока нет.</div>`
                    : `<div class="sync-log-list">
                           ${events
                               .map((ev) => {
                                   const ts = ev.createdAt ? formatTime(ev.createdAt) : '';
                                   const tag = ev.kind || 'sync';
                                   return `
                                       <div class="sync-log-row sync-log-row--${escapeAttr(ev.level || 'info')}">
                                           <span class="sync-log-row__time">${escapeHtml(ts)}</span>
                                           <span class="sync-log-row__tag">${escapeHtml(tag)}</span>
                                           <span class="sync-log-row__msg">
                                               ${ev.bookTitle ? `<strong>${escapeHtml(ev.bookTitle)}</strong> — ` : ''}${escapeHtml(ev.message)}
                                           </span>
                                       </div>
                                   `;
                               })
                               .join('')}
                       </div>`
            }
        </section>
    `;
}

export function bindStep4Events(root, { renderSyncModal, runProbeStep, startDirectPairingSession }) {
    // Explicit migration gdrive_legacy -> gdrive
    root.querySelector('#gdrive-start-migrate-btn')?.addEventListener('click', () => {
        modalState.migrateConfirmOpen = true;
        renderSyncModal();
    });
    root.querySelector('#gdrive-cancel-migrate-btn')?.addEventListener('click', () => {
        modalState.migrateConfirmOpen = false;
        renderSyncModal();
    });
    root.querySelector('#gdrive-confirm-migrate-btn')?.addEventListener('click', async () => {
        modalState.migrateBusy = true;
        renderSyncModal();
        try {
            let pst = modalState.gdrivePublicStatus;
            if (!pst?.connected) {
                pst = await api.connectGoogleDrivePublic();
                modalState.gdrivePublicStatus = pst;
            }
            const prof = await api.migrateGDriveLegacyToPublic();
            applyProfileUpdate(prof);
            modalState.migrateConfirmOpen = false;
            modalState.migrateBusy = false;
            modalState.wizard = {
                ...modalState.wizard,
                selectedTransport: TRANSPORTS.GDRIVE,
                notice: { type: 'ok', text: 'Создана папка MyReader/Books. Старая папка на Google Диске не затронута.' },
            };
            await runProbeStep();
        } catch (err) {
            modalState.migrateBusy = false;
            modalState.wizard = {
                ...modalState.wizard,
                error: mapSyncError(String(err), TRANSPORTS.GDRIVE),
            };
            if (modalState.open) renderSyncModal();
        }
    });

    root.querySelector('#sync-verify-probe-btn')?.addEventListener('click', () => runProbeStep());

    root.querySelector('#direct-lan-enabled-toggle')?.addEventListener('change', async (e) => {
        const enabled = Boolean(e.currentTarget.checked);
        try {
            const dst = await api.setDirectLanEnabled(enabled);
            modalState.directStatus = dst;
            const prof = await api.getSyncProfile().catch(() => null);
            if (prof) applyProfileUpdate(prof);
            toast(enabled ? 'Приём подключений в локальной сети включён' : 'Приём подключений отключён');
            renderSyncModal();
        } catch (err) {
            toast(`Ошибка переключения локального сервера: ${err}`, true);
        }
    });

    root.querySelector('#direct-add-device-btn')?.addEventListener('click', async () => {
        modalState.wizard = setWizardStep(modalState.wizard, WIZARD_STEPS.CONNECT);
        renderSyncModal();
        await startDirectPairingSession();
    });

    root.querySelectorAll('.direct-revoke-btn').forEach((btn) => {
        btn.addEventListener('click', async () => {
            const devId = btn.dataset.deviceId;
            if (!devId) return;
            try {
                const dst = await api.revokeDirectDevice(devId);
                modalState.directStatus = dst;
                const prof = await api.getSyncProfile().catch(() => null);
                if (prof) applyProfileUpdate(prof);
                toast('Доступ устройства отозван');
                renderSyncModal();
            } catch (err) {
                toast(`Ошибка отзыва доступа: ${err}`, true);
            }
        });
    });

    // Manage actions
    root.querySelector('#sync-change-method-btn')?.addEventListener('click', () => {
        modalState.wizard = requestChangeTransport(modalState.wizard);
        renderSyncModal();
    });
    root.querySelector('#sync-cancel-change-btn')?.addEventListener('click', () => {
        modalState.wizard = cancelChangeTransport(modalState.wizard);
        renderSyncModal();
    });
    root.querySelector('#sync-confirm-change-btn')?.addEventListener('click', () => {
        modalState.wizard = confirmChangeTransport(modalState.wizard);
        renderSyncModal();
    });

    root.querySelector('#sync-disconnect-active-btn')?.addEventListener('click', async () => {
        try {
            const prof = await api.disconnectActiveTransport();
            applyProfileUpdate(prof);
            modalState.wizard = createWizardState({ platform: 'pc', profile: prof });
            modalState.wizard.notice = { type: 'info', text: 'Хранилище отключено. Локальная библиотека сохранена.' };
            toast('Хранилище отключено');
            renderSyncModal();
        } catch (err) {
            toast(`Ошибка отключения: ${err}`, true);
        }
    });

    root.querySelector('#sync-cancel-now-btn')?.addEventListener('click', async () => {
        await api.cancelSyncNow().catch(() => {});
        toast('Остановка синхронизации — уже скачанные книги сохранены');
    });

    root.querySelector('#sync-run-now-btn')?.addEventListener('click', async () => {
        modalState.syncBusy = true;
        modalState.wizard = { ...modalState.wizard, error: null };
        renderSyncModal();
        try {
            const sum = await api.syncNow();
            const [prof, events, queue] = await Promise.all([
                api.getSyncProfile().catch(() => null),
                api.getSyncEvents(20).catch(() => []),
                api.getSyncQueue().catch(() => []),
            ]);
            if (prof) applyProfileUpdate(prof);
            state.syncEvents = events || [];
            state.syncQueue = queue || [];
            modalState.wizard = {
                ...modalState.wizard,
                notice: {
                    type: 'ok',
                    text: `Синхронизация завершена: скачано ${sum.downloaded}, выгружено ${sum.uploaded}, позиции ↙${sum.positionsPulled} ↗${sum.positionsPushed}.`,
                },
            };
            toast('Синхронизация завершена');
        } catch (err) {
            modalState.wizard = {
                ...modalState.wizard,
                error: mapSyncError(String(err), state.syncProfile?.activeTransport || modalState.wizard.selectedTransport),
            };
            toast(`Ошибка синхронизации: ${err}`, true);
        } finally {
            modalState.syncBusy = false;
            if (modalState.open) renderSyncModal();
        }
    });

    const savePrefsFromUI = async () => {
        const nextPrefs = {
            autoSyncOnStartup: Boolean(root.querySelector('#pref-auto-startup')?.checked),
            autoSyncOnBookOpen: Boolean(root.querySelector('#pref-auto-open')?.checked),
            autoSyncOnBookClose: Boolean(root.querySelector('#pref-auto-close')?.checked),
            autoUploadLocalBooks: Boolean(root.querySelector('#pref-auto-upload')?.checked),
            autoDownloadMode: root.querySelector('#pref-download-mode')?.value || 'po_only',
        };
        try {
            state.syncPrefs = await api.saveSyncPreferences(nextPrefs);
            toast('Настройки автосинхронизации сохранены');
        } catch (err) {
            toast(`Ошибка сохранения настроек: ${err}`, true);
        }
    };
    ['#pref-auto-startup', '#pref-auto-open', '#pref-auto-close', '#pref-auto-upload', '#pref-download-mode'].forEach((sel) => {
        root.querySelector(sel)?.addEventListener('change', savePrefsFromUI);
    });

    root.querySelector('#sync-refresh-log-btn')?.addEventListener('click', async () => {
        try {
            const [events, queue] = await Promise.all([
                api.getSyncEvents(20).catch(() => []),
                api.getSyncQueue().catch(() => []),
            ]);
            state.syncEvents = events || [];
            state.syncQueue = queue || [];
            renderSyncModal();
        } catch (_) {
            // ignore
        }
    });
}
