import { api } from '../api.js';
import { TRANSPORTS, mapSyncError } from './syncWizardState.js';
import { modalState, applyProfileUpdate, toast } from './syncModalState.js';
import { escapeAttr } from './syncModalFormat.js';
import { renderStep2Yandex, bindStep2YandexEvents } from './syncModalStep2Yandex.js';
import { renderStep2Direct, bindStep2DirectEvents } from './syncModalStep2Direct.js';
import {
    renderStep2GooglePublic,
    renderStep2GoogleLegacy,
    bindStep2GoogleEvents,
} from './syncModalStep2Google.js';

export function renderStep2Connect(w, profile, gst) {
    const tid = w.selectedTransport;
    const backBtn = `
        <div class="sync-step-nav">
            <button type="button" class="btn btn--small" id="sync-back-step1-btn">← Назад к выбору способа</button>
        </div>
    `;

    if (tid === TRANSPORTS.YANDEX || tid === TRANSPORTS.YANDEX_WEBDAV) {
        return renderStep2Yandex(w, profile, backBtn);
    }

    if (tid === TRANSPORTS.DIRECT) {
        return renderStep2Direct(w, profile, backBtn);
    }

    if (tid === TRANSPORTS.FOLDER) {
        return `
            ${backBtn}
            <section class="sync-card sync-card--surface">
                <div>
                    <div class="sync-account">Своя папка на компьютере</div>
                    <div class="sync-meta" style="margin-top: 4px;">
                        Укажите папку (например, каталог Syncthing, сетевой диск или флешку). Внутри автоматически создастся структура <code>Books/</code>.
                    </div>
                </div>

                <div class="sync-field">
                    <label for="folder-path-input">Путь к папке синхронизации</label>
                    <div class="sync-inline-row">
                        <input
                            type="text"
                            id="folder-path-input"
                            class="sync-input"
                            placeholder="Например, D:\\Sync\\MyReader"
                            value="${escapeAttr(modalState.folderInput)}"
                        />
                        <button type="button" class="btn btn--small" id="folder-browse-btn">Выбрать папку…</button>
                    </div>
                </div>

                <div class="sync-actions">
                    <button type="button" class="btn btn--primary" id="folder-connect-btn" ${w.authBusy ? 'disabled' : ''}>
                        ${w.authBusy ? 'Проверяем и подключаем…' : 'Проверить и подключить'}
                    </button>
                </div>
            </section>
        `;
    }

    // Google Drive public (drive.file)
    if (tid === TRANSPORTS.GDRIVE) {
        return renderStep2GooglePublic(w, backBtn);
    }

    // Google Drive (gdrive_legacy)
    return renderStep2GoogleLegacy(w, gst, backBtn);
}

export function bindStep2Events(root, ctx) {
    const { renderSyncModal, runProbeStep } = ctx;

    bindStep2YandexEvents(root, { renderSyncModal, runProbeStep });
    bindStep2DirectEvents(root, ctx);

    // Step 2: Folder
    root.querySelector('#folder-path-input')?.addEventListener('input', (e) => {
        modalState.folderInput = e.target.value;
    });
    root.querySelector('#folder-browse-btn')?.addEventListener('click', async () => {
        try {
            const selected = await api.selectSyncFolderDialog();
            if (selected) {
                modalState.folderInput = selected;
                renderSyncModal();
            }
        } catch (err) {
            toast(`Не удалось выбрать папку: ${err}`, true);
        }
    });
    root.querySelector('#folder-connect-btn')?.addEventListener('click', async () => {
        const inputEl = root.querySelector('#folder-path-input');
        const folderPath = (inputEl ? inputEl.value : modalState.folderInput || '').trim();
        modalState.folderInput = folderPath;
        if (!folderPath) {
            toast('Выберите папку для синхронизации', true);
            return;
        }
        modalState.wizard = { ...modalState.wizard, authBusy: true, error: null, notice: null };
        renderSyncModal();
        try {
            const prof = await api.selectSyncTransport(TRANSPORTS.FOLDER, folderPath);
            applyProfileUpdate(prof);
            modalState.wizard = { ...modalState.wizard, authBusy: false };
            await runProbeStep();
        } catch (err) {
            modalState.wizard = {
                ...modalState.wizard,
                authBusy: false,
                error: mapSyncError(String(err), TRANSPORTS.FOLDER),
                notice: { type: 'warn', text: String(err) },
            };
            if (modalState.open) renderSyncModal();
        }
    });

    bindStep2GoogleEvents(root, { renderSyncModal, runProbeStep });
}
