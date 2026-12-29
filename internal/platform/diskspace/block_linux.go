package diskspace

import "syscall"

func blockBytes(disk syscall.Statfs_t) int64 { return disk.Frsize }
