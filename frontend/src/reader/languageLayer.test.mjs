import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

registerHooks({
    load(url, context, nextLoad) {
        if (/\.(jpg|jpeg|png|webp|svg|ttf|otf|woff2?)$/i.test(url)) {
            return { format: 'module', shortCircuit: true, source: 'export default "mock-asset";' };
        }
        return nextLoad(url, context);
    },
});

// Minimal DOM & Canvas 2D stubs so PaginatorEngine can run headlessly in Node.
function makeMockCtx() {
    const drawnTexts = [];
    const ctx = {
        font: '18px Georgia, serif',
        fillStyle: '#000',
        strokeStyle: '#000',
        lineWidth: 1,
        textAlign: 'left',
        textBaseline: 'top',
        globalAlpha: 1,
        globalCompositeOperation: 'source-over',
        _drawnTexts: drawnTexts,
        measureText(text) {
            return { width: Array.from(String(text || '')).length * 8 };
        },
        save() {},
        restore() {},
        scale() {},
        drawImage() {},
        fillRect() {},
        strokeRect() {},
        beginPath() {},
        closePath() {},
        moveTo() {},
        lineTo() {},
        quadraticCurveTo() {},
        stroke() {},
        fill() {},
        setLineDash() {},
        fillText(text, x, y) {
            drawnTexts.push({ text, x, y, fillStyle: this.fillStyle });
        },
    };
    return ctx;
}

if (typeof globalThis.document === 'undefined') {
    globalThis.document = {
        createElement(tag) {
            if (tag === 'canvas') {
                const ctx = makeMockCtx();
                return {
                    width: 0,
                    height: 0,
                    getContext() {
                        return ctx;
                    },
                };
            }
            return {};
        },
    };
}

const { resolveQuoteRangeInChapter } = await import('../textAnchor.js');
const { PaginatorEngine } = await import('./PaginatorEngine.js');
const { VocabExposureTracker, MIN_DWELL_TIME_MS, EXPOSURE_COOLDOWN_MS } = await import('./vocabExposureTracker.js');

function makeCleanIndex(text) {
    const cps = Array.from(text);
    return {
        cleanText: text,
        cleanCodePoints: cps,
        totalCleanLen: cps.length,
        nodes: [],
    };
}

function makeAnchor(text, target, occurrence = 0) {
    let from = 0;
    let utf16 = -1;
    for (let i = 0; i <= occurrence; i++) {
        utf16 = text.indexOf(target, from);
        assert.ok(utf16 >= 0, `target "${target}" not found (occurrence ${occurrence})`);
        from = utf16 + target.length;
    }
    const startCp = Array.from(text.slice(0, utf16)).length;
    const lenCp = Array.from(target).length;
    const cps = Array.from(text);
    const anchorEnd = Math.min(cps.length, startCp + Math.max(48, lenCp));
    return {
        charOffset: startCp,
        lengthCp: lenCp,
        textAnchor: {
            prefix: cps.slice(Math.max(0, startCp - 24), startCp).join(''),
            anchor: cps.slice(startCp, anchorEnd).join(''),
            suffix: cps.slice(anchorEnd, Math.min(cps.length, anchorEnd + 24)).join(''),
        },
    };
}

function setupPaginatorWithBlocks(blocks, cleanText, { footnoteRanges = [], headingRanges = [] } = {}) {
    const engine = new PaginatorEngine();
    // Bypass HTML DOM parsing in Node by populating parsed block representation directly.
    engine.chapter = { index: 0, title: 'Глава 1', html: '<p>mock</p>' };
    engine.blocks = blocks;
    engine.cleanCodePoints = Array.from(cleanText);
    engine.cleanText = cleanText;
    engine._chapterWordCount = (cleanText.match(/[\p{L}\p{N}]+/gu) || []).length;
    engine._footnoteRanges = footnoteRanges;
    engine._headingRanges = headingRanges;
    return engine;
}

