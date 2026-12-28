import { api } from '../api.js';
import { state, SYSTEM_FONTS, DEFAULT_SETTINGS, normalizeReadingMode, normalizeLanguageSettings } from '../state.js';
import { createColorPicker } from './colorPicker.js';
import {
    MISSING_EN_VOICE_HINT,
    isSpeechSupported,
    listEnglishVoices,
    speakEnglishText,
    subscribeVoicesChanged,
} from '../reader/ttsHelper.js';
import leatherTexUrl from '../assets/images/leather-texture.webp';
import parchmentTexUrl from '../assets/images/parchment-paper.webp';

let saveTimer = null;

const TEXTURE_CHOICES = [
    { key: '', label: 'Нет' },
    { key: 'builtin:slate', label: 'Сланец' },
    { key: 'builtin:parchment', label: 'Пергамент' },
    { key: 'builtin:leather', label: 'Кожа' },
    { key: 'builtin:warm_paper', label: 'Бумага' },
    { key: 'builtin:night_stone', label: 'Камень' },
];

function parseArgbHex(hex, fallback = [251, 248, 241, 255]) {
    const clean = String(hex || '').trim().replace('#', '');
    if (clean.length === 8) {
        const a = parseInt(clean.slice(0, 2), 16);
        const r = parseInt(clean.slice(2, 4), 16);
        const g = parseInt(clean.slice(4, 6), 16);
        const b = parseInt(clean.slice(6, 8), 16);
        if (![a, r, g, b].some(Number.isNaN)) return [r, g, b, a];
    }
    if (clean.length === 6) {
        const r = parseInt(clean.slice(0, 2), 16);
        const g = parseInt(clean.slice(2, 4), 16);
        const b = parseInt(clean.slice(4, 6), 16);
        if (![r, g, b].some(Number.isNaN)) return [r, g, b, 255];
    }
    return [...fallback];
}

function toArgbHex(r, g, b, a = 255) {
    const h = (n) => Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, '0').toUpperCase();
    return `#${h(a)}${h(r)}${h(g)}${h(b)}`;
}

function toRgbHex(hex, fallback = '#FBF8F1') {
    const clean = String(hex || '').trim().replace('#', '');
    if (clean.length === 8) return `#${clean.slice(2).toUpperCase()}`;
    if (clean.length === 6) return `#${clean.toUpperCase()}`;
    return fallback;
}

function toCssRgba(hex, fallback = '#FBF8F1') {
    const clean = String(hex || '').trim().replace('#', '');
    if (clean.length === 8) {
        const [r, g, b, a] = parseArgbHex(hex);
        return `rgba(${r}, ${g}, ${b}, ${(a / 255).toFixed(3)})`;
    }
    if (clean.length === 6) return `#${clean}`;
    return fallback;
}

function previewTextureStyle(bgImage) {
    switch (bgImage) {
        case 'builtin:leather':
            return `background-image: url('${leatherTexUrl}'); background-size: cover; background-position: center;`;
        case 'builtin:parchment':
            return `background-image: url('${parchmentTexUrl}'); background-size: cover; background-position: center;`;
        case 'builtin:slate':
            return 'background: linear-gradient(180deg, #36414b 0%, #2b343c 50%, #232b32 100%);';
        case 'builtin:warm_paper':
            return 'background: linear-gradient(180deg, #f7f1e3 0%, #efe5cf 100%);';
        case 'builtin:night_stone':
            return 'background: linear-gradient(135deg, #1e2024 0%, #14161a 100%);';
        default:
            return 'background: #120e0a;';
    }
}

