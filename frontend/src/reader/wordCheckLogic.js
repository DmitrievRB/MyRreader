export const WORD_CHECK_MIN_ITEMS = 3;
export const WORD_CHECK_MAX_ITEMS = 5;

const BLANK_REGEX = /_{2,}|\[\.\.\.\]|\.{3,}|…/;

export function normalizeCheckWindowSize(raw) {
    const n = Number(raw);
    if (!Number.isFinite(n) || n < 1) return 2;
    if (n > 3) return 3;
    return Math.round(n);
}

/**
 * Tracks completed chapters inside a reading window (1–3 chapters) and decides when
 * to query the backend for an optional word check of 3–5 silent words.
 */
export class WordCheckWindowTracker {
    constructor({ windowChapters = 2 } = {}) {
        this.windowChapters = normalizeCheckWindowSize(windowChapters);
        this.visitedChapters = new Set();
        this.completedWindows = new Set();
        this.checkedChapters = new Set();
        this.inFlight = false;
    }

    setWindowChapters(windowChapters) {
        this.windowChapters = normalizeCheckWindowSize(windowChapters);
    }

    /**
     * Records a forward transition prevChapterIdx -> nextChapterIdx.
     * Returns sorted chapter indices to check, or null when the window is not ready.
     */
    recordChapterTransition(prevChapterIdx, nextChapterIdx) {
        if (this.inFlight) return null;
        const prev = Number(prevChapterIdx);
        const next = Number(nextChapterIdx);
        if (!Number.isInteger(prev) || prev < 0 || !Number.isInteger(next) || next <= prev) {
            return null;
        }
        if (this.checkedChapters.has(prev)) {
            return null;
        }
        this.visitedChapters.add(prev);
        if (this.visitedChapters.size < this.windowChapters) {
            return null;
        }
        const sorted = Array.from(this.visitedChapters).sort((a, b) => a - b);
        const key = sorted.join(',');
        if (this.completedWindows.has(key)) {
            return null;
        }
        return sorted;
    }

    markWindowShown(chapters) {
        const sorted = Array.from(new Set(chapters || []))
            .filter((n) => Number.isInteger(n) && n >= 0)
            .sort((a, b) => a - b);
        if (sorted.length > 0) {
            this.completedWindows.add(sorted.join(','));
            for (const ch of sorted) {
                this.checkedChapters.add(ch);
            }
        }
        this.visitedChapters.clear();
    }

    trimToWindowSize() {
        if (this.visitedChapters.size <= this.windowChapters) return;
        const sorted = Array.from(this.visitedChapters).sort((a, b) => a - b);
        const keep = sorted.slice(-this.windowChapters);
        this.visitedChapters = new Set(keep);
    }

    reset() {
        this.visitedChapters.clear();
        this.completedWindows.clear();
        this.checkedChapters.clear();
        this.inFlight = false;
    }
}

export function formatMaskedSentence(sentence, targetText = '') {
    const raw = String(sentence || '').trim();
    if (!raw) return '...';
    if (BLANK_REGEX.test(raw)) {
        return raw.replace(BLANK_REGEX, '...');
    }
    const target = String(targetText || '').trim();
    if (target) {
        const escaped = target.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
        const re = new RegExp(`\\b${escaped}\\b`, 'i');
        if (re.test(raw)) {
            return raw.replace(re, '...');
        }
    }
    return `${raw} ...`;
}

export function formatFilledSentence(sentence, targetText = '') {
    const raw = String(sentence || '').trim();
    const target = String(targetText || '').trim();
    if (!raw) return target;
    if (BLANK_REGEX.test(raw)) {
        return raw.replace(BLANK_REGEX, target || '...');
    }
    return raw;
}

function joinMaskedAnchor(left, right) {
    let out = '';
    if (left) {
        out += left;
        const last = left[left.length - 1];
        if (!'«(["„'.includes(last)) {
            out += ' ';
        }
    }
    out += '...';
    if (right) {
        const first = right[0];
        if (!',.!?;:»)]…"“'.includes(first)) {
            out += ' ';
        }
        out += right;
    }
    return out.trim();
}