function makeTheme() {
    return {
        cacheKey: 'test-light',
        pageBg: '#fbf8f1',
        textColor: '#24211e',
        headingColor: '#1a1714',
        metaColor: '#665b4f',
        accent: '#9c7838',
        accentBright: '#b9872d',
        isDark: false,
    };
}

function makeLayout() {
    return {
        pageW: 600,
        pageH: 800,
        paddingTop: 48,
        paddingBottom: 44,
        paddingX: 40,
        showHeader: false,
        showFooter: false,
    };
}

test('resolveQuoteRangeInChapter strict mode rejects approx matches and resolves LayerEntry anchors', () => {
    const text = 'Он медленно подошёл к окну и посмотрел на тёмную улицу внизу, где горели фонари.';
    const idx = makeCleanIndex(text);

    // Non-strict falls back to approx: true
    const approx = resolveQuoteRangeInChapter(idx, {
        sourceText: 'несуществующее',
        charOffset: 10,
    });
    assert.ok(approx);
    assert.equal(approx.approx, true);

    // Strict rejects approx fallback
    const rejectedMissing = resolveQuoteRangeInChapter(
        idx,
        { sourceText: 'несуществующее', charOffset: 10 },
        { strict: true }
    );
    assert.equal(rejectedMissing, null);

    // Strict rejects broken textAnchor even if sourceText exists elsewhere in chapter
    const rejectedBrokenAnchor = resolveQuoteRangeInChapter(
        idx,
        {
            sourceText: 'окну',
            charOffset: 22,
            textAnchor: { prefix: 'другой контекст ', anchor: 'совсем чужой якорь текста', suffix: '' },
        },
        { strict: true }
    );
    assert.equal(rejectedBrokenAnchor, null);

    // Strict resolves exact LayerEntry with sourceText + textAnchor
    const a = makeAnchor(text, 'окну');
    const exact = resolveQuoteRangeInChapter(
        idx,
        {
            sourceText: 'окну',
            charOffset: a.charOffset,
            lengthCp: a.lengthCp,
            textAnchor: a.textAnchor,
        },
        { strict: true }
    );
    assert.ok(exact);
    assert.equal(exact.approx, false);
    assert.equal(idx.cleanCodePoints.slice(exact.startChar, exact.endChar).join(''), 'окну');
});

