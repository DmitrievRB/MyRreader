package com.myreader.app.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.myreader.app.R

object ArchivistColors {
    val Gold = Color(0xFFDFB36B)
    val GoldBright = Color(0xFFF0CC88)
    val GoldBorder = Color(0xFF9A7648)
    val GoldBorderMuted = Color(0xFF7D5D35)
    val Cream = Color(0xFFEFE4D2)
    val MutedCream = Color(0xFFC7B093)
    val DarkLeather = Color(0xFF211208)
    val ParchmentBg = Color(0xFFFBF8F1)
    val InkText = Color(0xFF24160B)
    val StatusGreen = Color(0xFF4ADE80)
    val StatusAmber = Color(0xFFF59E0B)
}

@Composable
fun LeatherBackground(
    modifier: Modifier = Modifier,
    content: @Composable BoxScope.() -> Unit,
) {
    Box(modifier = modifier) {
        Image(
            painter = painterResource(R.drawable.bg_leather_texture),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.fillMaxSize(),
        )
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.radialGradient(
                        colors = listOf(
                            Color(0x0DFFD69C),
                            Color(0x6B0C0603),
                        )
                    )
                ),
        )
        content()
    }
}

@Composable
fun CopperRivet(
    size: Dp = 10.dp,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(
                Brush.radialGradient(
                    colors = listOf(
                        Color(0xFFF3D496),
                        Color(0xFFC48A41),
                        Color(0xFF6E4619),
                        Color(0xFF40260B),
                    )
                )
            )
            .border(1.dp, Color(0xEB180C05), CircleShape),
    )
}

@Composable
fun ArchivistGoldBorderBox(
    modifier: Modifier = Modifier,
    cornerRadius: Dp = 10.dp,
    showCornerRivets: Boolean = true,
    backgroundBrush: Brush = Brush.verticalGradient(
        listOf(Color(0x8A2E1E14), Color(0xB31A100A)),
    ),
    content: @Composable BoxScope.() -> Unit,
) {
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(cornerRadius))
            .background(backgroundBrush)
            .drawBehind {
                val r = cornerRadius.toPx()
                drawRoundRect(
                    color = ArchivistColors.GoldBorder,
                    cornerRadius = CornerRadius(r, r),
                    style = Stroke(width = 1.4.dp.toPx()),
                )
                val inset = 4.dp.toPx()
                drawRoundRect(
                    color = ArchivistColors.GoldBorderMuted.copy(alpha = 0.75f),
                    topLeft = Offset(inset, inset),
                    size = Size(size.width - inset * 2, size.height - inset * 2),
                    cornerRadius = CornerRadius((r - 3.dp.toPx()).coerceAtLeast(2f)),
                    style = Stroke(width = 0.9.dp.toPx()),
                )
            },
    ) {
        if (showCornerRivets) {
            CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.TopStart).padding(6.dp))
            CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.TopEnd).padding(6.dp))
            CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.BottomStart).padding(6.dp))
            CopperRivet(size = 7.dp, modifier = Modifier.align(Alignment.BottomEnd).padding(6.dp))
        }
        content()
    }
}

@Composable
fun LeatherClasp(modifier: Modifier = Modifier) {
    Box(
        modifier = modifier
            .width(28.dp)
            .height(24.dp)
            .clip(RoundedCornerShape(topStart = 4.dp, topEnd = 4.dp, bottomStart = 14.dp, bottomEnd = 14.dp))
            .background(Color(0xFF4A2E1B))
            .border(
                1.dp,
                ArchivistColors.GoldBorder,
                RoundedCornerShape(topStart = 4.dp, topEnd = 4.dp, bottomStart = 14.dp, bottomEnd = 14.dp),
            )
            .drawBehind {
                val inset = 2.5.dp.toPx()
                drawRoundRect(
                    color = Color(0x8CD4A86C),
                    topLeft = Offset(inset, inset),
                    size = Size(size.width - inset * 2, size.height - inset * 2),
                    cornerRadius = CornerRadius(10.dp.toPx()),
                    style = Stroke(
                        width = 1.dp.toPx(),
                        pathEffect = PathEffect.dashPathEffect(floatArrayOf(5f, 4f)),
                    ),
                )
            },
        contentAlignment = Alignment.Center,
    ) {
        CopperRivet(size = 7.dp)
    }
}

@Composable
fun GoldDriveIcon(
    modifier: Modifier = Modifier.size(24.dp),
    tint: Color = ArchivistColors.Gold,
) {
    Canvas(modifier = modifier) {
        val w = size.width
        val h = size.height
        val p1 = Path().apply {
            moveTo(w * 0.32f, h * 0.15f)
            lineTo(w * 0.05f, h * 0.62f)
            lineTo(w * 0.19f, h * 0.87f)
            lineTo(w * 0.46f, h * 0.40f)
            close()
        }
        val p2 = Path().apply {
            moveTo(w * 0.68f, h * 0.15f)
            lineTo(w * 0.39f, h * 0.15f)
            lineTo(w * 0.67f, h * 0.62f)
            lineTo(w * 0.95f, h * 0.62f)
            close()
        }
        val p3 = Path().apply {
            moveTo(w * 0.40f, h * 0.62f)
            lineTo(w * 0.26f, h * 0.87f)
            lineTo(w * 0.83f, h * 0.87f)
            lineTo(w * 0.96f, h * 0.62f)
            close()
        }
        drawPath(p1, tint)
        drawPath(p2, tint)
        drawPath(p3, tint)
    }
}

