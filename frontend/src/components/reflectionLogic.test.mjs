import test from 'node:test';
import assert from 'node:assert/strict';

import {
    describeReflectionButton,
    formatMatrixRowVisuals,
    buildClusterNoteDraft,
    buildAxisNoteDraft,
} from './reflectionLogic.js';

test('describeReflectionButton handles sleeping, calling, and running states', () => {
    const sleeping = describeReflectionButton(
        { state: 'sleeping', totalQuotes: 26, newQuotesCount: 2, hint: 'Прошло 2 дн.' },
        false,
        null
    );
    assert.equal(sleeping.mode, 'sleeping');
    assert.equal(sleeping.stateLabel, 'Спит');
    assert.equal(sleeping.badgeText, '+2');

    const calling = describeReflectionButton(
        { state: 'calling', totalQuotes: 26, newQuotesCount: 5, hint: 'Прошло 7 дн.' },
        false,
        null
    );
    assert.equal(calling.mode, 'calling');
    assert.equal(calling.stateLabel, 'Зовёт');
    assert.equal(calling.badgeText, '+5');

    const running = describeReflectionButton(calling, true, { progress: 72, message: 'LLM' });
    assert.equal(running.mode, 'running');
    assert.equal(running.badgeText, '72%');
});

test('formatMatrixRowVisuals distinguishes empty red skew vs honest low-data status', () => {
    const druzhba = formatMatrixRowVisuals({
        label: '#дружба',
        total: 7,
        yellowCount: 3,
        greenCount: 4,
        redCount: 0,
        emptyRoles: ['red'],
        hasSkew: true,
        lowData: false,
        alertMessage: 'Заметен перекос: пустая красная ячейка',
    });
    assert.equal(druzhba.hasEmptyRed, true);
    assert.ok(druzhba.cellClass('red').includes('cf-matrix-cell--empty-red'));
    assert.equal(druzhba.statusBadgeCls, 'cf-matrix-badge--warn');

    const agora = formatMatrixRowVisuals({
        label: '🏷️ #агорафобия',
        total: 1,
        yellowCount: 1,
        greenCount: 0,
        redCount: 0,
        emptyRoles: [],
        hasSkew: false,
        lowData: true,
        lowDataNotice: 'Пока мало данных для устойчивых выводов',
    });
    assert.equal(agora.hasEmptyRed, false);
    assert.ok(agora.cellClass('red').includes('cf-matrix-cell--muted'));
    assert.equal(agora.statusBadgeCls, 'cf-matrix-badge--low');
    assert.match(agora.statusBadgeText, /мало данных/i);
});

test('cluster and axis note drafts preserve tags and excerpts', () => {
    const qMap = new Map([
        [6, { id: 6, role: 'yellow', text: 'Устойчивое уважение держится на проверке временем.', tags: [{ name: 'уважение' }] }],
        [16, { id: 16, role: 'green', text: 'Связи, прошедшие проверку временем, дают опору.', tags: [{ name: 'дружба' }] }],
    ]);

    const cDraft = buildClusterNoteDraft(
        {
            title: 'Проверка временем',
            insight: 'Сквозной кластер',
            representative: 'Устойчивое уважение держится на проверке временем.',
            quoteIds: [6, 16],
            tagNames: ['уважение', 'дружба'],
        },
        qMap
    );
    assert.equal(cDraft.status, 'repository');
    assert.deepEqual(cDraft.tags, ['уважение', 'дружба']);
    assert.match(cDraft.body, /Устойчивое уважение/);

    const aDraft = buildAxisNoteDraft(
        {
            title: 'Проверке временем',
            bucketLabels: ['#уважение', '#дружба'],
            quoteIds: [6, 16],
            description: 'Проходит через две темы',
        },
        qMap
    );
    assert.match(aDraft.title, /Проверке временем/);
    assert.deepEqual(aDraft.tags, ['уважение', 'дружба']);
});