export function buildMaskedAnchorSentence(textAnchor, sourceText = '') {
    const rawPrefix = String(textAnchor?.prefix || '');
    const rawAnchor = String(textAnchor?.anchor || '');
    const rawSuffix = String(textAnchor?.suffix || '');
    const source = String(sourceText || '').trim();

    if (rawAnchor.trim() && source) {
        const anchorCps = Array.from(rawAnchor.toLocaleLowerCase('ru-RU'));
        const sourceCps = Array.from(source.toLocaleLowerCase('ru-RU'));
        const rawAnchorCps = Array.from(rawAnchor);
        if (sourceCps.length > 0 && sourceCps.length <= anchorCps.length) {
            for (let i = 0; i <= anchorCps.length - sourceCps.length; i++) {
                let matched = true;
                for (let j = 0; j < sourceCps.length; j++) {
                    if (anchorCps[i + j] !== sourceCps[j]) {
                        matched = false;
                        break;
                    }
                }
                if (matched) {
                    const left = (rawPrefix + rawAnchorCps.slice(0, i).join('')).trim();
                    const right = (rawAnchorCps.slice(i + sourceCps.length).join('') + rawSuffix).trim();
                    if (left || right) {
                        return joinMaskedAnchor(left, right);
                    }
                    break;
                }
            }
        }
    }
    const left = rawPrefix.trim();
    const right = rawSuffix.trim();
    if (left || right) {
        return joinMaskedAnchor(left, right);
    }
    return '...';
}

/**
 * Resolves question prompt, choices, and expected answer according to user profile.
 * - hearing: shows large Russian word (`ru` / `sourceText`) + optional hint, TTS for the English
 *   target word only (no English sentence), and checks `wordOptions`.
 * - deaf: no audio; shows masked Russian book context from `textAnchor` (ignoring English
 *   `checkPrompt.sentence`) with `...`, and checks `wordOptions`.
 */
export function buildCheckCardView(item, profile = 'hearing') {
    const isDeaf = profile === 'deaf';
    const targetText = String(item?.targetText || item?.displayText || item?.lemma || '').trim();
    const sourceText = String(item?.sourceText || '').trim();
    const ru = String(item?.ru || '').trim();
    const hint = String(item?.hint || '').trim();
    const wordOpts =
        Array.isArray(item?.wordOptions) && item.wordOptions.length >= 2
            ? item.wordOptions
            : [targetText, ...(item?.distractors || [])].filter(Boolean);
    const correctAnswer = String(item?.correctWord || targetText).trim();

    if (isDeaf) {
        const hasAnchor = Boolean(
            String(item?.textAnchor?.prefix || '').trim() ||
                String(item?.textAnchor?.anchor || '').trim() ||
                String(item?.textAnchor?.suffix || '').trim()
        );
        const masked = hasAnchor
            ? buildMaskedAnchorSentence(item.textAnchor, sourceText)
            : String(item?.maskedSentence || '').trim() || '...';
        return {
            mode: 'deaf',
            allowAudio: false,
            questionLabel: 'Выберите слово, подходящее по смыслу вместо многоточия (...)',
            promptText: masked,
            headword: '',
            ipa: '',
            speakWordText: '',
            speakSentenceText: '',
            options: wordOpts,
            correctAnswer,
            clueText: ru || hint,
            explanationWord: targetText,
            explanationRu: ru || sourceText,
            explanationHint: hint,
        };
    }

    const ruHeadword = ru || sourceText || targetText;
    return {
        mode: 'hearing',
        allowAudio: true,
        questionLabel: 'Выберите английский перевод слова',
        promptText: '',
        headword: ruHeadword,
        ipa: '',
        speakWordText: targetText,
        speakSentenceText: '',
        options: wordOpts,
        correctAnswer,
        clueText: hint,
        explanationWord: targetText,
        explanationRu: ru || sourceText,
        explanationHint: hint,
    };
}

export function isOptionCorrect(selected, correctAnswer) {
    return String(selected || '').trim().toLowerCase() === String(correctAnswer || '').trim().toLowerCase();
}

export function mapCheckOutcomeToEventType(outcome) {
    if (outcome === 'pass' || outcome === 'check_pass') return 'check_pass';
    if (outcome === 'fail' || outcome === 'check_fail') return 'check_fail';
    return 'check_skip';
}

const BUILTIN_BG_COLORS = {
    'builtin:leather': '#2B1E17',
    'builtin:slate': '#2B343C',
    'builtin:night_stone': '#1A1C20',
    'builtin:parchment': '#EBE0C9',
    'builtin:warm_paper': '#F3EBDA',
};

