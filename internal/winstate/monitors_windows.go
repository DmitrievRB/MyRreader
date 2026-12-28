//go:build windows

package winstate

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winMonitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

const monitorInfoPrimaryFlag = 1

var (
	user32DLL               = windows.NewLazySystemDLL("user32.dll")
	procEnumDisplayMonitors = user32DLL.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW     = user32DLL.NewProc("GetMonitorInfoW")

	shcoreDLL            = windows.NewLazySystemDLL("shcore.dll")
	procGetDpiForMonitor = shcoreDLL.NewProc("GetDpiForMonitor")
)

// GetMonitorAreas returns the usable work areas and DPI scale factors of all active displays.
func GetMonitorAreas() []MonitorArea {
	var monitors []MonitorArea
	cb := syscall.NewCallback(func(hMonitor, hdcMonitor uintptr, lprcMonitor *winRect, dwData uintptr) uintptr {
		var mi winMonitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		ret, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&mi)))
		if ret == 0 {
			return 1
		}

		scaleX, scaleY := 1.0, 1.0
		if procGetDpiForMonitor.Find() == nil {
			var dpiX, dpiY uint32
			r, _, _ := procGetDpiForMonitor.Call(
				hMonitor,
				0, // MDT_EFFECTIVE_DPI
				uintptr(unsafe.Pointer(&dpiX)),
				uintptr(unsafe.Pointer(&dpiY)),
			)
			if r == 0 && dpiX > 0 && dpiY > 0 {
				scaleX = float64(dpiX) / 96.0
				scaleY = float64(dpiY) / 96.0
			}
		}

		monitors = append(monitors, MonitorArea{
			WorkLeft:   int(mi.RcWork.Left),
			WorkTop:    int(mi.RcWork.Top),
			WorkRight:  int(mi.RcWork.Right),
			WorkBottom: int(mi.RcWork.Bottom),
			ScaleX:     scaleX,
			ScaleY:     scaleY,
			Primary:    (mi.DwFlags & monitorInfoPrimaryFlag) != 0,
		})
		return 1
	})

	_, _, _ = procEnumDisplayMonitors.Call(0, 0, cb, 0)
	return monitors
}
