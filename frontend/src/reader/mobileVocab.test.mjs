import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { VocabExposureTracker } from './vocabExposureTracker.js';

registerHooks({
    load(url, context, nextLoad) {
        if (/\.(jpg|jpeg|png|webp|svg|ttf|otf|woff2?)$/i.test(url)) {
            return { format: 'module', shortCircuit: true, source: 'export default "mock-asset";' };
        }
        return nextLoad(url, context);
    },
});

const { MobilePageRenderer } = await import('./MobilePageRenderer.js');

function createStubRenderer({ footnote = null, annotation = null, vocab = null } = {}) {
    const events = [];
    const renderer = new MobilePageRenderer();
    renderer.width = 400;
    renderer.height = 800;
    renderer.pageIdx = 0;
    renderer.paginator = {
        getPageCount: () => 2,
        hitTestFootnote: () => footnote,
        hitTestAnnotation: () => annotation,
        hitTestVocab: () => vocab,
    };
    renderer.callbacks = {
        onFootnoteClick: (fn) => events.push(['footnote', fn]),
        onAnnotationClick: (ann) => events.push(['annotation', ann]),
        onVocabClick: (hit) => events.push(['vocab', hit]),
        onToggleChrome: () => events.push(['chrome']),
    };
    return { renderer, events };
}

function tap(renderer, x, y) {
    renderer.onPointerDown(x, y);
    renderer.onPointerUp(x, y);
}

test('MobilePageRenderer tap priority: footnote > annotation > vocab > chrome/page', () => {
    const fnHit = { noteId: 'n1' };
    const annHit = { kind: 'quote', item: { id: 7 } };
    const vocabHit = { entryId: 'e1', lemma: 'lantern', entry: { entryId: 'e1', lemma: 'lantern' } };

    const all = createStubRenderer({ footnote: fnHit, annotation: annHit, vocab: vocabHit });
    tap(all.renderer, 200, 400);
    assert.deepEqual(all.events, [['footnote', fnHit]]);

    const noFn = createStubRenderer({ annotation: annHit, vocab: vocabHit });
    tap(noFn.renderer, 200, 400);
    assert.deepEqual(noFn.events, [['annotation', annHit]]);

    const onlyVocab = createStubRenderer({ vocab: vocabHit });
    tap(onlyVocab.renderer, 200, 400);
    assert.deepEqual(onlyVocab.events, [['vocab', vocabHit]]);

    const none = createStubRenderer();
    tap(none.renderer, 200, 400);
    assert.deepEqual(none.events, [['chrome']]);
});

test('MobilePageRenderer exposes visible page index for exposure tracking', () => {
    const { renderer } = createStubRenderer();
    renderer.pageIdx = 3;
    assert.deepEqual(renderer.getVisiblePageIndices(), [3]);
});

test('VocabExposureTracker requires dwellTime >= 1500 ms and deduplicates within 24h', () => {
    const flushed = [];
    const tracker = new VocabExposureTracker({
        bookFileHash: 'abc123',
        bookFileMd5: 'def456',
        onFlush: (ev) => flushed.push(...ev),
    });

    const entry = { entryId: 'e1', lemma: 'Lantern', targetText: 'lantern' };
    tracker.setVisibleEntries([entry], 1_000);
    tracker.setVisibleEntries([], 2_499); // dwell 1499ms -> ignored
    assert.equal(flushed.length, 0);

    tracker.setVisibleEntries([entry], 3_000);
    tracker.setVisibleEntries([], 4_500); // dwell 1500ms -> recorded
    assert.equal(flushed.length, 1);
    assert.equal(flushed[0].lemma, 'lantern');
    assert.equal(flushed[0].bookFileHash, 'abc123');
    assert.equal(flushed[0].type, 'exposure');

    tracker.setVisibleEntries([entry], 10_000);
    tracker.setVisibleEntries([], 15_000); // within 24h cooldown -> ignored
    assert.equal(flushed.length, 1);
});
