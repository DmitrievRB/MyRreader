import test from 'node:test';
import assert from 'node:assert/strict';

import {
    DEFAULT_PROFILE_COLOR,
    MAX_PROFILE_NAME_LEN,
    PROFILE_COLOR_PALETTE,
    normalizeProfileColor,
    getProfileDisplayColor,
    getActiveProfileDisplay,
    validateProfileName,
    canDeleteProfile,
    getShareTargetProfiles,
    formatShareBookOutcome,
    mapProfileError,
    pickNextProfileColor,
} from './profileLogic.js';

test('normalizeProfileColor handles 6-digit, 3-digit, empty, and invalid values safely', () => {
    assert.equal(normalizeProfileColor('#a1b2c3'), '#A1B2C3');
    assert.equal(normalizeProfileColor(' #abc '), '#AABBCC');
    assert.equal(normalizeProfileColor(''), DEFAULT_PROFILE_COLOR);
    assert.equal(normalizeProfileColor('red'), DEFAULT_PROFILE_COLOR);
    assert.equal(normalizeProfileColor('#123456\n'), DEFAULT_PROFILE_COLOR);
    assert.equal(getProfileDisplayColor({ id: 'default', color: '' }), DEFAULT_PROFILE_COLOR);
    assert.equal(getProfileDisplayColor({ id: 'mama', color: '#4f7b63' }), '#4F7B63');
});

test('getActiveProfileDisplay resolves active profile with clean defaults', () => {
    assert.deepEqual(getActiveProfileDisplay([], null), {
        id: 'default',
        name: 'Основной',
        color: DEFAULT_PROFILE_COLOR,
    });

    const list = [
        { id: 'default', name: 'Основной', color: '' },
        { id: 'mama', name: 'Мама', color: '#9E4B3B' },
    ];
    assert.deepEqual(getActiveProfileDisplay(list, { id: 'mama' }), {
        id: 'mama',
        name: 'Мама',
        color: '#9E4B3B',
    });
    assert.deepEqual(getActiveProfileDisplay(list, null), {
        id: 'default',
        name: 'Основной',
        color: DEFAULT_PROFILE_COLOR,
    });
});

test('validateProfileName enforces non-empty, control chars, length, and uniqueness', () => {
    const existing = [
        { id: 'default', name: 'Основной' },
        { id: 'mama', name: 'Мама' },
    ];

    assert.equal(validateProfileName('   ', existing).valid, false);
    assert.equal(validateProfileName('Анна\n', existing).valid, false);
    assert.equal(validateProfileName('А'.repeat(MAX_PROFILE_NAME_LEN + 1), existing).valid, false);

    const dup = validateProfileName('  мама ', existing);
    assert.equal(dup.valid, false);
    assert.match(dup.error, /существует/);

    // Renaming the same profile to its own name (with different case/trim) is allowed
    const selfRename = validateProfileName(' Мама ', existing, 'mama');
    assert.equal(selfRename.valid, true);
    assert.equal(selfRename.value, 'Мама');

    const ok = validateProfileName('  Папа  ', existing);
    assert.equal(ok.valid, true);
    assert.equal(ok.value, 'Папа');
});

test('canDeleteProfile protects last remaining and active profiles', () => {
    const single = [{ id: 'default', name: 'Основной' }];
    const lastCheck = canDeleteProfile(single[0], single, 'default');
    assert.equal(lastCheck.allowed, false);
    assert.match(lastCheck.reason, /единственный/);

    const two = [
        { id: 'default', name: 'Основной' },
        { id: 'mama', name: 'Мама' },
    ];
    const activeCheck = canDeleteProfile(two[0], two, 'default');
    assert.equal(activeCheck.allowed, false);
    assert.match(activeCheck.reason, /активный/);

    const inactiveCheck = canDeleteProfile(two[1], two, 'default');
    assert.equal(inactiveCheck.allowed, true);
    assert.equal(inactiveCheck.reason, '');
});

test('getShareTargetProfiles excludes active profile and formatShareBookOutcome handles both cases', () => {
    const list = [
        { id: 'default', name: 'Основной' },
        { id: 'mama', name: 'Мама' },
        { id: 'papa', name: 'Папа' },
    ];
    const targets = getShareTargetProfiles(list, 'default');
    assert.deepEqual(
        targets.map((p) => p.id),
        ['mama', 'papa']
    );

    const copied = formatShareBookOutcome(
        { book: { title: 'Дюна' }, alreadyExists: false, targetProfileId: 'mama' },
        'Мама'
    );
    assert.equal(copied.alreadyExists, false);
    assert.equal(copied.text, '«Дюна» скопирована в профиль «Мама»');

    const exists = formatShareBookOutcome(
        { book: { title: 'Дюна' }, alreadyExists: true, targetProfileId: 'mama' },
        'Мама'
    );
    assert.equal(exists.alreadyExists, true);
    assert.equal(exists.text, '«Дюна» уже есть в профиле «Мама»');
});

test('mapProfileError translates backend errors and pickNextProfileColor rotates unused palette colors', () => {
    assert.match(mapProfileError('profiles: cannot delete the last profile'), /единственный/);
    assert.match(mapProfileError('profiles: cannot delete the active profile'), /активный/);
    assert.match(mapProfileError('profiles: profile name cannot be empty'), /пустым/);
    assert.match(mapProfileError('profiles: profile not found'), /не найден/);
    assert.match(mapProfileError('profiles: invalid profile id'), /идентификатор/);
    assert.match(mapProfileError('profiles: invalid color'), /цвет/);

    const usedFirst = [{ id: 'a', color: PROFILE_COLOR_PALETTE[0].hex }];
    assert.equal(pickNextProfileColor(usedFirst), PROFILE_COLOR_PALETTE[1].hex);
});
