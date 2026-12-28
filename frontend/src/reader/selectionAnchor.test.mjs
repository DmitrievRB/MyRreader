import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
    cleanTagDisplay,
    normalizeTagName,
    buildSelectionTextQuoteSelector,
    extractSentenceContext,
    resolveQuoteRangeInChapter,
} from '../textAnchor.js';
import { SelectionController } from './SelectionHelper.js';
import { registerHooks } from 'node:module';

registerHooks({
    load(url, context, nextLoad) {
        if (/\.(jpg|jpeg|png|webp|svg|ttf|otf|woff2?)$/i.test(url)) {
            return { format: 'module', shortCircuit: true, source: 'export default "mock-asset";' };
        }
        return nextLoad(url, context);
    },
});

const { MobilePageRenderer } = await import('./MobilePageRenderer.js');

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '..', '..', '..');

function makeCleanIndex(text) {
    const cps = Array.from(text);
    return {
        cleanText: text,
        cleanCodePoints: cps,
        totalCleanLen: cps.length,
        nodes: [],
    };
}

test('tag normalization matches ADR-009 rules', () => {
    assert.equal(cleanTagDisplay('  ##Уважение   к   мастеру  '), 'Уважение к мастеру');
    assert.equal(normalizeTagName('  ##Уважение   к   мастеру  '), 'уважение к мастеру');
    assert.equal(normalizeTagName('###   '), '');
});

test('buildSelectionTextQuoteSelector and extractSentenceContext capture exact sentence context', () => {
    const chapter =
        'Настоящее уважение рождается не из громких титулов и не из страха перед должностью. ' +
        'Оно вырастает там, где слово человека совпадает с его поступками день за днём. ' +
        'Когда руководитель бережёт время команды и признаёт собственные просчёты, его авторитет становится естественной опорой для общего дела.';
    const idx = makeCleanIndex(chapter);

    const target = 'Оно вырастает там, где слово человека совпадает с его поступками день за днём.';
    const startUtf16 = chapter.indexOf(target);
    const start = Array.from(chapter.slice(0, startUtf16)).length;
    const end = start + Array.from(target).length;

    const selectorJson = buildSelectionTextQuoteSelector(idx.cleanCodePoints, start, end);
    const selector = JSON.parse(selectorJson);
    assert.ok(selector.prefix.endsWith('должностью. '));
    assert.ok(target.startsWith(selector.anchor));
    assert.ok(target.slice(selector.anchor.length).startsWith(selector.suffix.slice(0, 12)));

    const { contextBefore, contextAfter } = extractSentenceContext(idx.cleanCodePoints, start, end);
    assert.equal(contextBefore, 'Настоящее уважение рождается не из громких титулов и не из страха перед должностью.');
    assert.equal(contextAfter, 'Когда руководитель бережёт время команды и признаёт собственные просчёты, его авторитет становится естественной опорой для общего дела.');

    const resolved = resolveQuoteRangeInChapter(idx, {
        text: target,
        textAnchorJson: selectorJson,
        charOffset: 0,
    });
    assert.equal(resolved.startChar, start);
    assert.equal(resolved.endChar, end);
    assert.equal(resolved.approx, false);
});

test('resolveQuoteRangeInChapter resolves quotes and tag anchor from testdata/quotes_fixture', () => {
    const seedPath = path.join(repoRoot, 'testdata', 'quotes_fixture', 'quotes_seed.json');
    const fb2Path = path.join(repoRoot, 'testdata', 'quotes_fixture', 'sample_quotes_book.fb2');
    const seed = JSON.parse(fs.readFileSync(seedPath, 'utf8'));
    const fb2 = fs.readFileSync(fb2Path, 'utf8');

    // Extract Chapter 1 & Chapter 4 plain text paragraphs from sample_quotes_book.fb2
    const sectionMatches = [...fb2.matchAll(/<section>([\s\S]*?)<\/section>/g)];
    assert.equal(sectionMatches.length, 4);

    const stripTags = (xml) => xml.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim();
    const ch0Text = stripTags(sectionMatches[0][1]);
    const ch3Text = stripTags(sectionMatches[3][1]);

    const ch0Idx = makeCleanIndex(ch0Text);
    const ch0Quotes = seed.quotes.filter((q) => q.chapterIdx === 0);
    assert.ok(ch0Quotes.length >= 5);

    for (const q of ch0Quotes) {
        const range = resolveQuoteRangeInChapter(ch0Idx, q);
        assert.ok(range, `expected range for quote ${q.uuid}`);
        assert.equal(range.approx, false, `expected exact match for quote ${q.uuid}`);
        const sliced = ch0Idx.cleanCodePoints.slice(range.startChar, range.endChar).join('');
        assert.equal(sliced, q.text);
    }

    const ch3Idx = makeCleanIndex(ch3Text);
    const anchor = seed.tagAnchors[0];
    const anchorRange = resolveQuoteRangeInChapter(ch3Idx, {
        anchorExcerpt: anchor.anchorExcerpt,
        anchorCharOffset: anchor.charOffset,
    });
    assert.equal(anchorRange.approx, false);
    assert.equal(ch3Idx.cleanCodePoints.slice(anchorRange.startChar, anchorRange.endChar).join(''), 'агорафобия');
});