function parseBookHexArgb(hex, fallbackRgb = '#FBF8F1', fallbackAlpha = 255) {
    const clean = String(hex || '').trim().replace(/^#/, '');
    if (/^[0-9a-fA-F]{8}$/.test(clean)) {
        return {
            a: parseInt(clean.slice(0, 2), 16),
            r: parseInt(clean.slice(2, 4), 16),
            g: parseInt(clean.slice(4, 6), 16),
            b: parseInt(clean.slice(6, 8), 16),
        };
    }
    if (/^[0-9a-fA-F]{6}$/.test(clean)) {
        return {
            a: fallbackAlpha,
            r: parseInt(clean.slice(0, 2), 16),
            g: parseInt(clean.slice(2, 4), 16),
            b: parseInt(clean.slice(4, 6), 16),
        };
    }
    const fb = fallbackRgb.replace(/^#/, '');
    return {
        a: fallbackAlpha,
        r: parseInt(fb.slice(0, 2), 16),
        g: parseInt(fb.slice(2, 4), 16),
        b: parseInt(fb.slice(4, 6), 16),
    };
}

function rgbToHex({ r, g, b }) {
    const h = (n) => Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, '0').toUpperCase();
    return `#${h(r)}${h(g)}${h(b)}`;
}

function channelToLinear(v) {
    const c = Math.max(0, Math.min(1, v / 255));
    return c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
}

export function relativeLuminanceHex(hex) {
    const rgb = parseBookHexArgb(hex);
    return 0.2126 * channelToLinear(rgb.r) + 0.7152 * channelToLinear(rgb.g) + 0.0722 * channelToLinear(rgb.b);
}

export function contrastRatioHex(bgHex, fgHex) {
    const l1 = relativeLuminanceHex(bgHex);
    const l2 = relativeLuminanceHex(fgHex);
    const bright = Math.max(l1, l2);
    const dark = Math.min(l1, l2);
    return (bright + 0.05) / (dark + 0.05);
}

/**
 * Resolves accessible modal colors matching the current reading theme
 * (including builtin textures and a WCAG 4.5:1 contrast safety guard).
 */
export function resolveBookThemeColors(bookSettings) {
    const fontFamily = String(bookSettings?.fontFamily || 'Georgia, serif').trim();
    const bgParsed = parseBookHexArgb(bookSettings?.backgroundColor, '#FBF8F1', 255);
    const fgParsed = parseBookHexArgb(bookSettings?.textColor, '#24211E', 255);
    const fg = rgbToHex(fgParsed);
    const fgLum = relativeLuminanceHex(fg);
    const bgKey = String(bookSettings?.backgroundImage || '').trim();

    let bg = rgbToHex(bgParsed);
    if (BUILTIN_BG_COLORS[bgKey]) {
        bg = BUILTIN_BG_COLORS[bgKey];
    } else if (bgKey.startsWith('custom:')) {
        if (bgParsed.a < 180) {
            bg = fgLum > 0.45 ? '#1E1D1B' : '#FBF8F1';
        }
    }

    if (contrastRatioHex(bg, fg) < 4.5) {
        if (fgLum > 0.45) {
            bg = bgKey === 'builtin:leather' ? '#241B15' : '#1E1D1B';
        } else {
            bg = '#FBF8F1';
        }
    }

    const isDark = relativeLuminanceHex(bg) < 0.25;
    return {
        fontFamily,
        bg,
        fg,
        isDark,
        headerBg: isDark ? 'rgba(255, 255, 255, 0.04)' : 'rgba(0, 0, 0, 0.03)',
        surfaceBg: isDark ? 'rgba(255, 255, 255, 0.06)' : 'rgba(0, 0, 0, 0.03)',
        muted: isDark ? 'rgba(245, 238, 224, 0.72)' : 'rgba(36, 33, 30, 0.68)',
        border: isDark ? 'rgba(218, 185, 118, 0.32)' : 'rgba(128, 108, 86, 0.30)',
        borderStrong: isDark ? 'rgba(218, 185, 118, 0.52)' : 'rgba(128, 108, 86, 0.48)',
        accent: isDark ? '#D4AF6A' : '#8A672C',
        btnBg: isDark ? '#D4AF6A' : '#2A221B',
        btnFg: isDark ? '#1E1712' : '#E8C984',
        pass: isDark ? '#52B788' : '#2D6A4F',
        fail: isDark ? '#E07A7A' : '#9B2C2C',
    };
}

export function buildWordCheckEventInput(item, eventType, timestampMs = Date.now()) {
    const type = mapCheckOutcomeToEventType(eventType);
    const lemma = String(item?.lemma || '').trim().toLowerCase();
    const displayText = String(item?.displayText || item?.targetText || lemma).trim();
    return {
        eventUuid: '',
        entityUuid: String(item?.entityUuid || '').trim(),
        lemma,
        displayText,
        bookFileHash: String(item?.bookFileHash || '').trim().toLowerCase(),
        bookFileMd5: String(item?.bookFileMd5 || '').trim().toLowerCase(),
        entryId: String(item?.entryId || '').trim(),
        type,
        timestampMs: Math.round(timestampMs),
    };
}