export function renderAppearancePanel(
    container,
    {
        applyAppearanceToDOM,
        injectCustomFonts,
        showToast,
        onClose,
        onReadingModeChange,
        onReadingRulerChange,
        onLanguageSettingsChange,
    }
) {
    const s = state.settings;
    const langCfg = normalizeLanguageSettings(state.languageSettings);
    state.languageSettings = langCfg;
    const mode = normalizeReadingMode(s.readingMode);
    const presets = [...(state.presets || [])].sort((a, b) => a.slot - b.slot);
    let selectedSlot = presets.length > 0 ? presets[0].slot : null;
    if (state._selectedPresetSlot && presets.some((p) => p.slot === state._selectedPresetSlot)) {
        selectedSlot = state._selectedPresetSlot;
    }

    const [, , , bgAlphaByte] = parseArgbHex(s.backgroundColor, [251, 248, 241, 255]);
    const bgAlphaPct = Math.round((bgAlphaByte * 100) / 255);
    const fgCss = toCssRgba(s.textColor, '#24211E');
    const bgCss = toCssRgba(s.backgroundColor, '#FBF8F1');

    container.innerHTML = `
        <div class="settings-panel__header">
            <h2>Внешний вид</h2>
            <button id="close-settings-btn" class="icon-btn" title="Закрыть">✕</button>
        </div>
        <div class="settings-panel__body">
            <div class="live-preview-card" id="live-preview-card" style="${previewTextureStyle(s.backgroundImage)}">
                <div class="live-preview-card__overlay" id="live-preview-overlay" style="background:${escapeAttr(bgCss)};"></div>
                <div class="live-preview-card__content" id="live-preview-text" style="color:${escapeAttr(fgCss)};font-family:${escapeAttr(s.fontFamily || DEFAULT_SETTINGS.fontFamily)};">
                    <div class="live-preview-card__title">Образец страницы</div>
                    <div class="live-preview-card__sample">Так выглядят шрифт, текстура и оттенок бумаги во время чтения.</div>
                </div>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <span>Мои темы</span>
                </div>
                <div class="theme-manager">
                    <select id="theme-preset-select" class="setting-select" ${presets.length === 0 ? 'disabled' : ''}>
                        ${
                            presets.length === 0
                                ? '<option value="">Сохранённых тем пока нет</option>'
                                : presets
                                      .map(
                                          (p) =>
                                              `<option value="${p.slot}" ${p.slot === selectedSlot ? 'selected' : ''}>${escapeHtml(p.name)}</option>`
                                      )
                                      .join('')
                        }
                    </select>
                    <div class="theme-manager__actions">
                        <button type="button" id="theme-load-btn" class="btn btn--small" ${presets.length === 0 ? 'disabled' : ''}>Загрузить</button>
                        <button type="button" id="theme-save-open-btn" class="btn btn--small btn--accent">Сохранить</button>
                        <button type="button" id="theme-delete-btn" class="btn btn--small btn--danger" ${presets.length === 0 ? 'disabled' : ''}>Удалить</button>
                    </div>
                    <div class="theme-save-box" id="theme-save-box" style="display:none;">
                        <input type="text" id="theme-save-name" class="setting-input" placeholder="Название темы" maxlength="40" />
                        <div class="theme-save-box__modes">
                            <label><input type="radio" name="theme-save-mode" value="new" checked /> Как новую</label>
                            <label id="theme-overwrite-wrap" ${presets.length === 0 ? 'style="display:none;"' : ''}><input type="radio" name="theme-save-mode" value="overwrite" /> Перезаписать</label>
                        </div>
                        <div class="theme-save-box__btns">
                            <button type="button" id="theme-save-confirm-btn" class="btn btn--small btn--accent">Сохранить тему</button>
                            <button type="button" id="theme-save-cancel-btn" class="btn btn--small">Отмена</button>
                        </div>
                    </div>
                </div>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <span>Режим чтения</span>
                </div>
                <div class="segmented-control" id="reading-mode-toggle">
                    <button type="button" class="segmented-btn ${mode === 'spread' ? 'segmented-btn--active' : ''}" data-mode="spread">Разворот</button>
                    <button type="button" class="segmented-btn ${mode === 'desk' ? 'segmented-btn--active' : ''}" data-mode="desk">Секретер</button>
                    <button type="button" class="segmented-btn ${mode === 'ribbon' ? 'segmented-btn--active' : ''}" data-mode="ribbon">Лента</button>
                </div>
                <label class="setting-checkbox" id="reading-ruler-row" style="margin-top:8px;display:${mode === 'ribbon' ? 'flex' : 'none'};align-items:center;gap:8px;cursor:pointer;">
                    <input type="checkbox" id="reading-ruler-checkbox" ${s.readingRuler ? 'checked' : ''} />
                    <span>Линейка чтения (подсветка строки в ленте)</span>
                </label>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <span>Текстура фона</span>
                    <span id="texture-label">${escapeHtml(describeBgImage(s.backgroundImage))}</span>
                </div>
                <div class="texture-chips" id="texture-chips">
                    ${TEXTURE_CHOICES.map(
                        (t) =>
                            `<button type="button" class="texture-chip ${String(s.backgroundImage || '') === t.key ? 'texture-chip--active' : ''}" data-bg-image="${escapeAttr(t.key)}">${escapeHtml(t.label)}</button>`
                    ).join('')}
                </div>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <label for="bg-alpha-range">Прозрачность цвета фона</label>
                    <span id="bg-alpha-val">${bgAlphaPct}%</span>
                </div>
                <input id="bg-alpha-range" type="range" min="0" max="255" step="1" value="${bgAlphaByte}" />
            </div>

            <div id="fg-picker-slot"></div>
            <div id="bg-picker-slot"></div>

            <div class="contrast-badge" id="contrast-badge"></div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <label for="font-select">Шрифт</label>
                    <button id="upload-font-btn" class="btn btn--small">Загрузить шрифт</button>
                </div>
                <select id="font-select" class="setting-select">
                    ${renderFontOptions(s.fontFamily)}
                </select>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <label for="font-size-range">Размер шрифта</label>
                    <span id="font-size-val">${s.fontSize} px</span>
                </div>
                <input id="font-size-range" type="range" min="12" max="36" step="1" value="${s.fontSize}"/>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <label for="line-height-range">Межстрочный интервал</label>
                    <span id="line-height-val">${Number(s.lineHeight).toFixed(2)}</span>
                </div>
                <input id="line-height-range" type="range" min="1.1" max="2.4" step="0.05" value="${s.lineHeight}"/>
            </div>

            <div class="setting-group">
                <div class="setting-group__row">
                    <label for="col-width-range">Ширина колонки</label>
                    <span id="col-width-val">${s.columnWidth} px</span>
                </div>
                <input id="col-width-range" type="range" min="480" max="1100" step="20" value="${s.columnWidth}"/>
            </div>

            <div class="setting-group lang-settings-group">
                <div class="setting-group__row">
                    <span>Английский в контексте</span>
                    <label class="lang-toggle-label">
                        <input type="checkbox" id="lang-enabled-checkbox" ${langCfg.enabled ? 'checked' : ''} />
                        <span>${langCfg.enabled ? 'Вкл' : 'Выкл'}</span>
                    </label>
                </div>
                <div class="lang-settings-controls ${langCfg.enabled ? '' : 'lang-settings-controls--disabled'}" id="lang-settings-controls">
                    <div class="lang-settings-sublabel">Плотность вкраплений</div>
                    <div class="segmented-control" id="lang-density-toggle">
                        <button type="button" class="segmented-btn ${langCfg.densityPreset === 'light' ? 'segmented-btn--active' : ''}" data-density="light">~1%</button>
                        <button type="button" class="segmented-btn ${langCfg.densityPreset === 'base' ? 'segmented-btn--active' : ''}" data-density="base">~2%</button>
                        <button type="button" class="segmented-btn ${langCfg.densityPreset === 'dense' ? 'segmented-btn--active' : ''}" data-density="dense">~3.5%</button>
                    </div>
                    <label class="lang-settings-field">
                        <span class="lang-settings-sublabel">Профиль проверки</span>
                        <select id="lang-profile-select" class="setting-select">
                            <option value="hearing" ${langCfg.profile === 'hearing' ? 'selected' : ''}>Для слышащих (с TTS)</option>
                            <option value="deaf" ${langCfg.profile === 'deaf' ? 'selected' : ''}>Без аудио (пропуски ...)</option>
                        </select>
                    </label>
                    <label class="lang-settings-field">
                        <span class="lang-settings-sublabel">Окно проверки</span>
                        <select id="lang-window-select" class="setting-select">
                            <option value="1" ${langCfg.checkWindowChapters === 1 ? 'selected' : ''}>Каждую 1 главу</option>
                            <option value="2" ${langCfg.checkWindowChapters === 2 ? 'selected' : ''}>Каждые 2 главы</option>
                            <option value="3" ${langCfg.checkWindowChapters === 3 ? 'selected' : ''}>Каждые 3 главы</option>
                        </select>
                    </label>
                    <div class="lang-tts-block ${langCfg.profile === 'hearing' ? '' : 'lang-tts-block--hidden'}" id="lang-tts-block">
                        <div class="setting-group__row">
                            <span class="lang-settings-sublabel">Голос озвучки (en-*)</span>
                            <button type="button" class="chip-btn lang-tts-test-btn" id="lang-tts-test-btn" title="Прослушать пример">🔊 Проба</button>
                        </div>
                        <select id="lang-tts-voice-select" class="setting-select">
                            <option value="">Автовыбор (en-*)</option>
                        </select>
                        <div class="lang-tts-hint" id="lang-tts-hint" hidden></div>
                    </div>
                </div>
            </div>
        </div>
    `;

    function updateLivePreview() {
        const card = container.querySelector('#live-preview-card');
        const overlay = container.querySelector('#live-preview-overlay');
        const txt = container.querySelector('#live-preview-text');
        if (card) card.setAttribute('style', previewTextureStyle(state.settings.backgroundImage));
        if (overlay) overlay.style.background = toCssRgba(state.settings.backgroundColor, '#FBF8F1');
        if (txt) {
            txt.style.color = toCssRgba(state.settings.textColor, '#24211E');
            txt.style.fontFamily = state.settings.fontFamily || DEFAULT_SETTINGS.fontFamily;
        }
    }

    function persistSettings(relayout = false) {
        if (relayout) {
            window.dispatchEvent(new CustomEvent('myrreader:appearance-will-change'));
        }
        applyAppearanceToDOM(state.settings);
        localStorage.setItem('myrreader_appearance', JSON.stringify(state.settings));
        updateLivePreview();
        updateContrastBadge();
        window.dispatchEvent(new CustomEvent('myrreader:appearance-changed', { detail: { relayout } }));
        clearTimeout(saveTimer);
        saveTimer = setTimeout(() => {
            api.saveSettings(state.settings).catch(() => {});
        }, 300);
    }

    function updateContrastBadge() {
        const badge = container.querySelector('#contrast-badge');
        if (!badge) return;
        const ratio = contrastRatio(toRgbHex(state.settings.backgroundColor), toRgbHex(state.settings.textColor));
        const ok = ratio >= 4.5;
        badge.textContent = `Контрастность: ${ratio.toFixed(1)}:1 ${ok ? '✓ комфортно' : '⚠ низкая'}`;
        badge.classList.toggle('contrast-badge--warn', !ok);
    }

    // Theme preset manager
    const presetSelect = container.querySelector('#theme-preset-select');
    const saveBox = container.querySelector('#theme-save-box');
    const saveNameInput = container.querySelector('#theme-save-name');
    if (presetSelect) {
        presetSelect.addEventListener('change', () => {
            selectedSlot = Number(presetSelect.value) || null;
            state._selectedPresetSlot = selectedSlot;
        });
    }

    container.querySelector('#theme-load-btn')?.addEventListener('click', () => {
        const preset = presets.find((p) => p.slot === selectedSlot);
        if (!preset) return;
        try {
            const parsed = JSON.parse(preset.settingsJson);
            const prevMode = normalizeReadingMode(state.settings.readingMode);
            state.settings = { ...DEFAULT_SETTINGS, ...state.settings, ...parsed };
            localStorage.setItem('myrreader_appearance', JSON.stringify(state.settings));
            api.saveSettings(state.settings).catch(() => {});
            renderAppearancePanel(container, {
                applyAppearanceToDOM,
                injectCustomFonts,
                showToast,
                onClose,
                onReadingModeChange,
                onReadingRulerChange,
                onLanguageSettingsChange,
            });
            const nextMode = normalizeReadingMode(state.settings.readingMode);
            if (nextMode !== prevMode && onReadingModeChange) {
                applyAppearanceToDOM(state.settings);
                onReadingModeChange(nextMode);
            } else {
                persistSettings(true);
            }
            showToast(`Применена тема «${preset.name}»`);
        } catch (_) {
            showToast('Не удалось прочитать настройки темы', true);
        }
    });

    container.querySelector('#theme-save-open-btn')?.addEventListener('click', () => {
        if (!saveBox || !saveNameInput) return;
        const maxSlot = presets.reduce((acc, p) => Math.max(acc, p.slot), 0);
        saveNameInput.value = `Моя тема ${maxSlot + 1}`;
        saveBox.style.display = 'flex';
        saveNameInput.focus();
    });

    container.querySelector('#theme-save-cancel-btn')?.addEventListener('click', () => {
        if (saveBox) saveBox.style.display = 'none';
    });

    container.querySelectorAll('input[name="theme-save-mode"]').forEach((radio) => {
        radio.addEventListener('change', () => {
            if (!saveNameInput) return;
            const currentPreset = presets.find((p) => p.slot === selectedSlot);
            if (radio.value === 'overwrite' && currentPreset) {
                saveNameInput.value = currentPreset.name;
            } else if (radio.value === 'new') {
                const maxSlot = presets.reduce((acc, p) => Math.max(acc, p.slot), 0);
                saveNameInput.value = `Моя тема ${maxSlot + 1}`;
            }
        });
    });

    container.querySelector('#theme-save-confirm-btn')?.addEventListener('click', async () => {
        const modeVal = container.querySelector('input[name="theme-save-mode"]:checked')?.value || 'new';
        const currentPreset = presets.find((p) => p.slot === selectedSlot);
        let targetSlot;
        if (modeVal === 'overwrite' && currentPreset) {
            targetSlot = currentPreset.slot;
        } else {
            const used = new Set(presets.map((p) => p.slot));
            targetSlot = Array.from({ length: 30 }, (_, i) => i + 1).find((n) => !used.has(n));
            if (!targetSlot) {
                targetSlot = presets.reduce((acc, p) => Math.max(acc, p.slot), 0) + 1;
            }
        }
        const label = (saveNameInput?.value || '').trim() || (modeVal === 'overwrite' && currentPreset ? currentPreset.name : `Моя тема ${targetSlot}`);
        try {
            state.presets = (await api.savePreset(targetSlot, label, state.settings)) || [];
            state._selectedPresetSlot = targetSlot;
            renderAppearancePanel(container, {
                applyAppearanceToDOM,
                injectCustomFonts,
                showToast,
                onClose,
                onReadingModeChange,
                onReadingRulerChange,
                onLanguageSettingsChange,
            });
            showToast(`Тема «${label}» сохранена`);
        } catch (err) {
            showToast(`Ошибка сохранения темы: ${err}`, true);
        }
    });

    container.querySelector('#theme-delete-btn')?.addEventListener('click', async () => {
        const currentPreset = presets.find((p) => p.slot === selectedSlot);
        if (!currentPreset) return;
        try {
            state.presets = (await api.deletePreset(currentPreset.slot)) || [];
            state._selectedPresetSlot = state.presets[0]?.slot || null;
            renderAppearancePanel(container, {
                applyAppearanceToDOM,
                injectCustomFonts,
                showToast,
                onClose,
                onReadingModeChange,
                onReadingRulerChange,
                onLanguageSettingsChange,
            });
            showToast(`Тема «${currentPreset.name}» удалена`);
        } catch (err) {
            showToast(`Ошибка удаления темы: ${err}`, true);
        }
    });

    const rulerRow = container.querySelector('#reading-ruler-row');
    const rulerCheckbox = container.querySelector('#reading-ruler-checkbox');

    container.querySelectorAll('#reading-mode-toggle .segmented-btn').forEach((btn) => {
        btn.addEventListener('click', () => {
            const nextMode = normalizeReadingMode(btn.dataset.mode);
            if (normalizeReadingMode(state.settings.readingMode) === nextMode) return;
            state.settings.readingMode = nextMode;
            localStorage.setItem('myrreader_appearance', JSON.stringify(state.settings));
            api.saveSettings(state.settings).catch(() => {});
            container.querySelectorAll('#reading-mode-toggle .segmented-btn').forEach((b) => {
                b.classList.toggle('segmented-btn--active', b.dataset.mode === nextMode);
            });
            if (rulerRow) {
                rulerRow.style.display = nextMode === 'ribbon' ? 'flex' : 'none';
            }
            if (onReadingModeChange) {
                onReadingModeChange(nextMode);
            }
        });
    });

    rulerCheckbox?.addEventListener('change', () => {
        const enabled = !!rulerCheckbox.checked;
        state.settings.readingRuler = enabled;
        localStorage.setItem('myrreader_appearance', JSON.stringify(state.settings));
        api.saveSettings(state.settings).catch(() => {});
        if (onReadingRulerChange) {
            onReadingRulerChange(enabled);
        }
    });

    // Stage 10C/10D: English-in-Context settings & Web Speech API en-* voice picker
    if (typeof container._langTtsUnsub === 'function') {
        container._langTtsUnsub();
        container._langTtsUnsub = null;
    }
    const langEnabledCb = container.querySelector('#lang-enabled-checkbox');
    const langControlsEl = container.querySelector('#lang-settings-controls');
    const langProfileSel = container.querySelector('#lang-profile-select');
    const langWindowSel = container.querySelector('#lang-window-select');
    const langTtsBlock = container.querySelector('#lang-tts-block');
    const langTtsVoiceSel = container.querySelector('#lang-tts-voice-select');
    const langTtsHintEl = container.querySelector('#lang-tts-hint');
    const langTtsTestBtn = container.querySelector('#lang-tts-test-btn');

    function refreshEnglishVoices() {
        if (!langTtsVoiceSel || !langTtsHintEl) return;
        const supported = isSpeechSupported();
        if (!supported) {
            langTtsVoiceSel.innerHTML = '<option value="">TTS недоступен</option>';
            langTtsVoiceSel.disabled = true;
            if (langTtsTestBtn) langTtsTestBtn.disabled = true;
            langTtsHintEl.textContent = 'Web Speech API недоступен в этом окружении.';
            langTtsHintEl.hidden = false;
            return;
        }
        const voices = listEnglishVoices();
        const savedUri = String(state.languageSettings?.ttsVoiceUri || '').trim();
        const options = ['<option value="">Автовыбор (en-*)</option>'];
        let foundSaved = !savedUri;
        for (const v of voices) {
            const uri = String(v.voiceURI || v.name || '').trim();
            if (!uri) continue;
            const selected = uri === savedUri;
            if (selected) foundSaved = true;
            const label = `${v.name || uri} (${v.lang || 'en'})`;
            options.push(
                `<option value="${escapeAttr(uri)}" ${selected ? 'selected' : ''}>${escapeHtml(label)}</option>`
            );
        }
        if (!foundSaved && savedUri) {
            options.push(
                `<option value="${escapeAttr(savedUri)}" selected>${escapeHtml(savedUri)} (недоступен)</option>`
            );
        }
        langTtsVoiceSel.innerHTML = options.join('');
        langTtsVoiceSel.disabled = false;
        if (langTtsTestBtn) langTtsTestBtn.disabled = voices.length === 0;
        if (voices.length === 0) {
            langTtsHintEl.textContent = MISSING_EN_VOICE_HINT;
            langTtsHintEl.hidden = false;
        } else {
            langTtsHintEl.textContent = '';
            langTtsHintEl.hidden = true;
        }
    }

    function emitLanguageSettingsChange(patch) {
        const next = normalizeLanguageSettings({ ...state.languageSettings, ...patch });
        state.languageSettings = next;
        if (langEnabledCb) {
            langEnabledCb.checked = next.enabled;
            const span = langEnabledCb.parentElement?.querySelector('span');
            if (span) span.textContent = next.enabled ? 'Вкл' : 'Выкл';
        }
        if (langControlsEl) {
            langControlsEl.classList.toggle('lang-settings-controls--disabled', !next.enabled);
        }
        if (langTtsBlock) {
            langTtsBlock.classList.toggle('lang-tts-block--hidden', next.profile !== 'hearing');
        }
        container.querySelectorAll('#lang-density-toggle .segmented-btn').forEach((b) => {
            b.classList.toggle('segmented-btn--active', b.dataset.density === next.densityPreset);
        });
        api.saveLanguageSettings(next).catch(() => {});
        if (typeof onLanguageSettingsChange === 'function') {
            onLanguageSettingsChange(next);
        }
    }

    langEnabledCb?.addEventListener('change', () => {
        emitLanguageSettingsChange({ enabled: !!langEnabledCb.checked });
    });
    container.querySelectorAll('#lang-density-toggle .segmented-btn').forEach((btn) => {
        btn.addEventListener('click', () => {
            const densityPreset = btn.dataset.density || 'base';
            if (state.languageSettings?.densityPreset === densityPreset) return;
            emitLanguageSettingsChange({ densityPreset });
        });
    });
    langProfileSel?.addEventListener('change', () => {
        emitLanguageSettingsChange({ profile: langProfileSel.value || 'hearing' });
        refreshEnglishVoices();
    });
    langWindowSel?.addEventListener('change', () => {
        emitLanguageSettingsChange({ checkWindowChapters: Number(langWindowSel.value) || 2 });
    });
    langTtsVoiceSel?.addEventListener('change', () => {
        emitLanguageSettingsChange({ ttsVoiceUri: langTtsVoiceSel.value || '' });
    });
    langTtsTestBtn?.addEventListener('click', () => {
        const res = speakEnglishText('Reading in context helps remember new words.', {
            voiceUri: state.languageSettings?.ttsVoiceUri || '',
            showToast,
            onMissingVoice: (msg) => {
                if (langTtsHintEl) {
                    langTtsHintEl.textContent = msg;
                    langTtsHintEl.hidden = false;
                }
            },
        });
        if (!res.ok && res.reason === 'missing_en_voice') {
            refreshEnglishVoices();
        }
    });
    refreshEnglishVoices();
    container._langTtsUnsub = subscribeVoicesChanged(refreshEnglishVoices);

    // Texture chips + auto-alpha behavior (matching Android ReaderPanels.kt)
    const alphaRange = container.querySelector('#bg-alpha-range');
    const alphaVal = container.querySelector('#bg-alpha-val');
    const textureLabel = container.querySelector('#texture-label');
    container.querySelectorAll('#texture-chips .texture-chip').forEach((chip) => {
        chip.addEventListener('click', () => {
            const key = chip.dataset.bgImage || '';
            const [r, g, b, curAlpha] = parseArgbHex(state.settings.backgroundColor, [251, 248, 241, 255]);
            let nextAlpha = curAlpha;
            if (key && curAlpha === 255) {
                nextAlpha = 0;
            } else if (!key && curAlpha < 20) {
                nextAlpha = 255;
            }
            state.settings.backgroundImage = key;
            state.settings.backgroundColor = toArgbHex(r, g, b, nextAlpha);
            container.querySelectorAll('#texture-chips .texture-chip').forEach((c) => {
                c.classList.toggle('texture-chip--active', (c.dataset.bgImage || '') === key);
            });
            if (textureLabel) textureLabel.textContent = describeBgImage(key);
            if (alphaRange) alphaRange.value = String(nextAlpha);
            if (alphaVal) alphaVal.textContent = `${Math.round((nextAlpha * 100) / 255)}%`;
            persistSettings(false);
        });
    });

    if (alphaRange) {
        alphaRange.addEventListener('input', () => {
            const newAlpha = Math.max(0, Math.min(255, Number(alphaRange.value)));
            const [r, g, b] = parseArgbHex(state.settings.backgroundColor, [251, 248, 241, 255]);
            state.settings.backgroundColor = toArgbHex(r, g, b, newAlpha);
            if (alphaVal) alphaVal.textContent = `${Math.round((newAlpha * 100) / 255)}%`;
            persistSettings(false);
        });
    }

    container.querySelector('#fg-picker-slot').appendChild(
        createColorPicker({
            label: 'Цвет шрифта',
            initialColor: toRgbHex(s.textColor, '#24211E'),
            onChange: (hex) => {
                state.settings.textColor = hex;
                persistSettings(false);
            },
        })
    );

    container.querySelector('#bg-picker-slot').appendChild(
        createColorPicker({
            label: 'Цвет фона',
            initialColor: toRgbHex(s.backgroundColor, '#FBF8F1'),
            onChange: (hex) => {
                const [, , , curAlpha] = parseArgbHex(state.settings.backgroundColor, [251, 248, 241, 255]);
                const [r, g, b] = parseArgbHex(hex, [251, 248, 241, 255]);
                state.settings.backgroundColor = curAlpha < 255 ? toArgbHex(r, g, b, curAlpha) : hex;
                persistSettings(false);
            },
        })
    );

    updateContrastBadge();

    const fontSelect = container.querySelector('#font-select');
    fontSelect.addEventListener('change', () => {
        state.settings.fontFamily = fontSelect.value;
        persistSettings(true);
    });

    container.querySelector('#upload-font-btn').addEventListener('click', async () => {
        try {
            const added = await api.uploadFontDialog();
            if (!added) return;
            state.customFonts = (await api.listFonts()) || [];
            injectCustomFonts(state.customFonts);
            state.settings.fontFamily = `"${added.family}", serif`;
            fontSelect.innerHTML = renderFontOptions(state.settings.fontFamily);
            persistSettings(true);
            showToast(`Шрифт «${added.name}» загружен`);
        } catch (err) {
            showToast(`Ошибка загрузки шрифта: ${err}`, true);
        }
    });

    const sizeRange = container.querySelector('#font-size-range');
    const sizeVal = container.querySelector('#font-size-val');
    sizeRange.addEventListener('input', () => {
        state.settings.fontSize = Number(sizeRange.value);
        sizeVal.textContent = `${state.settings.fontSize} px`;
        persistSettings(true);
    });

    const lhRange = container.querySelector('#line-height-range');
    const lhVal = container.querySelector('#line-height-val');
    lhRange.addEventListener('input', () => {
        state.settings.lineHeight = Number(lhRange.value);
        lhVal.textContent = state.settings.lineHeight.toFixed(2);
        persistSettings(true);
    });

    const widthRange = container.querySelector('#col-width-range');
    const widthVal = container.querySelector('#col-width-val');
    widthRange.addEventListener('input', () => {
        state.settings.columnWidth = Number(widthRange.value);
        widthVal.textContent = `${state.settings.columnWidth} px`;
        persistSettings(true);
    });

    container.querySelector('#close-settings-btn').addEventListener('click', onClose);
}

