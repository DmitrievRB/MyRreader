import { api } from '../api.js';
import {
    TRANSPORTS,
    STORAGE_PRIVACY_NOTE,
    getStep1TransportOptions,
    selectTransportInWizard,
} from './syncWizardState.js';
import { modalState, applyProfileUpdate } from './syncModalState.js';
import { escapeHtml, escapeAttr } from './syncModalFormat.js';

export function renderStepper(currentStep) {
    const labels = [
        { num: 1, title: 'Выбор' },
        { num: 2, title: 'Вход' },
        { num: 3, title: 'Проверка' },
        { num: 4, title: 'Управление' },
    ];
    return `
        <div class="sync-stepper" aria-label="Шаги подключения">
            ${labels
                .map((s) => {
                    const cls =
                        s.num === currentStep
                            ? 'sync-stepper__item sync-stepper__item--active'
                            : s.num < currentStep
                              ? 'sync-stepper__item sync-stepper__item--done'
                              : 'sync-stepper__item';
                    return `<span class="${cls}"><span class="sync-stepper__num">${s.num < currentStep ? '✓' : s.num}</span>${s.title}</span>`;
                })
                .join('')}
        </div>
    `;
}

export function renderWizardErrorBanner(err) {
    if (!err) return '';
    return `
        <div class="sync-alert sync-alert--warn sync-error-row">
            <span>${escapeHtml(err.message)}</span>
            ${
                err.actionLabel
                    ? `<button type="button" class="btn btn--small btn--primary" id="sync-error-action-btn" data-action="${escapeAttr(err.actionId)}">${escapeHtml(err.actionLabel)}</button>`
                    : ''
            }
        </div>
    `;
}

export function renderNoticeBanner(notice) {
    if (!notice?.text) return '';
    const cls =
        notice.type === 'ok'
            ? 'sync-alert--ok'
            : notice.type === 'warn'
              ? 'sync-alert--warn'
              : 'sync-alert--info';
    return `<div class="sync-alert ${cls}">${escapeHtml(notice.text)}</div>`;
}

export function renderStep1Choose(w, profile = {}) {
    const { primary } = getStep1TransportOptions({ platform: 'pc' });
    return `
        <section class="sync-card sync-card--surface">
            <div>
                <div class="sync-account">Выберите, где хранить библиотеку и заметки</div>
                <div class="sync-meta" style="margin-top: 4px;">
                    Через выбранное хранилище книги, позиции чтения, цитаты и словарь будут обновляться на компьютере и телефоне.
                </div>
            </div>

            <div class="sync-transport-list">
                ${primary.map((opt) => renderTransportCard(opt)).join('')}
            </div>

            ${
                profile?.directHubHasData
                    ? `<div class="sync-alert sync-alert--info sync-error-row">
                           <span>В папке прямой связи (<code>data/sync_hub/</code>) остался локальный кэш.</span>
                           <button type="button" class="btn btn--small" id="direct-clear-hub-btn">Очистить кэш</button>
                       </div>`
                    : ''
            }

            <div class="sync-privacy-note">${escapeHtml(STORAGE_PRIVACY_NOTE)}</div>
        </section>
    `;
}

function renderTransportCard(opt) {
    const isStub = !opt.enabled;
    return `
        <button
            type="button"
            class="sync-transport-card ${isStub ? 'sync-transport-card--disabled' : ''}"
            data-pick-transport="${escapeAttr(opt.id)}"
            data-variant="${escapeAttr(opt.variant || '')}"
            ${isStub ? 'disabled' : ''}
        >
            <div class="sync-transport-card__head">
                <span class="sync-transport-card__title">${escapeHtml(opt.title)}</span>
                ${
                    opt.badge
                        ? `<span class="sync-badge ${opt.enabled ? 'sync-badge--ok' : ''}">${escapeHtml(opt.badge)}</span>`
                        : ''
                }
            </div>
            <div class="sync-transport-card__sub">${escapeHtml(opt.subtitle)}</div>
        </button>
    `;
}

export function bindStep1Events(root, { renderSyncModal, startDirectPairingSession }) {
    root.querySelectorAll('[data-pick-transport]').forEach((btn) => {
        btn.addEventListener('click', async () => {
            const tid = btn.dataset.pickTransport;
            const variant = btn.dataset.variant || '';
            if (!tid) return;
            modalState.wizard = selectTransportInWizard(modalState.wizard, tid, {
                advancedMode: variant === 'gdrive_advanced',
            });
            if (
                tid === TRANSPORTS.YANDEX ||
                tid === TRANSPORTS.GDRIVE ||
                tid === TRANSPORTS.GDRIVE_LEGACY ||
                tid === TRANSPORTS.DIRECT
            ) {
                try {
                    const prof = await api.selectSyncTransport(tid, '');
                    applyProfileUpdate(prof);
                } catch (_) {
                    // ignore non-fatal pre-selection error
                }
            }
            if (tid === TRANSPORTS.DIRECT) {
                renderSyncModal();
                await startDirectPairingSession();
                return;
            }
            renderSyncModal();
        });
    });
}