test('PaginatorEngine filters stage <= 2, enforces strict layer priority, and restores after quote removal', () => {
    const p1 = 'Заголовок первой главы';
    const p2 = 'Он медленно подошёл к окну и сказал доброе утро соседу, потом взял старую книгу со стола и открыл важное примечание у края страницы.';
    const cleanText = p1 + p2;
    const hEnd = Array.from(p1).length;
    const p2Start = hEnd;
    const fnWord = 'примечание';
    const fnStart = p2Start + Array.from(p2.slice(0, p2.indexOf(fnWord))).length;
    const fnEnd = fnStart + Array.from(fnWord).length;

    const blocks = [
        {
            type: 'h1',
            ids: [],
            startChar: 0,
            endChar: hEnd,
            segments: [{ text: p1, bold: true, italic: false, noteId: '', href: '', cleanStart: 0, cleanEnd: hEnd }],
        },
        {
            type: 'p',
            ids: [],
            startChar: p2Start,
            endChar: p2Start + Array.from(p2).length,
            segments: [
                {
                    text: p2.slice(0, p2.indexOf(fnWord)),
                    bold: false,
                    italic: false,
                    noteId: '',
                    href: '',
                    cleanStart: p2Start,
                    cleanEnd: fnStart,
                },
                {
                    text: fnWord,
                    bold: false,
                    italic: false,
                    noteId: 'n1',
                    href: '#n1',
                    cleanStart: fnStart,
                    cleanEnd: fnEnd,
                },
                {
                    text: p2.slice(p2.indexOf(fnWord) + fnWord.length),
                    bold: false,
                    italic: false,
                    noteId: '',
                    href: '',
                    cleanStart: fnEnd,
                    cleanEnd: p2Start + Array.from(p2).length,
                },
            ],
        },
    ];

    const engine = setupPaginatorWithBlocks(blocks, cleanText, {
        footnoteRanges: [{ startChar: fnStart, endChar: fnEnd, noteId: 'n1' }],
        headingRanges: [{ startChar: 0, endChar: hEnd }],
    });

    const mkEntry = (entryId, sourceText, targetText, stage, priority) => {
        const a = makeAnchor(cleanText, sourceText);
        return {
            entryId,
            stage,
            kind: sourceText.includes(' ') ? 'chunk' : 'word',
            priority,
            chapterIdx: 0,
            charOffset: a.charOffset,
            lengthCp: a.lengthCp,
            sourceText,
            targetText,
            lemma: targetText.toLowerCase(),
            textAnchor: a.textAnchor,
            gloss: { ru: sourceText, hint: 'подсказка', ipa: '' },
        };
    };

    const entries = [
        mkEntry('e_heading', 'Заголовок', 'Heading', 1, 99), // suppressed by heading
        mkEntry('e_fn', 'примечание', 'footnote', 1, 98), // suppressed by footnote
        mkEntry('e_quote', 'книгу', 'book', 1, 97), // suppressed by quote
        mkEntry('e_tag', 'соседу', 'neighbor', 1, 96), // suppressed by tag_anchor
        mkEntry('e_stage3', 'старую', 'ancient', 3, 95), // dropped because stage > 2
        mkEntry('e_ok1', 'окну', 'window', 1, 90), // kept
        mkEntry('e_ok2', 'доброе утро', 'good morning', 2, 85), // kept (stage 2 chunk)
        {
            entryId: 'e_approx',
            stage: 1,
            kind: 'word',
            priority: 100,
            sourceText: 'страницы',
            targetText: 'page',
            lemma: 'page',
            charOffset: 10,
            textAnchor: { prefix: 'bad', anchor: 'missing-anchor-text', suffix: 'bad' },
        },
    ];

    const quoteRange = makeAnchor(cleanText, 'старую книгу');
    const tagRange = makeAnchor(cleanText, 'соседу');
    engine.setAnnotations([
        { id: 'q:1', kind: 'quote', role: 'yellow', startChar: quoteRange.charOffset, endChar: quoteRange.charOffset + quoteRange.lengthCp },
        { id: 't:1', kind: 'tag_anchor', role: '', startChar: tagRange.charOffset, endChar: tagRange.charOffset + tagRange.lengthCp },
    ]);

    const active = engine.setLanguageEntries(entries, 'dense');
    const ids = active.map((e) => e.entryId).sort();
    // 25 words * 0.035 = 0.875 -> max(1, round) = 1 at 25 words; test priority directly with more words
    assert.ok(ids.length >= 1);
    assert.equal(ids.includes('e_heading'), false);
    assert.equal(ids.includes('e_fn'), false);
    assert.equal(ids.includes('e_quote'), false);
    assert.equal(ids.includes('e_tag'), false);
    assert.equal(ids.includes('e_stage3'), false);
    assert.equal(ids.includes('e_approx'), false);
    assert.equal(ids[0], 'e_ok1');

    // Removing overlapping quote restores 'e_quote' (priority 97 > 90)
    engine.setAnnotations([
        { id: 't:1', kind: 'tag_anchor', role: '', startChar: tagRange.charOffset, endChar: tagRange.charOffset + tagRange.lengthCp },
    ]);
    const restoredIds = engine.getActiveLanguageSpans().map((e) => e.entryId);
    assert.deepEqual(restoredIds, ['e_quote']);
});

