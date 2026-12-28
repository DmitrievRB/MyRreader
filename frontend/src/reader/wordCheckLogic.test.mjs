import test from 'node:test';
import assert from 'node:assert/strict';

import {
    WordCheckWindowTracker,
    buildCheckCardView,
    buildMaskedAnchorSentence,
    buildWordCheckEventInput,
    formatFilledSentence,
    formatMaskedSentence,
    isOptionCorrect,
    mapCheckOutcomeToEventType,
} from './wordCheckLogic.js';
import {
    MISSING_EN_VOICE_HINT,
    listEnglishVoices,
    pickEnglishVoice,
    speakEnglishText,
} from './ttsHelper.js';

test('WordCheckWindowTracker triggers on forward window of 1–3 chapters and avoids duplicates', () => {
    const tracker = new WordCheckWindowTracker({ windowChapters: 2 });

    // Going backwards never triggers
    assert.equal(tracker.recordChapterTransition(2, 1), null);
    // Single forward step is not enough for window=2
    assert.equal(tracker.recordChapterTransition(0, 1), null);
    // Second forward step completes [0, 1]
    const ready = tracker.recordChapterTransition(1, 2);
    assert.deepEqual(ready, [0, 1]);

    // Marking shown clears visited chapters and prevents repeating [0, 1]
    tracker.markWindowShown(ready);
    assert.equal(tracker.recordChapterTransition(0, 1), null);

    // Changing window size to 1 triggers immediately on next forward chapter transition
    tracker.setWindowChapters(1);
    const nextReady = tracker.recordChapterTransition(2, 3);
    assert.deepEqual(nextReady, [2]);
    tracker.markWindowShown(nextReady);

    // If window shrinks after collecting chapters without showing modal, trimToWindowSize retains latest N
    tracker.setWindowChapters(3);
    assert.equal(tracker.recordChapterTransition(3, 4), null);
    assert.equal(tracker.recordChapterTransition(4, 5), null);
    assert.equal(tracker.visitedChapters.size, 2);
    tracker.setWindowChapters(1);
    tracker.trimToWindowSize();
    assert.deepEqual(Array.from(tracker.visitedChapters), [4]);
});

test('buildCheckCardView configures hearing (RU word + TTS word + EN options) and deaf (RU textAnchor ellipsis + no audio)', () => {
    const item = {
        entryId: 'ch0_window',
        lemma: 'window',
        entityUuid: 'uuid-win',
        displayText: 'window',
        targetText: 'window',
        sourceText: 'окно',
        bookFileHash: 'SHA-1',
        bookFileMd5: 'MD5-1',
        ru: 'окно',
        hint: 'сущ.; оконный проём',
        ipa: '/ˈwɪn.doʊ/',
        sentence: 'She opened the ___ to let fresh air in.',
        filledSentence: 'She opened the window to let fresh air in.',
        maskedSentence: 'Она открыла ... и впустила свежий воздух.',
        distractors: ['table', 'river', 'jacket'],
        wordOptions: ['table', 'window', 'river', 'jacket'],
        meaningOptions: ['стол', 'окно', 'река', 'куртка'],
        correctWord: 'window',
        correctMeaning: 'окно',
    };

    const hearing = buildCheckCardView(item, 'hearing');
    assert.equal(hearing.mode, 'hearing');
    assert.equal(hearing.allowAudio, true);
    assert.equal(hearing.headword, 'окно');
    assert.equal(hearing.ipa, '');
    assert.equal(hearing.speakWordText, 'window');
    assert.equal(hearing.speakSentenceText, '');
    assert.equal(hearing.promptText, '');
    assert.equal(hearing.clueText, 'сущ.; оконный проём');
    assert.deepEqual(hearing.options, ['table', 'window', 'river', 'jacket']);
    assert.equal(hearing.correctAnswer, 'window');

    const deaf = buildCheckCardView(item, 'deaf');
    assert.equal(deaf.mode, 'deaf');
    assert.equal(deaf.allowAudio, false);
    assert.equal(deaf.speakWordText, '');
    assert.equal(deaf.speakSentenceText, '');
    assert.equal(deaf.promptText, 'Она открыла ... и впустила свежий воздух.');
    assert.deepEqual(deaf.options, ['table', 'window', 'river', 'jacket']);
    assert.equal(deaf.correctAnswer, 'window');

    // Deaf mode prefers Russian textAnchor over any English sentence or legacy English maskedSentence
    const deafFromAnchor = buildCheckCardView(
        {
            ...item,
            maskedSentence: 'She opened the ... to let fresh air in.',
            textAnchor: {
                prefix: 'Она быстро распахнула ',
                anchor: 'окно, и прохладный ветер сразу ворвался в тихую ко',
                suffix: 'мнату у самого сада.',
            },
        },
        'deaf'
    );
    assert.equal(
        deafFromAnchor.promptText,
        'Она быстро распахнула ..., и прохладный ветер сразу ворвался в тихую комнату у самого сада.'
    );
    assert.equal(deafFromAnchor.promptText.includes('She opened'), false);

    // Direct helper check for deaf fallback without textAnchor or maskedSentence (must NOT show English sentence)
    const deafNoContext = buildCheckCardView({ ...item, maskedSentence: '' }, 'deaf');
    assert.equal(deafNoContext.promptText, '...');

    assert.equal(
        buildMaskedAnchorSentence(
            { prefix: 'Он поднял ', anchor: 'фонарь над дверью.', suffix: '' },
            'фонарь'
        ),
        'Он поднял ... над дверью.'
    );
});

