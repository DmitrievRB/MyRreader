import {
    buildCheckCardView,
    buildWordCheckEventInput,
    isOptionCorrect,
    resolveBookThemeColors,
} from '../reader/wordCheckLogic.js';
import {
    MISSING_EN_VOICE_HINT,
    isSpeechSupported,
    listEnglishVoices,
    speakEnglishText,
    stopSpeech,
    subscribeVoicesChanged,
} from '../reader/ttsHelper.js';

function escapeHtml(str) {
    return String(str ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function escapeAttr(str) {
    return escapeHtml(str).replace(/'/g, '&#39;');
}

function renderPromptHtml(card) {
    const raw = String(card.promptText || '');
    if (card.mode === 'deaf') {
        const parts = raw.split('...');
        if (parts.length > 1) {
            return parts
                .map((part, idx) =>
                    idx < parts.length - 1
                        ? `${escapeHtml(part)}<span class="word-check__blank" aria-label="пропуск">…</span>`
                        : escapeHtml(part)
                )
                .join('');
        }
        return escapeHtml(raw);
    }
    const target = String(card.headword || '').trim();
    if (!target) return escapeHtml(raw);
    const escapedTarget = target.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const re = new RegExp(`(${escapedTarget})`, 'i');
    const parts = raw.split(re);
    if (parts.length === 1) return escapeHtml(raw);
    return parts
        .map((part, idx) =>
            idx % 2 === 1 ? `<mark class="word-check__target">${escapeHtml(part)}</mark>` : escapeHtml(part)
        )
        .join('');
}

function resolveBookContrastStyle(bookSettings) {
    const t = resolveBookThemeColors(bookSettings);
    return [
        `--wc-book-font: ${t.fontFamily}`,
        `--wc-book-bg: ${t.bg}`,
        `--wc-book-fg: ${t.fg}`,
        `--wc-book-header-bg: ${t.headerBg}`,
        `--wc-book-surface-bg: ${t.surfaceBg}`,
        `--wc-book-muted: ${t.muted}`,
        `--wc-book-border: ${t.border}`,
        `--wc-book-border-strong: ${t.borderStrong}`,
        `--wc-book-accent: ${t.accent}`,
        `--wc-book-btn-bg: ${t.btnBg}`,
        `--wc-book-btn-fg: ${t.btnFg}`,
        `--wc-book-pass: ${t.pass}`,
        `--wc-book-fail: ${t.fail}`,
    ].join('; ') + ';';
}

export function createWordCheckModal(
    hostEl,
    { getLanguageSettings, getBookSettings, onRecordResult, showToast, onClose } = {}
) {
    const backdrop = document.createElement('div');
    backdrop.className = 'word-check-backdrop';
    backdrop.hidden = true;
    backdrop.setAttribute('role', 'dialog');
    backdrop.setAttribute('aria-modal', 'true');
    backdrop.setAttribute('aria-label', 'Необязательная проверка слов');
    hostEl.appendChild(backdrop);

    let batch = null;
    let currentIndex = 0;
    let results = []; // index -> { type, word, selected, correct }
    let busy = false;
    let hintVisible = false;
    let showingSummary = false;
    let unsubVoices = null;

    function isOpen() {
        return !backdrop.hidden && Boolean(batch);
    }

    function stopVoicesListener() {
        if (typeof unsubVoices === 'function') {
            unsubVoices();
            unsubVoices = null;
        }
    }

    function currentLangCfg() {
        return typeof getLanguageSettings === 'function' ? getLanguageSettings() || {} : {};
    }

    function closeInternal(notify = true) {
        stopSpeech();
        stopVoicesListener();
        batch = null;
        currentIndex = 0;
        results = [];
        busy = false;
        hintVisible = false;
        showingSummary = false;
        backdrop.hidden = true;
        backdrop.innerHTML = '';
        if (notify && typeof onClose === 'function') {
            onClose();
        }
    }

    async function recordEventForItem(item, eventType) {
        const input = buildWordCheckEventInput(item, eventType, Date.now());
        if (typeof onRecordResult !== 'function') {
            return null;
        }
        return onRecordResult(input);
    }

    async function skipRemainingAndClose() {
        if (!batch || busy) {
            if (!busy) closeInternal(true);
            return;
        }
        const pending = [];
        for (let i = 0; i < batch.items.length; i++) {
            if (!results[i]) {
                pending.push(batch.items[i]);
            }
        }
        busy = true;
        const buttons = backdrop.querySelectorAll('button');
        buttons.forEach((b) => {
            b.disabled = true;
        });
        try {
            if (pending.length > 0) {
                await Promise.allSettled(pending.map((item) => recordEventForItem(item, 'check_skip')));
            }
        } finally {
            busy = false;
            closeInternal(true);
        }
    }

    function getVoiceMissingMessage() {
        if (!isSpeechSupported()) {
            return 'Озвучка TTS недоступна в этом окружении. Проверку можно пройти без звука.';
        }
        const voices = listEnglishVoices();
        if (voices.length === 0) {
            return MISSING_EN_VOICE_HINT;
        }
        return '';
    }

    function renderSummary() {
        showingSummary = true;
        const total = batch.items.length;
        let passed = 0;
        let failed = 0;
        let skipped = 0;
        for (let i = 0; i < total; i++) {
            const r = results[i];
            if (!r || r.type === 'check_skip') skipped++;
            else if (r.type === 'check_pass') passed++;
            else if (r.type === 'check_fail') failed++;
        }

        backdrop.innerHTML = `
            <div class="word-check-modal" style="${escapeAttr(resolveBookContrastStyle(getBookSettings?.()))}">
                <div class="word-check-modal__header">
                    <div>
                        <div class="word-check-modal__eyebrow">Проверка окна чтения завершена</div>
                        <h3 class="word-check-modal__title">Итоги по ${total} слов${total % 10 === 1 && total % 100 !== 11 ? 'у' : 'ам'}</h3>
                    </div>
                    <button type="button" class="icon-btn word-check__close" title="Закрыть">✕</button>
                </div>
                <div class="word-check-modal__body">
                    <div class="word-check-summary">
                        <div class="word-check-summary__stat word-check-summary__stat--pass">
                            <span class="word-check-summary__num">${passed}</span>
                            <span class="word-check-summary__label">подтверждено (тихий режим)</span>
                        </div>
                        <div class="word-check-summary__stat word-check-summary__stat--fail">
                            <span class="word-check-summary__num">${failed}</span>
                            <span class="word-check-summary__label">откат в активный повтор</span>
                        </div>
                        <div class="word-check-summary__stat word-check-summary__stat--skip">
                            <span class="word-check-summary__num">${skipped}</span>
                            <span class="word-check-summary__label">пропущено</span>
                        </div>
                    </div>
                </div>
                <div class="word-check-modal__footer">
                    <button type="button" class="word-check__btn word-check__btn--primary word-check__done">Продолжить чтение</button>
                </div>
            </div>
        `;
        backdrop.querySelector('.word-check__close')?.addEventListener('click', () => closeInternal(true));
        backdrop.querySelector('.word-check__done')?.addEventListener('click', () => closeInternal(true));
    }

    function renderCurrent() {
        if (!batch || !batch.items || batch.items.length === 0) {
            closeInternal(true);
            return;
        }
        if (currentIndex >= batch.items.length) {
            renderSummary();
            return;
        }
        showingSummary = false;
        const langCfg = currentLangCfg();
        const profile = langCfg.profile === 'deaf' ? 'deaf' : 'hearing';
        const voiceUri = String(langCfg.ttsVoiceUri || '').trim();
        const item = batch.items[currentIndex];
        const card = buildCheckCardView(item, profile);
        const answered = results[currentIndex] || null;
        const missingVoiceMsg = card.allowAudio ? getVoiceMissingMessage() : '';
        const bookStyle = resolveBookContrastStyle(getBookSettings?.());
        const isLast = currentIndex === batch.items.length - 1;

        const feedbackHtml = (() => {
            if (!answered) return '';
            if (answered.type === 'check_pass') {
                return `
                    <div class="word-check__feedback word-check__feedback--pass">
                        <strong>Верно!</strong> «${escapeHtml(card.explanationWord)}»${
                            card.explanationRu ? ` — ${escapeHtml(card.explanationRu)}` : ''
                        }.
                        <div class="word-check__feedback-note">Слово переведено в тихий режим (пониженный приоритет показов).</div>
                        ${card.explanationHint ? `<div class="word-check__feedback-hint">${escapeHtml(card.explanationHint)}</div>` : ''}
                    </div>
                `;
            }
            if (answered.type === 'check_fail') {
                return `
                    <div class="word-check__feedback word-check__feedback--fail">
                        <strong>Почти!</strong> Правильный вариант: «${escapeHtml(card.correctAnswer)}» (${escapeHtml(
                            card.explanationWord
                        )}${card.explanationRu ? ` — ${escapeHtml(card.explanationRu)}` : ''}).
                        <div class="word-check__feedback-note">Выполнен локальный откат: слово вернётся в активные вкрапления.</div>
                        ${card.explanationHint ? `<div class="word-check__feedback-hint">${escapeHtml(card.explanationHint)}</div>` : ''}
                    </div>
                `;
            }
            return `
                <div class="word-check__feedback word-check__feedback--skip">
                    Слово пропущено без изменения состояния.
                </div>
            `;
        })();

        backdrop.innerHTML = `
            <div class="word-check-modal ${profile === 'deaf' ? 'word-check-modal--deaf' : 'word-check-modal--hearing'}" style="${escapeAttr(bookStyle)}">
                <div class="word-check-modal__header">
                    <div>
                        <div class="word-check-modal__eyebrow">
                            ${profile === 'deaf' ? 'Контекстная проверка без аудио' : 'Проверка слов (режим с озвучкой)'}
                            · ${currentIndex + 1} из ${batch.items.length}
                        </div>
                        <h3 class="word-check-modal__title">Короткая сверка (необязательно)</h3>
                    </div>
                    <button type="button" class="icon-btn word-check__close" title="Пропустить и закрыть (Esc)">✕</button>
                </div>

                <div class="word-check-modal__body">
                    <div class="word-check__progress">
                        ${batch.items
                            .map((_, idx) => {
                                const r = results[idx];
                                const cls =
                                    idx === currentIndex
                                        ? 'is-current'
                                        : r?.type === 'check_pass'
                                          ? 'is-pass'
                                          : r?.type === 'check_fail'
                                            ? 'is-fail'
                                            : r?.type === 'check_skip'
                                              ? 'is-skip'
                                              : '';
                                return `<span class="word-check__dot ${cls}"></span>`;
                            })
                            .join('')}
                    </div>

                    ${
                        card.headword || (card.allowAudio && card.speakWordText)
                            ? `
                        <div class="word-check__headword-row">
                            ${
                                card.headword
                                    ? `<div class="word-check__headword ${card.mode === 'hearing' ? 'word-check__headword--ru' : ''}">
                                            <span>${escapeHtml(card.headword)}</span>
                                            ${card.ipa ? `<span class="word-check__ipa">${escapeHtml(card.ipa)}</span>` : ''}
                                       </div>`
                                    : ''
                            }
                            ${
                                card.allowAudio && card.speakWordText
                                    ? `<div class="word-check__audio-btns">
                                            <button type="button" class="word-check__audio-btn" id="wc-speak-word" title="Озвучить загаданное английское слово">🔊 Слово</button>
                                       </div>`
                                    : ''
                            }
                        </div>
                    `
                            : ''
                    }

                    ${
                        card.allowAudio && missingVoiceMsg
                            ? `<div class="word-check__voice-warning">${escapeHtml(missingVoiceMsg)}</div>`
                            : ''
                    }

                    <div class="word-check__question-label">${escapeHtml(card.questionLabel)}</div>
                    ${
                        card.promptText
                            ? `<div class="word-check__sentence ${profile === 'deaf' ? 'word-check__sentence--contrast' : ''}">
                                    ${renderPromptHtml(card)}
                               </div>`
                            : ''
                    }

                    ${
                        card.clueText && !answered
                            ? `<div class="word-check__clue-row">
                                    <button type="button" class="word-check__clue-toggle" id="wc-clue-toggle">
                                        ${hintVisible ? 'Скрыть подсказку' : 'Показать подсказку смысла'}
                                    </button>
                                    ${hintVisible ? `<span class="word-check__clue-text">${escapeHtml(card.clueText)}</span>` : ''}
                               </div>`
                            : ''
                    }

                    <div class="word-check__options" role="group" aria-label="Варианты ответа">
                        ${card.options
                            .map((opt, optIdx) => {
                                const isSelected = answered && answered.selected === opt;
                                const isRight = isOptionCorrect(opt, card.correctAnswer);
                                let cls = '';
                                if (answered) {
                                    if (isRight) cls = 'word-check__option--correct';
                                    else if (isSelected && answered.type === 'check_fail') cls = 'word-check__option--wrong';
                                }
                                return `<button type="button" class="word-check__option ${cls}" data-opt-idx="${optIdx}" ${
                                    answered || busy ? 'disabled' : ''
                                }>${escapeHtml(opt)}</button>`;
                            })
                            .join('')}
                    </div>

                    ${feedbackHtml}
                </div>

                <div class="word-check-modal__footer">
                    <button type="button" class="word-check__btn word-check__btn--ghost" id="wc-skip-all" ${busy ? 'disabled' : ''}>
                        Позже (пропустить всё)
                    </button>
                    <div class="word-check-modal__footer-right">
                        ${
                            !answered
                                ? `<button type="button" class="word-check__btn" id="wc-skip-one" ${busy ? 'disabled' : ''}>Пропустить слово</button>`
                                : `<button type="button" class="word-check__btn word-check__btn--primary" id="wc-next">
                                        ${isLast ? 'Показать итог' : 'Далее →'}
                                   </button>`
                        }
                    </div>
                </div>
            </div>
        `;

        backdrop.querySelector('.word-check__close')?.addEventListener('click', skipRemainingAndClose);
        backdrop.querySelector('#wc-skip-all')?.addEventListener('click', skipRemainingAndClose);

        backdrop.querySelector('#wc-speak-word')?.addEventListener('click', () => {
            speakEnglishText(card.speakWordText, { voiceUri, showToast });
        });
        backdrop.querySelector('#wc-clue-toggle')?.addEventListener('click', () => {
            hintVisible = !hintVisible;
            renderCurrent();
        });

        backdrop.querySelector('#wc-skip-one')?.addEventListener('click', async () => {
            if (busy || answered) return;
            busy = true;
            try {
                const updatedWord = await recordEventForItem(item, 'check_skip');
                results[currentIndex] = { type: 'check_skip', word: updatedWord, selected: '' };
                hintVisible = false;
                currentIndex++;
                renderCurrent();
            } catch (err) {
                showToast?.(`Не удалось сохранить пропуск слова: ${err}`, true);
            } finally {
                busy = false;
            }
        });

        backdrop.querySelector('#wc-next')?.addEventListener('click', () => {
            stopSpeech();
            hintVisible = false;
            currentIndex++;
            renderCurrent();
        });

        backdrop.querySelectorAll('.word-check__option').forEach((btn) => {
            btn.addEventListener('click', async () => {
                if (busy || answered) return;
                const optIdx = Number(btn.dataset.optIdx);
                const selected = card.options[optIdx];
                if (selected === undefined) return;
                const ok = isOptionCorrect(selected, card.correctAnswer);
                const eventType = ok ? 'check_pass' : 'check_fail';
                busy = true;
                backdrop.querySelectorAll('.word-check__option').forEach((b) => {
                    b.disabled = true;
                });
                try {
                    const updatedWord = await recordEventForItem(item, eventType);
                    results[currentIndex] = {
                        type: eventType,
                        word: updatedWord,
                        selected,
                        correct: ok,
                    };
                    hintVisible = false;
                    renderCurrent();
                } catch (err) {
                    showToast?.(`Не удалось записать результат проверки: ${err}`, true);
                    backdrop.querySelectorAll('.word-check__option').forEach((b) => {
                        b.disabled = false;
                    });
                } finally {
                    busy = false;
                }
            });
        });
    }

    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) {
            if (showingSummary) {
                closeInternal(true);
            } else {
                skipRemainingAndClose();
            }
        }
    });

    function open(nextBatch) {
        if (!nextBatch || !Array.isArray(nextBatch.items) || nextBatch.items.length === 0) {
            return;
        }
        stopSpeech();
        stopVoicesListener();
        batch = nextBatch;
        currentIndex = 0;
        results = new Array(nextBatch.items.length).fill(null);
        busy = false;
        hintVisible = false;
        showingSummary = false;
        backdrop.hidden = false;
        renderCurrent();
        unsubVoices = subscribeVoicesChanged(() => {
            if (isOpen() && !showingSummary && !busy) {
                renderCurrent();
            }
        });
    }

    function close() {
        closeInternal(false);
    }

    function handleEscape() {
        if (!isOpen()) return false;
        if (showingSummary) {
            closeInternal(true);
        } else {
            skipRemainingAndClose();
        }
        return true;
    }

    function destroy() {
        closeInternal(false);
        backdrop.remove();
    }

    return {
        open,
        close,
        isOpen,
        handleEscape,
        destroy,
    };
}
