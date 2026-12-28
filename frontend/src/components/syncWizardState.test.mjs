import test from 'node:test';
import assert from 'node:assert/strict';

import {
    WIZARD_STEPS,
    TRANSPORTS,
    CHANGE_TRANSPORT_WARNING,
    STORAGE_PRIVACY_NOTE,
    GDRIVE_FILE_SCOPE_NOTE,
    GDRIVE_LEGACY_MIGRATION_NOTE,
    YANDEX_APP_PASSWORD_NOTE,
    getStep1TransportOptions,
    resolveInitialWizardStep,
    createWizardState,
    selectTransportInWizard,
    setWizardStep,
    requestChangeTransport,
    cancelChangeTransport,
    confirmChangeTransport,
    applyProbeOutcome,
    formatFreeSpace,
    mapSyncError,
    containsTechnicalJargon,
} from './syncWizardState.js';

test('Step 1 options match PC vs Android and contain no technical jargon', () => {
    const pc = getStep1TransportOptions({ platform: 'pc' });
    assert.equal(pc.primary.length, 4);
    assert.equal(pc.primary[0].id, TRANSPORTS.YANDEX);
    assert.equal(pc.primary[0].enabled, true);
    assert.equal(pc.primary[1].id, TRANSPORTS.GDRIVE);
    assert.equal(pc.primary[1].enabled, true);
    assert.match(pc.primary[1].subtitle, /MyReader/);
    assert.equal(pc.primary[2].id, TRANSPORTS.DIRECT);
    assert.equal(pc.primary[2].enabled, true);
    assert.equal(pc.primary[3].id, TRANSPORTS.FOLDER);
    assert.equal(pc.primary[3].enabled, true);
    assert.equal(pc.advanced.length, 0);

    const android = getStep1TransportOptions({ platform: 'android' });
    assert.equal(android.primary.length, 3);
    assert.equal(android.advanced.length, 0);

    const allStrings = [
        CHANGE_TRANSPORT_WARNING,
        STORAGE_PRIVACY_NOTE,
        GDRIVE_FILE_SCOPE_NOTE,
        GDRIVE_LEGACY_MIGRATION_NOTE,
        YANDEX_APP_PASSWORD_NOTE,
        ...pc.primary.flatMap((o) => [o.title, o.subtitle, o.badge]),
        ...pc.advanced.flatMap((o) => [o.title, o.subtitle, o.badge]),
    ];
    for (const text of allStrings) {
        assert.equal(containsTechnicalJargon(text), false, `Found jargon in: ${text}`);
    }
});

test('resolveInitialWizardStep routes unconfigured, pending-auth, and connected profiles', () => {
    assert.equal(resolveInitialWizardStep(null), WIZARD_STEPS.CHOOSE_TRANSPORT);
    assert.equal(resolveInitialWizardStep({ activeTransport: '' }), WIZARD_STEPS.CHOOSE_TRANSPORT);
    assert.equal(
        resolveInitialWizardStep({ activeTransport: TRANSPORTS.YANDEX, connected: false }),
        WIZARD_STEPS.CONNECT
    );
    assert.equal(
        resolveInitialWizardStep({ activeTransport: TRANSPORTS.YANDEX, connected: true }),
        WIZARD_STEPS.MANAGE
    );
});

test('Wizard transitions through Step 1 -> Step 2 -> Step 3 -> Step 4 and change-method confirm', () => {
    let st = createWizardState({ platform: 'pc', profile: { activeTransport: '' } });
    assert.equal(st.step, WIZARD_STEPS.CHOOSE_TRANSPORT);

    // Direct can be selected in S5
    const afterDirect = selectTransportInWizard(st, TRANSPORTS.DIRECT);
    assert.equal(afterDirect.step, WIZARD_STEPS.CONNECT);
    assert.equal(afterDirect.selectedTransport, TRANSPORTS.DIRECT);

    st = selectTransportInWizard(st, TRANSPORTS.YANDEX);
    assert.equal(st.step, WIZARD_STEPS.CONNECT);
    assert.equal(st.selectedTransport, TRANSPORTS.YANDEX);

    st = applyProbeOutcome(st, {
        ok: true,
        transportId: TRANSPORTS.YANDEX,
        quotaKnown: true,
        freeBytes: 5 * 1024 * 1024 * 1024,
    });
    assert.equal(st.step, WIZARD_STEPS.PROBE_AND_OPTIONS);
    assert.equal(st.error, null);

    st = setWizardStep(st, WIZARD_STEPS.MANAGE);
    assert.equal(st.step, WIZARD_STEPS.MANAGE);

    st = requestChangeTransport(st);
    assert.equal(st.changeConfirmOpen, true);
    st = cancelChangeTransport(st);
    assert.equal(st.changeConfirmOpen, false);

    st = requestChangeTransport(st);
    st = confirmChangeTransport(st);
    assert.equal(st.step, WIZARD_STEPS.CHOOSE_TRANSPORT);
    assert.equal(st.changeConfirmOpen, false);
});

test('applyProbeOutcome maps failed probe into unified UI error', () => {
    const st0 = createWizardState({ platform: 'pc', profile: { activeTransport: TRANSPORTS.YANDEX } });
    const st1 = applyProbeOutcome(st0, {
        ok: false,
        transportId: TRANSPORTS.YANDEX,
        errorCode: 'quota_exceeded',
        errorMessage: 'transport: quota exceeded',
    });
    assert.equal(st1.error?.code, 'quota_exceeded');
    assert.equal(st1.error?.actionId, 'open_disk');
    assert.equal(st1.error?.actionLabel, 'Открыть диск');
});

test('mapSyncError covers all 6 rows of the unified error table without jargon', () => {
    const cases = [
        ['transport: unauthorized', TRANSPORTS.YANDEX, 'Вход устарел, нужно авторизоваться заново', 'Войти снова', 'reauth'],
        ['transport: forbidden', TRANSPORTS.YANDEX, 'Нет доступа к папке хранилища', 'Войти снова', 'reauth'],
        ['transport: rate limited (429)', TRANSPORTS.YANDEX, 'Сервис просит немного подождать, повторим автоматически', 'Повторить', 'retry'],
        ['transport: quota exceeded', TRANSPORTS.YANDEX, 'В хранилище закончилось свободное место', 'Открыть диск', 'open_disk'],
        ['transport: offline', TRANSPORTS.YANDEX, 'Нет подключения к интернету', 'Повторить', 'retry'],
        ['transport: offline', TRANSPORTS.DIRECT, 'Компьютер не найден в домашней сети', 'Проверить Wi-Fi', 'check_wifi'],
    ];

    for (const [input, transportId, expectedMsg, expectedAction, expectedId] of cases) {
        const res = mapSyncError(input, transportId);
        assert.equal(res.message, expectedMsg);
        assert.equal(res.actionLabel, expectedAction);
        assert.equal(res.actionId, expectedId);
        assert.equal(containsTechnicalJargon(res.message), false);
        assert.equal(containsTechnicalJargon(res.actionLabel), false);
    }
});

test('formatFreeSpace formats bytes cleanly', () => {
    assert.equal(formatFreeSpace(5 * 1024 * 1024 * 1024), '5,0 ГБ');
    assert.equal(formatFreeSpace(15 * 1024 * 1024 * 1024), '15 ГБ');
    assert.equal(formatFreeSpace(512 * 1024 * 1024), '512 МБ');
});