test('SelectionController drag, trim, word select and flash lifecycle', () => {
    const sc = new SelectionController();
    const mockPaginator = {
        trimSelectionRange(s, e) {
            const lo = Math.min(s, e);
            const hi = Math.max(s, e);
            if (hi <= lo) return null;
            return { startChar: lo, endChar: hi, text: 'уважение' };
        },
        getRangeRectsOnPage(pageIdx, s, e) {
            if (pageIdx !== 0 || e <= s) return [];
            return [{ x: 40, y: 80, w: 64, h: 24, size: 18 }];
        },
    };
    const mockCanvas = {
        getBoundingClientRect: () => ({ left: 100, top: 50, width: 600, height: 800 }),
    };
    const slots = [{ pageIdx: 0, x: 20, y: 10 }];

    sc.startPending(10, 120, 140);
    assert.equal(sc.updateDrag(121, 141, () => 12), false); // below 5px threshold
    assert.equal(sc.updateDrag(150, 140, () => 18), true);
    assert.equal(sc.isDragging(), true);

    const done = sc.finishDrag(mockPaginator, slots, mockCanvas);
    assert.equal(done.handled, true);
    assert.equal(done.payload.startChar, 10);
    assert.equal(done.payload.endChar, 18);
    assert.equal(done.payload.text, 'уважение');
    assert.equal(done.payload.clientRect.left, 160);
    assert.equal(done.payload.clientRect.top, 140);

    sc.triggerFlash(10, 18, 2000);
    assert.equal(sc.isFlashActive(), true);
    assert.equal(sc.clearSelection(), true);
    assert.equal(sc.hasSelection(), false);
});

test('SelectionController touch word activation and handle dragging', () => {
    const sc = new SelectionController();
    const mockPaginator = {
        getPage(idx) {
            return idx === 0 ? { startChar: 0, endChar: 100 } : null;
        },
        getRangeRectsOnPage(pageIdx, s, e) {
            if (pageIdx !== 0 || e <= s) return [];
            return [{ x: 40 + s * 2, y: 120, w: Math.max(12, (e - s) * 8), h: 24, size: 18 }];
        },
        trimSelectionRange(s, e) {
            const lo = Math.min(s, e);
            const hi = Math.max(s, e);
            if (hi <= lo) return null;
            return { startChar: lo, endChar: hi, text: `slice(${lo},${hi})` };
        },
    };
    const mockCanvas = {
        getBoundingClientRect: () => ({ left: 0, top: 0, width: 360, height: 640 }),
    };
    const slots = [{ pageIdx: 0, x: 0, y: 0 }];

    assert.equal(sc.activateWordTouch({ startChar: 12, endChar: 20 }), true);
    assert.equal(sc.isTouchActive(), true);

    // Drag right during continuous long-press drag
    assert.equal(sc.updateTouchDrag(220, 130, () => 28), true);
    assert.equal(sc.selection.startChar, 12);
    assert.equal(sc.selection.endChar, 28);

    const initialDone = sc.finishTouchSelection(mockPaginator, slots, mockCanvas);
    assert.equal(initialDone.handled, true);
    assert.equal(initialDone.payload.startChar, 12);
    assert.equal(initialDone.payload.endChar, 28);
    assert.equal(sc.selection.touchHandles, true);

    // Hit-test end handle knob (below-right of last rect: x = 40+12*2 + (16*8) + 6 = 198, y = 120+18+4+9 = 151)
    const hitEnd = sc.hitTestTouchHandle(mockPaginator, slots, 198, 151, 640);
    assert.ok(hitEnd);
    assert.equal(hitEnd.mode, 'handle-end');
    assert.equal(sc.startHandleDrag(hitEnd), true);

    // Drag handle-end past handle-start (flip boundaries)
    assert.equal(sc.updateTouchDrag(30, 151, () => 5), true);
    assert.equal(sc.selection.startChar, 5);
    assert.equal(sc.selection.endChar, 12);

    const flippedDone = sc.finishTouchSelection(mockPaginator, slots, mockCanvas);
    assert.equal(flippedDone.handled, true);
    assert.equal(flippedDone.payload.startChar, 5);
    assert.equal(flippedDone.payload.endChar, 12);
});

