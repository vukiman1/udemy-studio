//go:build darwin || linux

package diskspace

import (
	"fmt"
	"syscall"
)

func Free(dir string) (int64, error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(dir, &disk); err != nil {
		return 0, fmt.Errorf("read the free space of %s: %w", dir, err)
	}
	return int64(disk.Bavail) * blockBytes(disk), nil //nolint:gosec // reason: no disk has that many blocks
}