test('sentence formatters, option grading, and event payload mapping work as expected', () => {
    assert.equal(formatMaskedSentence('Open the ___ please.', 'window'), 'Open the ... please.');
    assert.equal(formatMaskedSentence('Open the window please.', 'window'), 'Open the ... please.');
    assert.equal(formatFilledSentence('Open the ___ please.', 'window'), 'Open the window please.');

    assert.equal(isOptionCorrect(' Window ', 'window'), true);
    assert.equal(isOptionCorrect('river', 'window'), false);
    assert.equal(mapCheckOutcomeToEventType('pass'), 'check_pass');
    assert.equal(mapCheckOutcomeToEventType('fail'), 'check_fail');
    assert.equal(mapCheckOutcomeToEventType('other'), 'check_skip');

    const payload = buildWordCheckEventInput(
        {
            lemma: 'Window',
            entityUuid: 'e-1',
            targetText: 'window',
            bookFileHash: 'ABC',
            bookFileMd5: 'DEF',
            entryId: 'ch0_window',
        },
        'check_fail',
        12345.6
    );
    assert.deepEqual(payload, {
        eventUuid: '',
        entityUuid: 'e-1',
        lemma: 'window',
        displayText: 'window',
        bookFileHash: 'abc',
        bookFileMd5: 'def',
        entryId: 'ch0_window',
        type: 'check_fail',
        timestampMs: 12346,
    });
});

test('ttsHelper filters en-* voices, honors saved voiceURI, and reports missing Windows voice', () => {
    const voices = [
        { name: 'Irina', lang: 'ru-RU', voiceURI: 'ru-irina', localService: true },
        { name: 'George', lang: 'en-GB', voiceURI: 'en-gb-george', localService: false },
        { name: 'David', lang: 'en-US', voiceURI: 'en-us-david', localService: true },
        { name: 'Zira', lang: 'en-US', voiceURI: 'en-us-zira', localService: true },
    ];
    const mockSynth = {
        getVoices: () => voices,
        cancel() {},
        speak() {},
    };

    const en = listEnglishVoices(mockSynth);
    assert.equal(en.length, 3);
    assert.equal(en[0].voiceURI, 'en-us-david');
    assert.equal(pickEnglishVoice(en, 'en-gb-george')?.voiceURI, 'en-gb-george');
    assert.equal(pickEnglishVoice(en, '')?.voiceURI, 'en-us-david');

    let missingMsg = '';
    const ruOnlySynth = {
        getVoices: () => [{ name: 'Irina', lang: 'ru-RU', voiceURI: 'ru-irina' }],
        cancel() {},
        speak() {
            throw new Error('should not speak without en-* voice');
        },
    };
    const res = speakEnglishText('window', {
        synth: ruOnlySynth,
        onMissingVoice: (msg) => {
            missingMsg = msg;
        },
    });
    assert.equal(res.ok, false);
    assert.equal(res.reason, 'missing_en_voice');
    assert.equal(missingMsg, MISSING_EN_VOICE_HINT);
});
