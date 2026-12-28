package com.myreader.app.data.model

import kotlinx.serialization.Serializable

@Serializable
data class TextQuoteSelector(
    val prefix: String = "",
    val anchor: String = "",
    val suffix: String = "",
)

@Serializable
data class AppearanceSettings(
    val backgroundColor: String = "#FBF8F1",
    val textColor: String = "#24211E",
    val backgroundImage: String = "",
    val fontFamily: String = "Georgia, serif",
    val fontSize: Int = 18,
    val lineHeight: Double = 1.65,
    val columnWidth: Int = 720,
    val readingMode: String = "spread",
    val readingRuler: Boolean = false,
    val brightness: Float = -1f,
    val volumeKeysPaging: Boolean = true,
)

@Serializable
data class SyncPreferences(
    val autoSyncOnStartup: Boolean = true,
    val autoSyncOnBookOpen: Boolean = true,
    val autoSyncOnBookClose: Boolean = true,
    val autoDownloadMode: String = "all",
    val autoUploadLocalBooks: Boolean = true,
)

data class PresetSeed(
    val slot: Int,
    val name: String,
    val settings: AppearanceSettings,
)

fun defaultPresets(): List<PresetSeed> = emptyList()
