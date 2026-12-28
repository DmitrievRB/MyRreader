//go:build !windows

package winstate

// GetMonitorAreas returns nil on non-Windows targets where Win32 monitor enumeration is unavailable.
func GetMonitorAreas() []MonitorArea {
	return nil
}
