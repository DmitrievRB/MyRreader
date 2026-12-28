import { state } from '../state.js';
import { describeReflectionButton } from './reflectionLogic.js';
import { escapeHtml, escapeAttr } from './libraryUtils.js';

export function applyReflectionWorkspaceData(data) {
    if (!data) return;
    const refl = state.cardfile.reflection;
    if (data.buttonState) refl.buttonState = data.buttonState;
    if (data.llmSettings) refl.llmSettings = data.llmSettings;
    refl.latestRun = data.latestRun || null;
    if (Array.isArray(data.history)) refl.history = data.history;
}

export function renderReflectionToolbarButton() {
    const refl = state.cardfile.reflection || {};
    const info = describeReflectionButton(refl.buttonState, refl.running, refl.progress);
    const cls =
        info.mode === 'running'
            ? 'cf-reflect-btn cf-reflect-btn--running'
            : info.mode === 'calling'
              ? 'cf-reflect-btn cf-reflect-btn--calling'
              : 'cf-reflect-btn cf-reflect-btn--sleeping';
    const icon = info.mode === 'running' ? '⟳' : info.mode === 'calling' ? '✨' : '🌙';
    return `
        <button
            type="button"
            id="cf-reflect-btn"
            class="${cls}"
            title="${escapeAttr(info.title)}"
            ${info.mode === 'running' ? 'disabled' : ''}
        >
            <span class="cf-reflect-btn__icon">${icon}</span>
            <span>${escapeHtml(info.label)}</span>
            <span class="cf-reflect-btn__badge">${escapeHtml(info.badgeText)}</span>
        </button>
    `;
}

export function renderReflectionTabBadge() {
    const refl = state.cardfile.reflection || {};
    if (refl.running) {
        return `<span class="cf-tab-badge cf-tab-badge--calling">…</span>`;
    }
    if (refl.buttonState?.state === 'calling' && Number(refl.buttonState?.totalQuotes || 0) > 0) {
        return `<span class="cf-tab-badge cf-tab-badge--calling" title="Кнопка осмысления зовёт">${escapeHtml(refl.buttonState.newQuotesCount || '!')}</span>`;
    }
    const clustersCount = refl.latestRun?.clusters?.length || 0;
    return `<span class="cf-tab-badge">${clustersCount}</span>`;
}
