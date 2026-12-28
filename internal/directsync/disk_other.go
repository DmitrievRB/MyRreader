//go:build !windows

package directsync

func diskQuotaForDir(_ string) (usedBytes, totalBytes int64, known bool) {
	return 0, 0, false
}
