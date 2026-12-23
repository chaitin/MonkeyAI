//go:build !linux

package selftest

import "errors"

func unmountNullNetNS(string) error {
	return errors.New("gVisor 自检仅支持 Linux")
}
