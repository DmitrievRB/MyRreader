import { speakEnglishText } from '../reader/ttsHelper.js';

function escapeHtml(s) {
    return String(s ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

export function createVocabPopover(containerEl, { getProfile, getVoiceUri, showToast, onClose } = {}) {
    const el = document.createElement('div');
    el.className = 'vocab-popover';
    el.hidden = true;
    el.setAttribute('role', 'dialog');
    el.setAttribute('aria-label', 'Перевод и подсказка');
    el.addEventListener('click', (e) => e.stopPropagation());
    containerEl.appendChild(el);

    let activeEntry = null;

    function isOpen() {
        return !el.hidden && Boolean(activeEntry);
    }

    function contains(target) {
        return el.contains(target);
    }

    function close(notify = false) {
        if (el.hidden && !activeEntry) return;
        activeEntry = null;
        el.hidden = true;
        el.innerHTML = '';
        if (notify && typeof onClose === 'function') {
            onClose();
        }
    }

    function positionAt(clientX, clientY) {
        const cRect = containerEl.getBoundingClientRect();
        const popW = Math.min(300, Math.max(220, cRect.width - 24));
        el.style.width = `${popW}px`;
        const left = Math.max(12, Math.min(cRect.width - popW - 12, clientX - cRect.left - popW * 0.5));
        const spaceBelow = cRect.bottom - clientY;
        el.style.left = `${left}px`;
        if (spaceBelow >= 150) {
            el.style.top = `${Math.max(8, clientY - cRect.top + 14)}px`;
            el.style.bottom = 'auto';
        } else {
            el.style.bottom = `${Math.max(8, cRect.bottom - clientY + 14)}px`;
            el.style.top = 'auto';
        }
    }

    function open(entry, clientX, clientY) {
        if (!entry) return;
        activeEntry = entry;
        const word = String(entry.displayText || entry.targetText || '').replace(/\u00AD/g, '').trim();
        const gloss = entry.gloss || {};
        const ru = String(gloss.ru || entry.sourceText || '').trim();
        const hint = String(gloss.hint || '').trim();
        const ipa = String(gloss.ipa || '').trim();
        const source = String(entry.sourceText || '').trim();
        const profile = typeof getProfile === 'function' ? getProfile() : 'hearing';
        const showTts = profile !== 'deaf';

        el.innerHTML = `
            <div class="vocab-popover__header">
                <div class="vocab-popover__term-wrap">
                    <span class="vocab-popover__word">${escapeHtml(word)}</span>
                    ${ipa ? `<span class="vocab-popover__ipa">${escapeHtml(ipa)}</span>` : ''}
                </div>
                <div class="vocab-popover__actions">
                    ${
                        showTts
                            ? `<button type="button" class="icon-btn vocab-popover__tts" title="Озвучить слово">🔊</button>`
                            : ''
                    }
                    <button type="button" class="icon-btn vocab-popover__close" title="Закрыть">✕</button>
                </div>
            </div>
            <div class="vocab-popover__body">
                <div class="vocab-popover__ru">${escapeHtml(ru || '—')}</div>
                ${hint ? `<div class="vocab-popover__hint">${escapeHtml(hint)}</div>` : ''}
                ${source ? `<div class="vocab-popover__source">В тексте: «${escapeHtml(source)}»</div>` : ''}
            </div>
        `;

        el.querySelector('.vocab-popover__close')?.addEventListener('click', () => close(true));
        el.querySelector('.vocab-popover__tts')?.addEventListener('click', () => {
            const voiceUri = typeof getVoiceUri === 'function' ? getVoiceUri() : '';
            speakEnglishText(word, { voiceUri, showToast });
        });
        el.hidden = false;
        positionAt(clientX, clientY);
    }

    function destroy() {
        close(false);
        el.remove();
    }

    return {
        el,
        open,
        close,
        isOpen,
        contains,
        destroy,
    };
}