test('PaginatorEngine preserves cleanStart/cleanEnd, strips soft hyphens, filters density, and generates vocabHits', () => {
    const fillerSentence = 'Старый моряк тихо сидел на берегу и внимательно слушал ровный шум прибоя. ';
    const targetSentence = 'Он открыл окно и прошептал доброе утро, затем спокойно продолжил долгий путь. ';
    const cleanText = targetSentence + fillerSentence.repeat(12); // ~169 words

    const blocks = [
        {
            type: 'p',
            ids: [],
            startChar: 0,
            endChar: Array.from(cleanText).length,
            segments: [{ text: cleanText, bold: false, italic: false, noteId: '', href: '', cleanStart: 0, cleanEnd: Array.from(cleanText).length }],
        },
    ];

    const engine = setupPaginatorWithBlocks(blocks, cleanText);

    const makeWordEntry = (entryId, sourceText, targetText, priority, stage = 1) => {
        const a = makeAnchor(cleanText, sourceText, 0);
        return {
            entryId,
            stage,
            kind: sourceText.includes(' ') ? 'chunk' : 'word',
            priority,
            chapterIdx: 0,
            charOffset: a.charOffset,
            lengthCp: a.lengthCp,
            sourceText,
            targetText,
            lemma: targetText.replace(/\u00AD/g, '').toLowerCase(),
            textAnchor: a.textAnchor,
            gloss: { ru: sourceText, hint: 'контекст', ipa: '/test/' },
        };
    };

    const entries = [
        makeWordEntry('e1', 'окно', 'win\u00ADdow', 95, 1), // longer than source + soft hyphen
        makeWordEntry('e2', 'доброе утро', 'good\u00ADmorning', 90, 2), // stage 2 chunk
        makeWordEntry('e3', 'спокойно', 'calmly', 80, 1),
        makeWordEntry('e4', 'долгий', 'long', 70, 1),
        makeWordEntry('e5', 'путь', 'path', 60, 1),
        makeWordEntry('e6', 'открыл', 'opened', 50, 1),
        makeWordEntry('e7', 'прошептал', 'whispered', 40, 1),
    ];

    // Check density presets on the fly (~1% / ~2% / ~3.5%)
    const lightActive = engine.setLanguageEntries(entries, 'light');
    const baseActive = engine.setLanguageEntries(entries, 'base');
    const denseActive = engine.setLanguageEntries(entries, 'dense');
    assert.ok(lightActive.length < baseActive.length, `expected light (${lightActive.length}) < base (${baseActive.length})`);
    assert.ok(baseActive.length < denseActive.length, `expected base (${baseActive.length}) < dense (${denseActive.length})`);
    assert.equal(lightActive[0].entryId, 'e1');
    assert.equal(lightActive[0].displayText, 'window'); // soft hyphen stripped!
    assert.ok(denseActive.some((e) => e.entryId === 'e2' && e.displayText === 'goodmorning'));

    // Verify cleanStart/cleanEnd are NOT shifted after rendering substituted tokens
    engine.setLanguageEntries(entries, 'dense');
    engine.paginate(engine.chapter, makeLayout(), { fontFamily: 'Georgia, serif', fontSize: 18, lineHeight: 1.6 });

    const allRuns = engine.pages.flatMap((p) => p.lines.flatMap((l) => l.runs));
    const winRun = allRuns.find((r) => r.vocabEntry?.entryId === 'e1');
    assert.ok(winRun, 'expected window vocab run');
    assert.equal(winRun.text, 'window');
    assert.equal(winRun.text.includes('\u00AD'), false);
    const origSlice1 = cleanText.slice(winRun.cleanStart, winRun.cleanEnd);
    assert.equal(origSlice1, 'окно');

    const chunkRun = allRuns.find((r) => r.vocabEntry?.entryId === 'e2');
    assert.ok(chunkRun, 'expected goodmorning vocab run');
    assert.equal(chunkRun.text, 'goodmorning');
    assert.equal(chunkRun.text.includes('\u00AD'), false);
    const origSlice2 = cleanText.slice(chunkRun.cleanStart, chunkRun.cleanEnd);
    assert.equal(origSlice2, 'доброе утро');

    // Subsequent normal word right after substitution keeps exact original coordinates
    const wordAfter = allRuns.find((r) => !r.isSpace && !r.vocabEntry && r.text.startsWith('затем'));
    assert.ok(wordAfter, 'expected subsequent word "затем"');
    assert.equal(cleanText.slice(wordAfter.cleanStart, wordAfter.cleanEnd), 'затем');

    // Render page 0 canvas to populate vocabHits and verify hitTestVocab + getPageVocabEntries
    const canvas = engine.getPageCanvas(0, makeTheme(), 1);
    assert.ok(canvas);
    assert.ok(engine.pages[0].vocabHits.length >= 2);
    const hit0 = engine.pages[0].vocabHits[0];
    const hitResult = engine.hitTestVocab(0, hit0.x + hit0.w * 0.5, hit0.y + hit0.h * 0.5);
    assert.ok(hitResult);
    assert.equal(hitResult.entryId, hit0.entryId);
    assert.equal(engine.hitTestVocab(0, 1, 1), null);

    const visibleEntries = engine.getPageVocabEntries(0);
    assert.ok(visibleEntries.some((e) => e.entryId === 'e1'));
    assert.ok(visibleEntries.some((e) => e.entryId === 'e2'));
});

