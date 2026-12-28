package winstate

import (
	"testing"

	"MyRreader/internal/models"
)

func TestSanitize_OffScreenAndDisconnectedMonitor(t *testing.T) {
	primary := MonitorArea{
		WorkLeft:   0,
		WorkTop:    0,
		WorkRight:  1920,
		WorkBottom: 1040,
		ScaleX:     1.0,
		ScaleY:     1.0,
		Primary:    true,
	}

	// 1. Disconnected secondary monitor (previously at x = 2200) -> centered back on primary
	ws := models.WindowState{
		Width:       1200,
		Height:      800,
		X:           2200,
		Y:           100,
		HasPosition: true,
	}
	got := Sanitize(ws, []MonitorArea{primary}, 800, 600, 1200, 800)
	if got.X != 360 || got.Y != 120 {
		t.Fatalf("expected recentered (360, 120), got (%d, %d)", got.X, got.Y)
	}

	// 2. Windows minimised sentinel (-32000, -32000) -> HasPosition cleared, size restored to min/default
	minSentinel := models.WindowState{
		Width:       160,
		Height:      28,
		X:           -32000,
		Y:           -32000,
		HasPosition: true,
	}
	gotMin := Sanitize(minSentinel, []MonitorArea{primary}, 800, 600, 1200, 800)
	if gotMin.HasPosition || gotMin.Width != 800 || gotMin.Height != 600 {
		t.Fatalf("unexpected minimized sentinel sanitize: %+v", gotMin)
	}

	// 3. Partially off-screen right/bottom -> clamped inside work area
	edgeOff := models.WindowState{
		Width:       1000,
		Height:      700,
		X:           1500,
		Y:           600,
		HasPosition: true,
	}
	gotEdge := Sanitize(edgeOff, []MonitorArea{primary}, 800, 600, 1200, 800)
	if gotEdge.X != 920 || gotEdge.Y != 340 {
		t.Fatalf("expected clamped (920, 340), got (%d, %d)", gotEdge.X, gotEdge.Y)
	}

	// 4. Windows 10/11 Snap DWM invisible 7px border preserved without drift
	snapped := models.WindowState{
		Width:       960,
		Height:      1040,
		X:           -7,
		Y:           0,
		HasPosition: true,
	}
	gotSnap := Sanitize(snapped, []MonitorArea{primary}, 800, 600, 1200, 800)
	if gotSnap.X != -7 || gotSnap.Y != 0 {
		t.Fatalf("expected DWM snap border (-7, 0) preserved, got (%d, %d)", gotSnap.X, gotSnap.Y)
	}
}

func TestSanitize_HighDPIAndResolutionShrink(t *testing.T) {
	laptop := MonitorArea{
		WorkLeft:   0,
		WorkTop:    0,
		WorkRight:  1920,
		WorkBottom: 1020,
		ScaleX:     1.5,
		ScaleY:     1.5,
		Primary:    true,
	}

	// Saved 1600x1000 from 4K@100% opened on 1080p@150% (max logical 1280x680)
	ws := models.WindowState{
		Width:       1600,
		Height:      1000,
		X:           100,
		Y:           80,
		HasPosition: true,
	}
	got := Sanitize(ws, []MonitorArea{laptop}, 800, 600, 1200, 800)
	if got.Width != 1280 || got.Height != 680 {
		t.Fatalf("expected DPI-clamped size 1280x680, got %dx%d", got.Width, got.Height)
	}
}

func TestSanitize_MultiMonitorAndWailsOffset(t *testing.T) {
	monitors := []MonitorArea{
		{WorkLeft: 0, WorkTop: 40, WorkRight: 1920, WorkBottom: 1080, ScaleX: 1, ScaleY: 1, Primary: true},
		{WorkLeft: -1920, WorkTop: 0, WorkRight: 0, WorkBottom: 1040, ScaleX: 1, ScaleY: 1, Primary: false},
	}

	ws := models.WindowState{
		Width:       1100,
		Height:      750,
		X:           -1700,
		Y:           120,
		HasPosition: true,
	}
	got := Sanitize(ws, monitors, 800, 600, 1200, 800)
	if got.X != -1700 || got.Y != 120 {
		t.Fatalf("expected left secondary monitor position preserved, got (%d, %d)", got.X, got.Y)
	}

	// Window starts on primary monitor (workTop=40); offset must compensate for workTop=40
	ax, ay := WailsSetPositionOffset(got.X, got.Y, 360, 180, monitors)
	if ax != -1700 || ay != 80 {
		t.Fatalf("expected Wails offset (-1700, 80), got (%d, %d)", ax, ay)
	}
}
