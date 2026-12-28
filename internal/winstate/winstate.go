package winstate

import (
	"math"

	"MyRreader/internal/models"
)

const (
	// dwmBorderTolerance allows Windows 10/11 invisible 7px shadow/resize borders
	// when a window is snapped to monitor edges without shifting it on restart.
	dwmBorderTolerance = 16

	// minVisibleTitleHeight ensures the window's draggable titlebar remains reachable.
	minVisibleTitleHeight = 48
)

// MonitorArea describes a display's usable work area in virtual-screen coordinates
// along with its DPI scale relative to 96 DPI.
type MonitorArea struct {
	WorkLeft   int
	WorkTop    int
	WorkRight  int
	WorkBottom int
	ScaleX     float64
	ScaleY     float64
	Primary    bool
}

// WorkWidth returns the physical width of the monitor's usable work area.
func (m MonitorArea) WorkWidth() int {
	if m.WorkRight <= m.WorkLeft {
		return 0
	}
	return m.WorkRight - m.WorkLeft
}

// WorkHeight returns the physical height of the monitor's usable work area.
func (m MonitorArea) WorkHeight() int {
	if m.WorkBottom <= m.WorkTop {
		return 0
	}
	return m.WorkBottom - m.WorkTop
}

func (m MonitorArea) effectiveScaleX() float64 {
	if m.ScaleX <= 0 {
		return 1.0
	}
	return m.ScaleX
}

func (m MonitorArea) effectiveScaleY() float64 {
	if m.ScaleY <= 0 {
		return 1.0
	}
	return m.ScaleY
}

// Sanitize clamps window geometry, position, and state against active monitors so
// a disconnected display, changed resolution, or corrupt/minimised coordinates can
// never leave the window off-screen or oversized.
func Sanitize(ws models.WindowState, monitors []MonitorArea, minW, minH, defW, defH int) models.WindowState {
	if defW <= 0 {
		defW = models.DefaultWindowWidth
	}
	if defH <= 0 {
		defH = models.DefaultWindowHeight
	}
	if minW <= 0 {
		minW = models.MinWindowWidth
	}
	if minH <= 0 {
		minH = models.MinWindowHeight
	}

	out := ws
	if out.Width <= 0 {
		out.Width = defW
	}
	if out.Height <= 0 {
		out.Height = defH
	}
	if out.Width < minW {
		out.Width = minW
	}
	if out.Height < minH {
		out.Height = minH
	}

	// Discard clearly invalid / minimised sentinel coordinates (e.g. -32000 on Windows).
	if out.HasPosition && (out.X <= -20000 || out.Y <= -20000 || out.X >= 30000 || out.Y >= 30000) {
		out.HasPosition = false
		out.X = 0
		out.Y = 0
	}

	if len(monitors) == 0 {
		return out
	}

	target, foundOverlap := pickTargetMonitor(out, monitors)
	scaleX := target.effectiveScaleX()
	scaleY := target.effectiveScaleY()

	workW := target.WorkWidth()
	workH := target.WorkHeight()
	if workW > 0 {
		maxLogW := int(math.Floor(float64(workW) / scaleX))
		effMinW := minInt(minW, maxLogW)
		if effMinW < 320 && maxLogW >= 320 {
			effMinW = 320
		}
		out.Width = clampInt(out.Width, effMinW, maxLogW)
	}
	if workH > 0 {
		maxLogH := int(math.Floor(float64(workH) / scaleY))
		effMinH := minInt(minH, maxLogH)
		if effMinH < 240 && maxLogH >= 240 {
			effMinH = 240
		}
		out.Height = clampInt(out.Height, effMinH, maxLogH)
	}

	if !out.HasPosition {
		return out
	}

	physW := int(math.Round(float64(out.Width) * scaleX))
	physH := int(math.Round(float64(out.Height) * scaleY))

	if !foundOverlap {
		// Previously on a disconnected monitor or completely off-screen:
		// center within target monitor's usable work area.
		out.X = target.WorkLeft + maxInt(0, (workW-physW)/2)
		out.Y = target.WorkTop + maxInt(0, (workH-physH)/2)
		return out
	}

	// Preserve Windows Snap / DWM border positions when the window already fits comfortably
	// inside the target monitor's work area within DWM border tolerance.
	withinX := out.X >= target.WorkLeft-dwmBorderTolerance &&
		out.X+physW <= target.WorkRight+dwmBorderTolerance
	withinY := out.Y >= target.WorkTop-dwmBorderTolerance &&
		out.Y+physH <= target.WorkBottom+dwmBorderTolerance

	if withinX && withinY {
		return out
	}

	// Clamp edges back inside the visible monitor work area.
	maxX := target.WorkLeft
	if workW > physW {
		maxX = target.WorkRight - physW
	}
	maxY := target.WorkTop
	if workH > physH {
		maxY = target.WorkBottom - physH
	}
	if !withinX {
		out.X = clampInt(out.X, target.WorkLeft, maxX)
	}
	if !withinY {
		out.Y = clampInt(out.Y, target.WorkTop, maxY)
	}
	return out
}