test('VocabExposureTracker enforces dwellTime >= 1500 ms, 24h cooldown, and hint_used suppression', () => {
    const flushed = [];
    const tracker = new VocabExposureTracker({
        bookFileHash: 'ABC123',
        bookFileMd5: 'DEF456',
        onFlush: (batch) => flushed.push(...batch),
    });

    const e1 = { entryId: 'ch0_10_window', lemma: 'Window', targetText: 'window' };
    const e2 = { entryId: 'ch0_40_path', lemma: 'path', targetText: 'path' };
    const t0 = 1_766_150_000_000;

    // Show e1 & e2 at t0
    assert.deepEqual(tracker.setVisibleEntries([e1, e2], t0), []);

    // Leave e1 quickly (< 1500 ms), keep e2 visible
    assert.deepEqual(tracker.setVisibleEntries([e2], t0 + MIN_DWELL_TIME_MS - 1), []);
    assert.equal(flushed.length, 0);

    // Leave e2 after >= 1500 ms -> emits exposure for e2
    const emitted2 = tracker.setVisibleEntries([], t0 + MIN_DWELL_TIME_MS);
    assert.equal(emitted2.length, 1);
    assert.equal(emitted2[0].entryId, 'ch0_40_path');
    assert.equal(emitted2[0].lemma, 'path');
    assert.equal(emitted2[0].bookFileHash, 'abc123');
    assert.equal(flushed.length, 1);

    // Show e2 again within 24h cooldown and dwell >= 1500 ms -> deduplicated
    tracker.setVisibleEntries([e2], t0 + 10_000);
    assert.deepEqual(tracker.flushAll(t0 + 15_000), []);
    assert.equal(flushed.length, 1);

    // Show e2 after 24h cooldown -> emitted again
    tracker.setVisibleEntries([e2], t0 + MIN_DWELL_TIME_MS + EXPOSURE_COOLDOWN_MS);
    const afterCooldown = tracker.flushAll(t0 + MIN_DWELL_TIME_MS + EXPOSURE_COOLDOWN_MS + 2000);
    assert.equal(afterCooldown.length, 1);

    // hint_used suppresses exposure on the same viewing session
    tracker.setVisibleEntries([e1], t0 + 50_000);
    tracker.markHintUsed('ch0_10_window');
    assert.deepEqual(tracker.flushAll(t0 + 55_000), []);
});

