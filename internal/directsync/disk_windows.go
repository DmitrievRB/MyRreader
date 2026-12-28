//go:build windows

package directsync

import (
	"golang.org/x/sys/windows"
)

func diskQuotaForDir(dir string) (usedBytes, totalBytes int64, known bool) {
	p16, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, false
	}
	var freeBytesAvailable uint64
	var totalNumberOfBytes uint64
	var totalNumberOfFreeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(p16, &freeBytesAvailable, &totalNumberOfBytes, &totalNumberOfFreeBytes); err != nil {
		return 0, 0, false
	}
	if totalNumberOfBytes == 0 {
		return 0, 0, false
	}
	used := int64(0)
	if totalNumberOfBytes >= freeBytesAvailable {
		used = int64(totalNumberOfBytes - freeBytesAvailable)
	}
	return used, int64(totalNumberOfBytes), true
}
