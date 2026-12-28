export const MISSING_EN_VOICE_HINT =
    'Английский голос TTS не найден в Windows. Откройте Параметры → Время и язык → Речь → Управление голосами и добавьте английский пакет (en-US / en-GB).';

export function getSpeechSynthesis(customSynth) {
    if (customSynth) return customSynth;
    if (typeof window !== 'undefined' && 'speechSynthesis' in window && window.speechSynthesis) {
        return window.speechSynthesis;
    }
    return null;
}

export function isSpeechSupported(customSynth) {
    return Boolean(getSpeechSynthesis(customSynth));
}

export function isEnglishVoice(voice) {
    if (!voice) return false;
    return /^en([-_]|$)/i.test(String(voice.lang || '').trim());
}

export function listEnglishVoices(customSynth) {
    const synth = getSpeechSynthesis(customSynth);
    if (!synth || typeof synth.getVoices !== 'function') return [];
    const all = synth.getVoices() || [];
    return all
        .filter(isEnglishVoice)
        .slice()
        .sort((a, b) => {
            const localDiff = Number(Boolean(b.localService)) - Number(Boolean(a.localService));
            if (localDiff !== 0) return localDiff;
            const langDiff = String(a.lang || '').localeCompare(String(b.lang || ''));
            if (langDiff !== 0) return langDiff;
            return String(a.name || '').localeCompare(String(b.name || ''));
        });
}

export function pickEnglishVoice(voices, preferredVoiceUri = '') {
    const list = (voices || []).filter(isEnglishVoice);
    if (list.length === 0) return null;
    const pref = String(preferredVoiceUri || '').trim();
    if (pref) {
        const byUri = list.find((v) => String(v.voiceURI || '').trim() === pref);
        if (byUri) return byUri;
        const byName = list.find((v) => String(v.name || '').trim() === pref);
        if (byName) return byName;
    }
    const enUS = list.find((v) => /^en[-_]us$/i.test(String(v.lang || '').trim()));
    if (enUS) return enUS;
    const enGB = list.find((v) => /^en[-_]gb$/i.test(String(v.lang || '').trim()));
    if (enGB) return enGB;
    return list[0];
}

export function stopSpeech(customSynth) {
    const synth = getSpeechSynthesis(customSynth);
    if (!synth || typeof synth.cancel !== 'function') return;
    try {
        synth.cancel();
    } catch (_) {
        // ignore Web Speech cancel errors
    }
}

export function speakEnglishText(
    text,
    { voiceUri = '', rate = 0.92, synth: customSynth = null, showToast = null, onMissingVoice = null, onError = null } = {}
) {
    const clean = String(text || '').replace(/\u00AD/g, '').trim();
    if (!clean) return { ok: false, reason: 'empty' };

    const synth = getSpeechSynthesis(customSynth);
    if (!synth || typeof synth.speak !== 'function') {
        const msg = 'Озвучка TTS недоступна в этом окружении.';
        showToast?.(msg, true);
        onError?.(msg);
        return { ok: false, reason: 'unsupported' };
    }

    const allVoices = typeof synth.getVoices === 'function' ? synth.getVoices() || [] : [];
    const enVoices = allVoices.filter(isEnglishVoice);
    if (allVoices.length > 0 && enVoices.length === 0) {
        onMissingVoice?.(MISSING_EN_VOICE_HINT);
        showToast?.(MISSING_EN_VOICE_HINT, true);
        return { ok: false, reason: 'missing_en_voice' };
    }

    const voice = pickEnglishVoice(enVoices, voiceUri);
    try {
        if (typeof synth.cancel === 'function') synth.cancel();
        const utter = new SpeechSynthesisUtterance(clean);
        utter.lang = voice?.lang || 'en-US';
        if (voice) utter.voice = voice;
        utter.rate = rate;
        synth.speak(utter);
        return { ok: true, voice };
    } catch (_) {
        const msg = 'Не удалось воспроизвести озвучку.';
        showToast?.(msg, true);
        onError?.(msg);
        return { ok: false, reason: 'error' };
    }
}

export function subscribeVoicesChanged(callback, customSynth) {
    const synth = getSpeechSynthesis(customSynth);
    if (!synth || typeof callback !== 'function') return () => {};
    if (typeof synth.addEventListener === 'function') {
        synth.addEventListener('voiceschanged', callback);
        return () => {
            try {
                synth.removeEventListener('voiceschanged', callback);
            } catch (_) {}
        };
    }
    const prev = synth.onvoiceschanged;
    synth.onvoiceschanged = (...args) => {
        if (typeof prev === 'function') prev(...args);
        callback(...args);
    };
    return () => {
        if (synth.onvoiceschanged === callback) {
            synth.onvoiceschanged = prev || null;
        }
    };
}
