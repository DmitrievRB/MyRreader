package com.myreader.app.sync

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.MyReaderApplication
import com.myreader.app.sync.transport.SyncProfile
import com.myreader.app.sync.transport.SyncProfileStore
import com.myreader.app.sync.yandex.YandexAuthManager
import com.myreader.app.sync.yandex.YandexDeviceCodeResponse
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
internal fun SyncWizardStep2Yandex(
    app: MyReaderApplication,
    syncProfile: SyncProfile,
    selectedTransport: String,
    authBusy: Boolean,
    yandexDevice: YandexDeviceCodeResponse?,
    yandexCodeCopied: Boolean,
    yandexResumeChannel: Channel<Unit>,
    yandexCodeInput: String,
    yandexVerifier: String,
    showYandexCodeBlock: Boolean,
    showYandexAppPassBlock: Boolean,
    yandexAppLogin: String,
    yandexAppPassword: String,
    onAuthBusyChange: (Boolean) -> Unit,
    onYandexDeviceChange: (YandexDeviceCodeResponse?) -> Unit,
    onYandexCodeCopiedChange: (Boolean) -> Unit,
    onCancelYandexPoll: () -> Unit,
    onReplaceYandexPollJob: (Job?) -> Unit,
    onYandexCodeInputChange: (String) -> Unit,
    onYandexVerifierChange: (String) -> Unit,
    onShowYandexCodeBlockChange: (Boolean) -> Unit,
    onShowYandexAppPassBlockChange: (Boolean) -> Unit,
    onYandexAppLoginChange: (String) -> Unit,
    onYandexAppPasswordChange: (String) -> Unit,
    onSelectedTransportChange: (String) -> Unit,
    onCopyYandexUserCode: (String) -> Unit,
    onNoticeTextChange: (String?) -> Unit,
    onNoticeErrorChange: (Boolean) -> Unit,
    onError: (SyncUiError?) -> Unit,
    onProbeStep: () -> Unit,
    scope: CoroutineScope,
) {
    val context = LocalContext.current
    val yConnected = (syncProfile.activeTransport == SyncProfileStore.TRANSPORT_YANDEX &&
        app.container.yandexAuthManager.isConnected()) ||
        (syncProfile.activeTransport == SyncProfileStore.TRANSPORT_YANDEX_WEBDAV &&
            app.container.yandexWebDavCredentialStore.isConfigured())
    val hasClientId = app.container.yandexAuthManager.hasClientId()
    val appPassExpanded = !hasClientId || showYandexAppPassBlock ||
        selectedTransport == SyncProfileStore.TRANSPORT_YANDEX_WEBDAV
    Card(
        colors = CardDefaults.cardColors(containerColor = Color.White),
        border = BorderStroke(1.dp, SheetGold.copy(alpha = 0.45f)),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text("Подключение Яндекс Диска", fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
            Text(
                text = if (hasClientId) {
                    "Приложение получит доступ только к своей папке на вашем Яндекс Диске и не увидит остальные файлы."
                } else {
                    "Вход по паролю приложения — данные сохраняются в папке MyReader на вашем Яндекс Диске."
                },
                color = SheetMuted,
                fontSize = 12.5.sp,
            )

            if (hasClientId) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Button(
                        enabled = !authBusy,
                        onClick = {
                            onAuthBusyChange(true)
                            onNoticeTextChange(null)
                            onYandexCodeCopiedChange(false)
                            onError(null)
                            onCancelYandexPoll()
                            val job = scope.launch {
                                runCatching {
                                    app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_YANDEX)
                                    val dev = app.container.yandexAuthManager.startDeviceAuth(
                                        deviceId = syncProfile.deviceId,
                                        deviceName = "MyReader Android",
                                        launchBrowser = false,
                                    )
                                    onYandexDeviceChange(dev)
                                    if (dev.userCode.isNotBlank()) {
                                        onCopyYandexUserCode(dev.userCode)
                                    }
                                    if (dev.verificationUrl.isNotBlank()) {
                                        YandexAuthManager.openInCustomTabOrBrowser(context, dev.verificationUrl)
                                    }
                                    app.container.yandexAuthManager.pollDeviceToken(
                                        deviceCode = dev.deviceCode,
                                        intervalMs = (dev.interval.coerceAtLeast(3)) * 1000L,
                                        expiresInSec = dev.expiresIn.coerceAtLeast(60),
                                        wakeSignal = yandexResumeChannel,
                                    )
                                }.onSuccess {
                                    onYandexDeviceChange(null)
                                    onYandexCodeCopiedChange(false)
                                    onAuthBusyChange(false)
                                    app.container.syncCoordinator.refreshStatus()
                                    onProbeStep()
                                }.onFailure { err ->
                                    onAuthBusyChange(false)
                                    if (err !is CancellationException) {
                                        onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_YANDEX))
                                    }
                                }
                            }
                            onReplaceYandexPollJob(job)
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                    ) {
                        Text(
                            text = when {
                                authBusy -> "Ожидаем подтверждение…"
                                yConnected -> "Войти заново"
                                else -> "Войти через Яндекс"
                            },
                            fontWeight = FontWeight.SemiBold,
                        )
                    }

                    if (authBusy) {
                        OutlinedButton(
                            onClick = {
                                onCancelYandexPoll()
                                onYandexDeviceChange(null)
                                onYandexCodeCopiedChange(false)
                                onAuthBusyChange(false)
                            },
                        ) {
                            Text("Отменить", color = ErrRed)
                        }
                    } else if (yConnected) {
                        OutlinedButton(onClick = onProbeStep) {
                            Text("Проверить →", color = Color(0xFF7A5A2B))
                        }
                    }
                }

                yandexDevice?.let { dev ->
                    if (dev.userCode.isNotBlank()) {
                        Card(
                            colors = CardDefaults.cardColors(containerColor = Color(0xFFF5EFE3)),
                        ) {
                            Column(
                                modifier = Modifier.padding(10.dp),
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Text(
                                    text = if (yandexCodeCopied) {
                                        "Код уже скопирован в буфер обмена — вставьте его в браузере"
                                    } else {
                                        "Если браузер попросит код, скопируйте и введите:"
                                    },
                                    fontSize = 12.sp,
                                    color = SheetMuted,
                                )
                                SelectionContainer {
                                    Text(
                                        text = dev.userCode,
                                        fontSize = 20.sp,
                                        fontWeight = FontWeight.Bold,
                                        fontFamily = FontFamily.Monospace,
                                        color = SheetInk,
                                    )
                                }
                                Row(
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    OutlinedButton(
                                        onClick = { onCopyYandexUserCode(dev.userCode) },
                                    ) {
                                        Text(
                                            text = if (yandexCodeCopied) "Скопировано ✓" else "Скопировать код",
                                            color = Color(0xFF7A5A2B),
                                        )
                                    }
                                    if (dev.verificationUrl.isNotBlank()) {
                                        OutlinedButton(
                                            onClick = {
                                                YandexAuthManager.openInCustomTabOrBrowser(context, dev.verificationUrl)
                                            },
                                        ) {
                                            Text("Открыть браузер ↗", color = Color(0xFF7A5A2B))
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                TextButton(
                    onClick = { onShowYandexCodeBlockChange(!showYandexCodeBlock) },
                    contentPadding = PaddingValues(0.dp),
                ) {
                    Text(
                        text = if (showYandexCodeBlock) "Скрыть ввод кода вручную" else "Войти по коду подтверждения с сайта",
                        color = Color(0xFF7A5A2B),
                        fontSize = 12.5.sp,
                    )
                }

                if (showYandexCodeBlock) {
                    OutlinedButton(
                        onClick = {
                            val pkce = app.container.yandexAuthManager.generatePkce()
                            onYandexVerifierChange(pkce.verifier)
                            val url = app.container.yandexAuthManager.buildAuthorizeUrl(codeChallenge = pkce.challenge)
                            YandexAuthManager.openInCustomTabOrBrowser(context, url)
                            onNoticeTextChange("Страница входа открыта. Скопируйте код и вставьте ниже.")
                            onNoticeErrorChange(false)
                        },
                    ) {
                        Text("Открыть страницу входа ↗", color = Color(0xFF7A5A2B))
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        OutlinedTextField(
                            value = yandexCodeInput,
                            onValueChange = onYandexCodeInputChange,
                            modifier = Modifier.weight(1f),
                            singleLine = true,
                            placeholder = { Text("Код с сайта...", fontSize = 12.sp) },
                        )
                        Button(
                            enabled = !authBusy && yandexCodeInput.isNotBlank(),
                            onClick = {
                                onAuthBusyChange(true)
                                scope.launch {
                                    runCatching {
                                        app.container.syncCoordinator.selectTransport(SyncProfileStore.TRANSPORT_YANDEX)
                                        app.container.yandexAuthManager.exchangeCode(
                                            code = yandexCodeInput,
                                            codeVerifier = yandexVerifier,
                                        )
                                    }.onSuccess {
                                        onYandexCodeInputChange("")
                                        onYandexVerifierChange("")
                                        onAuthBusyChange(false)
                                        app.container.syncCoordinator.refreshStatus()
                                        onProbeStep()
                                    }.onFailure { err ->
                                        onAuthBusyChange(false)
                                        onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_YANDEX))
                                    }
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                        ) {
                            Text("Войти")
                        }
                    }
                }

                TextButton(
                    onClick = { onShowYandexAppPassBlockChange(!showYandexAppPassBlock) },
                    contentPadding = PaddingValues(0.dp),
                ) {
                    Text(
                        text = if (appPassExpanded) "Скрыть вход по паролю приложения" else "Войти по паролю приложения",
                        color = Color(0xFF7A5A2B),
                        fontSize = 12.5.sp,
                    )
                }
            } else if (yConnected) {
                OutlinedButton(onClick = onProbeStep) {
                    Text("Проверить →", color = Color(0xFF7A5A2B))
                }
            }

            if (appPassExpanded) {
                Text(
                    text = SyncWizardState.YANDEX_APP_PASSWORD_NOTE,
                    color = SheetMuted,
                    fontSize = 12.sp,
                )
                OutlinedButton(
                    onClick = {
                        runCatching {
                            val intent = Intent(Intent.ACTION_VIEW, Uri.parse("https://id.yandex.ru/security/app-passwords")).apply {
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            }
                            context.startActivity(intent)
                        }
                    },
                ) {
                    Text("Открыть страницу паролей Яндекса ↗", color = Color(0xFF7A5A2B), fontSize = 12.5.sp)
                }
                OutlinedTextField(
                    value = yandexAppLogin,
                    onValueChange = onYandexAppLoginChange,
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    placeholder = { Text("Логин (например, name@yandex.ru)...", fontSize = 12.sp) },
                )
                OutlinedTextField(
                    value = yandexAppPassword,
                    onValueChange = onYandexAppPasswordChange,
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    visualTransformation = PasswordVisualTransformation(),
                    placeholder = { Text("Пароль приложения...", fontSize = 12.sp) },
                )
                Button(
                    enabled = !authBusy && yandexAppLogin.isNotBlank() && yandexAppPassword.isNotBlank(),
                    onClick = {
                        onAuthBusyChange(true)
                        onNoticeTextChange(null)
                        onError(null)
                        scope.launch {
                            runCatching {
                                withContext(Dispatchers.IO) {
                                    app.container.syncCoordinator.connectYandexWebDav(
                                        login = yandexAppLogin,
                                        appPassword = yandexAppPassword,
                                    )
                                }
                            }.onSuccess {
                                onYandexAppPasswordChange("")
                                onAuthBusyChange(false)
                                onSelectedTransportChange(SyncProfileStore.TRANSPORT_YANDEX_WEBDAV)
                                app.container.syncCoordinator.refreshStatus()
                                onProbeStep()
                            }.onFailure { err ->
                                onAuthBusyChange(false)
                                onError(SyncWizardState.mapThrowable(err, SyncProfileStore.TRANSPORT_YANDEX_WEBDAV))
                            }
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = SheetGold, contentColor = SheetDark),
                ) {
                    Text("Подключить", fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}
