//go:build darwin || linux

package diskspace

import "testing"

func TestFreeSpaceOfAFolderIsPlausible(t *testing.T) {
	t.Parallel()
	if free, err := Free(t.TempDir()); err != nil || free < 1<<20 || free > 1<<50 {
		t.Errorf("Free = %d, %v; want between 1 MiB and 1 PiB", free, err)
	}
	if _, err := Free("/no/such/folder"); err == nil {
		t.Error("a missing folder has free space")
	}
}
