import { api } from '../api.js';
import { WIZARD_STEPS, setWizardStep, formatFreeSpace } from './syncWizardState.js';
import { modalState, applyProfileUpdate } from './syncModalState.js';
import { escapeHtml } from './syncModalFormat.js';

export function renderStep3Probe(w) {
    const probe = w.probeResult;
    const freeLabel = probe?.ok && probe?.quotaKnown && probe?.freeBytes >= 0 ? formatFreeSpace(probe.freeBytes) : '';
    const statusLine = w.probeBusy
        ? 'Проверяем связь, структуру папок и пробную запись…'
        : probe?.ok
          ? `Подключено${freeLabel ? ` • Свободно ${freeLabel}` : ''}`
          : 'Проверка ещё не пройдена';

    const stepLabels = {
        ping: 'Связь с хранилищем',
        ensure_dir: 'Подготовка папок библиотеки',
        put: 'Пробная запись файла',
        open: 'Пробное чтение файла',
        move: 'Перемещение в архив',
        delete: 'Очистка пробного файла',
    };

    return `
        <div class="sync-step-nav">
            <button type="button" class="btn btn--small" id="sync-back-step2-btn">← Назад</button>
        </div>

        <section class="sync-card sync-card--surface">
            <div class="sync-card__top">
                <div>
                    <div class="sync-status-row">
                        <span class="sync-badge ${probe?.ok ? 'sync-badge--ok' : ''}">
                            <span class="sync-dot ${probe?.ok ? 'sync-dot--ok' : ''}"></span>
                            ${escapeHtml(statusLine)}
                        </span>
                    </div>
                    <div class="sync-meta" style="margin-top: 6px;">
                        «Пробный шар» проверяет, что приложение сможет без потерь сохранять книги, позиции и заметки.
                    </div>
                </div>
                <button type="button" class="btn btn--small" id="sync-run-probe-btn" ${w.probeBusy ? 'disabled' : ''}>
                    ${w.probeBusy ? 'Проверка…' : 'Проверить ещё раз'}
                </button>
            </div>

            ${
                probe?.steps?.length
                    ? `<div class="sync-probe-list">
                           ${probe.steps
                               .map(
                                   (s) => `
                               <div class="sync-probe-row ${s.ok ? 'sync-probe-row--ok' : 'sync-probe-row--fail'}">
                                   <span>${s.ok ? '✓' : '✕'}</span>
                                   <span>${escapeHtml(stepLabels[s.name] || s.name)}</span>
                               </div>`
                               )
                               .join('')}
                       </div>`
                    : ''
            }
        </section>

        <section class="sync-card sync-card--surface">
            <div class="sync-account">Что синхронизировать</div>
            <label class="sync-check">
                <input type="checkbox" id="contour-sync-metadata" ${w.syncMetadata ? 'checked' : ''} />
                <span>Синхронизировать прогресс, цитаты и словарь</span>
            </label>
            <label class="sync-check">
                <input type="checkbox" id="contour-sync-books" ${w.syncBookFiles ? 'checked' : ''} />
                <span>Синхронизировать файлы книг</span>
            </label>

            <div class="sync-actions" style="margin-top: 4px;">
                <button type="button" class="btn btn--primary" id="sync-finish-wizard-btn" ${w.probeBusy ? 'disabled' : ''}>
                    Готово
                </button>
            </div>
        </section>
    `;
}

export function bindStep3Events(root, { renderSyncModal, runProbeStep }) {
    root.querySelector('#sync-run-probe-btn')?.addEventListener('click', () => runProbeStep());
    root.querySelector('#sync-finish-wizard-btn')?.addEventListener('click', async () => {
        const prof = await api.getSyncProfile().catch(() => null);
        if (prof) applyProfileUpdate(prof);
        modalState.wizard = setWizardStep(modalState.wizard, WIZARD_STEPS.MANAGE);
        renderSyncModal();
    });
}