function describeBgImage(bgImage) {
    const found = TEXTURE_CHOICES.find((t) => t.key === (bgImage || ''));
    return found ? found.label : 'Своя';
}

function renderFontOptions(selected) {
    const sysOpts = SYSTEM_FONTS.map(
        (f) => `<option value='${f.value}' ${selected === f.value ? 'selected' : ''}>${f.label}</option>`
    ).join('');

    if (!state.customFonts || state.customFonts.length === 0) {
        return `<optgroup label="Базовые шрифты">${sysOpts}</optgroup>`;
    }

    const customOpts = state.customFonts
        .map((f) => {
            const val = `"${f.family}", serif`;
            return `<option value='${val}' ${selected === val ? 'selected' : ''}>${f.name}</option>`;
        })
        .join('');

    return `
        <optgroup label="Загруженные шрифты">${customOpts}</optgroup>
        <optgroup label="Базовые шрифты">${sysOpts}</optgroup>
    `;
}

function contrastRatio(hex1, hex2) {
    const lum = (hex) => {
        const c = (hex || '#000000').replace('#', '');
        const rgb = [0, 2, 4].map((i) => {
            const v = parseInt(c.slice(i, i + 2), 16) / 255;
            return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
        });
        return 0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2];
    };
    const l1 = lum(hex1);
    const l2 = lum(hex2);
    return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

function escapeHtml(str) {
    return String(str || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function escapeAttr(str) {
    return escapeHtml(str).replace(/'/g, '&#39;');
}
