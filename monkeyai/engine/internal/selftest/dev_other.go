//go:build !linux

package selftest

import "errors"

func prepareSelftestDev(string) error {
	return errors.New("Firecracker 自检仅支持 Linux")
}
