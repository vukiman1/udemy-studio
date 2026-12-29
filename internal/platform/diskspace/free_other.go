//go:build !darwin && !linux

package diskspace

import "errors"

var ErrUnsupported = errors.New("free disk space cannot be read on this system")

func Free(string) (int64, error) { return 0, ErrUnsupported }
