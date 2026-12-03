//go:build !windows

package storage

// DiskUsage на не-Windows системах не реализован.
func DiskUsage(path string) (free, total uint64, ok bool) {
	return 0, 0, false
}
