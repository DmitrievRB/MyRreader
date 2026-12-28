import { modalState } from './syncModalState.js';
import { escapeHtml, escapeAttr } from './syncModalFormat.js';

export function renderStep2Direct(w, profile, backBtn) {
    const dst = modalState.directStatus;
    const pairedList = dst?.pairedDevices || profile.pairedDevices || [];
    return `
            ${backBtn}
            <section class="sync-card sync-card--surface">
                <div class="sync-card__top">
                    <div>
                        <div class="sync-account">Прямая связь по домашней сети Wi-Fi</div>
                        <div class="sync-meta" style="margin-top: 4px;">
                            Синхронизация работает, когда компьютер включён, «Источник» запущен и оба устройства находятся в одной домашней Wi-Fi сети.
                        </div>
                    </div>
                    <span class="sync-badge ${pairedList.length > 0 ? 'sync-badge--ok' : ''}">
                        <span class="sync-dot ${pairedList.length > 0 ? 'sync-dot--ok' : ''}"></span>
                        ${pairedList.length > 0 ? `Подключено (${pairedList.length})` : 'Ожидание телефона…'}
                    </span>
                </div>

                ${
                    modalState.directLoading
                        ? `<div class="sync-meta">Запускаем локальный обмен и готовим QR-код…</div>`
                        : dst?.error
                          ? `<div class="sync-alert sync-alert--warn">${escapeHtml(dst.error)}</div>`
                          : dst?.qrDataUrl
                            ? `<div class="sync-direct-grid">
                                   <div class="sync-qr-box">
                                       <img src="${escapeAttr(dst.qrDataUrl)}" alt="QR-код для сопряжения" />
                                   </div>
                                   <div class="sync-direct-codes">
                                       <div>
                                           <div class="sync-meta">1. На телефоне откройте «Источник» → Синхронизация → «Прямая связь по Wi-Fi» → «Сканировать QR-код».</div>
                                       </div>
                                       <div>
                                           <div class="sync-meta">Или введите вручную:</div>
                                           <div class="sync-meta" style="margin-top: 4px;">Адрес: <strong>${escapeHtml(dst.ip)}:${escapeHtml(String(dst.port))}</strong></div>
                                           <div style="margin-top: 6px; display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
                                               <span class="sync-meta">Код:</span>
                                               <span class="sync-code-pill">${escapeHtml(dst.code || '')}</span>
                                           </div>
                                           <div style="margin-top: 6px; display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
                                               <span class="sync-meta">Проверочный код:</span>
                                               <span class="sync-sas-pill">${escapeHtml(dst.sas || '')}</span>
                                           </div>
                                       </div>
                                   </div>
                               </div>`
                            : `<div class="sync-meta">Нажмите кнопку ниже, чтобы сформировать QR-код и 6-значный код для телефона.</div>`
                }

                <div class="sync-alert sync-alert--info">
                    Если Windows спросит о доступе к сети, нажмите «Разрешить доступ» для частных сетей.
                </div>

                <div class="sync-actions">
                    <button type="button" class="btn btn--primary" id="direct-refresh-qr-btn" ${modalState.directLoading ? 'disabled' : ''}>
                        ${dst?.qrDataUrl ? 'Обновить код и QR' : 'Показать QR-код'}
                    </button>
                    ${
                        pairedList.length > 0
                            ? `<button type="button" class="btn btn--small" id="direct-proceed-probe-btn">Перейти к проверке →</button>`
                            : ''
                    }
                </div>
            </section>
        `;
}

export function bindStep2DirectEvents(root, { startDirectPairingSession, runProbeStep }) {
    root.querySelector('#direct-refresh-qr-btn')?.addEventListener('click', () => startDirectPairingSession());
    root.querySelector('#direct-proceed-probe-btn')?.addEventListener('click', () => runProbeStep());
}