test('PaginatorEngine suppresses repeated lemma within 350 chars and preserves source capitalization', () => {
    const s1 = 'Дворец стоял над рекой. ';
    const s2 = 'Старый дворец манил гостей тишиной и покоем. ';
    const filler = 'Долгая дорога уводила путников сквозь тихий сосновый бор мимо светлых полян и прохладных ручьев. ';
    const s3 = 'Поздним вечером дворец вновь вспыхнул золотыми огнями на вершине далекого холма над водой. ';
    const cleanText = s1 + s2 + filler.repeat(5) + s3;

    const blocks = [
        {
            type: 'p',
            ids: [],
            startChar: 0,
            endChar: Array.from(cleanText).length,
            segments: [
                {
                    text: cleanText,
                    bold: false,
                    italic: false,
                    noteId: '',
                    href: '',
                    cleanStart: 0,
                    cleanEnd: Array.from(cleanText).length,
                },
            ],
        },
    ];
    const engine = setupPaginatorWithBlocks(blocks, cleanText);

    const a0 = makeAnchor(cleanText, 'Дворец', 0);
    const a1 = makeAnchor(cleanText, 'дворец', 0); // inside s2, < 350 chars from a0
    const a2 = makeAnchor(cleanText, 'дворец', 1); // inside s3, > 350 chars from a0
    assert.ok(a1.charOffset - (a0.charOffset + a0.lengthCp) < 350);
    assert.ok(a2.charOffset - (a0.charOffset + a0.lengthCp) >= 350);

    const entries = [
        {
            entryId: 'palace_0',
            stage: 1,
            kind: 'word',
            priority: 90,
            chapterIdx: 0,
            charOffset: a0.charOffset,
            lengthCp: a0.lengthCp,
            sourceText: 'Дворец',
            targetText: 'palace',
            lemma: 'palace',
            textAnchor: a0.textAnchor,
            gloss: { ru: 'дворец', hint: '', ipa: '' },
        },
        {
            entryId: 'palace_1',
            stage: 1,
            kind: 'word',
            priority: 85,
            chapterIdx: 0,
            charOffset: a1.charOffset,
            lengthCp: a1.lengthCp,
            sourceText: 'дворец',
            targetText: 'palace',
            lemma: 'palace',
            textAnchor: a1.textAnchor,
            gloss: { ru: 'дворец', hint: '', ipa: '' },
        },
        {
            entryId: 'palace_2',
            stage: 1,
            kind: 'word',
            priority: 80,
            chapterIdx: 0,
            charOffset: a2.charOffset,
            lengthCp: a2.lengthCp,
            sourceText: 'дворец',
            targetText: 'palace',
            lemma: 'palace',
            textAnchor: a2.textAnchor,
            gloss: { ru: 'дворец', hint: '', ipa: '' },
        },
    ];

    const active = engine.setLanguageEntries(entries, 'dense');
    assert.deepEqual(
        active.map((e) => e.entryId),
        ['palace_0', 'palace_2']
    );
    assert.equal(active[0].displayText, 'Palace');
    assert.equal(active[1].displayText, 'palace');
});

test('resolveBookThemeColors honors builtin textures and enforces WCAG 4.5 contrast', async () => {
    const { resolveBookThemeColors, contrastRatioHex } = await import('./wordCheckLogic.js');

    const leather = resolveBookThemeColors({
        backgroundColor: '#00FBF8F1',
        textColor: '#E8DEC8',
        backgroundImage: 'builtin:leather',
        fontFamily: 'Georgia, serif',
    });
    assert.equal(leather.isDark, true);
    assert.ok(contrastRatioHex(leather.bg, leather.fg) >= 4.5);

    const parchment = resolveBookThemeColors({
        backgroundColor: '#00FBF8F1',
        textColor: '#24211E',
        backgroundImage: 'builtin:parchment',
    });
    assert.equal(parchment.isDark, false);
    assert.ok(contrastRatioHex(parchment.bg, parchment.fg) >= 4.5);

    const conflict = resolveBookThemeColors({
        backgroundColor: '#FFFBF8F1',
        textColor: '#F5EFE2',
        backgroundImage: 'custom:bg.jpg',
    });
    assert.equal(conflict.isDark, true);
    assert.ok(contrastRatioHex(conflict.bg, conflict.fg) >= 4.5);
});
