import test from 'node:test';
import assert from 'node:assert/strict';

import {
    REMOTE_POSITION_PROMPT,
    resolveRemotePositionUpdate,
} from './readerPositionSync.js';

test('ignores remote position events for a different or missing book', () => {
    assert.deepEqual(
        resolveRemotePositionUpdate({
            event: { bookId: 9, chapterIdx: 3, charOffset: 500, progressPercent: 40 },
            activeBookId: 7,
            currentPos: { chapterIdx: 0, charOffset: 0, progressPercent: 0 },
        }),
        { action: 'ignore', autoJump: false, target: null }
    );
    assert.deepEqual(
        resolveRemotePositionUpdate({
            event: null,
            activeBookId: 7,
        }),
        { action: 'ignore', autoJump: false, target: null }
    );
});

test('ignores remote position when it matches current reader position within tolerance', () => {
    const res = resolveRemotePositionUpdate({
        event: { bookId: 7, chapterIdx: 2, charOffset: 110, progressPercent: 25.1 },
        activeBookId: 7,
        currentPos: { chapterIdx: 2, charOffset: 100, progressPercent: 25.0 },
        chapterCount: 10,
    });
    assert.equal(res.action, 'ignore');
    assert.equal(res.autoJump, false);
});

test('prompts without silent jump when remote position differs and user has not navigated yet', () => {
    const res = resolveRemotePositionUpdate({
        event: { bookId: 7, chapterIdx: 5, charOffset: 840, progressPercent: 61.5, textAnchor: '{"exact":"abc"}' },
        activeBookId: 7,
        currentPos: { chapterIdx: 0, charOffset: 0, progressPercent: 0 },
        userHasNavigated: false,
        chapterCount: 10,
    });
    assert.equal(res.action, 'prompt');
    assert.equal(res.autoJump, false);
    assert.equal(res.message, REMOTE_POSITION_PROMPT);
    assert.deepEqual(res.target, {
        chapterIdx: 5,
        charOffset: 840,
        textAnchor: '{"exact":"abc"}',
        progressPercent: 61.5,
    });
});

test('race protection: never auto-jumps after user started turning pages', () => {
    const res = resolveRemotePositionUpdate({
        event: { bookId: 7, chapterIdx: 8, charOffset: 1200, progressPercent: 80 },
        activeBookId: 7,
        currentPos: { chapterIdx: 1, charOffset: 240, progressPercent: 12 },
        userHasNavigated: true,
        chapterCount: 10,
    });
    assert.equal(res.action, 'prompt');
    assert.equal(res.autoJump, false);
    assert.equal(res.target.chapterIdx, 8);
});