test('MobilePageRenderer long-press selection, tap-to-clear and annotation tap without swipe conflict', async () => {
    const renderer = new MobilePageRenderer();
    const events = [];
    const mockCanvas = {
        getContext: () => ({}),
        getBoundingClientRect: () => ({ left: 0, top: 0, width: 360, height: 640 }),
    };
    const mockPaginator = {
        getPageCount: () => 2,
        getPage: (idx) => (idx === 0 ? { startChar: 0, endChar: 80 } : { startChar: 80, endChar: 160 }),
        getPageCanvas: () => null,
        hitTestFootnote: () => null,
        hitTestAnnotation: (pageIdx, lx, ly) => {
            if (pageIdx === 0 && lx >= 100 && lx <= 180 && ly >= 200 && ly <= 230) {
                return { kind: 'quote', startChar: 20, endChar: 35, item: { id: 7 } };
            }
            return null;
        },
        hitTestWord: (pageIdx, lx, ly) => {
            if (pageIdx === 0 && lx >= 40 && lx <= 120 && ly >= 90 && ly <= 120) {
                return { startChar: 10, endChar: 19, text: 'агорафобия' };
            }
            return null;
        },
        hitTestPosition: (_pageIdx, lx) => ({ charOffset: lx > 120 ? 30 : 10, exact: true }),
        getRangeRectsOnPage: (pageIdx, s, e) => (pageIdx === 0 && e > s ? [{ x: 40, y: 100, w: 80, h: 24, size: 18 }] : []),
        trimSelectionRange: (s, e) => {
            const lo = Math.min(s, e);
            const hi = Math.max(s, e);
            return hi > lo ? { startChar: lo, endChar: hi, text: 'агорафобия и страх' } : null;
        },
    };

    renderer.mount(mockCanvas, mockPaginator, { pageBg: '#fbf8f1', accentBright: '#c8a258' }, {
        onSelectionHaptic: () => events.push('haptic'),
        onSelectionComplete: (p) => events.push(`complete:${p.startChar}-${p.endChar}`),
        onSelectionClear: () => events.push('clear'),
        onAnnotationClick: (ann) => events.push(`ann:${ann.item.id}`),
        onToggleChrome: () => events.push('chrome'),
        onPageChange: (p) => events.push(`page:${p}`),
        onNeedRender: () => {},
    });
    renderer.onResize(360, 640, 1);

    // 1. Long press triggers word selection + drag extends range + release commits without page flip
    renderer.onPointerDown(70, 105);
    await new Promise((r) => setTimeout(r, 430));
    assert.ok(events.includes('haptic'));
    assert.equal(renderer.sel.isTouchActive(), true);
    renderer.onPointerMove(160, 105);
    renderer.onPointerUp(160, 105);
    assert.ok(events.includes('complete:10-30'));
    assert.equal(renderer.getCurrentPageIndex(), 0);

    // 2. Tap outside handles clears selection without toggling chrome or paging
    renderer.onPointerDown(300, 300);
    renderer.onPointerUp(300, 300);
    assert.ok(events.includes('clear'));
    assert.equal(events.includes('chrome'), false);
    assert.equal(renderer.getCurrentPageIndex(), 0);

    // 3. Tap on highlighted annotation opens annotation inspector instead of toggling chrome
    renderer.onPointerDown(140, 215);
    renderer.onPointerUp(140, 215);
    assert.ok(events.includes('ann:7'));
    assert.equal(events.includes('chrome'), false);

    renderer.destroy();
});
