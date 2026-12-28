package com.myreader.app.reader

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.myreader.app.library.LibraryCatalogHelper
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.roundToInt
import kotlin.math.sin

@Composable
internal fun CheckerboardCanvas(modifier: Modifier = Modifier) {
    Canvas(modifier = modifier) {
        val cell = 6.dp.toPx()
        val cols = (size.width / cell).toInt() + 1
        val rows = (size.height / cell).toInt() + 1
        for (r in 0 until rows) {
            for (c in 0 until cols) {
                val light = (r + c) % 2 == 0
                drawRect(
                    color = if (light) Color(0xFFE0E0E0) else Color(0xFFAAAAAA),
                    topLeft = Offset(c * cell, r * cell),
                    size = Size(cell, cell),
                )
            }
        }
    }
}

@Composable
internal fun RgbaColorPickerDialog(
    title: String,
    initialArgb: Int,
    onDismiss: () -> Unit,
    onConfirm: (Int) -> Unit,
) {
    var r by remember(initialArgb) { mutableIntStateOf(android.graphics.Color.red(initialArgb)) }
    var g by remember(initialArgb) { mutableIntStateOf(android.graphics.Color.green(initialArgb)) }
    var b by remember(initialArgb) { mutableIntStateOf(android.graphics.Color.blue(initialArgb)) }
    var a by remember(initialArgb) { mutableIntStateOf(android.graphics.Color.alpha(initialArgb)) }
    var hexInput by remember(initialArgb) { mutableStateOf(argbToHex(initialArgb)) }

    val currentArgb = (a shl 24) or (r shl 16) or (g shl 8) or b
    val syncFromRgbA: (Int, Int, Int, Int) -> Unit = { nr, ng, nb, na ->
        r = nr.coerceIn(0, 255)
        g = ng.coerceIn(0, 255)
        b = nb.coerceIn(0, 255)
        a = na.coerceIn(0, 255)
        hexInput = argbToHex((a shl 24) or (r shl 16) or (g shl 8) or b)
    }

    val dialogBg = Color(0xFF1A1B1E)
    val cardBg = Color(0xFF222328)
    val cardBorder = Color(0xFF34363E)
    val pillBg = Color(0xFF18191D)
    val sliderAccent = Color(0xFF9FB0F0)

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Card(
            modifier = Modifier
                .fillMaxWidth(0.92f)
                .clip(RoundedCornerShape(22.dp)),
            colors = CardDefaults.cardColors(containerColor = dialogBg),
            border = BorderStroke(1.dp, cardBorder),
            shape = RoundedCornerShape(22.dp),
        ) {
            Column(
                modifier = Modifier.padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(
                    text = title,
                    color = Color.White,
                    fontSize = 18.sp,
                    fontWeight = FontWeight.SemiBold,
                )

                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = cardBg),
                    border = BorderStroke(1.dp, cardBorder),
                    shape = RoundedCornerShape(16.dp),
                ) {
                    Column(
                        modifier = Modifier.padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        RgbaChannelSliderRow("(R)", r, sliderAccent) { syncFromRgbA(it, g, b, a) }
                        RgbaChannelSliderRow("(G)", g, sliderAccent) { syncFromRgbA(r, it, b, a) }
                        RgbaChannelSliderRow("(B)", b, sliderAccent) { syncFromRgbA(r, g, it, a) }
                        RgbaChannelSliderRow("(A)", a, sliderAccent) { syncFromRgbA(r, g, b, it) }

                        HorizontalDivider(color = cardBorder, thickness = 1.dp)

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            // Vertical rounded preview swatch with checkerboard
                            Box(
                                modifier = Modifier
                                    .width(44.dp)
                                    .height(104.dp)
                                    .clip(RoundedCornerShape(12.dp))
                                    .border(1.dp, cardBorder, RoundedCornerShape(12.dp)),
                            ) {
                                CheckerboardCanvas(modifier = Modifier.fillMaxSize())
                                Box(
                                    modifier = Modifier
                                        .fillMaxSize()
                                        .background(Color(currentArgb)),
                                )
                            }

                            // Circular Color Wheel
                            Box(
                                modifier = Modifier
                                    .size(108.dp)
                                    .clip(RoundedCornerShape(14.dp))
                                    .border(1.dp, cardBorder, RoundedCornerShape(14.dp))
                                    .padding(4.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                ColorWheelCanvas(
                                    r = r,
                                    g = g,
                                    b = b,
                                    onRgbSelected = { nr, ng, nb -> syncFromRgbA(nr, ng, nb, a) },
                                )
                            }

                            // 3x3 quick colors grid
                            val quickColors = listOf(
                                listOf(Color(0xFFFF0000), Color(0xFFFFFFFF), Color(0xFFFFFF00)),
                                listOf(Color(0xFF00FF00), Color(0xFF888888), Color(0xFF00FFFF)),
                                listOf(Color(0xFF0000FF), Color(0xFF000000), Color(0xFFFF00FF)),
                            )
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .clip(RoundedCornerShape(8.dp))
                                    .background(Color(0xFF9E9E9E))
                                    .padding(4.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                quickColors.forEach { rowColors ->
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        rowColors.forEach { qc ->
                                            Box(
                                                modifier = Modifier
                                                    .weight(1f)
                                                    .height(28.dp)
                                                    .clip(RoundedCornerShape(4.dp))
                                                    .background(qc)
                                                    .clickable {
                                                        val argb = qc.toArgb()
                                                        syncFromRgbA(
                                                            android.graphics.Color.red(argb),
                                                            android.graphics.Color.green(argb),
                                                            android.graphics.Color.blue(argb),
                                                            a,
                                                        )
                                                    },
                                            )
                                        }
                                    }
                                }
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.End,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "HEX(RGB|ARGB):",
                                color = Color(0xFFC2C4CC),
                                fontSize = 12.sp,
                            )
                            Spacer(modifier = Modifier.width(8.dp))
                            OutlinedTextField(
                                value = hexInput,
                                onValueChange = { raw ->
                                    hexInput = raw
                                    LibraryCatalogHelper.normalizeHexColor(raw)?.let { norm ->
                                        val parsed = parseHexToArgb(norm, currentArgb)
                                        r = android.graphics.Color.red(parsed)
                                        g = android.graphics.Color.green(parsed)
                                        b = android.graphics.Color.blue(parsed)
                                        a = android.graphics.Color.alpha(parsed)
                                    }
                                },
                                modifier = Modifier.width(134.dp),
                                singleLine = true,
                                isError = !LibraryCatalogHelper.isValidHexColor(hexInput),
                                colors = OutlinedTextFieldDefaults.colors(
                                    focusedTextColor = Color.White,
                                    unfocusedTextColor = Color.White,
                                    focusedContainerColor = pillBg,
                                    unfocusedContainerColor = pillBg,
                                    focusedBorderColor = sliderAccent,
                                    unfocusedBorderColor = cardBorder,
                                ),
                            )
                        }
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    OutlinedButton(
                        onClick = onDismiss,
                        modifier = Modifier.weight(1f),
                        border = BorderStroke(1.dp, cardBorder),
                    ) {
                        Text("Отмена", color = Color(0xFFE5E6EB))
                    }
                    Button(
                        onClick = { onConfirm(currentArgb) },
                        modifier = Modifier.weight(1f),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = Color(0xFF4F556B),
                            contentColor = Color.White,
                        ),
                    ) {
                        Text("OK", fontWeight = FontWeight.SemiBold)
                    }
                }
            }
        }
    }
}

