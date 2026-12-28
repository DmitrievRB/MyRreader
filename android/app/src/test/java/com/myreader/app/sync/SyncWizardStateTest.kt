package com.myreader.app.sync

import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.transport.TransportException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SyncWizardStateTest {

    @Test
    fun `step 1 options have yandex, gdrive, enabled direct and zero technical jargon`() {
        val opts = SyncWizardState.step1Options()
        assertEquals(3, opts.size)
        assertEquals(SyncProfileStore.TRANSPORT_YANDEX, opts[0].id)
        assertTrue(opts[0].enabled)
        assertEquals(SyncProfileStore.TRANSPORT_GDRIVE, opts[1].id)
        assertTrue(opts[1].enabled)
        assertTrue(opts[1].subtitle.contains("MyReader"))
        assertEquals(SyncProfileStore.TRANSPORT_DIRECT, opts[2].id)
        assertTrue(opts[2].enabled)

        val texts = listOf(
            SyncWizardState.CHANGE_TRANSPORT_WARNING,
            SyncWizardState.STORAGE_PRIVACY_NOTE,
            SyncWizardState.GDRIVE_FILE_SCOPE_NOTE,
            SyncWizardState.GDRIVE_LEGACY_MIGRATION_NOTE,
            SyncWizardState.GMS_UNAVAILABLE_NOTE,
            SyncWizardState.YANDEX_APP_PASSWORD_NOTE,
        ) + opts.flatMap { listOf(it.title, it.subtitle, it.badge) }
        for (text in texts) {
            assertFalse("Unexpected technical jargon in: $text", SyncWizardState.containsTechnicalJargon(text))
        }
    }

    @Test
    fun `resolveInitialStep routes unconfigured, pending, and connected profiles`() {
        assertEquals(WizardStep.CHOOSE_TRANSPORT, SyncWizardState.resolveInitialStep(null, false))
        assertEquals(
            WizardStep.CHOOSE_TRANSPORT,
            SyncWizardState.resolveInitialStep(SyncProfile(activeTransport = ""), false),
        )
        assertEquals(
            WizardStep.CONNECT,
            SyncWizardState.resolveInitialStep(SyncProfile(activeTransport = SyncProfileStore.TRANSPORT_YANDEX), false),
        )
        assertEquals(
            WizardStep.MANAGE,
            SyncWizardState.resolveInitialStep(SyncProfile(activeTransport = SyncProfileStore.TRANSPORT_YANDEX), true),
        )
    }

    @Test
    fun `wizard transitions and change transport confirmation`() {
        var st = SyncWizardState.createInitialState(SyncProfile(activeTransport = ""), isConnected = false)
        assertEquals(WizardStep.CHOOSE_TRANSPORT, st.step)
        assertTrue(st.wifiOnlyForBooks)

        // Direct can be selected in S5
        val afterDirect = SyncWizardState.selectTransport(st, SyncProfileStore.TRANSPORT_DIRECT)
        assertEquals(WizardStep.CONNECT, afterDirect.step)
        assertEquals(SyncProfileStore.TRANSPORT_DIRECT, afterDirect.selectedTransport)

        st = SyncWizardState.selectTransport(st, SyncProfileStore.TRANSPORT_YANDEX)
        assertEquals(WizardStep.CONNECT, st.step)
        assertEquals(SyncProfileStore.TRANSPORT_YANDEX, st.selectedTransport)

        st = SyncWizardState.applyProbeOutcome(
            st,
            ProbeOutcome(
                ok = true,
                transportId = SyncProfileStore.TRANSPORT_YANDEX,
                quotaKnown = true,
                freeBytes = 5L * 1024 * 1024 * 1024,
            ),
        )
        assertEquals(WizardStep.PROBE_AND_OPTIONS, st.step)
        assertNull(st.error)

        st = SyncWizardState.requestChangeTransport(st)
        assertTrue(st.changeConfirmOpen)
        st = SyncWizardState.cancelChangeTransport(st)
        assertFalse(st.changeConfirmOpen)

        st = SyncWizardState.requestChangeTransport(st)
        st = SyncWizardState.confirmChangeTransport(st)
        assertEquals(WizardStep.CHOOSE_TRANSPORT, st.step)
        assertFalse(st.changeConfirmOpen)
    }

    @Test
    fun `error table maps all 6 transport error cases cleanly`() {
        val cases = listOf(
            Triple(TransportException.Unauthorized(), SyncProfileStore.TRANSPORT_YANDEX, Triple("Вход устарел, нужно авторизоваться заново", "Войти снова", SyncErrorAction.REAUTH)),
            Triple(TransportException.Forbidden(), SyncProfileStore.TRANSPORT_YANDEX, Triple("Нет доступа к папке хранилища", "Войти снова", SyncErrorAction.REAUTH)),
            Triple(TransportException.RateLimited(5000L), SyncProfileStore.TRANSPORT_YANDEX, Triple("Сервис просит немного подождать, повторим автоматически", "Повторить", SyncErrorAction.RETRY)),
            Triple(TransportException.QuotaExceeded(), SyncProfileStore.TRANSPORT_YANDEX, Triple("В хранилище закончилось свободное место", "Открыть диск", SyncErrorAction.OPEN_DISK)),
            Triple(TransportException.Offline(), SyncProfileStore.TRANSPORT_YANDEX, Triple("Нет подключения к интернету", "Повторить", SyncErrorAction.RETRY)),
            Triple(TransportException.Offline(), SyncProfileStore.TRANSPORT_DIRECT, Triple("Компьютер не найден в домашней сети", "Проверить Wi-Fi", SyncErrorAction.CHECK_WIFI)),
        )

        for ((err, transportId, expected) in cases) {
            val mapped = SyncWizardState.mapThrowable(err, transportId)
            assertEquals(expected.first, mapped.message)
            assertEquals(expected.second, mapped.actionLabel)
            assertEquals(expected.third, mapped.action)
            assertFalse(SyncWizardState.containsTechnicalJargon(mapped.message))
            assertFalse(SyncWizardState.containsTechnicalJargon(mapped.actionLabel))
        }
    }

    @Test
    fun `formatFreeSpace formats bytes nicely`() {
        assertEquals("5,0 ГБ", SyncWizardState.formatFreeSpace(5L * 1024 * 1024 * 1024))
        assertEquals("15 ГБ", SyncWizardState.formatFreeSpace(15L * 1024 * 1024 * 1024))
        assertEquals("512 МБ", SyncWizardState.formatFreeSpace(512L * 1024 * 1024))
    }
}