@Composable
fun QuillIcon(
    modifier: Modifier = Modifier.size(22.dp),
    tint: Color = ArchivistColors.Gold,
) {
    Canvas(modifier = modifier) {
        val w = size.width
        val h = size.height
        val feather = Path().apply {
            moveTo(w * 0.84f, h * 0.16f)
            cubicTo(w * 0.62f, h * 0.17f, w * 0.42f, h * 0.32f, w * 0.32f, h * 0.56f)
            lineTo(w * 0.23f, h * 0.78f)
            lineTo(w * 0.45f, h * 0.69f)
            cubicTo(w * 0.69f, h * 0.59f, w * 0.84f, h * 0.39f, w * 0.84f, h * 0.16f)
            close()
        }
        drawPath(feather, tint.copy(alpha = 0.26f))
        drawPath(feather, tint, style = Stroke(width = 1.5.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
        drawLine(
            color = tint,
            start = Offset(w * 0.16f, h * 0.84f),
            end = Offset(w * 0.64f, h * 0.36f),
            strokeWidth = 1.5.dp.toPx(),
            cap = StrokeCap.Round,
        )
    }
}

@Composable
fun FlourishSIcon(
    modifier: Modifier = Modifier.width(26.dp).height(12.dp),
    tint: Color = ArchivistColors.Gold,
) {
    Canvas(modifier = modifier) {
        val w = size.width
        val h = size.height
        val path = Path().apply {
            moveTo(w * 0.04f, h * 0.52f)
            lineTo(w * 0.58f, h * 0.52f)
            cubicTo(w * 0.72f, h * 0.52f, w * 0.78f, h * 0.20f, w * 0.88f, h * 0.28f)
            cubicTo(w * 0.96f, h * 0.35f, w * 0.96f, h * 0.72f, w * 0.86f, h * 0.78f)
            cubicTo(w * 0.77f, h * 0.82f, w * 0.72f, h * 0.66f, w * 0.76f, h * 0.52f)
        }
        drawPath(path, tint, style = Stroke(width = 1.4.dp.toPx(), cap = StrokeCap.Round))
    }
}

@Composable
fun BookWithBookmarkIcon(
    modifier: Modifier = Modifier.size(36.dp),
    tint: Color = ArchivistColors.Gold,
) {
    Canvas(modifier = modifier) {
        val w = size.width
        val h = size.height
        drawRoundRect(
            color = tint,
            topLeft = Offset(w * 0.16f, h * 0.08f),
            size = Size(w * 0.68f, h * 0.84f),
            cornerRadius = CornerRadius(4.dp.toPx()),
        )
        // Spine cut
        drawLine(
            color = ArchivistColors.DarkLeather,
            start = Offset(w * 0.28f, h * 0.10f),
            end = Offset(w * 0.28f, h * 0.90f),
            strokeWidth = 1.4.dp.toPx(),
        )
        // Bookmark ribbon
        val ribbon = Path().apply {
            moveTo(w * 0.52f, h * 0.08f)
            lineTo(w * 0.72f, h * 0.08f)
            lineTo(w * 0.72f, h * 0.44f)
            lineTo(w * 0.62f, h * 0.34f)
            lineTo(w * 0.52f, h * 0.44f)
            close()
        }
        drawPath(ribbon, ArchivistColors.DarkLeather)
    }
}

@Composable
fun OpenBookIcon(
    modifier: Modifier = Modifier.size(30.dp),
    tint: Color = ArchivistColors.Gold,
) {
    Canvas(modifier = modifier) {
        val w = size.width
        val h = size.height
        val leftPage = Path().apply {
            moveTo(w * 0.50f, h * 0.26f)
            cubicTo(w * 0.35f, h * 0.16f, w * 0.18f, h * 0.18f, w * 0.10f, h * 0.24f)
            lineTo(w * 0.10f, h * 0.82f)
            cubicTo(w * 0.20f, h * 0.76f, w * 0.35f, h * 0.76f, w * 0.50f, h * 0.86f)
            close()
        }
        val rightPage = Path().apply {
            moveTo(w * 0.50f, h * 0.26f)
            cubicTo(w * 0.65f, h * 0.16f, w * 0.82f, h * 0.18f, w * 0.90f, h * 0.24f)
            lineTo(w * 0.90f, h * 0.82f)
            cubicTo(w * 0.80f, h * 0.76f, w * 0.65f, h * 0.76f, w * 0.50f, h * 0.86f)
            close()
        }
        drawPath(leftPage, tint.copy(alpha = 0.22f))
        drawPath(rightPage, tint.copy(alpha = 0.22f))
        drawPath(leftPage, tint, style = Stroke(width = 1.6.dp.toPx(), join = StrokeJoin.Round))
        drawPath(rightPage, tint, style = Stroke(width = 1.6.dp.toPx(), join = StrokeJoin.Round))
    }
}
