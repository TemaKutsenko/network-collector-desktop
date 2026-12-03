//go:build windows

package storage

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// DiskUsage возвращает свободное и общее место на диске, где лежит path
// (если каталога ещё нет, берётся ближайший существующий родительский).
func DiskUsage(path string) (free, total uint64, ok bool) {
	p := path
	for {
		if _, err := os.Stat(p); err == nil {
			break
		}
		parent := filepath.Dir(p)
		if parent == p {
			return 0, 0, false
		}
		p = parent
	}
	ptr, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return 0, 0, false
	}
	var avail, tot, totFree uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &avail, &tot, &totFree); err != nil {
		return 0, 0, false
	}
	return avail, tot, true
}