// WailsSetPositionOffset converts virtual-screen coordinates (targetX, targetY) into
// the monitor-work-area-relative arguments expected by Wails Windows WindowSetPosition
// given the window's current position (curX, curY).
func WailsSetPositionOffset(targetX, targetY, curX, curY int, monitors []MonitorArea) (int, int) {
	if len(monitors) == 0 {
		return targetX, targetY
	}
	curMon := monitorForPoint(curX, curY, monitors)
	return targetX - curMon.WorkLeft, targetY - curMon.WorkTop
}

func pickTargetMonitor(ws models.WindowState, monitors []MonitorArea) (MonitorArea, bool) {
	primary := primaryMonitor(monitors)
	if !ws.HasPosition {
		return primary, false
	}

	bestIdx := -1
	bestArea := int64(0)
	for i, mon := range monitors {
		physW := int(math.Round(float64(ws.Width) * mon.effectiveScaleX()))
		physH := int(math.Round(float64(ws.Height) * mon.effectiveScaleY()))

		interLeft := maxInt(ws.X, mon.WorkLeft)
		interTop := maxInt(ws.Y, mon.WorkTop)
		interRight := minInt(ws.X+physW, mon.WorkRight)
		interBottom := minInt(ws.Y+physH, mon.WorkBottom)

		if interRight <= interLeft || interBottom <= interTop {
			continue
		}

		// Require meaningful visible intersection including top titlebar region.
		interW := interRight - interLeft
		interH := interBottom - interTop
		minNeedW := minInt(160, maxInt(1, physW/3))
		minNeedH := minInt(minVisibleTitleHeight, maxInt(1, physH/4))
		titleVisible := ws.Y >= mon.WorkTop-dwmBorderTolerance && ws.Y+minVisibleTitleHeight <= mon.WorkBottom

		if interW < minNeedW || interH < minNeedH || !titleVisible {
			continue
		}

		area := int64(interW) * int64(interH)
		if area > bestArea {
			bestArea = area
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		return monitors[bestIdx], true
	}
	return primary, false
}

func monitorForPoint(x, y int, monitors []MonitorArea) MonitorArea {
	for _, mon := range monitors {
		if x >= mon.WorkLeft-dwmBorderTolerance && x < mon.WorkRight+dwmBorderTolerance &&
			y >= mon.WorkTop-dwmBorderTolerance && y < mon.WorkBottom+dwmBorderTolerance {
			return mon
		}
	}
	return primaryMonitor(monitors)
}

func primaryMonitor(monitors []MonitorArea) MonitorArea {
	for _, mon := range monitors {
		if mon.Primary {
			return mon
		}
	}
	return monitors[0]
}

func clampInt(v, minVal, maxVal int) int {
	if maxVal < minVal {
		return minVal
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
