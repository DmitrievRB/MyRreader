package com.myreader.app.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.myreader.app.R
import com.myreader.app.sync.SyncProgressState
import kotlin.math.atan2

@Composable
fun SyncShowcaseOverlay(
    syncProgress: SyncProgressState,
    onContinueInBackground: () -> Unit,
) {
    if (!syncProgress.visible) return

    val phase = syncProgress.phase
    val isActive = phase != "done" && phase != "error"
    val pct = syncProgress.progress.coerceIn(0, 100)

    val infiniteTransition = rememberInfiniteTransition(label = "sync_showcase")
    val spinSlow by infiniteTransition.animateFloat(
        initialValue = 0f,
        targetValue = 360f,
        animationSpec = infiniteRepeatable(tween(20_000, easing = LinearEasing)),
        label = "spinSlow",
    )
    val spinRev by infiniteTransition.animateFloat(
        initialValue = 360f,
        targetValue = 0f,
        animationSpec = infiniteRepeatable(tween(13_000, easing = LinearEasing)),
        label = "spinRev",
    )
    val bookFlight by infiniteTransition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(tween(5_400, easing = LinearEasing), RepeatMode.Restart),
        label = "bookFlight",
    )
    val sandFlow by infiniteTransition.animateFloat(
        initialValue = 0f,
        targetValue = 12f,
        animationSpec = infiniteRepeatable(tween(700, easing = LinearEasing), RepeatMode.Restart),
        label = "sandFlow",
    )

    val subtitle = when (phase) {
        "positions" -> "Сверка закладок • Хроника прочитанного"
        "done" -> "Собрание выверено • Архив обновлён"
        "error" -> "Заминка архивариуса • Проверьте соединение"
        else -> "Наполнение библиотеки • Извлечение вековых фолиантов"
    }
    val footerNote = when (phase) {
        "done" -> "Собрание сформировано • Можно приступать к чтению"
        "error" -> "Синхронизация прервана • Подробности в журнале архива"
        else -> "Собрание формируется • Пожалуйста, подождите"
    }
    val borderColor = when (phase) {
        "done" -> Color(0xA66EC88C)
        "error" -> Color(0xB8E06B5E)
        else -> Color(0xA8D7A75B)
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xCC0D0704))
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = {},
            )
            .padding(horizontal = 18.dp, vertical = 24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier.fillMaxWidth(),
        ) {
            Card(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 34.dp, bottom = 21.dp),
                shape = RoundedCornerShape(12.dp),
                border = BorderStroke(1.5.dp, borderColor),
                colors = CardDefaults.cardColors(containerColor = Color(0xFF21130C)),
            ) {
                Box(modifier = Modifier.fillMaxWidth()) {
                    Image(
                        painter = painterResource(R.drawable.bg_leather_texture),
                        contentDescription = null,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.matchParentSize(),
                        alpha = 0.55f,
                    )

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 16.dp, end = 16.dp, top = 34.dp, bottom = 32.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(
                            text = subtitle,
                            color = Color(0xFFDCC6A6),
                            fontSize = 12.sp,
                            fontStyle = FontStyle.Italic,
                            fontFamily = FontFamily.Serif,
                            textAlign = TextAlign.Center,
                        )

                        Spacer(Modifier.height(10.dp))

                        // Scene + warm brown books gliding along the golden magic thread
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .aspectRatio(760f / 424f)
                                .clip(RoundedCornerShape(8.dp))
                                .border(1.dp, Color(0x55D7A75B), RoundedCornerShape(8.dp)),
                        ) {
                            Image(
                                painter = painterResource(R.drawable.img_sync_scene),
                                contentDescription = null,
                                contentScale = ContentScale.FillBounds,
                                modifier = Modifier.fillMaxSize(),
                            )
                            Canvas(modifier = Modifier.fillMaxSize()) {
                                val w = size.width
                                val h = size.height
                                val sx = w / 760f
                                val sy = h / 424f
                                val haloCenter = Offset(134f * sx, 116f * sy)
                                rotate(degrees = if (isActive) spinSlow else 0f, pivot = haloCenter) {
                                    drawCircle(
                                        color = Color(0x66F1CB7E),
                                        radius = 102f * sx,
                                        center = haloCenter,
                                        style = Stroke(
                                            width = 1.dp.toPx(),
                                            pathEffect = PathEffect.dashPathEffect(floatArrayOf(10f, 8f)),
                                        ),
                                    )
                                }

                                if (isActive) {
                                    // Sparkles along #sync-magic-wave
                                    val sparks = listOf(
                                        Offset(258f * sx, 272f * sy) to 2.2.dp.toPx(),
                                        Offset(436f * sx, 320f * sy) to 2.5.dp.toPx(),
                                        Offset(556f * sx, 224f * sy) to 2.0.dp.toPx(),
                                        Offset(496f * sx, 120f * sy) to 1.9.dp.toPx(),
                                        Offset(394f * sx, 96f * sy) to 2.2.dp.toPx(),
                                    )
                                    sparks.forEachIndexed { i, (pt, r) ->
                                        val pulse = 0.45f + 0.55f * kotlin.math.abs(
                                            kotlin.math.sin(((bookFlight * 2f + i * 0.27f) * Math.PI)).toFloat()
                                        )
                                        drawCircle(
                                            color = Color(0xFFFFE7A3).copy(alpha = pulse),
                                            radius = r,
                                            center = pt,
                                        )
                                    }

                                    // Exact 4-segment cubic Bezier path matching #sync-magic-wave (760x424)
                                    val segments = listOf(
                                        arrayOf(Offset(176f * sx, 312f * sy), Offset(235f * sx, 256f * sy), Offset(315f * sx, 266f * sy), Offset(385f * sx, 305f * sy)),
                                        arrayOf(Offset(385f * sx, 305f * sy), Offset(455f * sx, 344f * sy), Offset(548f * sx, 302f * sy), Offset(560f * sx, 206f * sy)),
                                        arrayOf(Offset(560f * sx, 206f * sy), Offset(570f * sx, 132f * sy), Offset(482f * sx, 86f * sy), Offset(392f * sx, 96f * sy)),
                                        arrayOf(Offset(392f * sx, 96f * sy), Offset(350f * sx, 101f * sy), Offset(325f * sx, 120f * sy), Offset(308f * sx, 144f * sy)),
                                    )

                                    fun evalSeg(seg: Array<Offset>, u: Float): Pair<Offset, Offset> {
                                        val p0 = seg[0]; val p1 = seg[1]; val p2 = seg[2]; val p3 = seg[3]
                                        val inv = 1f - u
                                        val inv2 = inv * inv
                                        val u2 = u * u
                                        val x = inv2 * inv * p0.x + 3f * inv2 * u * p1.x + 3f * inv * u2 * p2.x + u2 * u * p3.x
                                        val y = inv2 * inv * p0.y + 3f * inv2 * u * p1.y + 3f * inv * u2 * p2.y + u2 * u * p3.y
                                        val dx = 3f * inv2 * (p1.x - p0.x) + 6f * inv * u * (p2.x - p1.x) + 3f * u2 * (p3.x - p2.x)
                                        val dy = 3f * inv2 * (p1.y - p0.y) + 6f * inv * u * (p2.y - p1.y) + 3f * u2 * (p3.y - p2.y)
                                        return Offset(x, y) to Offset(dx, dy)
                                    }

                                    // Arc-length table for smooth uniform velocity along all 4 segments
                                    val stepsPerSeg = 16
                                    val totalSteps = segments.size * stepsPerSeg
                                    val cumLen = FloatArray(totalSteps + 1)
                                    var prevPt = segments[0][0]
                                    for (sIdx in segments.indices) {
                                        for (step in 1..stepsPerSeg) {
                                            val idx = sIdx * stepsPerSeg + step
                                            val pt = evalSeg(segments[sIdx], step.toFloat() / stepsPerSeg).first
                                            val dist = kotlin.math.hypot((pt.x - prevPt.x).toDouble(), (pt.y - prevPt.y).toDouble()).toFloat()
                                            cumLen[idx] = cumLen[idx - 1] + dist
                                            prevPt = pt
                                        }
                                    }
                                    val totalLen = cumLen[totalSteps].coerceAtLeast(1f)

                                    listOf(0f, 1f / 3f, 2f / 3f).forEachIndexed { idx, offset ->
                                        val t = (bookFlight + offset) % 1f
                                        val targetDist = t * totalLen
                                        var lo = 0
                                        while (lo < totalSteps - 1 && cumLen[lo + 1] < targetDist) lo++
                                        val segStart = cumLen[lo]
                                        val segEnd = cumLen[lo + 1]
                                        val frac = if (segEnd > segStart) (targetDist - segStart) / (segEnd - segStart) else 0f
                                        val globalStep = lo + frac
                                        val sIdx = (globalStep / stepsPerSeg).toInt().coerceIn(0, segments.lastIndex)
                                        val u = ((globalStep - sIdx * stepsPerSeg) / stepsPerSeg).coerceIn(0f, 1f)
                                        val (center, tangent) = evalSeg(segments[sIdx], u)

                                        val bx = center.x
                                        val by = center.y
                                        val angleDeg = Math.toDegrees(atan2(tangent.y.toDouble(), tangent.x.toDouble())).toFloat()

                                        val alpha = when {
                                            t < 0.12f -> t / 0.12f
                                            t > 0.86f -> (1f - t) / 0.14f
                                            else -> 1f
                                        }
                                        val bw = 20f * sx
                                        val bh = 25f * sy

                                        // Soft golden aura
                                        drawCircle(
                                            brush = Brush.radialGradient(
                                                colors = listOf(
                                                    Color(0x66FFE29A).copy(alpha = 0.6f * alpha),
                                                    Color.Transparent,
                                                ),
                                                center = center,
                                                radius = bw * 1.4f,
                                            ),
                                            radius = bw * 1.4f,
                                            center = center,
                                        )

                                        val coverColor = if (idx % 2 == 0) Color(0xFF5A331C) else Color(0xFF6E3F22)
                                        rotate(degrees = angleDeg, pivot = center) {
                                            drawRoundRect(
                                                color = coverColor.copy(alpha = 0.96f * alpha),
                                                topLeft = Offset(bx - bw * 0.5f, by - bh * 0.5f),
                                                size = Size(bw, bh),
                                                cornerRadius = CornerRadius(2.dp.toPx()),
                                            )
                                            // Spine highlight
                                            drawLine(
                                                color = Color(0xFFE7B86A).copy(alpha = 0.82f * alpha),
                                                start = Offset(bx - bw * 0.31f, by - bh * 0.42f),
                                                end = Offset(bx - bw * 0.31f, by + bh * 0.42f),
                                                strokeWidth = 1.2.dp.toPx(),
                                            )
                                            // Page edge
                                            drawLine(
                                                color = Color(0xFFF6DFB0).copy(alpha = 0.88f * alpha),
                                                start = Offset(bx + bw * 0.40f, by - bh * 0.40f),
                                                end = Offset(bx + bw * 0.40f, by + bh * 0.40f),
                                                strokeWidth = 1.3.dp.toPx(),
                                            )
                                            drawRoundRect(
                                                color = Color(0xFFF3CF7E).copy(alpha = 0.92f * alpha),
                                                topLeft = Offset(bx - bw * 0.5f, by - bh * 0.5f),
                                                size = Size(bw, bh),
                                                cornerRadius = CornerRadius(2.dp.toPx()),
                                                style = Stroke(width = 0.9.dp.toPx()),
                                            )
                                        }
                                    }
                                }
                            }
                        }

                        Spacer(Modifier.height(10.dp))

                        // Status columns + Hourglass
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Column(
                                modifier = Modifier.weight(1f),
                                horizontalAlignment = Alignment.End,
                            ) {
                                Text(
                                    text = "Переплёт за переплётом…",
                                    color = Color(0xFFEBC98C),
                                    fontSize = 12.sp,
                                    fontStyle = FontStyle.Italic,
                                    fontFamily = FontFamily.Serif,
                                    textAlign = TextAlign.End,
                                )
                                Text(
                                    text = syncProgress.title.ifBlank { "Архивариус сверяет полку и архив…" },
                                    color = Color(0xFFE7D6BC),
                                    fontSize = 11.sp,
                                    textAlign = TextAlign.End,
                                    maxLines = 3,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }

                            // Hourglass
                            Canvas(modifier = Modifier.size(width = 42.dp, height = 56.dp)) {
                                val w = size.width
                                val h = size.height
                                val ratio = (pct / 100f).coerceIn(0.08f, 0.95f)
                                val brass = Color(0xFFEBC57B)
                                val sand = Color(0xFFF5D587)
                                drawRoundRect(brass, Offset(w * 0.16f, h * 0.06f), Size(w * 0.68f, h * 0.07f), CornerRadius(2.dp.toPx()))
                                drawRoundRect(brass, Offset(w * 0.16f, h * 0.87f), Size(w * 0.68f, h * 0.07f), CornerRadius(2.dp.toPx()))
                                val bulb = Path().apply {
                                    moveTo(w * 0.28f, h * 0.14f)
                                    lineTo(w * 0.72f, h * 0.14f)
                                    lineTo(w * 0.52f, h * 0.50f)
                                    lineTo(w * 0.72f, h * 0.86f)
                                    lineTo(w * 0.28f, h * 0.86f)
                                    lineTo(w * 0.48f, h * 0.50f)
                                    close()
                                }
                                drawPath(bulb, Color(0x18FFECC2))
                                drawPath(bulb, Color(0xFFDFB56C), style = Stroke(width = 1.2.dp.toPx()))

                                // Top sand
                                val topFill = 1f - ratio * 0.78f
                                val topPath = Path().apply {
                                    moveTo(w * (0.50f - 0.16f * topFill), h * (0.48f - 0.24f * topFill))
                                    lineTo(w * (0.50f + 0.16f * topFill), h * (0.48f - 0.24f * topFill))
                                    lineTo(w * 0.50f, h * 0.48f)
                                    close()
                                }
                                drawPath(topPath, sand)

                                // Bottom sand
                                val botFill = 0.35f + ratio * 0.62f
                                val botPath = Path().apply {
                                    moveTo(w * (0.50f - 0.18f * botFill), h * 0.85f)
                                    lineTo(w * 0.50f, h * (0.85f - 0.20f * botFill))
                                    lineTo(w * (0.50f + 0.18f * botFill), h * 0.85f)
                                    close()
                                }
                                drawPath(botPath, sand)

                                if (isActive) {
                                    drawLine(
                                        color = sand,
                                        start = Offset(w * 0.50f, h * 0.48f),
                                        end = Offset(w * 0.50f, h * 0.82f),
                                        strokeWidth = 1.4.dp.toPx(),
                                        pathEffect = PathEffect.dashPathEffect(floatArrayOf(5f, 5f), phase = sandFlow),
                                    )
                                }
                            }

                            Column(
                                modifier = Modifier.weight(1f),
                                horizontalAlignment = Alignment.Start,
                            ) {
                                Text(
                                    text = if (phase == "positions") "Строка за строкой…" else "Фолиант за фолиантом…",
                                    color = Color(0xFFEBC98C),
                                    fontSize = 12.sp,
                                    fontStyle = FontStyle.Italic,
                                    fontFamily = FontFamily.Serif,
                                )
                                Text(
                                    text = syncProgress.detail.ifBlank { "Идёт каталогизация и сверка" },
                                    color = Color(0xFFE7D6BC),
                                    fontSize = 11.sp,
                                    maxLines = 3,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }

                        Spacer(Modifier.height(10.dp))

                        // Visible golden progress bar + percentage
                        val barColors = when (phase) {
                            "done" -> listOf(Color(0xFF2D8A56), Color(0xFF6EC88C))
                            "error" -> listOf(Color(0xFF9B2C2C), Color(0xFFE06B5E))
                            else -> listOf(Color(0xFFB98234), Color(0xFFF1CC7B))
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .height(8.dp)
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(Color(0xD9120A06))
                                    .border(1.dp, Color(0x7AD7A75B), RoundedCornerShape(999.dp)),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth((pct / 100f).coerceIn(0f, 1f))
                                        .height(8.dp)
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(Brush.horizontalGradient(barColors)),
                                )
                            }
                            Text(
                                text = "$pct%",
                                color = Color(0xFFF4CE7C),
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Bold,
                                fontFamily = FontFamily.Serif,
                            )
                        }

                        Spacer(Modifier.height(8.dp))

                        // Chronometer
                        val stepIdx = when (phase) {
                            "done" -> 3
                            "positions" -> 2
                            else -> 1
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.Center,
                        ) {
                            ChronoStep("I · Каталог", active = stepIdx == 1, done = stepIdx > 1)
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .height(1.dp)
                                    .padding(horizontal = 4.dp)
                                    .background(if (stepIdx > 1) ArchivistColors.Gold else Color(0x55D7A75B)),
                            )
                            ChronoStep("II · Фолианты", active = stepIdx == 2, done = stepIdx > 2)
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .height(1.dp)
                                    .padding(horizontal = 4.dp)
                                    .background(if (stepIdx > 2) ArchivistColors.Gold else Color(0x55D7A75B)),
                            )
                            ChronoStep("III · Хроника", active = stepIdx == 3, done = false)
                        }

                        Spacer(Modifier.height(6.dp))
                        Text(
                            text = footerNote,
                            color = Color(0xFFC7B093),
                            fontSize = 11.sp,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            }

            // Top gears crest + Parchment Scroll Ribbon straddling top Card border (50% above / 50% inside)
            Column(
                modifier = Modifier.align(Alignment.TopCenter),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Canvas(modifier = Modifier.size(width = 110.dp, height = 16.dp)) {
                    val cMain = Offset(size.width * 0.5f, size.height * 0.75f)
                    val cLeft = Offset(size.width * 0.25f, size.height * 0.90f)
                    val cRight = Offset(size.width * 0.75f, size.height * 0.90f)
                    rotate(if (isActive) spinSlow else 0f, cMain) {
                        drawCircle(Color(0xFFD8A759), 10.dp.toPx(), cMain, style = Stroke(1.8.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(5f, 3f))))
                    }
                    rotate(if (isActive) spinRev else 0f, cLeft) {
                        drawCircle(Color(0xFFB6833E), 6.dp.toPx(), cLeft, style = Stroke(1.8.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(4f, 3f))))
                    }
                    rotate(if (isActive) spinRev else 0f, cRight) {
                        drawCircle(Color(0xFFB6833E), 6.dp.toPx(), cRight, style = Stroke(1.8.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(4f, 3f))))
                    }
                }
                Box(
                    modifier = Modifier
                        .widthIn(min = 250.dp, max = 310.dp)
                        .height(38.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Image(
                        painter = painterResource(R.drawable.img_series_scroll_badge),
                        contentDescription = null,
                        contentScale = ContentScale.FillBounds,
                        modifier = Modifier.matchParentSize(),
                    )
                    Text(
                        text = "ПРИОБЩЕНИЕ К ЗНАНИЯМ",
                        color = Color(0xFF24160D),
                        fontSize = 11.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Serif,
                        letterSpacing = 0.6.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(horizontal = 28.dp),
                    )
                }
            }

            // Bottom scroll button straddling bottom Card border (below footerNote)
            Box(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .widthIn(min = 260.dp, max = 320.dp)
                    .height(42.dp)
                    .clickable(onClick = onContinueInBackground),
                contentAlignment = Alignment.Center,
            ) {
                Image(
                    painter = painterResource(R.drawable.img_series_scroll_badge),
                    contentDescription = null,
                    contentScale = ContentScale.FillBounds,
                    modifier = Modifier.matchParentSize(),
                )
                Text(
                    text = if (isActive) "Продолжить в фоновом режиме" else "Закрыть",
                    color = Color(0xFF24160B),
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Serif,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(horizontal = 30.dp),
                )
            }
        }
    }
}

@Composable
private fun ChronoStep(label: String, active: Boolean, done: Boolean) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Box(
            modifier = Modifier
                .size(7.dp)
                .clip(CircleShape)
                .background(
                    when {
                        active -> Color(0xFFF4CE7C)
                        done -> Color(0xFFC99141)
                        else -> Color(0xFF22140C)
                    }
                )
                .border(1.dp, if (active || done) Color(0xFFF2CB7F) else Color(0x73D7A75B), CircleShape),
        )
        Text(
            text = label,
            color = when {
                active -> Color(0xFFF7DFB0)
                done -> Color(0xFFDFC397)
                else -> Color(0x8FD7BE98)
            },
            fontSize = 10.sp,
            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
            fontFamily = FontFamily.Serif,
        )
    }
}