@Composable
private fun RgbaChannelSliderRow(
    label: String,
    value: Int,
    accent: Color,
    onValueChange: (Int) -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = label,
            color = Color(0xFFD0D2DA),
            fontSize = 12.sp,
            modifier = Modifier.width(26.dp),
        )
        Box(
            modifier = Modifier
                .width(46.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(Color(0xFF18191D))
                .border(1.dp, Color(0xFF34363E), RoundedCornerShape(10.dp))
                .padding(vertical = 4.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(text = value.toString(), color = Color.White, fontSize = 12.sp)
        }
        Slider(
            value = value.toFloat(),
            onValueChange = { onValueChange(it.roundToInt().coerceIn(0, 255)) },
            valueRange = 0f..255f,
            modifier = Modifier.weight(1f),
            colors = SliderDefaults.colors(
                thumbColor = accent,
                activeTrackColor = accent,
                inactiveTrackColor = Color(0xFF34363E),
            ),
        )
    }
}

@Composable
private fun ColorWheelCanvas(
    r: Int,
    g: Int,
    b: Int,
    onRgbSelected: (Int, Int, Int) -> Unit,
) {
    val hsv = remember(r, g, b) {
        FloatArray(3).also { android.graphics.Color.RGBToHSV(r, g, b, it) }
    }
    val pickAt: (Offset, Float) -> Unit = { pos, side ->
        val cx = side * 0.5f
        val cy = side * 0.5f
        val radius = side * 0.5f
        val dx = pos.x - cx
        val dy = pos.y - cy
        val dist = hypot(dx, dy).coerceAtMost(radius)
        val sat = (dist / radius).coerceIn(0f, 1f)
        var angleDeg = Math.toDegrees(atan2(dy.toDouble(), dx.toDouble())).toFloat()
        if (angleDeg < 0f) angleDeg += 360f
        val rgbInt = android.graphics.Color.HSVToColor(floatArrayOf(angleDeg, sat, 1f))
        onRgbSelected(
            android.graphics.Color.red(rgbInt),
            android.graphics.Color.green(rgbInt),
            android.graphics.Color.blue(rgbInt),
        )
    }

    Canvas(
        modifier = Modifier
            .fillMaxSize()
            .pointerInput(Unit) {
                detectTapGestures { offset ->
                    pickAt(offset, size.width.toFloat().coerceAtLeast(1f))
                }
            }
            .pointerInput(Unit) {
                detectDragGestures { change, _ ->
                    change.consume()
                    pickAt(change.position, size.width.toFloat().coerceAtLeast(1f))
                }
            },
    ) {
        val radius = size.minDimension * 0.5f
        val center = Offset(size.width * 0.5f, size.height * 0.5f)
        val hueSweep = Brush.sweepGradient(
            colors = listOf(
                Color.Red, Color.Yellow, Color.Green, Color.Cyan, Color.Blue, Color.Magenta, Color.Red,
            ),
            center = center,
        )
        drawCircle(brush = hueSweep, radius = radius, center = center)
        drawCircle(
            brush = Brush.radialGradient(
                colors = listOf(Color.White, Color.Transparent),
                center = center,
                radius = radius,
            ),
            radius = radius,
            center = center,
        )

        val rad = Math.toRadians(hsv[0].toDouble())
        val dist = hsv[1].coerceIn(0f, 1f) * radius
        val px = center.x + (cos(rad) * dist).toFloat()
        val py = center.y + (sin(rad) * dist).toFloat()
        drawCircle(color = Color.Black, radius = 5.dp.toPx(), center = Offset(px, py), style = Stroke(width = 2.dp.toPx()))
        drawCircle(color = Color.White, radius = 4.dp.toPx(), center = Offset(px, py), style = Stroke(width = 1.5.dp.toPx()))
    }
}
