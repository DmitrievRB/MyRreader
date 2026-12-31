import { resolveBookThemeColors } from '../reader/wordCheckLogic.js';
import {
    buildMeaningViewState,
    computePopoverPosition,
    createLookupRequestGuard,
    normalizeLookupText,
} from './wordMeaningLogic.js';

function escapeHtml(str) {
    return String(str ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

export function createWordMeaningCard(
    containerEl,
    { lookupWord, getBookSettings, onCopyText, onOpenUrl, onClose } = {}
) {
    const el = document.createElement('div');
    el.className = 'word-meaning-card';
    el.hidden = true;
    el.setAttribute('role', 'dialog');
    el.setAttribute('aria-label', 'Значение слова в русской Википедии');
    el.addEventListener('click', (e) => e.stopPropagation());
    containerEl.appendChild(el);

    const guard = createLookupRequestGuard();
    let destroyed = false;
    let open = false;
    let anchorRect = null;
    let currentQuery = '';
    let viewState = null;

    function applyTheme() {
        const settings = typeof getBookSettings === 'function' ? getBookSettings() : {};
        const t = resolveBookThemeColors(settings);
        el.style.setProperty('--wm-font', t.fontFamily);
        el.style.setProperty('--wm-bg', t.bg);
        el.style.setProperty('--wm-fg', t.fg);
        el.style.setProperty('--wm-header-bg', t.headerBg);
        el.style.setProperty('--wm-surface-bg', t.surfaceBg);
        el.style.setProperty('--wm-muted', t.muted);
        el.style.setProperty('--wm-border', t.border);
        el.style.setProperty('--wm-border-strong', t.borderStrong);
        el.style.setProperty('--wm-accent', t.accent);
        el.style.setProperty('--wm-btn-bg', t.btnBg);
        el.style.setProperty('--wm-btn-fg', t.btnFg);
    }

    function reposition() {
        if (el.hidden || !open || !anchorRect) return;
        const cRect = containerEl.getBoundingClientRect();
        const cardW = el.offsetWidth || 360;
        const cardH = el.offsetHeight || 220;
        const pos = computePopoverPosition(cRect, anchorRect, cardW, cardH);
        el.style.left = `${pos.left}px`;
        el.style.top = `${pos.top}px`;
    }

    function isOpen() {
        return open && !el.hidden;
    }

    function contains(target) {
        return el.contains(target);
    }

    function close(notify = true) {
        guard.invalidate();
        if (!open && el.hidden) return;
        open = false;
        anchorRect = null;
        currentQuery = '';
        viewState = null;
        el.hidden = true;
        el.innerHTML = '';
        if (notify && typeof onClose === 'function') {
            onClose();
        }
    }

    function render() {
        if (!viewState) return;
        applyTheme();

        const badges = [];
        if (viewState.isDisambiguation) {
            badges.push('<span class="wm-badge wm-badge--disambig">Многозначный термин</span>');
        }
        if (viewState.fromCache) {
            badges.push('<span class="wm-badge wm-badge--cache">из кэша</span>');
        }

        let bodyHtml = '';
        if (viewState.status === 'loading') {
            bodyHtml = `
                <div class="wm-state wm-state--loading">
                    <span class="wm-spinner" aria-hidden="true"></span>
                    <span>${escapeHtml(viewState.message)}</span>
                </div>
            `;
        } else if (viewState.status === 'not_found') {
            bodyHtml = `
                <div class="wm-state wm-state--empty">
                    <p class="wm-state__text">${escapeHtml(viewState.message)}</p>
                </div>
            `;
        } else if (viewState.status === 'error') {
            bodyHtml = `
                <div class="wm-state wm-state--error">
                    <p class="wm-state__text">${escapeHtml(viewState.message)}</p>
                </div>
            `;
        } else {
            bodyHtml = `
                ${viewState.description ? `<div class="wm-description">${escapeHtml(viewState.description)}</div>` : ''}
                ${viewState.extract ? `<div class="wm-extract">${escapeHtml(viewState.extract)}</div>` : ''}
            `;
        }

        const canCopy = Boolean(viewState.copyText);
        const canOpenUrl = Boolean(viewState.url);
        const canRetry = viewState.status === 'error' && Boolean(currentQuery);

        el.innerHTML = `
            <div class="wm-header">
                <div class="wm-title-wrap">
                    <span class="wm-kicker">📖 ru.wikipedia.org</span>
                    <div class="wm-title">${escapeHtml(viewState.title)}</div>
                </div>
                <button type="button" class="wm-close-btn" data-wm-close="1" title="Закрыть (Esc)" aria-label="Закрыть">✕</button>
            </div>
            ${badges.length > 0 ? `<div class="wm-badges">${badges.join('')}</div>` : ''}
            <div class="wm-body">${bodyHtml}</div>
            <div class="wm-footer">
                <div class="wm-footer__left">
                    ${canCopy ? '<button type="button" class="wm-btn" data-wm-copy="1">📋 Копировать</button>' : ''}
                    ${canRetry ? '<button type="button" class="wm-btn" data-wm-retry="1">↻ Повторить</button>' : ''}
                </div>
                ${
                    canOpenUrl
                        ? '<button type="button" class="wm-btn wm-btn--primary" data-wm-open="1">Открыть в Википедии</button>'
                        : ''
                }
            </div>
        `;

        el.querySelector('[data-wm-close]')?.addEventListener('click', () => close(true));
        el.querySelector('[data-wm-copy]')?.addEventListener('click', () => {
            if (typeof onCopyText === 'function' && viewState?.copyText) {
                onCopyText(viewState.copyText);
            }
        });
        el.querySelector('[data-wm-open]')?.addEventListener('click', () => {
            if (typeof onOpenUrl === 'function' && viewState?.url) {
                onOpenUrl(viewState.url);
            }
        });
        el.querySelector('[data-wm-retry]')?.addEventListener('click', () => {
            if (currentQuery) {
                startLookup(currentQuery);
            }
        });

        requestAnimationFrame(reposition);
    }

    async function startLookup(query) {
        const token = guard.next();
        currentQuery = query;
        open = true;
        el.hidden = false;
        viewState = buildMeaningViewState({ status: 'loading', query });
        render();

        if (typeof lookupWord !== 'function') {
            viewState = buildMeaningViewState({
                status: 'error',
                query,
                error: 'Сервис поиска недоступен',
                isOnline: typeof navigator === 'undefined' ? true : navigator.onLine !== false,
            });
            render();
            return;
        }

        try {
            const result = await lookupWord(query);
            if (destroyed || !open || !guard.isCurrent(token)) return;
            viewState = buildMeaningViewState({ status: 'done', query, result });
            render();
        } catch (err) {
            if (destroyed || !open || !guard.isCurrent(token)) return;
            const isOnline = typeof navigator === 'undefined' ? true : navigator.onLine !== false;
            viewState = buildMeaningViewState({ status: 'error', query, error: err, isOnline });
            render();
        }
    }

    function openForSelection(selectionPayload) {
        const norm = normalizeLookupText(selectionPayload?.text);
        if (!norm.valid) return false;
        anchorRect = selectionPayload?.clientRect || null;
        startLookup(norm.text);
        return true;
    }

    function refreshTheme() {
        if (!isOpen()) return;
        applyTheme();
    }

    function destroy() {
        destroyed = true;
        close(false);
        el.remove();
    }

    return {
        el,
        openForSelection,
        close,
        isOpen,
        contains,
        refreshTheme,
        destroy,
    };
}
